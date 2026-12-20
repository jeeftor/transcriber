package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
)

type chapterFakeABS struct {
	server  *httptest.Server
	item    abs.LibraryItem
	updated []abs.Chapter
	scanned bool
	matched bool
	lookups int
}

func newChapterFakeABS(t *testing.T) *chapterFakeABS {
	t.Helper()
	fake := &chapterFakeABS{}
	fake.item = abs.LibraryItem{
		ID: "item-1", LibraryID: "lib-1", MediaType: "book",
		Media: abs.Media{
			Metadata: abs.Metadata{Title: "Test Book", AuthorName: "Author", ASIN: "B012345678"},
			Duration: 300,
			Chapters: []abs.Chapter{
				{ID: 0, Title: "part1", Start: 0, End: 150},
				{ID: 1, Title: "part2", Start: 150, End: 300},
			},
			AudioFiles: []abs.AudioFile{
				{LibraryFile: abs.LibraryFile{Ino: "a1", Metadata: abs.FileMetadata{Filename: "part1.mp3", Size: 1, MtimeMs: 1}}, Index: 1, Duration: 150},
				{LibraryFile: abs.LibraryFile{Ino: "a2", Metadata: abs.FileMetadata{Filename: "part2.mp3", Size: 1, MtimeMs: 1}}, Index: 2, Duration: 150},
			},
		},
		LibraryFiles: []abs.LibraryFile{{Ino: "a1", Metadata: abs.FileMetadata{Filename: "part1.mp3"}}, {Ino: "a2", Metadata: abs.FileMetadata{Filename: "part2.mp3"}}},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/libraries", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"libraries": []abs.Library{{ID: "lib-1", Name: "Books", MediaType: "book"}}})
	})
	mux.HandleFunc("/api/libraries/lib-1/items", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(abs.LibraryItemsPage{Results: []abs.LibraryItem{{ID: "item-1"}}, Total: 1, Limit: 100})
	})
	mux.HandleFunc("/api/items/item-1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(fake.item)
	})
	mux.HandleFunc("/api/search/chapters", func(w http.ResponseWriter, r *http.Request) {
		fake.lookups++
		_ = json.NewEncoder(w).Encode(abs.ChapterLookup{
			ASIN: "B012345678", IsAccurate: true, RuntimeLengthMs: 300000, RuntimeLengthSec: 300,
			Chapters: []abs.LookupChapter{
				{Title: "Opening", StartOffsetMs: 0, StartOffsetSec: 0, LengthMs: 20000},
				{Title: "Chapter 1", StartOffsetMs: 20000, StartOffsetSec: 20, LengthMs: 130000},
				{Title: "Chapter 2", StartOffsetMs: 150000, StartOffsetSec: 150, LengthMs: 150000},
			},
		})
	})
	mux.HandleFunc("/api/items/item-1/chapters", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Chapters []abs.Chapter `json:"chapters"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		fake.updated = append([]abs.Chapter(nil), payload.Chapters...)
		fake.item.Media.Chapters = append([]abs.Chapter(nil), payload.Chapters...)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
	})
	mux.HandleFunc("/api/items/item-1/scan", func(w http.ResponseWriter, r *http.Request) {
		fake.scanned = true
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/items/item-1/match", func(w http.ResponseWriter, r *http.Request) {
		fake.matched = true
		fake.item.Media.Metadata.ASIN = "B012345678"
		_ = json.NewEncoder(w).Encode(map[string]any{"updated": true})
	})
	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func setupChapterHygieneAPI(t *testing.T, fake *chapterFakeABS) *httptest.Server {
	t.Helper()
	store := testStore(t)
	client, err := abs.NewClient(fake.server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	scanner := NewScanner(store.DB(), client)
	if err := scanner.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for scanner.Scanning() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	manager := NewManager(store, nil, 1, time.Hour, false)
	manager.SetABSClient(client)
	api := httptest.NewServer(NewServer(manager, nil, Config{ABSClient: client}).Routes())
	t.Cleanup(api.Close)
	return api
}

func TestChapterHygieneListLookupAndApply(t *testing.T) {
	fake := newChapterFakeABS(t)
	api := setupChapterHygieneAPI(t, fake)

	response, err := http.Get(api.URL + "/api/abs/chapter-hygiene?filter=file")
	if err != nil {
		t.Fatal(err)
	}
	var list chapterHygieneListResponse
	if err := json.NewDecoder(response.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if len(list.Items) != 1 || list.Items[0].ChapterKind != "file" || list.Summary.File != 1 || list.Summary.LookupCandidates != 1 {
		t.Fatalf("unexpected list response: %+v", list)
	}

	request, _ := http.NewRequest(http.MethodPost, api.URL+"/api/abs/items/item-1/chapter-lookup", bytes.NewReader([]byte(`{"region":"us"}`)))
	lookupResponse, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var lookupPayload struct {
		Status string `json:"status"`
		Detail struct {
			LookupChapterCount int `json:"lookup_chapter_count"`
		} `json:"detail"`
	}
	if err := json.NewDecoder(lookupResponse.Body).Decode(&lookupPayload); err != nil {
		t.Fatal(err)
	}
	_ = lookupResponse.Body.Close()
	if lookupResponse.StatusCode != http.StatusOK || lookupPayload.Status != "found" {
		t.Fatalf("lookup response = %d body %+v", lookupResponse.StatusCode, lookupPayload)
	}
	// The nested detail shape is a full ChapterHygieneDetail; verify the cache
	// through the detail endpoint rather than relying on anonymous partial JSON.
	detailResponse, err := http.Get(api.URL + "/api/abs/items/item-1/chapter-hygiene")
	if err != nil {
		t.Fatal(err)
	}
	var detail ChapterHygieneDetail
	if err := json.NewDecoder(detailResponse.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	_ = detailResponse.Body.Close()
	if detail.Item.LookupStatus != "found" || len(detail.LookupChapters) != 3 || detail.LookupChapters[2].End != 300 {
		t.Fatalf("cached lookup detail wrong: %+v", detail)
	}

	applyResponse, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-lookup/apply", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	var applyPayload struct {
		Status   string `json:"status"`
		BackupID string `json:"backup_id"`
	}
	if err := json.NewDecoder(applyResponse.Body).Decode(&applyPayload); err != nil {
		t.Fatal(err)
	}
	_ = applyResponse.Body.Close()
	if applyResponse.StatusCode != http.StatusOK || applyPayload.Status != "applied" || applyPayload.BackupID == "" {
		body, _ := http.Get(api.URL + "/api/abs/items/item-1/chapter-hygiene")
		_ = body.Body.Close()
		t.Fatalf("apply response = %d payload %+v", applyResponse.StatusCode, applyPayload)
	}
	if len(fake.updated) != 3 || fake.updated[1].Start != 20 || fake.item.Media.Chapters[0].Title != "Opening" {
		t.Fatalf("ABS chapters not updated correctly: %+v", fake.updated)
	}
}

func TestChapterHygieneScanAndMatchActions(t *testing.T) {
	fake := newChapterFakeABS(t)
	api := setupChapterHygieneAPI(t, fake)
	for _, path := range []string{"scan", "match"} {
		response, err := http.Post(api.URL+"/api/abs/items/item-1/"+path, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d", path, response.StatusCode)
		}
	}
	if !fake.scanned || !fake.matched {
		t.Fatalf("scan=%v match=%v", fake.scanned, fake.matched)
	}
}
