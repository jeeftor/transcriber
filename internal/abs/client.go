package abs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client is a small authenticated Audiobookshelf API client.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// NewClient constructs a client. Token may be empty for local tests, but real
// Audiobookshelf API access normally requires it.
func NewClient(baseURL, token string) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("Audiobookshelf server URL is empty")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid Audiobookshelf server URL %q", baseURL)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("invalid Audiobookshelf server URL scheme %q", parsed.Scheme)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, fmt.Errorf("Audiobookshelf server URL must not contain credentials, query, or fragment")
	}
	return &Client{
		baseURL: baseURL,
		token:   token,
		// Do not set http.Client.Timeout here: it covers response-body reads and
		// would truncate multi-GB streaming downloads long before the worker's
		// transcription context expires. Individual callers provide contexts.
		http: &http.Client{},
	}, nil
}

// BaseURL returns the configured server URL for display/logging. It contains
// no credential material because tokens are sent only as bearer headers.
func (c *Client) BaseURL() string { return c.baseURL }

func (c *Client) do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer resp.Body.Close()
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4097))
		text := strings.TrimSpace(string(message))
		if c.token != "" {
			text = strings.ReplaceAll(text, c.token, "[redacted-token]")
		}
		if len(text) > 4096 {
			text = text[:4096] + "…"
		}
		return nil, fmt.Errorf("audiobookshelf %s %s returned %s: %s", method, path, resp.Status, text)
	}
	return resp, nil
}

const metadataRequestTimeout = 30 * time.Second

func (c *Client) getJSON(ctx context.Context, path string, target any) error {
	ctx, cancel := context.WithTimeout(ctx, metadataRequestTimeout)
	defer cancel()
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(target)
}

// Me validates the token and returns Audiobookshelf's current-user payload.
func (c *Client) Me(ctx context.Context) (map[string]any, error) {
	var result map[string]any
	if err := c.getJSON(ctx, "/api/me", &result); err != nil {
		return nil, err
	}
	return result, nil
}

// Libraries returns all visible libraries.
func (c *Client) Libraries(ctx context.Context) ([]Library, error) {
	var result struct {
		Libraries []Library `json:"libraries"`
	}
	if err := c.getJSON(ctx, "/api/libraries", &result); err != nil {
		return nil, err
	}
	return result.Libraries, nil
}

