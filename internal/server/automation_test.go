package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
)

// automationFixture builds a server with fake ABS and a manager but no real
// backends; submitted jobs stay queued, which is exactly what capacity logic
// needs.
func automationFixture(t *testing.T) (*httptest.Server, *Store, *Server, *Scheduler) {
	t.Helper()
	item := abs.LibraryItem{
		ID:        "item-auto",
		LibraryID: "lib-1",
		Media: abs.Media{
			Metadata:   abs.Metadata{Title: "Automation Book", AuthorName: "Author"},
			Duration:   3600,
			AudioFiles: []abs.AudioFile{{LibraryFile: abs.LibraryFile{Ino: "a1", Metadata: abs.FileMetadata{Filename: "book.mp3", Path: "/x/book.mp3"}}, Index: 1}},
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/libraries", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"libraries": []abs.Library{{ID: "lib-1", Name: "Audiobooks", MediaType: "book"}}})
	})
	mux.HandleFunc("/api/libraries/lib-1/items", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(abs.LibraryItemsPage{Results: []abs.LibraryItem{{ID: "item-auto"}}, Total: 1, Limit: 100})
	})
	mux.HandleFunc("/api/items/item-auto", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(item)
	})
	fake := httptest.NewServer(mux)

	store := testStore(t)
	client, err := abs.NewClient(fake.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store, nil, 1, time.Hour, false)
	manager.SetABSClient(client)
	api := NewServer(manager, nil, Config{ABSClient: client, DefaultModel: "test-model"})
	scheduler := NewScheduler(api, AutomationConfig{
		Enabled:           true,
		ScanInterval:      time.Hour,
		MaxConcurrentJobs: 1,
		MaxAttempts:       3,
		FailureCooldown:   24 * time.Hour,
	})
	return fake, store, api, scheduler
}

func seedCandidate(t *testing.T, store *Store) {
	t.Helper()
	_, err := store.DB().Exec(`INSERT INTO inventory_items(item_id, library_id, title, coverage, duration, last_scan, audio_files, complete_files, missing_vtt, missing_srt, has_ebook, auto_attempts, excluded)
		VALUES('item-auto','lib-1','Automation Book','missing',3600,?,1,0,1,1,0,0,0)`, time.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
}

func TestSchedulerEnqueuesCandidateExactlyOnce(t *testing.T) {
	fake, store, _, scheduler := automationFixture(t)
	defer fake.Close()
	seedCandidate(t, store)

	scheduler.tick(context.Background())
	jobs := store.List()
	if len(jobs) != 1 {
		t.Fatalf("expected 1 automation job, got %d", len(jobs))
	}
	if !jobs[0].Automation {
		t.Fatal("job not marked automated")
	}
	if jobs[0].Model != "test-model" {
		t.Fatalf("expected default model, got %q", jobs[0].Model)
	}

	// A second tick must not duplicate: active-job protection and capacity.
	scheduler.tick(context.Background())
	if got := len(store.List()); got != 1 {
		t.Fatalf("duplicate automation submission: %d jobs", got)
	}
}

func TestSchedulerBackoffAftermath(t *testing.T) {
	fake, store, _, scheduler := automationFixture(t)
	defer fake.Close()
	seedCandidate(t, store)

	scheduler.tick(context.Background())
	jobs := store.List()
	if len(jobs) != 1 {
		t.Fatalf("expected job, got %d", len(jobs))
	}
	// Fail the job.
	if err := store.Update(jobs[0].ID, func(j *Job) {
		j.Status = StatusFailed
		j.Error = "backend exploded"
	}); err != nil {
		t.Fatal(err)
	}
	scheduler.tick(context.Background())
	fresh, _ := store.Get(jobs[0].ID)
	if !fresh.AutomationProcessed {
		t.Fatal("aftermath not marked processed")
	}
	items, _ := store.ListInventory("", "")
	if len(items) != 1 || items[0].AutoAttempts != 1 || items[0].FailureReason != "backend exploded" {
		t.Fatalf("backoff not recorded: %+v", items)
	}
	// Exactly-once: a third tick must not double-count the failure.
	scheduler.tick(context.Background())
	items, _ = store.ListInventory("", "")
	if items[0].AutoAttempts != 1 {
		t.Fatalf("backoff double-counted: %d attempts", items[0].AutoAttempts)
	}
}

func TestSchedulerRespectsExclusion(t *testing.T) {
	fake, store, _, scheduler := automationFixture(t)
	defer fake.Close()
	seedCandidate(t, store)
	if err := store.SetInventoryExcluded("item-auto", true); err != nil {
		t.Fatal(err)
	}
	scheduler.tick(context.Background())
	if got := len(store.List()); got != 0 {
		t.Fatalf("excluded item was automated: %d jobs", got)
	}
}

func TestSchedulerRescansWithAutomationDisabled(t *testing.T) {
	fake, store, api, _ := automationFixture(t)
	defer fake.Close()
	// Stale inventory: the row is older than the scan interval, so the next
	// tick must rescan even though job automation is disabled.
	_, err := store.DB().Exec(`INSERT INTO inventory_items(item_id, library_id, title, coverage, duration, last_scan, audio_files, complete_files, missing_vtt, missing_srt, has_ebook, auto_attempts, excluded)
		VALUES('item-auto','lib-1','Automation Book','missing',3600,?,1,0,1,1,0,0,0)`, time.Now().Add(-2*time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}
	scheduler := NewScheduler(api, AutomationConfig{Enabled: false, ScanInterval: time.Hour})
	scheduler.tick(context.Background())

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var lastScan int64
		if err := store.DB().QueryRow(`SELECT last_scan FROM inventory_items WHERE item_id='item-auto'`).Scan(&lastScan); err == nil {
			if time.Since(time.Unix(lastScan, 0)) < time.Minute {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	var lastScan int64
	if err := store.DB().QueryRow(`SELECT last_scan FROM inventory_items WHERE item_id='item-auto'`).Scan(&lastScan); err != nil {
		t.Fatal(err)
	}
	if time.Since(time.Unix(lastScan, 0)) >= time.Minute {
		t.Fatalf("scan did not refresh inventory with automation disabled; last_scan %v ago", time.Since(time.Unix(lastScan, 0)))
	}
	if jobs := store.List(); len(jobs) != 0 {
		t.Fatalf("disabled automation must not create jobs, got %d", len(jobs))
	}
}
