package server

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/jeeftor/transcriber/internal/lemonade"
)

// Backend is one configured transcription server. Milestone 1/early Milestone
// 2 uses the same default model for every backend; capability-aware backend
// model selection is specified in spec/010-backends.md.
type Backend struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	BaseURL string           `json:"-"`
	Model   string           `json:"model"`
	Client  *lemonade.Client `json:"-"`
}

func NewBackends(baseURLs []string, model, apiKey string) ([]Backend, error) {
	backends := make([]Backend, 0, len(baseURLs))
	seen := make(map[string]bool)
	for _, rawURL := range baseURLs {
		baseURL := strings.TrimRight(strings.TrimSpace(rawURL), "/")
		if baseURL == "" {
			continue
		}
		if seen[baseURL] {
			continue
		}
		seen[baseURL] = true
		index := len(backends) + 1
		name := fmt.Sprintf("Lemonade %d", index)
		if parsed, err := url.Parse(baseURL); err == nil && parsed.Host != "" {
			name = "Lemonade " + parsed.Host
		}
		backends = append(backends, Backend{
			ID:      fmt.Sprintf("backend-%d", index),
			Name:    name,
			BaseURL: baseURL,
			Model:   model,
			Client:  lemonade.NewClient(baseURL, model, apiKey),
		})
	}
	if len(backends) == 0 {
		return nil, fmt.Errorf("at least one backend URL is required")
	}
	return backends, nil
}

func ParseBackendURLs(value, fallback string) []string {
	if value == "" {
		value = fallback
	}
	parts := strings.Split(value, ",")
	urls := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			urls = append(urls, trimmed)
		}
	}
	return urls
}
