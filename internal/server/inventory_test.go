package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
)

// fakeABS serves a minimal library tree for scanner tests.
func fakeABS(t *testing.T) *httptest.Server {
	t.Helper()
	item := abs.LibraryItem{
		ID:        "item-1",
		LibraryID: "lib-1",
		Media: abs.Media{
			Metadata: abs.Metadata{Title: "Test Book", AuthorName: "Test Author"},
			Duration: 3600,
			AudioFiles: []abs.AudioFile{
				{LibraryFile: abs.LibraryFile{Ino: "a1", Metadata: abs.FileMetadata{Filename: "part1.mp3", Size: 100, MtimeMs: 1000}}, Index: 1},
			},
		},
		LibraryFiles: []abs.LibraryFile{
			{Ino: "a1", Metadata: abs.FileMetadata{Filename: "part1.mp3"}},
			{Ino: "s1", Metadata: abs.FileMetadata{Filename: "part1.vtt"}},
			// no .srt — partial coverage
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/libraries", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"libraries": []abs.Library{{ID: "lib-1", Name: "Audiobooks", MediaType: "book"}}})
	})
	mux.HandleFunc("/api/libraries/lib-1/items", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(abs.LibraryItemsPage{Results: []abs.LibraryItem{{ID: "item-1"}}, Total: 1, Limit: 100})
	})
	mux.HandleFunc("/api/items/item-1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(item)
	})
	return httptest.NewServer(mux)
}

