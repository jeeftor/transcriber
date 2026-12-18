package lemonade

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jeeftor/transcriber/internal/transcribe"
)

// Client is a small OpenAI-compatible Lemonade transcription client.
type Client struct {
	BaseURL string
	Model   string
	APIKey  string
	HTTP    *http.Client
}

func NewClient(baseURL, model, apiKey string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Model:   model,
		APIKey:  apiKey,
		HTTP:    &http.Client{},
	}
}

// Health returns Lemonade's rich health response as generic JSON.
func (c *Client) Health(ctx context.Context) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/v1/health", nil)
	if err != nil {
		return nil, err
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("lemonade health returned %s: %s", resp.Status, errorBodySnippet(body, c.APIKey))
	}
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

// TranscribeFile streams one local audio file to /v1/audio/transcriptions and
// asks for verbose_json so future chapter detection has segment/word timings.
// The multipart body is an io.MultiReader rather than an in-memory buffer, so
// multi-GB audiobooks do not need to fit in RAM.
func (c *Client) TranscribeFile(ctx context.Context, path, displayName, model string) (transcribe.Transcript, []byte, error) {
	if model == "" {
		model = c.Model
	}
	if displayName == "" {
		displayName = filepath.Base(path)
	}
	if strings.ContainsAny(model, "\r\n") || strings.ContainsAny(displayName, "\r\n") {
		return transcribe.Transcript{}, nil, fmt.Errorf("model or display filename contains a newline")
	}

	file, err := os.Open(path)
	if err != nil {
		return transcribe.Transcript{}, nil, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return transcribe.Transcript{}, nil, err
	}

	boundary := multipart.NewWriter(io.Discard).Boundary()
	header, trailer := multipartBookends(boundary, model, displayName)
	body := io.MultiReader(bytes.NewReader(header), file, bytes.NewReader(trailer))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/audio/transcriptions", body)
	if err != nil {
		return transcribe.Transcript{}, nil, err
	}
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	req.Header.Set("Accept", "application/json")
	req.ContentLength = int64(len(header)) + stat.Size() + int64(len(trailer))
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return transcribe.Transcript{}, nil, err
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return transcribe.Transcript{}, nil, fmt.Errorf("read transcription response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return transcribe.Transcript{}, responseBody, fmt.Errorf("lemonade transcription returned %s: %s", resp.Status, errorBodySnippet(responseBody, c.APIKey))
	}

	var transcript transcribe.Transcript
	if err := json.Unmarshal(responseBody, &transcript); err != nil {
		return transcribe.Transcript{}, responseBody, fmt.Errorf("decode transcription response: %w", err)
	}
	if len(transcript.Segments) == 0 && strings.TrimSpace(transcript.Text) != "" {
		return transcribe.Transcript{}, responseBody, fmt.Errorf("model %q returned text without segment timestamps; select a model that supports timestamped transcripts", model)
	}
	if transcript.Model == "" {
		transcript.Model = model
	}
	return transcript, responseBody, nil
}

func errorBodySnippet(body []byte, apiKey string) string {
	text := strings.TrimSpace(string(body))
	if apiKey != "" {
		text = strings.ReplaceAll(text, apiKey, "[redacted-token]")
	}
	if len(text) > 4096 {
		text = text[:4096] + "…"
	}
	return text
}

func multipartBookends(boundary, model, filename string) ([]byte, []byte) {
	quoteEscaper := strings.NewReplacer("\\", "\\\\", "\"", "\\\"")
	escapedFilename := quoteEscaper.Replace(filename)

	var header bytes.Buffer
	writeField := func(name, value string) {
		fmt.Fprintf(&header, "--%s\r\nContent-Disposition: form-data; name=\"%s\"\r\n\r\n%s\r\n", boundary, name, value)
	}
	writeField("model", model)
	writeField("response_format", "verbose_json")
	fmt.Fprintf(&header, "--%s\r\nContent-Disposition: form-data; name=\"file\"; filename=\"%s\"\r\nContent-Type: application/octet-stream\r\n\r\n", boundary, escapedFilename)

	trailer := fmt.Sprintf("\r\n--%s--\r\n", boundary)
	return header.Bytes(), []byte(trailer)
}
