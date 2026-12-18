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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jeeftor/transcriber/internal/media"
)

func findChunkingTools(t *testing.T) *media.Tools {
	t.Helper()
	tools, err := media.FindTools("")
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	return tools
}

// generateLongAudio builds a wav with alternating tone/silence so the
// silence-aware planner has real boundaries to find. The pattern is one
// minute of 6s tone + 4s silence cycles, giving clean midpoints throughout.
func generateLongAudio(t *testing.T, tools *media.Tools, dir string, seconds int) string {
	t.Helper()
	path := filepath.Join(dir, "long.wav")
	// lavfi: tone for 6s then silence for 4s, repeated. Use aevalsrc silent
	// segments interleaved through concat.
	cycles := seconds / 10
	var inputs []string
	var filter strings.Builder
	for i := 0; i < cycles; i++ {
		inputs = append(inputs, "-f", "lavfi", "-i", "sine=frequency=440:duration=6")
		inputs = append(inputs, "-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono:d=4")
	}
	for i := 0; i < cycles*2; i++ {
		fmt.Fprintf(&filter, "[%d]", i)
	}
	fmt.Fprintf(&filter, "concat=n=%d:v=0:a=1", cycles*2)
	args := append([]string{"-v", "error", "-y"}, inputs...)
	args = append(args, "-filter_complex", filter.String(), path)
	cmd := exec.Command(tools.FFMPEG, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate long audio: %v: %s", err, out)
	}
	return path
}

