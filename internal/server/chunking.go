package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jeeftor/transcriber/internal/chunk"
	"github.com/jeeftor/transcriber/internal/media"
	"github.com/jeeftor/transcriber/internal/transcribe"
)

// ChunkingConfig controls silence-aware long-file chunking. A nil Tools value
// means ffmpeg/ffprobe are unavailable and chunking degrades to whole-file
// transcription.
type ChunkingConfig struct {
	Enabled       bool
	Target        time.Duration
	MinFileLength time.Duration
	Tools         *media.Tools
	// Concurrency caps parallel chunk transcription within one file. Zero
	// means auto: one worker per configured backend.
	Concurrency int
}

// SetChunking configures long-file chunking behavior. It is a setter rather
// than a constructor parameter so existing tests and embedding callers keep
// the simple whole-file default.
func (m *Manager) SetChunking(cfg ChunkingConfig) {
	m.chunking = cfg
}

// chunkManifest records the chunk plan and per-chunk completion state for one
// input file. It is written atomically after every chunk completes, so a
// retry or server restart can reuse finished chunks instead of re-transcribing
// hours of audio.
type chunkManifest struct {
	Version        int               `json:"version"`
	Fingerprint    string            `json:"fingerprint"`
	FileSize       int64             `json:"file_size"`
	FileModTimeUTC time.Time         `json:"file_mod_time_utc"`
	SourceDuration float64           `json:"source_duration"`
	Chunks         []chunkChunkState `json:"chunks"`
}

type chunkChunkState struct {
	Index    int     `json:"index"`
	Start    float64 `json:"start"`
	End      float64 `json:"end"`
	HardCut  bool    `json:"hard_cut,omitempty"`
	Complete bool    `json:"complete,omitempty"`
	Segments int     `json:"segments,omitempty"`
}

func chunkManifestPath(jobDir string, fileIndex int) string {
	return filepath.Join(jobDir, "parts", fmt.Sprintf("%03d-chunks.json", fileIndex+1))
}

func chunkArtifactPath(jobDir string, fileIndex, chunkIndex int) string {
	return filepath.Join(jobDir, "parts", fmt.Sprintf("%03d-c%02d.json", fileIndex+1, chunkIndex))
}

func loadChunkManifest(path string) (*chunkManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var manifest chunkManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	if manifest.Version != 1 {
		return nil, fmt.Errorf("unsupported chunk manifest version %d", manifest.Version)
	}
	return &manifest, nil
}

func writeChunkManifest(path string, manifest *chunkManifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, 0o644)
}

