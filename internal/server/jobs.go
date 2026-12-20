package server

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type JobStatus string

const (
	StatusQueued   JobStatus = "queued"
	StatusRunning  JobStatus = "running"
	StatusComplete JobStatus = "complete"
	StatusFailed   JobStatus = "failed"
	StatusCanceled JobStatus = "canceled"
)

type AudioFile struct {
	Name             string           `json:"name"`
	Path             string           `json:"path"`
	Size             int64            `json:"size"`
	Status           JobStatus        `json:"status"`
	Duration         float64          `json:"duration,omitempty"`
	SegmentCount     int              `json:"segment_count,omitempty"`
	ChunkCount       int              `json:"chunk_count,omitempty"`
	CompletedChunks  int              `json:"completed_chunks,omitempty"`
	InputExpired     bool             `json:"input_expired,omitempty"`
	Source           *AudioFileSource `json:"source,omitempty"`
	PublishStatus    string           `json:"publish_status,omitempty"`
	PublishedFormats []string         `json:"published_formats,omitempty"`
	PublishError     string           `json:"publish_error,omitempty"`
	PublishedAt      *time.Time       `json:"published_at,omitempty"`
	PublishedSHA     string           `json:"published_sha,omitempty"`
	PublishStale     bool             `json:"publish_stale,omitempty"`
	// TranscribeSeconds is measured backend wall time spent transcribing
	// this file (summed across chunks for chunked files). It is zero for
	// files reused from a previous attempt, and partial while a chunked
	// file is still running, so consumers can measure throughput mid-job.
	TranscribeSeconds float64 `json:"transcribe_seconds,omitempty"`
}

// AudioFileSource describes a remote source that can be materialized into the
// job input directory when direct library filesystem access is unavailable.
type AudioFileSource struct {
	Type       string `json:"type"`
	ItemID     string `json:"item_id,omitempty"`
	Ino        string `json:"ino,omitempty"`
	ServerPath string `json:"server_path,omitempty"`
	RelPath    string `json:"rel_path,omitempty"`
	Size       int64  `json:"size,omitempty"`
	MtimeMs    int64  `json:"mtime_ms,omitempty"`
}

type JobEvent struct {
	Time      time.Time `json:"time"`
	Stage     string    `json:"stage"`
	Message   string    `json:"message"`
	FileIndex int       `json:"file_index,omitempty"`
	FileName  string    `json:"file_name,omitempty"`
}

// ABSJobSource links a transcription job back to an Audiobookshelf item.
type ABSJobSource struct {
	Fingerprint string `json:"fingerprint,omitempty"`
	ItemID      string `json:"item_id"`
	LibraryID   string `json:"library_id"`
	Title       string `json:"title,omitempty"`
	Author      string `json:"author,omitempty"`
}

type Job struct {
	ID                string        `json:"id"`
	Name              string        `json:"name"`
	Model             string        `json:"model"`
	ABS               *ABSJobSource `json:"abs,omitempty"`
	BackendID         string        `json:"backend_id,omitempty"`
	BackendName       string        `json:"backend_name,omitempty"`
	Status            JobStatus     `json:"status"`
	Message           string        `json:"message,omitempty"`
	Error             string        `json:"error,omitempty"`
	CreatedAt         time.Time     `json:"created_at"`
	StartedAt         *time.Time    `json:"started_at,omitempty"`
	CompletedAt       *time.Time    `json:"completed_at,omitempty"`
	Files             []AudioFile   `json:"files"`
	CompletedFiles    int           `json:"completed_files"`
	SilenceScan       *SilenceScan  `json:"silence_scan,omitempty"`
	Duration          float64       `json:"duration,omitempty"`
	SegmentCount      int           `json:"segment_count,omitempty"`
	TranscriptPreview string        `json:"transcript_preview,omitempty"`
	Events            []JobEvent    `json:"events,omitempty"`
	// Automation marks jobs created by the nightly automation loop rather
	// than by a human. AutomationProcessed records that the scheduler has
	// already applied terminal-state aftermath (backoff, auto-publish).
	Automation          bool   `json:"automation,omitempty"`
	AutomationProcessed bool   `json:"automation_processed,omitempty"`
	AutomationPublish   string `json:"automation_publish,omitempty"`
	ChapterCount        int    `json:"chapter_count,omitempty"`
	ChapterSource       string `json:"chapter_source,omitempty"`
	CorrectionCount     int    `json:"correction_count,omitempty"`
	// ChaptersUploadedAt/ChaptersUploadedCount record the last successful
	// chapter upload to Audiobookshelf so the UI can show durable done-state
	// without parsing event text.
	ChaptersUploadedAt    *time.Time `json:"chapters_uploaded_at,omitempty"`
	ChaptersUploadedCount int        `json:"chapters_uploaded_count,omitempty"`
}

// SilenceScan reports the decoded position in the input file being scanned.
type SilenceScan struct {
	FileIndex int     `json:"file_index"`
	Position  float64 `json:"position_seconds"`
	Duration  float64 `json:"duration_seconds"`
}

var ErrJobNotFound = errors.New("job not found")

