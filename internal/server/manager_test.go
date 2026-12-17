package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
)

func TestPrepareAudioFilePartialDownloadCleanupAndRetry(t *testing.T) {
	fullAudio := []byte("complete audiobook bytes")
	downloads := 0
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/items/item-1/file/11" {
			http.NotFound(w, r)
			return
		}
		downloads++
		if downloads == 1 {
			_, _ = w.Write(fullAudio[:8])
			return
		}
		_, _ = w.Write(fullAudio)
	}))
	defer backend.Close()
	absClient, err := abs.NewClient(backend.URL, "token")
	if err != nil {
		t.Fatalf("abs.NewClient: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, 5*time.Second, false)
	manager.SetABSClient(absClient)
	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatalf("AllocateJob: %v", err)
	}
	input := AudioFile{
		Name:   "part1.mp3",
		Size:   int64(len(fullAudio)),
		Status: StatusQueued,
		Source: &AudioFileSource{Type: "abs-file", ItemID: "item-1", Ino: "11", ServerPath: "/srv/book/part1.mp3"},
	}

	if _, err := manager.prepareAudioFile(context.Background(), jobID, 0, input); err == nil || !strings.Contains(err.Error(), "size mismatch") {
		t.Fatalf("first download error = %v, want size mismatch", err)
	}
	finalPath := filepath.Join(jobDir, "input", "0001-part1.mp3")
	if _, err := os.Stat(finalPath); !os.IsNotExist(err) {
		t.Fatalf("partial final input exists: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(jobDir, "input")); err != nil || len(entries) != 0 {
		t.Fatalf("temporary download artifacts remain: entries=%v err=%v", entries, err)
	}

	prepared, err := manager.prepareAudioFile(context.Background(), jobID, 0, input)
	if err != nil {
		t.Fatalf("retry download: %v", err)
	}
	data, err := os.ReadFile(prepared.Path)
	if err != nil || string(data) != string(fullAudio) {
		t.Fatalf("retried input = %q, %v", data, err)
	}
	if downloads != 2 {
		t.Fatalf("downloads = %d, want 2", downloads)
	}
}

func TestPrepareAudioFileRejectsDirectPathRedirectedBySymlink(t *testing.T) {
	root := t.TempDir()
	bookDir := filepath.Join(root, "Book")
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir book: %v", err)
	}
	originalPath := filepath.Join(bookDir, "01.mp3")
	audio := []byte("same-size")
	if err := os.WriteFile(originalPath, audio, 0o644); err != nil {
		t.Fatalf("write original: %v", err)
	}
	canonicalPath, err := filepath.EvalSymlinks(originalPath)
	if err != nil {
		t.Fatalf("canonicalize original: %v", err)
	}

	outsideBook := filepath.Join(t.TempDir(), "Book")
	if err := os.MkdirAll(outsideBook, 0o755); err != nil {
		t.Fatalf("mkdir outside book: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outsideBook, "01.mp3"), audio, 0o644); err != nil {
		t.Fatalf("write outside replacement: %v", err)
	}
	if err := os.RemoveAll(bookDir); err != nil {
		t.Fatalf("remove original book: %v", err)
	}
	if err := os.Symlink(outsideBook, bookDir); err != nil {
		t.Fatalf("replace book with symlink: %v", err)
	}

	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	_, err = manager.prepareAudioFile(context.Background(), "job-1", 0, AudioFile{
		Name: "01.mp3", Path: canonicalPath, Size: int64(len(audio)), Status: StatusQueued,
		Source: &AudioFileSource{Type: "abs-file", ItemID: "item-1", Ino: "11", Size: int64(len(audio))},
	})
	if err == nil || !strings.Contains(err.Error(), "validated canonical path") {
		t.Fatalf("redirected direct path error = %v, want canonical-path rejection", err)
	}
}

func TestLateCancelOrFailureDoesNotOverwriteCompleteJob(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	job := &Job{ID: "job-1", Name: "fixture", Status: StatusComplete, CreatedAt: time.Now()}
	if err := store.Add(job); err != nil {
		t.Fatalf("Add: %v", err)
	}
	manager.markCanceled(job.ID)
	manager.failJob(job.ID, "late failure")
	got, err := store.Get(job.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != StatusComplete {
		t.Fatalf("late worker update overwrote terminal state: %s", got.Status)
	}
}

func TestSecondRetryOfQueuedJobIsRejected(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	job := &Job{ID: "job-1", Name: "fixture", Status: StatusCanceled, CreatedAt: time.Now()}
	if err := store.Add(job); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := manager.Retry(job.ID); err != nil {
		t.Fatalf("first Retry: %v", err)
	}
	if err := manager.Retry(job.ID); err == nil {
		t.Fatal("second Retry unexpectedly succeeded")
	}
}

func TestJobFailsWhenAudioChangesDuringTranscription(t *testing.T) {
	var audioPath string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// Simulate a library file being replaced while the transcription request
		// is in flight. The size change makes the fingerprint mismatch reliable
		// even on filesystems with coarse mtime granularity.
		if err := os.WriteFile(audioPath, []byte("replacement audio with different length"), 0o644); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "fixture", "duration": 1, "text": "text",
			"segments": []map[string]any{{"id": 0, "start": 0, "end": 1, "text": " text"}},
		})
	}))
	defer backend.Close()
	backends, err := NewBackends([]string{backend.URL}, "fixture", "")
	if err != nil {
		t.Fatalf("NewBackends: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, backends, 1, 5*time.Second, false)
	ctx, cancel := context.WithCancel(context.Background())
	manager.Start(ctx)
	defer func() {
		cancel()
		manager.Wait()
	}()

	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatalf("AllocateJob: %v", err)
	}
	audioPath = filepath.Join(jobDir, "input", "0001-part1.mp3")
	if err := os.WriteFile(audioPath, []byte("audio"), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	job := &Job{
		ID: jobID, Name: "fixture", Model: "fixture", Status: StatusQueued, CreatedAt: time.Now(),
		Files: []AudioFile{{Name: "part1.mp3", Path: audioPath, Size: 5, Status: StatusQueued}},
	}
	if err := manager.Submit(job); err != nil {
		t.Fatalf("Submit: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		stored, err := store.Get(jobID)
		if err == nil && stored.Status == StatusFailed {
			if !strings.Contains(stored.Error, "changed during transcription") {
				t.Fatalf("job failed for wrong reason: %q", stored.Error)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for mutation failure; last job = %+v err=%v", stored, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
