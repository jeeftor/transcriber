package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jeeftor/transcriber/internal/abs"
)

func TestABSEPUBLookup(t *testing.T) {
	const title = "Doomsday Book"
	for _, scenario := range []struct {
		name   string
		status string
	}{
		{"unique", "matched"},
		{"tie", "ambiguous"},
		{"no matching EPUB", "not_found"},
		{"upstream failure", ""},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload any
				switch r.URL.Path {
				case "/api/items/audio":
					payload = abs.LibraryItem{ID: "audio", LibraryID: "audio-library", Media: abs.Media{
						Metadata: abs.Metadata{Title: title, AuthorName: "Connie Willis"},
					}}
				case "/api/libraries":
					payload = map[string]any{"libraries": []abs.Library{
						{ID: "audio-library", Name: "Audiobooks", MediaType: "book"},
						{ID: "print-library", Name: "Books", MediaType: "book"},
						{ID: "podcasts", MediaType: "podcast"},
					}}
				case "/api/libraries/print-library/search":
					if r.URL.Query().Get("q") != title {
						t.Errorf("search query = %q", r.URL.Query().Get("q"))
					}
					if scenario.name == "upstream failure" {
						http.Error(w, "search offline", http.StatusServiceUnavailable)
						return
					}
					ebook := func(id, author, filename string, audioFiles int) map[string]abs.LibraryItem {
						return map[string]abs.LibraryItem{"libraryItem": {
							ID: id, Path: "/srv/private/books", Media: abs.Media{
								Metadata:      abs.Metadata{Title: title, AuthorName: author},
								NumAudioFiles: audioFiles,
								EbookFile:     &abs.EbookFile{LibraryFile: abs.LibraryFile{Metadata: abs.FileMetadata{Filename: filename}}},
							},
						}}
					}
					items := []map[string]abs.LibraryItem{
						ebook("wrong-format", "Connie Willis", "book.pdf", 0),
						ebook("wrong-author", "Another Author", "book.epub", 0),
						ebook("audiobook", "Connie Willis", "book.epub", 2),
					}
					if scenario.name == "unique" || scenario.name == "tie" {
						items = append(items, ebook("ebook", "Willis, Connie", "book.EPUB", 0))
					}
					if scenario.name == "tie" {
						items = append(items, ebook("second-ebook", "Connie Willis", "book.epub", 0))
					}
					payload = map[string]any{"book": items}
				default:
					t.Errorf("unexpected upstream request %s", r.URL.Path)
					http.NotFound(w, r)
					return
				}
				_ = json.NewEncoder(w).Encode(payload)
			}))
			defer backend.Close()
			client, err := abs.NewClient(backend.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			response := httptest.NewRecorder()
			NewServer(nil, nil, Config{ABSClient: client}).Routes().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/abs/items/audio/epub-match", nil))
			if scenario.status == "" {
				if response.Code != http.StatusBadGateway {
					t.Fatalf("status = %d, body = %s", response.Code, response.Body)
				}
				return
			}
			var result absEPUBSearchResult
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if response.Code != http.StatusOK || result.Status != scenario.status || strings.Contains(response.Body.String(), "/srv/private") {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body)
			}
			if scenario.status == "matched" {
				if result.Match == nil || result.Match.ItemID != "ebook" || result.Match.Library != "Books" {
					t.Fatalf("unexpected match: %+v", result.Match)
				}
			} else if result.Match != nil {
				t.Fatalf("unexpected match: %+v", result.Match)
			}
		})
	}
}

func TestABSCover(t *testing.T) {
	var cover bytes.Buffer
	if err := png.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" || r.URL.Query().Get("width") != "256" {
			t.Errorf("missing cover authorization or resize parameter")
		}
		switch r.URL.Path {
		case "/api/items/audio/cover":
			_, _ = w.Write(cover.Bytes())
		case "/api/items/invalid/cover":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte("<svg></svg>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()
	client, err := abs.NewClient(backend.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	routes := NewServer(nil, nil, Config{ABSClient: client}).Routes()
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/abs/items/audio/cover", nil))
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "image/png" || !bytes.Equal(response.Body.Bytes(), cover.Bytes()) {
		t.Fatalf("unexpected cover response: %d %v", response.Code, response.Header())
	}
	for _, id := range []string{"invalid", "missing"} {
		response := httptest.NewRecorder()
		routes.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/abs/items/"+id+"/cover", nil))
		if response.Code != http.StatusBadGateway || strings.Contains(response.Body.String(), "<svg>") {
			t.Fatalf("unexpected %s cover response: %d %s", id, response.Code, response.Body)
		}
	}
}
