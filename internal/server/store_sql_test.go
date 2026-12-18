package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLegacyJSONMigration(t *testing.T) {
	dir := t.TempDir()
	// Build a legacy job directory exactly as the pre-SQLite store wrote it.
	legacyID := "abcdef0123456789"
	legacyDir := filepath.Join(dir, legacyID)
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatalf("mkdir legacy: %v", err)
	}
	legacy := Job{
		ID: legacyID, Name: "legacy book", Model: "m", Status: StatusComplete,
		CreatedAt: time.Now().Add(-time.Hour),
		Files:     []AudioFile{{Name: "a.mp3", Status: StatusComplete}},
		Events: []JobEvent{
			{Time: time.Now().Add(-time.Hour), Stage: "queued", Message: "job queued"},
			{Time: time.Now(), Stage: "complete", Message: "done"},
		},
		ABS: &ABSJobSource{ItemID: "item-9", LibraryID: "lib-1"},
	}
	data, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatalf("marshal legacy: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "job.json"), data, 0o644); err != nil {
		t.Fatalf("write legacy job.json: %v", err)
	}

	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	job, err := store.Get(legacyID)
	if err != nil {
		t.Fatalf("legacy job not migrated: %v", err)
	}
	if job.Name != "legacy book" || job.Status != StatusComplete {
		t.Fatalf("migrated job mismatch: %+v", job)
	}
	if len(job.Events) != 2 || job.Events[0].Stage != "queued" || job.Events[1].Stage != "complete" {
		t.Fatalf("events not migrated intact: %+v", job.Events)
	}
	if job.ABS == nil || job.ABS.ItemID != "item-9" {
		t.Fatalf("ABS link not migrated: %+v", job.ABS)
	}
	// Legacy file stays in place; migration is idempotent so a second open
	// neither duplicates nor fails.
	if _, err := os.Stat(filepath.Join(legacyDir, "job.json")); err != nil {
		t.Fatalf("legacy job.json should remain: %v", err)
	}
	store2, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("second OpenStore: %v", err)
	}
	if len(store2.List()) != 1 {
		t.Fatalf("idempotent migration produced %d jobs, want 1", len(store2.List()))
	}
}

func TestSQLiteRestartRecovery(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	job := &Job{ID: "restartjob1", Name: "book", Status: StatusRunning, CreatedAt: time.Now(),
		Files: []AudioFile{{Name: "a.mp3", Status: StatusRunning}}}
	if err := store.Add(job); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := store.Update(job.ID, func(j *Job) {
		appendJobEvent(j, "transcribe", "working", 1, "a.mp3")
		appendJobEvent(j, "chunk", "chunk 1/3 done", 1, "a.mp3")
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	// Simulate restart: brand-new store instance over the same directory.
	reopened, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	restored, err := reopened.Get(job.ID)
	if err != nil {
		t.Fatalf("job missing after restart: %v", err)
	}
	if restored.Status != StatusRunning {
		t.Fatalf("status = %s, want running", restored.Status)
	}
	if len(restored.Events) != 2 || restored.Events[1].Message != "chunk 1/3 done" {
		t.Fatalf("events not preserved across restart: %+v", restored.Events)
	}
}

func TestSQLiteEventAppendSequence(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	job := &Job{ID: "eventjob01", Name: "book", Status: StatusRunning, CreatedAt: time.Now()}
	if err := store.Add(job); err != nil {
		t.Fatalf("Add: %v", err)
	}
	// Multiple independent updates must produce a continuous untrimmed
	// sequence with no gaps or duplicates after reload.
	for round := 0; round < 5; round++ {
		round := round
		if err := store.Update(job.ID, func(j *Job) {
			appendJobEvent(j, "chunk", "round event", 1, "a.mp3")
			_ = round
		}); err != nil {
			t.Fatalf("Update round %d: %v", round, err)
		}
	}
	reopened, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	restored, err := reopened.Get(job.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(restored.Events) != 5 {
		t.Fatalf("events = %d, want exactly 5 (no gaps/dupes)", len(restored.Events))
	}
	for i, event := range restored.Events {
		if event.Stage != "chunk" {
			t.Fatalf("event %d wrong stage: %+v", i, event)
		}
	}
}