func TestScannerStoresCoverage(t *testing.T) {
	server := fakeABS(t)
	defer server.Close()
	store := testStore(t)
	client, err := abs.NewClient(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	scanner := NewScanner(store.DB(), client)
	if err := scanner.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for scanner.Scanning() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	items, err := store.ListInventory("", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 inventory item, got %d", len(items))
	}
	got := items[0]
	if got.ItemID != "item-1" || got.Title != "Test Book" || got.Coverage != "partial" {
		t.Fatalf("unexpected inventory row: %+v", got)
	}
	if got.MissingSRT != 1 || got.MissingVTT != 0 || got.CompleteFiles != 0 {
		t.Fatalf("unexpected coverage counts: %+v", got)
	}
	summary, err := store.InventorySummary()
	if err != nil {
		t.Fatal(err)
	}
	if summary.Partial != 1 || summary.TotalItems != 1 || summary.TotalFiles != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestScannerPrunesDisappearedItems(t *testing.T) {
	server := fakeABS(t)
	defer server.Close()
	store := testStore(t)
	client, _ := abs.NewClient(server.URL, "")
	scanner := NewScanner(store.DB(), client)
	_ = scanner.Scan(context.Background())
	deadline := time.Now().Add(5 * time.Second)
	for scanner.Scanning() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	// Insert a phantom row not present in the scan, then rescan.
	if _, err := store.DB().Exec(`INSERT INTO inventory_items(item_id, library_id, title, coverage, last_scan, audio_files, complete_files, missing_vtt, missing_srt, has_ebook) VALUES('gone','lib-1','Gone','missing',0,0,0,0,0,0)`); err != nil {
		t.Fatal(err)
	}
	_ = scanner.Scan(context.Background())
	for scanner.Scanning() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	items, _ := store.ListInventory("", "")
	for _, item := range items {
		if item.ItemID == "gone" {
			t.Fatal("phantom item was not pruned")
		}
	}
}

func TestAutomationCandidatesRespectBackoff(t *testing.T) {
	store := testStore(t)
	now := time.Now()
	insert := func(id string, attempts int, lastFailure *time.Time, excluded bool) {
		ex := 0
		if excluded {
			ex = 1
		}
		var failure any
		if lastFailure != nil {
			failure = lastFailure.Unix()
		}
		_, err := store.DB().Exec(`INSERT INTO inventory_items(item_id, library_id, title, coverage, auto_attempts, last_failure, excluded, duration, last_scan, audio_files, complete_files, missing_vtt, missing_srt, has_ebook)
			VALUES(?,?,?,?,?,?,?,?,0,0,0,0,0,0)`, id, "lib", id, "missing", attempts, failure, ex, 100.0)
		if err != nil {
			t.Fatal(err)
		}
	}
	recent := now.Add(-time.Hour)
	old := now.Add(-48 * time.Hour)
	insert("fresh", 0, nil, false)            // eligible
	insert("exhausted", 3, &old, false)       // exhausted attempts
	insert("cooling-down", 1, &recent, false) // within cooldown
	insert("cooled-off", 1, &old, false)      // eligible again
	insert("excluded", 0, nil, true)          // excluded
	candidates, err := store.AutomationCandidates(3, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, item := range candidates {
		ids[item.ItemID] = true
	}
	if !ids["fresh"] || !ids["cooled-off"] {
		t.Fatalf("expected fresh and cooled-off candidates, got %v", ids)
	}
	if ids["exhausted"] || ids["cooling-down"] || ids["excluded"] {
		t.Fatalf("backoff/exclusion violated: %v", ids)
	}
}

func TestInventoryEndpointAnnotatesActiveJobs(t *testing.T) {
	server := fakeABS(t)
	defer server.Close()
	store := testStore(t)
	if _, err := store.DB().Exec(`INSERT INTO inventory_items(item_id, library_id, title, coverage, duration, last_scan, audio_files, complete_files, missing_vtt, missing_srt, has_ebook) VALUES('item-1','lib','T','missing',100,0,0,0,0,0,0)`); err != nil {
		t.Fatal(err)
	}
	client, _ := abs.NewClient(server.URL, "")
	manager := NewManager(store, nil, 1, time.Hour, false)
	manager.SetABSClient(client)
	api := NewServer(manager, nil, Config{ABSClient: client})
	// Simulate an active job for the item.
	job := &Job{ID: "job-1", Name: "T", Status: StatusQueued, CreatedAt: time.Now(), ABS: &ABSJobSource{ItemID: "item-1"}}
	store.mu.Lock()
	store.jobs["job-1"] = job
	store.mu.Unlock()

	req := httptest.NewRequest(http.MethodGet, "/api/inventory", nil)
	recorder := httptest.NewRecorder()
	api.Routes().ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "job-1") {
		t.Fatalf("expected active job annotation, got %s", recorder.Body.String())
	}
}

func testStore(t *testing.T) *Store {
	t.Helper()
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestAutomationSuccessPreventsReTranscriptionLoop(t *testing.T) {
	store := newTestStore(t)
	now := time.Now().Unix()
	// Simulate a scanned book with missing coverage.
	_, err := store.DB().Exec(`INSERT INTO inventory_items
		(item_id, library_id, library_name, title, author, duration, audio_files, complete_files,
		 missing_vtt, missing_srt, has_ebook, fingerprint, coverage, auto_attempts, excluded, last_scan)
		VALUES ('item1','lib','lib','Book','Author',100,1,0,1,1,0,'fp-abc','missing',0,0,?)`, now)
	if err != nil {
		t.Fatal(err)
	}

	// Before success: the book is a candidate.
	candidates, err := store.AutomationCandidates(2, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate before success, got %d", len(candidates))
	}

	// After success with the same fingerprint: no longer a candidate even
	// though coverage is still missing (auto-publish off means the library
	// never gains sidecars — the loop this test guards against).
	store.RecordAutomationSuccess("item1", "fp-abc")
	candidates, err = store.AutomationCandidates(2, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("successful item must not be re-transcribed, got %d candidates", len(candidates))
	}

	// A fingerprint change (audio replaced) re-qualifies the item: the
	// transcript is stale and automation should redo it.
	if _, err := store.DB().Exec(`UPDATE inventory_items SET fingerprint='fp-changed' WHERE item_id='item1'`); err != nil {
		t.Fatal(err)
	}
	candidates, err = store.AutomationCandidates(2, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 {
		t.Fatalf("changed audio must re-qualify, got %d candidates", len(candidates))
	}
}
