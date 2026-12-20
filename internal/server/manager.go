package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/transcribe"
)

type Manager struct {
	chunking             ChunkingConfig
	ebookResolver        func(serverPath string) string
	correctionMu         sync.Mutex
	store                *Store
	backends             []Backend
	pool                 *BackendPool
	absClient            *abs.Client
	queueMu              sync.Mutex
	pending              []string
	queueWake            chan struct{}
	workers              int
	transcriptionTimeout time.Duration
	wordVTT              bool
	nextBackend          atomic.Uint64
	wg                   sync.WaitGroup
	cancelsMu            sync.Mutex
	cancels              map[string]context.CancelFunc
	absSubmitMu          sync.Mutex
	retryMu              sync.Mutex
}

func NewManager(store *Store, backends []Backend, workers int, transcriptionTimeout time.Duration, wordVTT bool) *Manager {
	if workers < 1 {
		workers = 1
	}
	m := &Manager{
		store:                store,
		backends:             backends,
		queueWake:            make(chan struct{}, workers),
		workers:              workers,
		transcriptionTimeout: transcriptionTimeout,
		wordVTT:              wordVTT,
		cancels:              make(map[string]context.CancelFunc),
	}
	m.pool = NewBackendPool(backends, 1)
	return m
}

// SetBackendPool replaces the default pool (used in tests and for configured
// per-backend concurrency). Must be called before Start.
func (m *Manager) SetBackendPool(pool *BackendPool) {
	m.pool = pool
}

// BackendPool exposes the pool for the operator API and health probing.
func (m *Manager) BackendPool() *BackendPool {
	return m.pool
}

func (m *Manager) Start(ctx context.Context) {
	// Start consumers before restoring persisted work. The handoff channel is
	// deliberately bounded, and filling it before any worker is running would
	// deadlock startup for a large pre-existing queue.
	for i := 0; i < m.workers; i++ {
		m.wg.Add(1)
		go m.worker(ctx, i+1)
	}

	// A restart can interrupt a multi-hour upload/transcription. Persisted
	// queued/running jobs are put back into the queue and processed from the
	// beginning rather than trying to infer partial remote state.
	for _, job := range m.store.List() {
		if job.Status == StatusQueued || job.Status == StatusRunning {
			err := m.store.Update(job.ID, func(j *Job) {
				j.Status = StatusQueued
				j.Message = "waiting for worker"
				appendJobEvent(j, "queued", "requeued after server restart", 0, "")
				j.Error = ""
				j.StartedAt = nil
				j.SilenceScan = nil
				for i := range j.Files {
					j.Files[i].Status = StatusQueued
				}
			})
			if err == nil {
				m.enqueue(job.ID)
			}
		}
	}
}

func (m *Manager) Wait() {
	m.wg.Wait()
}

// SetABSClient configures the optional Audiobookshelf client used to
// materialize API-backed audio inputs inside workers.
// SetEbookResolver installs the server-path-to-local-path mapping used for
// backing ebook acquisition. Nil disables correction.
func (m *Manager) SetEbookResolver(resolver func(serverPath string) string) {
	m.ebookResolver = resolver
}

func (m *Manager) SetABSClient(client *abs.Client) {
	m.absClient = client
}

func (m *Manager) Store() *Store {
	return m.store
}

func (m *Manager) AllocateJob() (string, string, error) {
	id, err := NewJobID()
	if err != nil {
		return "", "", err
	}
	dir := m.store.JobDir(id)
	if err := os.MkdirAll(filepath.Join(dir, "input"), 0o755); err != nil {
		return "", "", err
	}
	return id, dir, nil
}

// appendJobEvent appends to the job's durable activity timeline. Events are
// append-only and untrimmed: the SQLite events table stores them as rows, so
// the historical JSON-document rewrite cost that originally motivated a
// 200-event cap no longer exists, and trimming would corrupt the append-only
// sequence positions the store relies on. Even a multi-day book chunked at
// 20-minute intervals produces only a few hundred small events.
func appendJobEvent(job *Job, stage, message string, fileIndex int, fileName string) {
	job.Events = append(job.Events, JobEvent{
		Time:      time.Now(),
		Stage:     stage,
		Message:   message,
		FileIndex: fileIndex,
		FileName:  fileName,
	})
}

