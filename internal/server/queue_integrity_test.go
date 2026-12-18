package server

import (
	"context"
	"encoding/json"
	"github.com/jeeftor/transcriber/internal/abs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestConcurrentBackendCapacity(t *testing.T) {
	for range 1000 {
		p := NewBackendPool([]Backend{testBackend("only")}, 1)
		var count atomic.Int32
		var wait sync.WaitGroup
		start := make(chan struct{})
		for range 32 {
			wait.Go(func() {
				<-start
				if _, _, ok := p.tryAcquire(); ok {
					count.Add(1)
				}
			})
		}
		close(start)
		wait.Wait()
		if count.Load() > 1 {
			t.Fatalf("capacity 1 admitted %d concurrent requests", count.Load())
		}
	}
}

func TestRetryPreservesOneActiveJobPerItem(t *testing.T) {
	store := testStore(t)
	manager := NewManager(store, nil, 1, time.Hour, false)
	for _, job := range []*Job{
		{ID: "old", Status: StatusFailed, ABS: &ABSJobSource{ItemID: "book"}},
		{ID: "new", Status: StatusQueued, ABS: &ABSJobSource{ItemID: "book"}},
	} {
		if err := store.Add(job); err != nil {
			t.Fatal(err)
		}
	}
	if err := manager.Retry("old"); err == nil {
		t.Fatal("retry admitted a second active job for the same item")
	}
}

func TestAutomationRecordsProcessedFingerprint(t *testing.T) {
	fake, store, _, scheduler := automationFixture(t)
	defer fake.Close()
	seedCandidate(t, store)
	if _, err := store.DB().Exec("UPDATE inventory_items SET fingerprint='original'"); err != nil {
		t.Fatal(err)
	}
	scheduler.enqueueCandidates(context.Background(), store)
	jobs := store.List()
	if len(jobs) != 1 {
		t.Fatalf("jobs: %d", len(jobs))
	}
	if _, err := store.DB().Exec("UPDATE inventory_items SET fingerprint='replacement'"); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(jobs[0].ID, func(j *Job) { j.Status = StatusComplete }); err != nil {
		t.Fatal(err)
	}
	scheduler.processTerminalJobs(context.Background(), store)
	candidates, err := store.AutomationCandidates(3, 0, 10)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("replacement should remain eligible, got %d candidates, %v", len(candidates), err)
	}
}

func TestScanKeepsExclusionOnTransientItemFailure(t *testing.T) {
	store := testStore(t)
	seedCandidate(t, store)
	if err := store.SetInventoryExcluded("item-auto", true); err != nil {
		t.Fatal(err)
	}
	other := abs.LibraryItem{ID: "other", LibraryID: "lib-1", Media: abs.Media{Metadata: abs.Metadata{Title: "Other"}}}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/libraries", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"libraries": []abs.Library{{ID: "lib-1", MediaType: "book"}}})
	})
	mux.HandleFunc("/api/libraries/lib-1/items", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(abs.LibraryItemsPage{Results: []abs.LibraryItem{{ID: "item-auto"}, other}, Total: 2})
	})
	mux.HandleFunc("/api/items/other", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(other)
	})
	mux.HandleFunc("/api/items/item-auto", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	fake := httptest.NewServer(mux)
	defer fake.Close()
	client, err := abs.NewClient(fake.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	err = NewScanner(store.DB(), client).scanAll(context.Background())
	if err == nil || !strings.Contains(err.Error(), "1 item") {
		t.Fatalf("partial scan error = %v", err)
	}
	var excluded bool
	if err := store.DB().QueryRow("SELECT excluded FROM inventory_items WHERE item_id='item-auto'").Scan(&excluded); err != nil || !excluded {
		t.Fatalf("detail failure lost an existing exclusion: excluded=%v, err=%v", excluded, err)
	}
}

func TestPairingRejectsSameTitleByDifferentAuthor(t *testing.T) {
	store := testStore(t)
	for _, query := range []string{
		"INSERT INTO inventory_items(item_id,library_id,title,author,audio_files) VALUES('audio','audio-lib','Meridian','Alice Walker',1)",
		"INSERT INTO ebook_items(item_id,library_id,title,author,format) VALUES('ebook','book-lib','Meridian','Another Author','epub')",
	} {
		if _, err := store.DB().Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := NewScanner(store.DB(), nil).Repair(); err != nil {
		t.Fatal(err)
	}
	pair, err := store.PairForItem("audio")
	if err != nil {
		t.Fatal(err)
	}
	if pair.EbookItemID != "" {
		t.Fatalf("automatically paired different authors at confidence %.2f", pair.Confidence)
	}
}