type Store struct {
	retentionMu sync.Mutex
	mu          sync.RWMutex
	dir         string
	db          *sql.DB
	jobs        map[string]*Job
}

// OpenStore opens the SQLite-backed job store in dir. Legacy per-job
// job.json files are imported once into the database; audio, chunk, and
// transcript artifact files are never moved or modified.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	db, err := openStoreDB(dir)
	if err != nil {
		return nil, err
	}
	if _, err := migrateLegacyJSON(db, dir); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate legacy job store: %w", err)
	}
	jobs, err := loadJobsSQL(db)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{dir: dir, db: db, jobs: jobs}, nil
}

func NewJobID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func validJobID(id string) bool {
	if id == "" || id == "." || id == ".." || filepath.Clean(id) != id {
		return false
	}
	return !strings.ContainsAny(id, `/\\`)
}

func (s *Store) Dir() string {
	return s.dir
}

func (s *Store) JobDir(id string) string {
	return filepath.Join(s.dir, id)
}

func (s *Store) Add(job *Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validJobID(job.ID) {
		return fmt.Errorf("unsafe job ID %q", job.ID)
	}
	if _, exists := s.jobs[job.ID]; exists {
		return fmt.Errorf("job %s already exists", job.ID)
	}
	copy := copyJob(job)
	// Persist before publishing the job in memory. Otherwise a failed save can
	// leave a phantom job that disappears after restart.
	if err := insertJobSQL(s.db, &copy); err != nil {
		return err
	}
	s.jobs[job.ID] = &copy
	return nil
}

// DB exposes the underlying SQLite handle for subsystem stores that share
// the same database file (inventory, automation state). Callers must treat
// it as read-mostly infrastructure and use the single-connection discipline.
func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) Get(id string) (Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	job, ok := s.jobs[id]
	if !ok {
		return Job{}, ErrJobNotFound
	}
	return copyJob(job), nil
}

func (s *Store) List() []Job {
	s.mu.RLock()
	defer s.mu.RUnlock()
	jobs := make([]Job, 0, len(s.jobs))
	for _, job := range s.jobs {
		jobs = append(jobs, copyJob(job))
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].CreatedAt.Before(jobs[j].CreatedAt) })
	return jobs
}

type jobSummary struct {
	Job
	EventCount int `json:"event_count"`
}

func (s *Store) jobSummaries(offset, limit int) ([]jobSummary, int, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	jobs := make([]*Job, 0, len(s.jobs))
	active := 0
	for _, job := range s.jobs {
		jobs = append(jobs, job)
		if job.Status == StatusQueued || job.Status == StatusRunning {
			active++
		}
	}
	sort.Slice(jobs, func(i, j int) bool {
		if jobs[i].CreatedAt.Equal(jobs[j].CreatedAt) {
			return jobs[i].ID > jobs[j].ID
		}
		return jobs[i].CreatedAt.After(jobs[j].CreatedAt)
	})
	offset = min(offset, len(jobs))
	page := jobs[offset:min(offset+limit, len(jobs))]
	summaries := make([]jobSummary, 0, len(page))
	for _, job := range page {
		summary := *job
		summary.Events = nil
		summaries = append(summaries, jobSummary{Job: copyJob(&summary), EventCount: len(job.Events)})
	}
	return summaries, len(jobs), active
}

func (s *Store) Update(id string, mutate func(*Job)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[id]
	if !ok {
		return ErrJobNotFound
	}
	eventsBefore := len(job.Events)
	updated := copyJob(job)
	mutate(&updated)
	// Keep the in-memory copy unchanged when persistence fails. Several worker
	// paths intentionally continue after an update error, and exposing a state
	// that was never committed would make restart behavior impossible to reason
	// about.
	if err := updateJobSQL(s.db, &updated, eventsBefore); err != nil {
		return err
	}
	s.jobs[id] = &updated
	return nil
}

func copyJob(job *Job) Job {
	copy := *job
	if job.SilenceScan != nil {
		scan := *job.SilenceScan
		copy.SilenceScan = &scan
	}
	if copy.StartedAt != nil {
		startedAt := *copy.StartedAt
		copy.StartedAt = &startedAt
	}
	if copy.CompletedAt != nil {
		completedAt := *copy.CompletedAt
		copy.CompletedAt = &completedAt
	}
	if copy.ChaptersUploadedAt != nil {
		uploadedAt := *copy.ChaptersUploadedAt
		copy.ChaptersUploadedAt = &uploadedAt
	}
	copy.Files = append([]AudioFile(nil), job.Files...)
	copy.Events = append([]JobEvent(nil), job.Events...)
	for i := range copy.Files {
		if copy.Files[i].Source != nil {
			source := *copy.Files[i].Source
			copy.Files[i].Source = &source
		}
		copy.Files[i].PublishedFormats = append([]string(nil), copy.Files[i].PublishedFormats...)
		if copy.Files[i].PublishedAt != nil {
			publishedAt := *copy.Files[i].PublishedAt
			copy.Files[i].PublishedAt = &publishedAt
		}
	}
	if copy.ABS != nil {
		absSource := *copy.ABS
		copy.ABS = &absSource
	}
	return copy
}
