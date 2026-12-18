package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEndToEndArtifactsAndPerFileDownloads(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		var text string
		switch header.Filename {
		case "part1.mp3":
			text = "hello everyone"
		case "part2.mp3":
			text = "second file"
		default:
			http.Error(w, "unexpected filename "+header.Filename, http.StatusBadRequest)
			return
		}
		response := map[string]any{
			"model":    "fixture-model",
			"task":     "transcribe",
			"language": "en",
			"duration": 10,
			"text":     text,
			"segments": []map[string]any{{
				"id":    0,
				"start": 1,
				"end":   3,
				"text":  " " + text,
				"words": []map[string]any{
					{"start": 1, "end": 1.5, "word": " " + strings.Split(text, " ")[0]},
					{"start": 1.6, "end": 2.5, "word": " " + strings.Split(text, " ")[1]},
				},
			}},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer backend.Close()

	backends, err := NewBackends([]string{backend.URL}, "fixture-model", "")
	if err != nil {
		t.Fatalf("NewBackends: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, backends, 1, 5*time.Second, true)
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
	var files []AudioFile
	for index, name := range []string{"part1.mp3", "part2.mp3"} {
		path := filepath.Join(jobDir, "input", fmt.Sprintf("%04d-%s", index+1, name))
		if err := os.WriteFile(path, []byte("fixture audio"), 0o644); err != nil {
			t.Fatalf("write input: %v", err)
		}
		files = append(files, AudioFile{Name: name, Path: path, Size: int64(len("fixture audio")), Status: StatusQueued})
	}
	job := &Job{
		ID: jobID, Name: "fixture book", Model: "fixture-model", Status: StatusQueued,
		CreatedAt: time.Now(), Files: files,
	}
	if err := manager.Submit(job); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitForJobStatus(t, store, jobID, StatusComplete)

	completeJob, err := store.Get(jobID)
	if err != nil {
		t.Fatalf("Get complete job: %v", err)
	}
	if completeJob.Duration != 20 || completeJob.SegmentCount != 2 {
		t.Fatalf("unexpected merged job stats: %+v", completeJob)
	}
	stages := map[string]int{}
	for _, event := range completeJob.Events {
		stages[event.Stage]++
	}
	for _, stage := range []string{"queued", "started", "input", "transcribe", "artifact", "complete"} {
		if stages[stage] == 0 {
			t.Fatalf("job events missing %q stage: %+v", stage, completeJob.Events)
		}
	}
	if completeJob.Message == "" || completeJob.Message == "transcribing file 1 of 2" {
		t.Fatalf("completion message did not summarize outcome: %q", completeJob.Message)
	}

	mergedVTT := readArtifact(t, jobDir, "transcript.vtt")
	if !strings.Contains(mergedVTT, "00:00:11.000 --> 00:00:13.000") {
		t.Fatalf("merged VTT lacks cumulative second-file cue:\n%s", mergedVTT)
	}
	if !strings.Contains(mergedVTT, "<00:00:11.000>") {
		t.Fatalf("merged VTT lacks word-level inline timestamps:\n%s", mergedVTT)
	}

	part1VTT := readArtifact(t, jobDir, filepath.Join("files", "001.vtt"))
	part2VTT := readArtifact(t, jobDir, filepath.Join("files", "002.vtt"))
	for label, body := range map[string]string{"part1": part1VTT, "part2": part2VTT} {
		if !strings.Contains(body, "00:00:01.000 --> 00:00:03.000") {
			t.Fatalf("%s per-file VTT is not file-relative:\n%s", label, body)
		}
	}
	if strings.Contains(part2VTT, "00:00:11.000") {
		t.Fatalf("part2 per-file VTT incorrectly contains cumulative offset:\n%s", part2VTT)
	}

	manifest := readArtifact(t, jobDir, "artifacts.json")
	if !strings.Contains(manifest, "\"stem\": \"part1\"") || !strings.Contains(manifest, "files/002.vtt") {
		t.Fatalf("artifact manifest incomplete:\n%s", manifest)
	}

	httpServer := httptest.NewServer(NewServer(manager, backends, Config{}).Routes())
	defer httpServer.Close()
	resp, err := http.Get(httpServer.URL + "/api/jobs/" + jobID + "/files/2/download/vtt")
	if err != nil {
		t.Fatalf("download per-file VTT: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("download status = %s", resp.Status)
	}
	if disposition := resp.Header.Get("Content-Disposition"); !strings.Contains(disposition, "part2.vtt") {
		t.Fatalf("unexpected Content-Disposition: %q", disposition)
	}
	body := make([]byte, 4096)
	n, _ := resp.Body.Read(body)
	downloaded := string(body[:n])
	if !strings.Contains(downloaded, ">second") || !strings.Contains(downloaded, ">file") {
		t.Fatalf("download body did not contain second transcript words: %q", downloaded)
	}
}

func waitForJobStatus(t *testing.T, store *Store, id string, status JobStatus) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		job, err := store.Get(id)
		if err == nil && job.Status == status {
			return
		}
		if err == nil && (job.Status == StatusFailed || job.Status == StatusCanceled) {
			t.Fatalf("job ended as %s: %s", job.Status, job.Error)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for job %s to become %s", id, status)
}

func readArtifact(t *testing.T, jobDir, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(jobDir, rel))
	if err != nil {
		t.Fatalf("read artifact %s: %v", rel, err)
	}
	return string(data)
}