func (m *Manager) addJobEvent(id, stage, message string, fileIndex int, fileName string) {
	_ = m.store.Update(id, func(j *Job) {
		appendJobEvent(j, stage, message, fileIndex, fileName)
	})
}

func (m *Manager) Submit(job *Job) error {
	if len(job.Events) == 0 {
		appendJobEvent(job, "queued", "job queued", 0, "")
	}
	if err := m.store.Add(job); err != nil {
		return err
	}
	m.enqueue(job.ID)
	return nil
}

var errActiveABSJobExists = errors.New("active transcription job already exists for Audiobookshelf item")

type activeABSJobError struct {
	jobID string
}

func (e *activeABSJobError) Error() string {
	return fmt.Sprintf("active transcription job %s already exists for this item", e.jobID)
}

func (e *activeABSJobError) Unwrap() error {
	return errActiveABSJobExists
}

// SubmitABSJob atomically enforces the one-active-job-per-ABS-item policy.
// Doing the check and insertion under one manager mutex closes the race between
// concurrent import requests.
func (m *Manager) SubmitABSJob(job *Job) error {
	m.absSubmitMu.Lock()
	defer m.absSubmitMu.Unlock()
	if job.ABS != nil {
		if active := m.store.ActiveJobForItem(job.ABS.ItemID); active != "" {
			return &activeABSJobError{jobID: active}
		}
	}
	return m.Submit(job)
}

