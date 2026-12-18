package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// resumeBackend counts transcription requests and returns one segment per call.
func resumeBackend(requests *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		n := requests.Add(1)
		response := map[string]any{
			"model": "fixture-model", "task": "transcribe", "language": "en", "duration": 10,
			"text":     fmt.Sprintf("file part %d", n),
			"segments": []map[string]any{{"id": 0, "start": 0, "end": 5, "text": fmt.Sprintf(" part %d", n)}},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
}

func submitTwoFileJob(t *testing.T, manager *Manager, audioPaths []string) string {
	t.Helper()
	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatalf("AllocateJob: %v", err)
	}
	files := make([]AudioFile, 0, len(audioPaths))
	for i, src := range audioPaths {
		// Copy into the job input layout like a real upload: file identity
		// (size+mtime) must survive into the job store for fingerprinting.
		dest := filepath.Join(jobDir, "input", filepath.Base(src))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			t.Fatal(err)
		}
		// Preserve mtime so fingerprint identity is deterministic in test.
		stat, _ := os.Stat(src)
		_ = os.Chtimes(dest, stat.ModTime(), stat.ModTime())
		files = append(files, AudioFile{
			Name: fmt.Sprintf("part%d.wav", i+1), Path: dest, Status: StatusQueued, Size: stat.Size(),
		})
	}
	job := &Job{
		ID: jobID, Name: "multi-file book", Model: "fixture-model", Status: StatusQueued,
		CreatedAt: time.Now(), Files: files,
	}
	if err := manager.Submit(job); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	return jobID
}

// restartAndComplete simulates a server crash+restart mid-job: forces the job
// back to running, boots a fresh manager (which requeues it exactly as startup
// recovery would), waits for completion, then shuts the manager down. The
// cancel must precede the wait or teardown deadlocks on idle workers.
func restartAndComplete(t *testing.T, store *Store, backends []Backend, jobID string) {
	t.Helper()
	if err := store.Update(jobID, func(j *Job) {
		j.Status = StatusRunning
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	manager := NewManager(store, backends, 1, 5*time.Minute, false)
	manager.Start(ctx)
	waitForJobStatus(t, store, jobID, StatusComplete)
	cancel()
	manager.Wait()
}

func TestMultiFileResumeSkipsCompletedFiles(t *testing.T) {
	var requests atomic.Int32
	backend := resumeBackend(&requests)
	defer backend.Close()

	backends, err := NewBackends([]string{backend.URL}, "fixture-model", "")
	if err != nil {
		t.Fatalf("NewBackends: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, backends, 1, 5*time.Minute, false)
	ctx, cancel := context.WithCancel(context.Background())
	manager.Start(ctx)
	defer func() {
		cancel()
		manager.Wait()
	}()

	// Two small audio files — no chunking involved; this tests file-level resume.
	dir := t.TempDir()
	var paths []string
	for i, freq := range []string{"440", "550"} {
		path := filepath.Join(dir, fmt.Sprintf("part%d.wav", i+1))
		cmd := fmt.Sprintf("sine=frequency=%s:duration=2", freq)
		out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", cmd, path).CombinedOutput()
		if err != nil {
			t.Skipf("ffmpeg unavailable: %v: %s", err, out)
		}
		paths = append(paths, path)
	}

	jobID := submitTwoFileJob(t, manager, paths)
	waitForJobStatus(t, store, jobID, StatusComplete)
	baseline := requests.Load()
	if baseline != 2 {
		t.Fatalf("baseline requests = %d, want 2 (one per file)", baseline)
	}

	// Retry the fully complete job... is rejected? Retry semantics: only
	// failed/canceled jobs retry. Simulate the crash scenario instead: force
	// the job back to running as restart recovery would, then requeue.
	restartAndComplete(t, store, backends, jobID)

	if got := requests.Load(); got != baseline {
		t.Fatalf("restart made %d total backend requests, want %d (both files reused, zero new)", got, baseline)
	}

	// Partial resume: destroy file 2's artifacts, restart again — exactly one
	// new request for file 2 only.
	jobDir := store.JobDir(jobID)
	for _, name := range []string{"002.json", "002.fingerprint"} {
		if err := os.Remove(filepath.Join(jobDir, "parts", name)); err != nil {
			t.Fatalf("remove artifact: %v", err)
		}
	}
	restartAndComplete(t, store, backends, jobID)

	if got := requests.Load(); got != baseline+1 {
		t.Fatalf("partial resume made %d total requests, want %d (only file 2 re-transcribed)", got, baseline+1)
	}

	// The reused path must surface in the activity timeline.
	finalJob, err := store.Get(jobID)
	if err != nil {
		t.Fatal(err)
	}
	resumeEvents := 0
	for _, event := range finalJob.Events {
		if event.Stage == "resume" {
			resumeEvents++
		}
	}
	if resumeEvents == 0 {
		t.Error("expected at least one resume event in the job timeline")
	}
}

func TestResumeRejectsCorruptArtifact(t *testing.T) {
	store := newTestStore(t)
	jobDir := store.JobDir("job-x")
	partsDir := filepath.Join(jobDir, "parts")
	if err := os.MkdirAll(partsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store, []Backend{{ID: "b", Name: "b"}}, 1, time.Minute, false)

	// Valid fingerprint but corrupt JSON — must not validate as reusable.
	audio := filepath.Join(t.TempDir(), "a.wav")
	if err := os.WriteFile(audio, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fp, err := fingerprintAudioFile(audio)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(partsDir, "001.fingerprint"), []byte(formatAudioFingerprint(fp)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(partsDir, "001.json"), []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := manager.tryReusePartArtifact("job-x", 0, fp); ok {
		t.Error("corrupt artifact must not be reused")
	}
}