// transcribeFileChunked transcribes one long input file as sequential
// silence-aware chunks. It returns the merged file-relative transcript.
// Durable per-chunk artifacts make retries cheap: completed chunks whose
// manifest fingerprint matches the current plan are reused verbatim.
func (m *Manager) transcribeFileChunked(ctx context.Context, id string, fileIndex int, audioFile AudioFile, backend Backend, job *Job, duration float64) (transcribe.Transcript, []byte, error) {
	jobDir := m.store.JobDir(id)
	if err := os.MkdirAll(filepath.Join(jobDir, "parts"), 0o755); err != nil {
		return transcribe.Transcript{}, nil, err
	}

	tools := m.chunking.Tools
	_ = m.store.Update(id, func(j *Job) {
		j.Message = fmt.Sprintf("scanning %s for silence boundaries: %s", formatSeconds(duration), audioFile.Name)
		j.SilenceScan = &SilenceScan{FileIndex: fileIndex + 1, Duration: duration}
		appendJobEvent(j, "chunk-scan", fmt.Sprintf("scanning %s of audio for silence boundaries", formatSeconds(duration)), fileIndex+1, audioFile.Name)
	})
	scanStarted := time.Now()

	// Scan the entire file exactly once. Input seeking in long MP3s decodes
	// forward from the file start, so per-boundary window scans cost more the
	// later they land; a single sequential decode pass over the whole file is
	// dramatically cheaper (a 26-hour book scans in about a minute). The
	// planner's per-window detector then just filters the cached intervals.
	var lastReport time.Time
	fullSilences, err := tools.DetectSilences(ctx, audioFile.Path, 0, duration, func(position float64) {
		if time.Since(lastReport) < time.Second && position < duration {
			return
		}
		lastReport = time.Now()
		_ = m.store.Update(id, func(j *Job) {
			if j.Status == StatusRunning {
				j.SilenceScan = &SilenceScan{FileIndex: fileIndex + 1, Position: position, Duration: duration}
			}
		})
	})
	if err != nil {
		return transcribe.Transcript{}, nil, fmt.Errorf("scan silence: %w", err)
	}
	detector := func(_ context.Context, start, end float64) ([]chunk.Interval, error) {
		intervals := make([]chunk.Interval, 0)
		for _, silence := range fullSilences {
			if silence.End > start && silence.Start < end {
				intervals = append(intervals, chunk.Interval{Start: silence.Start, End: silence.End})
			}
		}
		return intervals, nil
	}

	plan, err := chunk.PlanChunks(ctx, duration, m.chunking.Target.Seconds(), detector)
	if err != nil {
		return transcribe.Transcript{}, nil, fmt.Errorf("plan chunks: %w", err)
	}

	hardCuts := 0
	for _, c := range plan.Chunks {
		if c.HardCut {
			hardCuts++
		}
	}
	planMessage := fmt.Sprintf("split %s into %d chunks near silence midpoints (boundary scan took %s)", formatSeconds(duration), len(plan.Chunks), time.Since(scanStarted).Round(time.Second))
	if hardCuts > 0 {
		planMessage += fmt.Sprintf(" (%d hard-cut fallback boundaries)", hardCuts)
	}
	_ = m.store.Update(id, func(j *Job) {
		j.Message = planMessage
		j.SilenceScan = nil
		j.Files[fileIndex].ChunkCount = len(plan.Chunks)
		appendJobEvent(j, "chunk-plan", planMessage, fileIndex+1, audioFile.Name)
	})

	// Resume: reuse completion state when the fingerprinted plan is identical
	// and the source file has not changed.
	manifestPath := chunkManifestPath(jobDir, fileIndex)
	stat, statErr := os.Stat(audioFile.Path)
	manifest := &chunkManifest{
		Version:        1,
		Fingerprint:    plan.Fingerprint(),
		SourceDuration: duration,
		Chunks:         make([]chunkChunkState, 0, len(plan.Chunks)),
	}
	for _, c := range plan.Chunks {
		manifest.Chunks = append(manifest.Chunks, chunkChunkState{
			Index: c.Index, Start: c.Start, End: c.End, HardCut: c.HardCut,
		})
	}
	if statErr == nil {
		manifest.FileSize = stat.Size()
		manifest.FileModTimeUTC = stat.ModTime().UTC()
	}
	reused := 0
	if existing, err := loadChunkManifest(manifestPath); err == nil &&
		existing.Fingerprint == manifest.Fingerprint &&
		existing.FileSize == manifest.FileSize &&
		existing.FileModTimeUTC.Equal(manifest.FileModTimeUTC) &&
		len(existing.Chunks) == len(manifest.Chunks) {
		for i := range manifest.Chunks {
			if existing.Chunks[i].Complete {
				if _, err := os.Stat(chunkArtifactPath(jobDir, fileIndex, existing.Chunks[i].Index)); err == nil {
					manifest.Chunks[i].Complete = true
					manifest.Chunks[i].Segments = existing.Chunks[i].Segments
					reused++
				}
			}
		}
	}
	if reused > 0 {
		m.addJobEvent(id, "chunk-resume", fmt.Sprintf("reusing %d completed chunks from previous attempt", reused), fileIndex+1, audioFile.Name)
	}
	_ = m.store.Update(id, func(j *Job) {
		j.Files[fileIndex].CompletedChunks = reused
	})
	if err := writeChunkManifest(manifestPath, manifest); err != nil {
		return transcribe.Transcript{}, nil, fmt.Errorf("write chunk manifest: %w", err)
	}

	chunksDir := filepath.Join(jobDir, "chunks")
	if err := os.MkdirAll(chunksDir, 0o755); err != nil {
		return transcribe.Transcript{}, nil, err
	}
	// Chunks are always extracted as 16 kHz mono WAV regardless of the source
	// container; see media.ExtractChunk for the rationale.
	ext := ".wav"

	// Parallel chunk transcription. Chunks are independent by construction —
	// each rebases by its nominal offset, so ordering never affects the merge.
	// A small worker pool (default: number of backends) pulls pending chunks,
	// extracts just-in-time, transcribes, and persists artifacts as they
	// finish. The first failure cancels the rest; completed artifacts survive
	// for resume either way.
	concurrency := m.chunking.Concurrency
	if concurrency < 1 {
		concurrency = len(m.backends)
		if concurrency < 1 {
			concurrency = 1
		}
	}
	pending := make([]int, 0, len(plan.Chunks))
	for i := range plan.Chunks {
		if !manifest.Chunks[i].Complete {
			pending = append(pending, i)
		}
	}
	completed := reused
	if len(pending) > 0 {
		if concurrency > len(pending) {
			concurrency = len(pending)
		}
		if concurrency > 1 {
			m.addJobEvent(id, "chunk-parallel", fmt.Sprintf("transcribing %d chunks with %d parallel worker(s)", len(pending), concurrency), fileIndex+1, audioFile.Name)
		}
		workCtx, cancelWork := context.WithCancel(ctx)
		defer cancelWork()
		nextIndex := atomic.Int64{}
		var completedMu sync.Mutex
		var manifestMu sync.Mutex
		errCh := make(chan error, concurrency)
		var wg sync.WaitGroup
		for worker := 0; worker < concurrency; worker++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					position := int(nextIndex.Add(1) - 1)
					if position >= len(pending) {
						return
					}
					i := pending[position]
					planned := plan.Chunks[i]
					state := &manifest.Chunks[i]
					if workCtx.Err() != nil {
						return
					}

					chunkFile := filepath.Join(chunksDir, fmt.Sprintf("%03d-c%02d%s", fileIndex+1, planned.Index, ext))
					if err := tools.ExtractChunk(workCtx, audioFile.Path, chunkFile, planned.Start, planned.End); err != nil {
						if workCtx.Err() == nil {
							cancelWork()
							errCh <- fmt.Errorf("extract chunk %d: %w", planned.Index, err)
						}
						return
					}

					chunkBackend, release, acquireErr := m.pool.Acquire(workCtx)
					if acquireErr != nil {
						if workCtx.Err() == nil {
							cancelWork()
							errCh <- fmt.Errorf("acquire backend slot: %w", acquireErr)
						}
						return
					}
					chunkStarted := time.Now()
					part, rawPart, transcribeErr := chunkBackend.Client.TranscribeFile(workCtx, chunkFile, safeFilename(audioFile.Name)+fmt.Sprintf(".c%02d", planned.Index)+ext, job.Model)
					release()
					if transcribeErr == nil {
						m.pool.RecordSuccess(chunkBackend.ID, planned.End-planned.Start)
					} else {
						m.pool.RecordFailure(chunkBackend.ID, transcribeErr)
					}
					// Extraction artifacts are intermediates; the durable artifact is
					// the backend response JSON. Delete even on failure.
					_ = os.Remove(chunkFile)
					if transcribeErr != nil {
						if workCtx.Err() == nil {
							cancelWork()
							errCh <- fmt.Errorf("transcribe chunk %d of %d: %w", planned.Index, len(plan.Chunks), transcribeErr)
						}
						return
					}

					if err := writeFileAtomic(chunkArtifactPath(jobDir, fileIndex, planned.Index), rawPart, 0o644); err != nil {
						if workCtx.Err() == nil {
							cancelWork()
							errCh <- fmt.Errorf("write chunk %d artifact: %w", planned.Index, err)
						}
						return
					}
					manifestMu.Lock()
					state.Complete = true
					state.Segments = len(part.Segments)
					manifestErr := writeChunkManifest(manifestPath, manifest)
					manifestMu.Unlock()
					if manifestErr != nil && workCtx.Err() == nil {
						cancelWork()
						errCh <- fmt.Errorf("update chunk manifest: %w", manifestErr)
						return
					}
					completedMu.Lock()
					completed++
					completedCount := completed
					completedMu.Unlock()
					elapsed := time.Since(chunkStarted).Round(time.Second)
					_ = m.store.Update(id, func(j *Job) {
						j.Files[fileIndex].CompletedChunks = completedCount
						j.Files[fileIndex].TranscribeSeconds += time.Since(chunkStarted).Seconds()
						j.Message = fmt.Sprintf("finished chunk %d of %d for file %d of %d", planned.Index, len(plan.Chunks), fileIndex+1, len(j.Files))
						appendJobEvent(j, "chunk", fmt.Sprintf("chunk %d/%d complete on %s: %d segments covering %s in %s",
							planned.Index, len(plan.Chunks), chunkBackend.Name, len(part.Segments), formatSeconds(part.Duration), elapsed), fileIndex+1, audioFile.Name)
					})
				}
			}()
		}
		wg.Wait()
		select {
		case err := <-errCh:
			return transcribe.Transcript{}, nil, err
		default:
		}
		if ctx.Err() != nil {
			return transcribe.Transcript{}, nil, ctx.Err()
		}
	}

	// All chunks are durable now; decode and merge in plan order. Reading the
	// artifacts back (rather than caching bytes in memory) keeps the merge
	// path identical whether chunks were reused or freshly transcribed.
	parts := make([]transcribe.ChunkPart, 0, len(plan.Chunks))
	for i, planned := range plan.Chunks {
		if !manifest.Chunks[i].Complete {
			return transcribe.Transcript{}, nil, fmt.Errorf("chunk %d incomplete after transcription pass", planned.Index)
		}
		raw, readErr := os.ReadFile(chunkArtifactPath(jobDir, fileIndex, planned.Index))
		if readErr != nil {
			return transcribe.Transcript{}, nil, fmt.Errorf("read completed chunk artifact: %w", readErr)
		}
		var chunkTranscript transcribe.Transcript
		if err := json.Unmarshal(raw, &chunkTranscript); err != nil {
			return transcribe.Transcript{}, nil, fmt.Errorf("decode chunk %d transcript: %w", planned.Index, err)
		}
		parts = append(parts, transcribe.ChunkPart{Offset: planned.Start, Transcript: chunkTranscript})
	}

	merged := transcribe.MergeChunks(parts, duration)
	mergedRaw, err := json.Marshal(merged)
	if err != nil {
		return transcribe.Transcript{}, nil, fmt.Errorf("encode merged chunk transcript: %w", err)
	}
	return merged, mergedRaw, nil
}

// shouldChunk decides whether one prepared file uses the chunked pipeline.
// The boolean second return reports whether probing succeeded; a probe
// failure degrades gracefully to whole-file transcription.
func (m *Manager) shouldChunk(ctx context.Context, audioFile AudioFile) (float64, bool) {
	if !m.chunking.Enabled || m.chunking.Tools == nil {
		return 0, false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	duration, err := m.chunking.Tools.ProbeDuration(probeCtx, audioFile.Path)
	if err != nil {
		return 0, false
	}
	if duration < m.chunking.MinFileLength.Seconds() {
		return duration, false
	}
	return duration, true
}
