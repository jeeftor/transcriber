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
)

// TestCueChaptersDetectedAfterTranscription proves the end-to-end chain: a
// job whose source audio sits beside a cue sheet produces a chapters.json
// artifact with cue-derived candidates.
func TestCueChaptersDetectedAfterTranscription(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := map[string]any{
			"model": "fixture-model", "duration": 8,
			"text": "hello world",
			"segments": []map[string]any{
				{"id": 0, "start": 0, "end": 4, "text": " hello"},
				{"id": 1, "start": 4, "end": 8, "text": " world"},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer backend.Close()

	backends, err := NewBackends([]string{backend.URL}, "fixture-model", "")
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store, backends, 1, time.Minute, false)
	ctx, cancel := context.WithCancel(context.Background())
	manager.Start(ctx)
	defer func() { cancel(); manager.Wait() }()

	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatal(err)
	}
	// Source audio lives in a separate "library" directory beside a cue sheet,
	// mimicking a direct-read ABS import.
	libDir := t.TempDir()
	audioPath := filepath.Join(libDir, "book.wav")
	if err := os.WriteFile(audioPath, []byte("fake audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	cue := "TRACK 1 AUDIO\n  TITLE \"Opening\"\n  INDEX 01 0:0:00\nTRACK 2 AUDIO\n  TITLE \"Chapter 1\"\n  INDEX 01 0:5:00\n"
	if err := os.WriteFile(filepath.Join(libDir, "book.cue.txt"), []byte(cue), 0o644); err != nil {
		t.Fatal(err)
	}
	job := &Job{
		ID: jobID, Name: "cue book", Model: "fixture-model", Status: StatusQueued,
		CreatedAt: time.Now(),
		Files:     []AudioFile{{Name: "book.wav", Path: audioPath, Status: StatusQueued}},
	}
	if err := manager.Submit(job); err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, store, jobID, StatusComplete)

	artifact, err := readChapterArtifact(jobDir)
	if err != nil {
		t.Fatalf("read chapters artifact: %v", err)
	}
	if artifact.Source != "cue" {
		t.Fatalf("source = %q, want cue", artifact.Source)
	}
	if len(artifact.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(artifact.Candidates))
	}
	if artifact.Candidates[1].Title != "Chapter 1" || artifact.Candidates[1].Start != 5 {
		t.Fatalf("candidate wrong: %+v", artifact.Candidates[1])
	}
	completeJob, _ := store.Get(jobID)
	if completeJob.ChapterCount != 2 || completeJob.ChapterSource != "cue" {
		t.Fatalf("job chapter fields wrong: %+v", completeJob)
	}
	found := false
	for _, event := range completeJob.Events {
		if event.Stage == "chapters" {
			found = true
		}
	}
	if !found {
		t.Error("expected chapters activity event")
	}
}

func TestHeuristicFallbackWhenNoCue(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := map[string]any{
			"model": "fixture-model", "duration": 10,
			"text": "Chapter One\nstuff",
			"segments": []map[string]any{
				{"id": 0, "start": 0, "end": 2, "text": "Chapter One"},
				{"id": 1, "start": 2, "end": 10, "text": " narration"},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer backend.Close()
	backends, _ := NewBackends([]string{backend.URL}, "fixture-model", "")
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store, backends, 1, time.Minute, false)
	ctx, cancel := context.WithCancel(context.Background())
	manager.Start(ctx)
	defer func() { cancel(); manager.Wait() }()

	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatal(err)
	}
	audioPath := filepath.Join(t.TempDir(), "book.wav")
	if err := os.WriteFile(audioPath, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := &Job{
		ID: jobID, Name: "heuristic book", Model: "fixture-model", Status: StatusQueued,
		CreatedAt: time.Now(),
		Files:     []AudioFile{{Name: "book.wav", Path: audioPath, Status: StatusQueued}},
	}
	if err := manager.Submit(job); err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, store, jobID, StatusComplete)

	artifact, err := readChapterArtifact(jobDir)
	if err != nil {
		t.Fatalf("read chapters artifact: %v", err)
	}
	if artifact.Source != "transcript" {
		t.Fatalf("source = %q, want transcript", artifact.Source)
	}
	if len(artifact.Candidates) == 0 {
		t.Fatal("expected heuristic candidates")
	}
	if !strings.Contains(strings.ToLower(artifact.Candidates[0].Title), "chapter") {
		t.Fatalf("unexpected title %q", artifact.Candidates[0].Title)
	}
}
