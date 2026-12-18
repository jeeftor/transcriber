package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStorePersistsAndReloadsJobs(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	job := &Job{
		ID: "test-job", Name: "test", Model: "model", Status: StatusQueued,
		CreatedAt: time.Now(), Files: []AudioFile{{Name: "part1.mp3", Path: filepath.Join(dir, "test-job", "input", "part1.mp3"), Size: 12, Status: StatusQueued}},
		Events: []JobEvent{{Time: time.Now(), Stage: "queued", Message: "job queued"}},
	}
	if err := store.Add(job); err != nil {
		t.Fatalf("Add: %v", err)
	}

	reloaded, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("reload OpenStore: %v", err)
	}
	got, err := reloaded.Get("test-job")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != "test" || len(got.Files) != 1 || got.Files[0].Path == "" {
		t.Fatalf("reloaded job = %+v", got)
	}
	if len(got.Events) != 1 || got.Events[0].Stage != "queued" || got.Events[0].Message != "job queued" {
		t.Fatalf("events were not persisted: %+v", got.Events)
	}
}

func TestPublicJobRedactsLocalPaths(t *testing.T) {
	job := publicJob(Job{
		Error:  "open /secret/path: permission denied",
		Events: []JobEvent{{Stage: "failed", Message: "open /secret/path: permission denied"}},
		Files: []AudioFile{{
			Name:         "a.mp3",
			Path:         "/secret/path",
			PublishError: "write /secret/path.vtt failed",
			Source:       &AudioFileSource{ServerPath: "/abs-private/book/a.mp3"},
		}},
	})
	if job.Files[0].Path != "" {
		t.Fatalf("path was not redacted: %+v", job.Files[0])
	}
	if job.Files[0].Source == nil || job.Files[0].Source.ServerPath != "" {
		t.Fatalf("server path was not redacted: %+v", job.Files[0].Source)
	}
	if strings.Contains(job.Error, "/secret/path") || strings.Contains(job.Files[0].PublishError, "/secret/path") {
		t.Fatalf("errors still contain local paths: %q / %q", job.Error, job.Files[0].PublishError)
	}
	if len(job.Events) != 1 || strings.Contains(job.Events[0].Message, "/secret/path") {
		t.Fatalf("event messages still contain local paths: %+v", job.Events)
	}
}

func TestStoreAddFailureDoesNotExposePhantomJob(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	// Closing the database makes every subsequent persistence operation fail,
	// exercising the phantom-job invariant against the SQLite backend.
	if err := store.db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	err = store.Add(&Job{ID: "blocked", Name: "blocked", Status: StatusQueued, CreatedAt: time.Now()})
	if err == nil {
		t.Fatal("Add unexpectedly succeeded")
	}
	if _, err := store.Get("blocked"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("phantom job visible after failed Add: %v", err)
	}
}

func TestStoreUpdateFailureLeavesMemoryAtPersistedState(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	job := &Job{ID: "job-1", Name: "fixture", Status: StatusQueued, CreatedAt: time.Now()}
	if err := store.Add(job); err != nil {
		t.Fatalf("Add: %v", err)
	}
	// Closing the database after the add makes the next persistence operation
	// fail without touching the in-memory working copy.
	if err := store.db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := store.Update(job.ID, func(j *Job) { j.Status = StatusFailed }); err == nil {
		t.Fatal("Update unexpectedly succeeded")
	}
	got, err := store.Get(job.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != StatusQueued {
		t.Fatalf("in-memory state diverged after failed persistence: %s", got.Status)
	}
}

func TestRedactConfiguredErrorIncludesJobStoreRoot(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	server := NewServer(manager, nil, Config{})
	redacted := server.redactConfiguredError(fmt.Errorf("mkdir %s: permission denied", filepath.Join(dir, "job-1", "input")))
	if redacted == nil || strings.Contains(redacted.Error(), dir) || !strings.Contains(redacted.Error(), "[redacted-path]") {
		t.Fatalf("store root was not redacted: %v", redacted)
	}
}

func TestOpenStoreRejectsUnsafeMismatchedJobID(t *testing.T) {
	dir := t.TempDir()
	jobDir := filepath.Join(dir, "safe")
	if err := os.MkdirAll(jobDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(Job{ID: "../outside", Name: "bad", Status: StatusQueued, CreatedAt: time.Now()})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(jobDir, "job.json"), data, 0o644); err != nil {
		t.Fatalf("write job: %v", err)
	}
	if _, err := OpenStore(dir); err == nil {
		t.Fatal("OpenStore accepted unsafe mismatched job ID")
	}
}
