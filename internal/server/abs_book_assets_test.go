package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/transcribe"
)

func TestConfirmEPUBUsesAudiobookshelfDownloadForCorrection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.epub")
	writeTestEPUB(t, path, "Kivrin walked. Kivrin talked. Kivrin listened.")
	ebook, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/items/audio":
			_ = json.NewEncoder(w).Encode(abs.LibraryItem{ID: "audio", LibraryID: "audio-lib", Media: abs.Media{AudioFiles: []abs.AudioFile{{Index: 1}}}})
		case "/api/items/ebook":
			_ = json.NewEncoder(w).Encode(abs.LibraryItem{ID: "ebook", LibraryID: "ebook-lib", Media: abs.Media{
				Metadata: abs.Metadata{Title: "Doomsday Book"}, EbookFile: &abs.EbookFile{LibraryFile: abs.LibraryFile{
					Ino: "epub-ino", Metadata: abs.FileMetadata{Filename: "book.epub", Size: int64(len(ebook))},
				}},
			}})
		case "/api/items/ebook/file/epub-ino":
			_, _ = w.Write(ebook)
		default:
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()
	client, err := abs.NewClient(backend.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	store := testStore(t)
	manager := NewManager(store, nil, 1, time.Hour, true)
	manager.SetABSClient(client)
	api := NewServer(manager, nil, Config{ABSClient: client}).Routes()
	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/abs/items/audio/epub-match", strings.NewReader(`{"ebook_item_id":"ebook"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("confirmation status %d: %s", w.Code, w.Body)
	}
	pair, err := store.PairForItem("audio")
	if err != nil || !pair.Manual || pair.EbookItemID != "ebook" {
		t.Fatalf("pair = %+v, err = %v", pair, err)
	}
	id, dir, err := manager.AllocateJob()
	if err != nil {
		t.Fatal(err)
	}
	job := Job{ID: id, Status: StatusComplete, ABS: &ABSJobSource{ItemID: "audio"}, Files: []AudioFile{{Name: "book.mp3"}}}
	if err := store.Add(&job); err != nil {
		t.Fatal(err)
	}
	merged := transcribe.Transcript{Segments: []transcribe.Segment{{Start: 0, End: 2, Text: "kivrin walked"}}, Duration: 2}
	if err := writeTranscriptOutputs(dir, merged, []transcribe.Transcript{merged}, job.Files, true); err != nil {
		t.Fatal(err)
	}
	if result := manager.applyEbookCorrection(t.Context(), id, merged, []transcribe.Transcript{merged}, &job); result == nil || result.TotalFixed == 0 {
		t.Fatalf("downloaded EPUB correction = %+v", result)
	}
	if result := manager.currentCorrection(t.Context(), job); result == nil || result.EbookItemID != "ebook" {
		t.Fatalf("confirmed correction set = %+v", result)
	}
}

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
