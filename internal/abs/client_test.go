package abs

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientCoreAPI(t *testing.T) {
	var sawAuth bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer test-token" {
			sawAuth = true
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "user-1", "username": "test"})
		case r.URL.Path == "/api/libraries":
			_ = json.NewEncoder(w).Encode(map[string]any{"libraries": []map[string]any{{
				"id": "lib-1", "name": "Audiobooks", "mediaType": "book",
				"folders": []map[string]any{{"id": "folder-1", "path": "/audiobooks", "fullPath": "/srv/audiobooks"}},
			}}})
		case r.URL.Path == "/api/libraries/lib-1/items":
			if r.URL.Query().Get("limit") != "100" || r.URL.Query().Get("page") != "0" {
				http.Error(w, "bad pagination", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 1, "limit": 100, "page": 0,
				"results": []map[string]any{{"id": "item-1", "libraryId": "lib-1", "mediaType": "book", "media": map[string]any{"metadata": map[string]any{"title": "Fixture"}}}},
			})
		case r.URL.Path == "/api/items/item-1":
			if r.URL.Query().Get("expanded") != "1" {
				http.Error(w, "missing expanded=1", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "item-1", "libraryId": "lib-1", "mediaType": "book",
				"media": map[string]any{
					"metadata": map[string]any{"title": "Fixture"},
					"audioFiles": []map[string]any{{
						"ino": "123", "index": 1, "duration": 42.5,
						"metadata": map[string]any{"filename": "01.mp3", "path": "/books/fixture/01.mp3", "relPath": "01.mp3", "size": 99},
					}},
				},
				"libraryFiles": []map[string]any{{"ino": "123", "fileType": "audio", "metadata": map[string]any{"filename": "01.mp3"}}},
			})
		case r.URL.Path == "/api/items/item-1/file/123":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte("audio bytes"))
		case r.URL.Path == "/api/items/item-1/scan" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case r.URL.Path == "/api/libraries/lib-1/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"book": []map[string]any{{"libraryItem": map[string]any{"id": "item-1", "libraryId": "lib-1", "media": map[string]any{"metadata": map[string]any{"title": "Fixture"}}}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "test-token")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx := context.Background()
	if _, err := client.Me(ctx); err != nil {
		t.Fatalf("Me: %v", err)
	}
	libraries, err := client.Libraries(ctx)
	if err != nil || len(libraries) != 1 || libraries[0].ID != "lib-1" {
		t.Fatalf("Libraries = %+v, %v", libraries, err)
	}
	items, err := client.AllLibraryItems(ctx, "lib-1")
	if err != nil || len(items) != 1 || items[0].ID != "item-1" {
		t.Fatalf("AllLibraryItems = %+v, %v", items, err)
	}
	item, err := client.Item(ctx, "item-1")
	if err != nil {
		t.Fatalf("Item: %v", err)
	}
	if len(item.Media.AudioFiles) != 1 || item.Media.AudioFiles[0].Ino != "123" || item.Media.AudioFiles[0].Metadata.Filename != "01.mp3" {
		t.Fatalf("expanded audio files incorrect: %+v", item.Media.AudioFiles)
	}
	matches, err := client.SearchLibrary(ctx, "lib-1", "Fixture")
	if err != nil || len(matches) != 1 || matches[0].ID != "item-1" {
		t.Fatalf("SearchLibrary = %+v, %v", matches, err)
	}
	body, contentLength, err := client.DownloadFile(ctx, "item-1", "123")
	if err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}
	if contentLength != int64(len("audio bytes")) {
		t.Fatalf("download content length = %d", contentLength)
	}
	data, _ := io.ReadAll(body)
	_ = body.Close()
	if string(data) != "audio bytes" {
		t.Fatalf("download body = %q", data)
	}
	if err := client.ScanItem(ctx, "item-1"); err != nil {
		t.Fatalf("ScanItem: %v", err)
	}
	if !sawAuth {
		t.Fatal("fake server never saw bearer authorization")
	}
}

func TestNewClientRejectsCredentialOrQueryURLs(t *testing.T) {
	for _, rawURL := range []string{
		"http://user:password@example.com",
		"https://example.com?token=secret",
		"https://example.com#fragment",
		"file:///tmp/abs",
	} {
		if _, err := NewClient(rawURL, "token"); err == nil {
			t.Fatalf("NewClient(%q) unexpectedly succeeded", rawURL)
		}
	}
}

func TestClientErrorIncludesStatusWithoutToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "secret-token")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = client.Me(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Audiobookshelf's library search only matches book titles/subtitles/identifiers
// in the book bucket: author and series matches arrive in separate buckets, so
// a search for an author name returns zero book results unless the client
// merges them itself.
func TestSearchLibraryMergesAuthorsAndSeries(t *testing.T) {
	item := func(id, title string) map[string]any {
		return map[string]any{"id": id, "libraryId": "lib-1", "mediaType": "book", "media": map[string]any{"metadata": map[string]any{"title": title}}}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/libraries/lib-1/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"book":    []map[string]any{{"libraryItem": item("item-title", "Oryx and Crake")}},
				"authors": []map[string]any{{"id": "author-1", "name": "Margaret Atwood"}},
				"series": []map[string]any{{
					"series": map[string]any{"id": "series-1", "name": "MaddAddam"},
					"books":  []map[string]any{item("item-series", "MaddAddam"), item("item-title", "Oryx and Crake")},
				}},
			})
		case r.URL.Path == "/api/authors/author-1":
			if r.URL.Query().Get("include") != "items" {
				http.Error(w, "missing include=items", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":           "author-1",
				"name":         "Margaret Atwood",
				"libraryItems": []map[string]any{item("item-author", "The Year of the Flood"), item("item-title", "Oryx and Crake")},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "test-token")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	matches, err := client.SearchLibrary(context.Background(), "lib-1", "atwood")
	if err != nil {
		t.Fatalf("SearchLibrary: %v", err)
	}
	ids := make([]string, 0, len(matches))
	seen := map[string]bool{}
	for _, match := range matches {
		if seen[match.ID] {
			t.Fatalf("duplicate item %q in merged results", match.ID)
		}
		seen[match.ID] = true
		ids = append(ids, match.ID)
	}
	if len(ids) != 3 || ids[0] != "item-title" {
		t.Fatalf("merged ids = %v; want title match first plus deduped author/series books", ids)
	}
	for _, want := range []string{"item-author", "item-series"} {
		if !seen[want] {
			t.Fatalf("merged ids = %v; missing %s", ids, want)
		}
	}
}

// A failed author-items lookup must not sink an otherwise successful search:
// partial results beat an error for a search-as-you-type UI.
func TestSearchLibraryToleratesAuthorFetchFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/libraries/lib-1/search" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"book":    []map[string]any{{"libraryItem": map[string]any{"id": "item-1", "media": map[string]any{"metadata": map[string]any{"title": "Fixture"}}}}},
				"authors": []map[string]any{{"id": "author-1", "name": "Broken"}},
			})
			return
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "test-token")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	matches, err := client.SearchLibrary(context.Background(), "lib-1", "fixture")
	if err != nil || len(matches) != 1 {
		t.Fatalf("SearchLibrary = %+v, %v", matches, err)
	}
}
