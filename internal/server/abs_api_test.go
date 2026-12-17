package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jeeftor/transcriber/internal/abs"
)

func TestABSAPIEndpointsSanitizeLocalPaths(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "user-1", "username": "reader", "type": "user", "token": "must-not-leak"})
		case r.URL.Path == "/api/libraries":
			_ = json.NewEncoder(w).Encode(map[string]any{"libraries": []map[string]any{{
				"id": "lib-1", "name": "Audiobooks", "mediaType": "book",
				"folders": []map[string]any{{"id": "folder-1", "path": "/audiobooks", "fullPath": "/srv/private/audiobooks"}},
			}}})
		case r.URL.Path == "/api/libraries/lib-1/items":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 1, "limit": 100, "page": 0,
				"results": []map[string]any{{
					"id": "item-1", "libraryId": "lib-1", "mediaType": "book", "path": "/srv/private/audiobooks/Fixture",
					"media": map[string]any{"duration": 100, "size": 200, "numAudioFiles": 2, "metadata": map[string]any{"title": "Fixture", "authorName": "Author"}},
				}},
			})
		case r.URL.Path == "/api/libraries/lib-1/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"book": []map[string]any{{"libraryItem": map[string]any{
				"id": "item-1", "libraryId": "lib-1", "media": map[string]any{"duration": 100, "metadata": map[string]any{"title": "Fixture"}},
			}}}})
		case r.URL.Path == "/api/items/item-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "item-1", "libraryId": "lib-1", "mediaType": "book",
				"media": map[string]any{
					"duration": 100, "size": 200, "numAudioFiles": 2, "numChapters": 2,
					"metadata": map[string]any{"title": "Fixture", "authorName": "Author"},
					"audioFiles": []map[string]any{
						{"ino": "11", "index": 1, "duration": 50, "codec": "mp3", "metadata": map[string]any{"filename": "01.mp3", "path": "/srv/private/audiobooks/Fixture/01.mp3", "relPath": "01.mp3", "size": 100}},
						{"ino": "12", "index": 2, "duration": 50, "codec": "mp3", "metadata": map[string]any{"filename": "02.mp3", "path": "/srv/private/audiobooks/Fixture/02.mp3", "relPath": "02.mp3", "size": 100}},
					},
					"ebookFile": map[string]any{"ino": "99", "metadata": map[string]any{"filename": "book.epub", "path": "/srv/private/audiobooks/Fixture/book.epub", "relPath": "book.epub"}},
				},
				"libraryFiles": []map[string]any{
					{"ino": "11", "fileType": "audio", "metadata": map[string]any{"filename": "01.mp3", "path": "/srv/private/audiobooks/Fixture/01.mp3", "relPath": "01.mp3"}},
					{"ino": "13", "fileType": "unknown", "metadata": map[string]any{"filename": "01.vtt", "path": "/srv/private/audiobooks/Fixture/01.vtt", "relPath": "01.vtt"}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()

	client, err := abs.NewClient(backend.URL, "secret")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	api := httptest.NewServer(NewServer(nil, nil, Config{ABSClient: client, ABSLibraryRoots: []string{"/local/library"}}).Routes())
	defer api.Close()

	t.Run("status", func(t *testing.T) {
		body := getBody(t, api.URL+"/api/abs/status")
		if !strings.Contains(body, "\"ok\":true") || !strings.Contains(body, "reader") {
			t.Fatalf("unexpected status body: %s", body)
		}
		if strings.Contains(body, "must-not-leak") || strings.Contains(body, "secret") {
			t.Fatalf("status leaked token material: %s", body)
		}
	})

	t.Run("libraries", func(t *testing.T) {
		body := getBody(t, api.URL+"/api/abs/libraries")
		if !strings.Contains(body, "Audiobooks") {
			t.Fatalf("libraries missing fixture: %s", body)
		}
		if strings.Contains(body, "/srv/private") || strings.Contains(body, "/audiobooks") || strings.Contains(body, "fullPath") || strings.Contains(body, "\"path\"") {
			t.Fatalf("libraries leaked server-local path: %s", body)
		}
	})

	t.Run("items", func(t *testing.T) {
		body := getBody(t, api.URL+"/api/abs/libraries/lib-1/items")
		if !strings.Contains(body, "Fixture") || !strings.Contains(body, "\"num_audio_files\":2") {
			t.Fatalf("unexpected items body: %s", body)
		}
		if strings.Contains(body, "/srv/private") || strings.Contains(body, "\"path\"") {
			t.Fatalf("items leaked server-local path: %s", body)
		}
	})

	t.Run("search", func(t *testing.T) {
		body := getBody(t, api.URL+"/api/abs/libraries/lib-1/items?q=Fixture")
		if !strings.Contains(body, "Fixture") {
			t.Fatalf("unexpected search body: %s", body)
		}
	})

	t.Run("detail", func(t *testing.T) {
		body := getBody(t, api.URL+"/api/abs/items/item-1")
		for _, want := range []string{"01.mp3", "02.mp3", "book.epub", "\"chapter_count\":2"} {
			if !strings.Contains(body, want) {
				t.Fatalf("detail missing %s: %s", want, body)
			}
		}
		if strings.Contains(body, "/srv/private") || strings.Contains(body, "\"path\"") {
			t.Fatalf("detail leaked server-local path: %s", body)
		}
	})
}

func TestABSAPIUnconfigured(t *testing.T) {
	api := httptest.NewServer(NewServer(nil, nil, Config{}).Routes())
	defer api.Close()
	resp, err := http.Get(api.URL + "/api/abs/libraries")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %s", resp.Status)
	}
}

func getBody(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status %s: %s", url, resp.Status, body)
	}
	return string(body)
}