func TestChunkedTranscriptionEndToEnd(t *testing.T) {
	tools := findChunkingTools(t)

	var requests atomic.Int32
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
		if !strings.Contains(header.Filename, ".c") {
			http.Error(w, "expected chunk filename, got "+header.Filename, http.StatusBadRequest)
			return
		}
		n := requests.Add(1)
		// Each chunk response: one segment in chunk-relative time. Chunk-relative
		// start times deliberately overlap the nominal boundary slightly to prove
		// rebasing uses nominal offsets, not backend durations.
		response := map[string]any{
			"model":    "fixture-model",
			"task":     "transcribe",
			"language": "en",
			"duration": 30,
			"text":     fmt.Sprintf("chunk %d text", n),
			"segments": []map[string]any{{
				"id":    0,
				"start": 1,
				"end":   5,
				"text":  fmt.Sprintf(" chunk %d text", n),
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
	manager := NewManager(store, backends, 1, 5*time.Minute, false)
	manager.SetChunking(ChunkingConfig{
		Enabled:       true,
		Target:        20 * time.Second,
		MinFileLength: 30 * time.Second,
		Tools:         tools,
	})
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
	// 60 seconds of tone/silence cycles, 20s target → 3 chunks.
	audioPath := generateLongAudio(t, tools, jobDir, 60)
	job := &Job{
		ID: jobID, Name: "chunked book", Model: "fixture-model", Status: StatusQueued,
		CreatedAt: time.Now(),
		Files: []AudioFile{{
			Name: "long.wav", Path: audioPath, Status: StatusQueued,
		}},
	}
	stat, err := os.Stat(audioPath)
	if err != nil {
		t.Fatalf("stat audio: %v", err)
	}
	job.Files[0].Size = stat.Size()
	if err := manager.Submit(job); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitForJobStatus(t, store, jobID, StatusComplete)

	completeJob, err := store.Get(jobID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if completeJob.Files[0].ChunkCount < 2 {
		t.Fatalf("chunk count = %d, want at least 2", completeJob.Files[0].ChunkCount)
	}
	if completeJob.Files[0].CompletedChunks != completeJob.Files[0].ChunkCount {
		t.Fatalf("completed chunks %d != count %d", completeJob.Files[0].CompletedChunks, completeJob.Files[0].ChunkCount)
	}
	if int(requests.Load()) != completeJob.Files[0].ChunkCount {
		t.Fatalf("backend requests = %d, want one per chunk (%d)", requests.Load(), completeJob.Files[0].ChunkCount)
	}

	// Durable artifacts: manifest + per-chunk raw responses.
	manifestPath := chunkManifestPath(jobDir, 0)
	manifest, err := loadChunkManifest(manifestPath)
	if err != nil {
		t.Fatalf("load chunk manifest: %v", err)
	}
	for _, state := range manifest.Chunks {
		if !state.Complete {
			t.Fatalf("manifest chunk %d incomplete after success", state.Index)
		}
		if _, err := os.Stat(chunkArtifactPath(jobDir, 0, state.Index)); err != nil {
			t.Fatalf("missing chunk artifact for %d: %v", state.Index, err)
		}
	}

	// Timestamps rebase by nominal offsets: chunk 2 starts at manifest.Chunks[1].Start,
	// so its segment (backend-relative 1..5) must start at offset+1.
	merged := readArtifact(t, jobDir, "transcript.json")
	var transcript struct {
		Duration float64 `json:"duration"`
		Segments []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
		} `json:"segments"`
	}
	if err := json.Unmarshal([]byte(merged), &transcript); err != nil {
		t.Fatalf("decode merged transcript: %v", err)
	}
	if len(transcript.Segments) != len(manifest.Chunks) {
		t.Fatalf("merged segments = %d, want one per chunk (%d)", len(transcript.Segments), len(manifest.Chunks))
	}
	for i, state := range manifest.Chunks {
		wantStart := state.Start + 1
		if transcript.Segments[i].Start < wantStart-0.75 || transcript.Segments[i].Start > wantStart+0.75 {
			t.Errorf("chunk %d segment start = %v, want ~%v (nominal rebase)", state.Index, transcript.Segments[i].Start, wantStart)
		}
	}
	// Merged duration must be probed duration (~60s), not backend-reported 30s sums.
	if transcript.Duration < 55 || transcript.Duration > 65 {
		t.Errorf("merged duration = %v, want ~60 probed duration", transcript.Duration)
	}

	// Events show granular progress.
	chunkEvents := 0
	for _, event := range completeJob.Events {
		if event.Stage == "chunk" {
			chunkEvents++
		}
	}
	if chunkEvents != len(manifest.Chunks) {
		t.Errorf("chunk events = %d, want %d", chunkEvents, len(manifest.Chunks))
	}

	// Resume: retry the job. Completed chunks must be reused — zero new backend requests.
	if err := manager.Retry(jobID); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	waitForJobStatus(t, store, jobID, StatusComplete)
	if int(requests.Load()) != len(manifest.Chunks) {
		t.Fatalf("retry made %d total backend requests, want %d (all chunks reused)", requests.Load(), len(manifest.Chunks))
	}
	resumed, err := store.Get(jobID)
	if err != nil {
		t.Fatalf("Get resumed: %v", err)
	}
	resumeEvent := false
	for _, event := range resumed.Events {
		if event.Stage == "resume" {
			resumeEvent = true
		}
	}
	if !resumeEvent {
		t.Errorf("resumed job lacks part-level resume event")
	}

	// Chunk-level resume underneath part-level: destroy the part artifacts
	// (simulating a crash after chunks completed but before the merged part
	// was written) and retry again. Chunk artifacts must still be reused —
	// zero additional backend requests — now via the chunk-resume path.
	for _, name := range []string{"001.json", "001.fingerprint"} {
		if err := os.Remove(filepath.Join(jobDir, "parts", name)); err != nil {
			t.Fatalf("remove part artifact: %v", err)
		}
	}
	if err := manager.Retry(jobID); err != nil {
		t.Fatalf("Retry after part loss: %v", err)
	}
	waitForJobStatus(t, store, jobID, StatusComplete)
	if int(requests.Load()) != len(manifest.Chunks) {
		t.Fatalf("chunk-resume retry made %d total backend requests, want %d (all chunks reused)", requests.Load(), len(manifest.Chunks))
	}
	chunkResumed, err := store.Get(jobID)
	if err != nil {
		t.Fatalf("Get chunk-resumed: %v", err)
	}
	chunkResumeEvent := false
	for _, event := range chunkResumed.Events {
		if event.Stage == "chunk-resume" {
			chunkResumeEvent = true
		}
	}
	if !chunkResumeEvent {
		t.Errorf("resumed job lacks chunk-resume event after part artifact loss")
	}
}

func TestChunkingDegradesWithoutFFmpeg(t *testing.T) {
	// Nil tools must mean whole-file transcription exactly as before.
	manager := NewManager(nil, nil, 1, time.Minute, false)
	manager.SetChunking(ChunkingConfig{Enabled: true, Target: time.Minute, MinFileLength: time.Minute, Tools: nil})
	if _, chunk := manager.shouldChunk(context.Background(), AudioFile{Path: "/nonexistent"}); chunk {
		t.Fatal("shouldChunk true with nil tools")
	}
}

// TestParallelChunksAcrossBackends proves chunks transcribe concurrently when
// concurrency allows, distribute across the backend pool, and still merge in
// nominal plan order regardless of completion order.
func TestParallelChunksAcrossBackends(t *testing.T) {
	tools := findChunkingTools(t)

	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	var totalRequests atomic.Int32
	makeBackend := func(delay time.Duration) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/audio/transcriptions" {
				http.NotFound(w, r)
				return
			}
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			file, header, err := r.FormFile("file")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_ = file.Close()
			current := inFlight.Add(1)
			for {
				peak := maxInFlight.Load()
				if current <= peak || maxInFlight.CompareAndSwap(peak, current) {
					break
				}
			}
			totalRequests.Add(1)
			time.Sleep(delay)
			inFlight.Add(-1)
			response := map[string]any{
				"model": "fixture-model", "duration": 20,
				"text":     header.Filename + " text",
				"segments": []map[string]any{{"id": 0, "start": 1, "end": 5, "text": " words"}},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(response)
		}))
	}
	backendA := makeBackend(300 * time.Millisecond)
	defer backendA.Close()
	backendB := makeBackend(300 * time.Millisecond)
	defer backendB.Close()

	backends, err := NewBackends([]string{backendA.URL, backendB.URL}, "fixture-model", "")
	if err != nil {
		t.Fatalf("NewBackends: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, backends, 1, 5*time.Minute, false)
	manager.SetChunking(ChunkingConfig{
		Enabled: true, Target: 20 * time.Second, MinFileLength: 30 * time.Second,
		Tools: tools, Concurrency: 2,
	})
	ctx, cancel := context.WithCancel(context.Background())
	manager.Start(ctx)
	defer func() { cancel(); manager.Wait() }()

	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatalf("AllocateJob: %v", err)
	}
	// 80 seconds → 4+ chunks at 20s target.
	audioPath := generateLongAudio(t, tools, jobDir, 80)
	stat, err := os.Stat(audioPath)
	if err != nil {
		t.Fatalf("stat audio: %v", err)
	}
	job := &Job{
		ID: jobID, Name: "parallel book", Model: "fixture-model", Status: StatusQueued,
		CreatedAt: time.Now(),
		Files:     []AudioFile{{Name: "long.wav", Path: audioPath, Size: stat.Size(), Status: StatusQueued}},
	}
	if err := manager.Submit(job); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitForJobStatus(t, store, jobID, StatusComplete)

	completeJob, err := store.Get(jobID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	chunks := completeJob.Files[0].ChunkCount
	if chunks < 3 {
		t.Fatalf("chunk count = %d, want at least 3 for meaningful parallelism", chunks)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("max concurrent backend requests = %d, want at least 2 (parallelism did not happen)", maxInFlight.Load())
	}
	if int(totalRequests.Load()) != chunks {
		t.Fatalf("backend requests = %d, want one per chunk (%d)", totalRequests.Load(), chunks)
	}
	// Merged segments are still in ascending nominal order.
	merged := readArtifact(t, jobDir, "transcript.json")
	var transcript struct {
		Segments []struct {
			Start float64 `json:"start"`
		} `json:"segments"`
	}
	if err := json.Unmarshal([]byte(merged), &transcript); err != nil {
		t.Fatalf("decode merged transcript: %v", err)
	}
	if len(transcript.Segments) != chunks {
		t.Fatalf("merged segments = %d, want %d", len(transcript.Segments), chunks)
	}
	for i := 1; i < len(transcript.Segments); i++ {
		if transcript.Segments[i].Start < transcript.Segments[i-1].Start {
			t.Fatalf("merged segment order broken at %d: %v after %v", i, transcript.Segments[i].Start, transcript.Segments[i-1].Start)
		}
	}
	// Events should mention parallel workers.
	found := false
	for _, event := range completeJob.Events {
		if event.Stage == "chunk-parallel" {
			found = true
		}
	}
	if !found {
		t.Error("expected chunk-parallel activity event")
	}
}
