package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return store
}

func TestRetentionSweepRemovesOnlyTransientDirs(t *testing.T) {
	store := newTestStore(t)
	old := time.Now().Add(-10 * 24 * time.Hour)

	makeJob := func(id string, status JobStatus, completed *time.Time) *Job {
		job := &Job{ID: id, Name: id, Status: status, CreatedAt: old, CompletedAt: completed}
		if err := store.Add(job); err != nil {
			t.Fatal(err)
		}
		dir := store.JobDir(id)
		for _, sub := range []string{"input", "chunks"} {
			if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, sub, "audio.wav"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "transcript.txt"), []byte("keep me"), 0o644); err != nil {
			t.Fatal(err)
		}
		return job
	}

	completeOld := makeJob("complete-old", StatusComplete, &old)
	makeJob("upload-old", StatusComplete, &old)
	if err := store.Update(completeOld.ID, func(job *Job) {
		job.Files = []AudioFile{{
			Path:   filepath.Join(store.JobDir(job.ID), "input", "audio.wav"),
			Source: &AudioFileSource{Type: "abs-file", ItemID: "book", Ino: "audio"},
		}}
	}); err != nil {
		t.Fatal(err)
	}
	recent := time.Now().Add(-time.Hour)
	makeJob("complete-recent", StatusComplete, &recent)
	makeJob("running", StatusRunning, nil)

	runRetentionSweep(store, 7, 7)

	dir := store.JobDir(completeOld.ID)
	if _, err := os.Stat(filepath.Join(dir, "input")); !os.IsNotExist(err) {
		t.Error("old complete job input should be removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "chunks")); !os.IsNotExist(err) {
		t.Error("old complete job chunks should be removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "transcript.txt")); err != nil {
		t.Error("transcript must never be removed")
	}
	if _, err := os.Stat(filepath.Join(store.JobDir("upload-old"), "input", "audio.wav")); err != nil {
		t.Fatal("uploaded original must be retained", err)
	}
	stored, err := store.Get(completeOld.ID)
	if err != nil || !stored.Files[0].InputExpired {
		t.Fatal("downloaded input expiry must be visible", err)
	}

	dirRecent := store.JobDir("complete-recent")
	if _, err := os.Stat(filepath.Join(dirRecent, "input")); err != nil {
		t.Error("recent job input must be kept")
	}
	dirRunning := store.JobDir("running")
	if _, err := os.Stat(filepath.Join(dirRunning, "input")); err != nil {
		t.Error("running job input must never be touched")
	}
}

func TestRetentionSweepDisabled(t *testing.T) {
	store := newTestStore(t)
	old := time.Now().Add(-30 * 24 * time.Hour)
	job := &Job{ID: "x", Name: "x", Status: StatusComplete, CreatedAt: old, CompletedAt: &old}
	if err := store.Add(job); err != nil {
		t.Fatal(err)
	}
	dir := store.JobDir(job.ID)
	if err := os.MkdirAll(filepath.Join(dir, "input"), 0o755); err != nil {
		t.Fatal(err)
	}
	runRetentionSweep(store, 0, 0)
	if _, err := os.Stat(filepath.Join(dir, "input")); err != nil {
		t.Error("zero retention config must disable cleanup entirely")
	}
}

func TestRetentionIndependentWindows(t *testing.T) {
	store := newTestStore(t)
	old := time.Now().Add(-10 * 24 * time.Hour)
	job := &Job{ID: "y", Name: "y", Status: StatusComplete, CreatedAt: old, CompletedAt: &old}
	if err := store.Add(job); err != nil {
		t.Fatal(err)
	}
	dir := store.JobDir(job.ID)
	for _, sub := range []string{"input", "chunks"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Chunks cleaned, inputs kept.
	runRetentionSweep(store, 0, 7)
	if _, err := os.Stat(filepath.Join(dir, "chunks")); !os.IsNotExist(err) {
		t.Error("chunks should be removed when only chunk_keep_days is set")
	}
	if _, err := os.Stat(filepath.Join(dir, "input")); err != nil {
		t.Error("input should be kept when input_keep_days is zero")
	}
}