func (m *Manager) Cancel(id string) error {
	job, err := m.store.Get(id)
	if err != nil {
		return err
	}
	if job.Status != StatusQueued && job.Status != StatusRunning {
		return fmt.Errorf("job is %s and cannot be canceled", job.Status)
	}
	m.markCanceled(id)

	m.cancelsMu.Lock()
	cancel := m.cancels[id]
	m.cancelsMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (m *Manager) Retry(id string) error {
	m.retryMu.Lock()
	defer m.retryMu.Unlock()
	m.store.retentionMu.Lock()
	defer m.store.retentionMu.Unlock()
	m.absSubmitMu.Lock()
	defer m.absSubmitMu.Unlock()
	m.correctionMu.Lock()
	defer m.correctionMu.Unlock()
	job, err := m.store.Get(id)
	if err != nil {
		return err
	}
	if job.Status == StatusQueued || job.Status == StatusRunning {
		return errors.New("job is already queued or running")
	}
	if job.ABS != nil {
		if active := m.store.ActiveJobForItem(job.ABS.ItemID); active != "" {
			return &activeABSJobError{jobID: active}
		}
	}
	m.cancelsMu.Lock()
	_, stillStopping := m.cancels[id]
	m.cancelsMu.Unlock()
	if stillStopping {
		return errors.New("job is still stopping; retry after the worker exits")
	}
	if err := m.store.Update(id, func(j *Job) {
		j.Status = StatusQueued
		j.Message = "waiting for worker"
		appendJobEvent(j, "queued", "job retried", 0, "")
		j.Error = ""
		j.StartedAt = nil
		j.SilenceScan = nil
		j.CompletedAt = nil
		j.AutomationProcessed = false
		j.AutomationPublish = ""
		j.CompletedFiles = 0
		j.Duration = 0
		j.SegmentCount = 0
		j.TranscriptPreview = ""
		for i := range j.Files {
			j.Files[i].Status = StatusQueued
			j.Files[i].Duration = 0
			j.Files[i].SegmentCount = 0
			// ChunkCount/CompletedChunks are deliberately preserved: durable
			// chunk artifacts survive retry, and the manifest fingerprint check
			// decides whether they can be reused.
		}
	}); err != nil {
		return err
	}
	m.enqueue(id)
	return nil
}

func (m *Manager) selectBackend() Backend {
	if len(m.backends) == 1 {
		return m.backends[0]
	}
	next := m.nextBackend.Add(1)
	return m.backends[int((next-1)%uint64(len(m.backends)))]
}

func (m *Manager) enqueue(id string) {
	m.queueMu.Lock()
	m.pending = append(m.pending, id)
	m.queueMu.Unlock()
	select {
	case m.queueWake <- struct{}{}:
	default:
	}
}

func (m *Manager) dequeue(ctx context.Context) (string, bool) {
	for {
		m.queueMu.Lock()
		if len(m.pending) > 0 {
			id := m.pending[0]
			m.pending[0] = ""
			m.pending = m.pending[1:]
			if len(m.pending) == 0 {
				m.pending = nil
			}
			m.queueMu.Unlock()
			return id, true
		}
		m.queueMu.Unlock()

		select {
		case <-ctx.Done():
			return "", false
		case <-m.queueWake:
		}
	}
}

func (m *Manager) worker(ctx context.Context, workerNumber int) {
	defer m.wg.Done()
	for {
		id, ok := m.dequeue(ctx)
		if !ok {
			return
		}
		m.process(ctx, id, workerNumber)
	}
}

func (m *Manager) process(ctx context.Context, id string, workerNumber int) {
	job, err := m.store.Get(id)
	if err != nil || job.Status != StatusQueued {
		return
	}

	jobCtx, cancel := context.WithCancel(ctx)
	m.cancelsMu.Lock()
	m.cancels[id] = cancel
	m.cancelsMu.Unlock()
	defer func() {
		cancel()
		m.cancelsMu.Lock()
		delete(m.cancels, id)
		m.cancelsMu.Unlock()
	}()

	// Cancel can race with worker startup. Re-check after registering the
	// cancellation function so a queued cancellation cannot be missed.
	job, err = m.store.Get(id)
	if err != nil || job.Status != StatusQueued {
		return
	}

	backend := m.selectBackend()
	started := time.Now()
	claimed := false
	err = m.store.Update(id, func(j *Job) {
		if j.Status != StatusQueued {
			return
		}
		claimed = true
		j.Status = StatusRunning
		j.BackendID = backend.ID
		j.BackendName = backend.Name
		j.StartedAt = &started
		j.CompletedAt = nil
		j.Error = ""
		j.CompletedFiles = 0
		j.Message = fmt.Sprintf("worker %d started on %s", workerNumber, backend.Name)
		appendJobEvent(j, "started", fmt.Sprintf("worker %d started on %s", workerNumber, backend.Name), 0, "")
	})
	if err != nil || !claimed {
		return
	}

	parts := make([]transcribe.Transcript, 0, len(job.Files))
	for index, audioFile := range job.Files {
		select {
		case <-jobCtx.Done():
			m.interrupted(ctx, id)
			return
		default:
		}

		_ = m.store.Update(id, func(j *Job) {
			j.Files[index].Status = StatusRunning
			j.Message = fmt.Sprintf("preparing file %d of %d: %s", index+1, len(j.Files), audioFile.Name)
			appendJobEvent(j, "prepare", fmt.Sprintf("preparing file %d of %d", index+1, len(j.Files)), index+1, audioFile.Name)
		})

		fileCtx, fileCancel := context.WithTimeout(jobCtx, m.transcriptionTimeout)
		prepared, err := m.prepareAudioFile(fileCtx, id, index, audioFile)
		var before audioFingerprint
		if err == nil {
			before, err = fingerprintAudioFile(prepared.Path)
		}
		var part transcribe.Transcript
		var raw []byte
		var transcribeSeconds float64
		reused := false
		if err == nil {
			part, raw, reused = m.tryReusePartArtifact(id, index, before)
			if reused {
				m.addJobEvent(id, "resume", fmt.Sprintf("reusing completed transcript for file %d of %d (fingerprint match)", index+1, len(job.Files)), index+1, prepared.Name)
			}
		}
		if err == nil && !reused {
			chunked := false
			var probeDuration float64
			probeDuration, chunked = m.shouldChunk(fileCtx, prepared)
			// Persist the probed duration immediately so progress/ETA
			// weighting works during transcription rather than only after
			// the file completes. The completed-part write overwrites it
			// with the backend-reported duration later.
			if probeDuration > 0 {
				_ = m.store.Update(id, func(j *Job) {
					j.Files[index].Duration = probeDuration
				})
			}
			if chunked {
				m.addJobEvent(id, "chunk-probe", fmt.Sprintf("probed duration %s exceeds chunking threshold; using silence-aware chunking", formatSeconds(probeDuration)), index+1, prepared.Name)
				part, raw, err = m.transcribeFileChunked(fileCtx, id, index, prepared, backend, &job, probeDuration)
			} else {
				displayName := safeFilename(prepared.Name)
				_ = m.store.Update(id, func(j *Job) {
					j.Message = fmt.Sprintf("transcribing file %d of %d on %s: %s", index+1, len(j.Files), backend.Name, prepared.Name)
					appendJobEvent(j, "transcribe", fmt.Sprintf("sent %.1f MB to %s using %s; waiting for backend response", float64(prepared.Size)/(1024*1024), backend.Name, job.Model), index+1, prepared.Name)
				})
				acquired, release, acquireErr := m.pool.Acquire(fileCtx)
				if acquireErr != nil {
					err = acquireErr
				} else {
					backend = acquired
					// Measure pure backend time (excluding pool-slot wait) so
					// the recorded duration feeds honest throughput estimates.
					transcribeStarted := time.Now()
					part, raw, err = backend.Client.TranscribeFile(fileCtx, prepared.Path, displayName, job.Model)
					release()
					if err == nil {
						transcribeSeconds = time.Since(transcribeStarted).Seconds()
						m.pool.RecordSuccess(backend.ID, part.Duration)
					} else {
						m.pool.RecordFailure(backend.ID, err)
					}
				}
				if err == nil {
					m.addJobEvent(id, "transcribe", fmt.Sprintf("backend returned %d segments covering %s in %s", len(part.Segments), formatSeconds(part.Duration), time.Duration(transcribeSeconds*float64(time.Second)).Round(time.Second)), index+1, prepared.Name)
				}
			}
			if err == nil {
				var after audioFingerprint
				after, err = fingerprintAudioFile(prepared.Path)
				if err == nil && after != before {
					err = errors.New("audio file changed during transcription")
				}
			}
		}
		fileCancel()
		if err != nil {
			if jobCtx.Err() != nil {
				m.interrupted(ctx, id)
			} else {
				message := redactSensitivePaths(fmt.Sprintf("%s: %v", audioFile.Name, err), audioFile.Path, prepared.Path, m.store.JobDir(id))
				m.failJob(id, message)
			}
			return
		}

		if err := os.MkdirAll(filepath.Join(m.store.JobDir(id), "parts"), 0o755); err != nil {
			m.failJob(id, redactSensitivePaths(err.Error(), m.store.JobDir(id)))
			return
		}
		partPath := filepath.Join(m.store.JobDir(id), "parts", fmt.Sprintf("%03d.json", index+1))
		if !reused {
			fingerprintPath := filepath.Join(m.store.JobDir(id), "parts", fmt.Sprintf("%03d.fingerprint", index+1))
			if err := os.Remove(fingerprintPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				m.failJob(id, "could not invalidate the previous transcript fingerprint")
				return
			}
			m.addJobEvent(id, "artifact", "writing raw backend response", index+1, audioFile.Name)
			if err := writeFileAtomic(partPath, raw, 0o644); err != nil {
				message := redactSensitivePaths(fmt.Errorf("write raw transcript part: %v", err).Error(), m.store.JobDir(id), partPath)
				m.failJob(id, message)
				return
			}
			// The fingerprint sidecar is the resume contract: it records exactly
			// which source audio produced this part, so a later crash/retry can
			// reuse the artifact only when the input is byte-identical in
			// size+mtime. Written after the artifact itself so a crash between
			// the two writes degrades to re-transcription, never stale reuse.
			_ = writeFileAtomic(fingerprintPath, []byte(formatAudioFingerprint(before)), 0o644)
		}

		parts = append(parts, part)
		_ = m.store.Update(id, func(j *Job) {
			j.Files[index].Status = StatusComplete
			j.Files[index].Duration = part.Duration
			j.Files[index].SegmentCount = len(part.Segments)
			if transcribeSeconds > 0 {
				// Chunked files accumulate per-chunk timing incrementally
				// instead; only the whole-file path sets it here.
				j.Files[index].TranscribeSeconds = transcribeSeconds
			}
			j.CompletedFiles = index + 1
			j.Message = fmt.Sprintf("finished file %d of %d", index+1, len(j.Files))
		})
	}

	select {
	case <-jobCtx.Done():
		m.interrupted(ctx, id)
		return
	default:
	}

	merged := transcribe.Merge(parts)
	m.addJobEvent(id, "artifact", fmt.Sprintf("merging %d parts and writing transcript artifacts", len(parts)), 0, "")
	if err := writeTranscriptOutputs(m.store.JobDir(id), merged, parts, job.Files, m.wordVTT); err != nil {
		m.failJob(id, redactSensitivePaths(err.Error(), m.store.JobDir(id)))
		return
	}

	m.detectJobChapters(jobCtx, id, merged, parts, &job)
	m.applyEbookCorrection(jobCtx, id, merged, parts, &job)

	completed := time.Now()
	preview := strings.TrimSpace(merged.Text)
	if utf8.RuneCountInString(preview) > 700 {
		runes := []rune(preview)
		preview = string(runes[:700]) + "…"
	}
	_ = m.store.Update(id, func(j *Job) {
		// Cancellation can race the final store update. If cancellation won the
		// race, preserve that user-visible state instead of resurrecting the job
		// as complete merely because the backend response arrived concurrently.
		if j.Status == StatusCanceled {
			return
		}
		j.Status = StatusComplete
		j.CompletedAt = &completed
		j.Duration = merged.Duration
		j.SegmentCount = len(merged.Segments)
		j.TranscriptPreview = preview
		j.Message = fmt.Sprintf("transcript complete: %d segments covering %s", len(merged.Segments), formatSeconds(merged.Duration))
		appendJobEvent(j, "complete", fmt.Sprintf("completed %d files, %d segments, %s of audio", len(j.Files), len(merged.Segments), formatSeconds(merged.Duration)), 0, "")
	})
}

func formatSeconds(seconds float64) string {
	if seconds <= 0 {
		return "unknown duration"
	}
	return (time.Duration(seconds * float64(time.Second))).Round(time.Second).String()
}

type audioFingerprint struct {
	Size    int64
	ModTime time.Time
}

func fingerprintAudioFile(path string) (audioFingerprint, error) {
	stat, err := os.Lstat(path)
	if err != nil {
		return audioFingerprint{}, err
	}
	if !stat.Mode().IsRegular() {
		return audioFingerprint{}, fmt.Errorf("audio input is not a regular file")
	}
	return audioFingerprint{Size: stat.Size(), ModTime: stat.ModTime()}, nil
}

func redactSensitivePaths(message string, paths ...string) string {
	nonEmpty := make([]string, 0, len(paths))
	for _, path := range paths {
		if path != "" {
			nonEmpty = append(nonEmpty, path)
		}
	}
	// Replace children before their parent directories so messages retain as
	// little path structure as possible.
	sort.SliceStable(nonEmpty, func(i, j int) bool { return len(nonEmpty[i]) > len(nonEmpty[j]) })
	for _, path := range nonEmpty {
		message = strings.ReplaceAll(message, path, "[redacted-path]")
	}
	return message
}

// prepareAudioFile returns a local readable path for an audio file. Direct
// library paths are used when available; otherwise Audiobookshelf-backed
// inputs are streamed into the job input directory with crash-safe temporary
// names. Partial downloads are never treated as valid inputs.
func (m *Manager) prepareAudioFile(ctx context.Context, jobID string, index int, audioFile AudioFile) (AudioFile, error) {
	if audioFile.Path != "" {
		if audioFile.Source != nil && audioFile.Source.Type == "abs-file" {
			// Direct ABS paths were fully canonicalized under a configured root at
			// import time. Re-resolve immediately before use so replacing any path
			// component with a symlink cannot redirect the read outside that root.
			resolved, resolveErr := filepath.EvalSymlinks(audioFile.Path)
			if resolveErr == nil && resolved != filepath.Clean(audioFile.Path) {
				return audioFile, errors.New("direct audio input no longer resolves to its validated canonical path")
			}
		}
		// Do not follow a last-minute replacement symlink. Direct paths were
		// canonicalized when imported, so a valid input here should itself be a
		// regular file; parent-directory replacement remains an inherent filesystem
		// race but a final-component symlink must not be silently followed.
		if stat, err := os.Lstat(audioFile.Path); err == nil && stat.Mode().IsRegular() {
			if audioFile.Source != nil && audioFile.Source.Size > 0 && stat.Size() != audioFile.Source.Size {
				return audioFile, fmt.Errorf("audio input size changed since Audiobookshelf scan: got %d bytes, expected %d", stat.Size(), audioFile.Source.Size)
			}
			if audioFile.Source != nil && audioFile.Source.MtimeMs > 0 &&
				!pathInside(filepath.Join(m.store.JobDir(jobID), "input"), audioFile.Path) &&
				stat.ModTime().UnixMilli() != audioFile.Source.MtimeMs {
				return audioFile, errors.New("audio input changed since Audiobookshelf import")
			}
			m.addJobEvent(jobID, "input", fmt.Sprintf("using local input file (%.1f MB)", float64(stat.Size())/(1024*1024)), index+1, audioFile.Name)
			return audioFile, nil
		}
	}
	if audioFile.Source == nil || audioFile.Source.Type != "abs-file" || audioFile.Source.ItemID == "" || audioFile.Source.Ino == "" {
		return audioFile, errors.New("audio input is unavailable locally and has no supported remote source")
	}
	if m.absClient == nil {
		return audioFile, errors.New("audio input requires Audiobookshelf download, but ABS is not configured")
	}

	_ = m.store.Update(jobID, func(j *Job) {
		j.Message = fmt.Sprintf("downloading file %d: %s", index+1, audioFile.Name)
		appendJobEvent(j, "download", "downloading input from Audiobookshelf", index+1, audioFile.Name)
	})
	downloadStarted := time.Now()
	body, contentLength, err := m.absClient.DownloadFile(ctx, audioFile.Source.ItemID, audioFile.Source.Ino)
	if err != nil {
		return audioFile, fmt.Errorf("download from Audiobookshelf: %w", err)
	}
	defer body.Close()

	inputDir := filepath.Join(m.store.JobDir(jobID), "input")
	if err := os.MkdirAll(inputDir, 0o755); err != nil {
		return audioFile, err
	}
	filename := fmt.Sprintf("%04d-%s", index+1, safeFilename(audioFile.Name))
	finalPath := filepath.Join(inputDir, filename)
	tmpPath := finalPath + ".download"
	out, err := os.Create(tmpPath)
	if err != nil {
		return audioFile, err
	}
	written, copyErr := io.Copy(out, body)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return audioFile, fmt.Errorf("stream download: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return audioFile, closeErr
	}
	expectedSize := audioFile.Size
	if expectedSize <= 0 && audioFile.Source.Size > 0 {
		expectedSize = audioFile.Source.Size
	}
	if expectedSize <= 0 && contentLength >= 0 {
		expectedSize = contentLength
	}
	if expectedSize > 0 && written != expectedSize {
		_ = os.Remove(tmpPath)
		return audioFile, fmt.Errorf("download size mismatch: got %d bytes, expected %d", written, expectedSize)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return audioFile, err
	}
	audioFile.Path = finalPath
	audioFile.Size = written
	m.addJobEvent(jobID, "download", fmt.Sprintf("downloaded %.1f MB in %s", float64(written)/(1024*1024), time.Since(downloadStarted).Round(time.Second)), index+1, audioFile.Name)
	_ = m.store.Update(jobID, func(j *Job) {
		if index < len(j.Files) {
			j.Files[index].Path = finalPath
			j.Files[index].Size = written
			j.Files[index].InputExpired = false
		}
	})
	return audioFile, nil
}

// interrupted distinguishes explicit job cancellation from server shutdown.
// Shutdown interruptions are returned to queued state so the next startup can
// resume them automatically.
func (m *Manager) interrupted(ctx context.Context, id string) {
	if ctx.Err() != nil {
		_ = m.store.Update(id, func(j *Job) {
			if j.Status != StatusCanceled {
				j.Status = StatusQueued
				j.SilenceScan = nil
				j.Message = "interrupted by shutdown; will resume on restart"
				appendJobEvent(j, "interrupted", "interrupted by server shutdown; will resume on restart", 0, "")
				for i := range j.Files {
					if j.Files[i].Status == StatusRunning {
						j.Files[i].Status = StatusQueued
					}
				}
			}
		})
		return
	}
	m.markCanceled(id)
}

func (m *Manager) markCanceled(id string) {
	finished := time.Now()
	_ = m.store.Update(id, func(j *Job) {
		if j.Status != StatusQueued && j.Status != StatusRunning {
			return
		}
		j.Status = StatusCanceled
		j.SilenceScan = nil
		j.Error = ""
		j.Message = "transcription canceled"
		appendJobEvent(j, "canceled", "transcription canceled", 0, "")
		j.CompletedAt = &finished
		for i := range j.Files {
			if j.Files[i].Status == StatusRunning || j.Files[i].Status == StatusQueued {
				j.Files[i].Status = StatusCanceled
			}
		}
	})
}

func (m *Manager) failJob(id, message string) {
	finished := time.Now()
	_ = m.store.Update(id, func(j *Job) {
		if j.Status != StatusQueued && j.Status != StatusRunning {
			return
		}
		j.Status = StatusFailed
		j.SilenceScan = nil
		j.Error = message
		j.Message = "transcription failed"
		appendJobEvent(j, "failed", message, 0, "")
		j.CompletedAt = &finished
		for i := range j.Files {
			if j.Files[i].Status == StatusRunning {
				j.Files[i].Status = StatusFailed
			}
		}
	})
}

type artifactManifest struct {
	Merged map[string]string `json:"merged"`
	Files  []fileArtifacts   `json:"files"`
}

type fileArtifacts struct {
	Index   int               `json:"index"`
	Name    string            `json:"name"`
	Stem    string            `json:"stem"`
	Formats map[string]string `json:"formats"`
}

func writeTranscriptOutputs(jobDir string, transcript transcribe.Transcript, parts []transcribe.Transcript, files []AudioFile, wordVTT bool) error {
	jsonData, err := json.MarshalIndent(transcript, "", "  ")
	if err != nil {
		return fmt.Errorf("encode merged transcript: %w", err)
	}
	renderOptions := transcribe.RenderOptions{WordTimestamps: wordVTT}
	outputs := map[string][]byte{
		"transcript.json": jsonData,
		"transcript.txt":  []byte(transcribe.RenderText(transcript)),
		"transcript.srt":  []byte(transcribe.RenderSRT(transcript)),
		"transcript.vtt":  []byte(transcribe.RenderVTTWithOptions(transcript, renderOptions)),
	}
	for name, data := range outputs {
		if err := writeFileAtomic(filepath.Join(jobDir, name), data, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
	}

	manifest := artifactManifest{Merged: map[string]string{
		"json": "transcript.json",
		"txt":  "transcript.txt",
		"srt":  "transcript.srt",
		"vtt":  "transcript.vtt",
	}}

	filesDir := filepath.Join(jobDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return fmt.Errorf("create per-file artifact directory: %w", err)
	}
	for index, part := range parts {
		if index >= len(files) {
			break
		}
		part = transcribe.NormalizeTimings(part)
		base := fmt.Sprintf("%03d", index+1)
		partJSON, err := json.MarshalIndent(part, "", "  ")
		if err != nil {
			return fmt.Errorf("encode transcript part %d: %w", index+1, err)
		}
		partOutputs := map[string][]byte{
			"json": partJSON,
			"txt":  []byte(transcribe.RenderText(part)),
			"srt":  []byte(transcribe.RenderSRT(part)),
			"vtt":  []byte(transcribe.RenderVTTWithOptions(part, renderOptions)),
		}
		formats := make(map[string]string, len(partOutputs))
		for format, data := range partOutputs {
			name := base + "." + format
			rel := filepath.Join("files", name)
			if err := writeFileAtomic(filepath.Join(jobDir, rel), data, 0o644); err != nil {
				return fmt.Errorf("write %s: %w", rel, err)
			}
			formats[format] = rel
		}
		name := files[index].Name
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		manifest.Files = append(manifest.Files, fileArtifacts{
			Index:   index + 1,
			Name:    name,
			Stem:    stem,
			Formats: formats,
		})
	}

	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode artifact manifest: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(jobDir, "artifacts.json"), manifestData, 0o644); err != nil {
		return fmt.Errorf("write artifact manifest: %w", err)
	}
	return nil
}