// LibraryItems returns one page of library items.
func (c *Client) LibraryItems(ctx context.Context, libraryID string, limit, page int) (*LibraryItemsPage, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	if page < 0 {
		page = 0
	}
	path := fmt.Sprintf("/api/libraries/%s/items?limit=%d&page=%d", url.PathEscape(libraryID), limit, page)
	var result LibraryItemsPage
	if err := c.getJSON(ctx, path, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// AllLibraryItems pages through one library.
func (c *Client) AllLibraryItems(ctx context.Context, libraryID string) ([]LibraryItem, error) {
	const limit = 100
	var all []LibraryItem
	for page := 0; ; page++ {
		result, err := c.LibraryItems(ctx, libraryID, limit, page)
		if err != nil {
			return nil, err
		}
		all = append(all, result.Results...)
		if len(result.Results) == 0 || len(all) >= result.Total {
			return all, nil
		}
	}
}

// SearchLibrary searches a library using Audiobookshelf's library search API.
// Audiobookshelf matches only titles, subtitles, and identifiers in its book
// bucket: author matches arrive as bare author entities and series matches as
// series objects with embedded books. Both are merged here so that searching
// an author or series name surfaces the actual audiobooks, with title matches
// first and duplicates removed.
func (c *Client) SearchLibrary(ctx context.Context, libraryID, query string) ([]LibraryItem, error) {
	path := fmt.Sprintf("/api/libraries/%s/search?q=%s", url.PathEscape(libraryID), url.QueryEscape(query))
	var result struct {
		Results []LibraryItem `json:"results"`
		Book    []struct {
			LibraryItem LibraryItem `json:"libraryItem"`
		} `json:"book"`
		Authors []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"authors"`
		Series []struct {
			Books []LibraryItem `json:"books"`
		} `json:"series"`
	}
	if err := c.getJSON(ctx, path, &result); err != nil {
		return nil, err
	}
	if len(result.Results) > 0 {
		return result.Results, nil
	}

	seen := map[string]bool{}
	items := make([]LibraryItem, 0, len(result.Book))
	merge := func(item LibraryItem) {
		if item.ID == "" || seen[item.ID] {
			return
		}
		seen[item.ID] = true
		items = append(items, item)
	}
	for _, match := range result.Book {
		merge(match.LibraryItem)
	}

	// Author books need one follow-up request per author. Cap the fan-out so a
	// broad query cannot explode into dozens of lookups; failed lookups are
	// skipped because partial results beat an error in a search-as-you-type UI.
	const authorFetchCap = 3
	for i, author := range result.Authors {
		if i >= authorFetchCap {
			break
		}
		books, err := c.AuthorItems(ctx, author.ID)
		if err != nil {
			continue
		}
		for _, book := range books {
			merge(book)
		}
	}
	for _, series := range result.Series {
		for _, book := range series.Books {
			merge(book)
		}
	}
	return items, nil
}

// AuthorItems returns the library items written by one author.
func (c *Client) AuthorItems(ctx context.Context, authorID string) ([]LibraryItem, error) {
	var result struct {
		LibraryItems []LibraryItem `json:"libraryItems"`
	}
	if err := c.getJSON(ctx, "/api/authors/"+url.PathEscape(authorID)+"?include=items", &result); err != nil {
		return nil, err
	}
	return result.LibraryItems, nil
}

// Item returns one expanded library item.
func (c *Client) Item(ctx context.Context, itemID string) (*LibraryItem, error) {
	var result LibraryItem
	if err := c.getJSON(ctx, "/api/items/"+url.PathEscape(itemID)+"?expanded=1", &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// Cover opens a resized cover response. The caller must close the body.
func (c *Client) Cover(ctx context.Context, itemID string) (io.ReadCloser, error) {
	resp, err := c.do(ctx, http.MethodGet, "/api/items/"+url.PathEscape(itemID)+"/cover?width=256", nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// DownloadFile opens a streaming response for an item file. The caller must
// close the returned body. The returned size is the response Content-Length,
// or -1 when the server does not provide one.
func (c *Client) DownloadFile(ctx context.Context, itemID, ino string) (io.ReadCloser, int64, error) {
	path := fmt.Sprintf("/api/items/%s/file/%s", url.PathEscape(itemID), url.PathEscape(ino))
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, -1, err
	}
	return resp.Body, resp.ContentLength, nil
}

// ScanItem asks Audiobookshelf to rescan one item after sidecar publication.
func (c *Client) ScanItem(ctx context.Context, itemID string) error {
	ctx, cancel := context.WithTimeout(ctx, metadataRequestTimeout)
	defer cancel()
	resp, err := c.do(ctx, http.MethodPost, "/api/items/"+url.PathEscape(itemID)+"/scan", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// UpdateChapters replaces an item's chapter list. This is included in the low-
// level client early, but higher-level behavior must remain review-gated.
func (c *Client) UpdateChapters(ctx context.Context, itemID string, chapters []Chapter) error {
	ctx, cancel := context.WithTimeout(ctx, metadataRequestTimeout)
	defer cancel()
	payload, err := json.Marshal(map[string]any{"chapters": chapters})
	if err != nil {
		return err
	}
	resp, err := c.do(ctx, http.MethodPost, "/api/items/"+url.PathEscape(itemID)+"/chapters", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// SearchChapters asks Audiobookshelf's provider integration for Audible
// chapter data. Region is Audiobookshelf's lowercase region code; empty means
// the server default (us in current Audiobookshelf versions).
func (c *Client) SearchChapters(ctx context.Context, asin, region string) (*ChapterLookup, error) {
	asin = strings.TrimSpace(asin)
	if asin == "" {
		return nil, fmt.Errorf("asin is empty")
	}
	if region == "" {
		region = "us"
	}
	path := "/api/search/chapters?asin=" + url.QueryEscape(asin) + "&region=" + url.QueryEscape(region)
	var result ChapterLookup
	if err := c.getJSON(ctx, path, &result); err != nil {
		return nil, err
	}
	if result.Error != "" {
		return &result, fmt.Errorf("chapter lookup unavailable: %s", result.Error)
	}
	if len(result.Chapters) == 0 {
		return &result, fmt.Errorf("chapter lookup returned no chapters")
	}
	return &result, nil
}

// MatchItem asks Audiobookshelf to quick-match one book against a metadata
// provider. This can update the item metadata in Audiobookshelf; callers must
// treat it as a mutation and obtain user confirmation in interactive flows.
func (c *Client) MatchItem(ctx context.Context, itemID, provider string, overrideCover, overrideDetails bool) (*MatchResult, error) {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		provider = "audible"
	}
	payload, err := json.Marshal(map[string]any{
		"provider":        provider,
		"overrideCover":   overrideCover,
		"overrideDetails": overrideDetails,
	})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	resp, err := c.do(ctx, http.MethodPost, "/api/items/"+url.PathEscape(itemID)+"/match", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var result MatchResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode match response: %w", err)
	}
	return &result, nil
}
