package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/buildinfo"
	"github.com/jeeftor/transcriber/internal/config"
	"github.com/jeeftor/transcriber/internal/web"
)

type Config struct {
	DefaultModel       string
	UploadMaxBytes     int64
	AllowedExtensions  []string
	LemonadeConfigured bool
	ABSClient          *abs.Client
	ABSLibraryRoots    []string
	ABSPathMappings    []config.PathMapping
	Settings           *config.Editor
	ScanInterval       time.Duration
}

type Server struct {
	manager   *Manager
	backends  []Backend
	config    Config
	publishMu sync.Mutex
	scanner   *Scanner
}

func NewServer(manager *Manager, backends []Backend, config Config) *Server {
	s := &Server{manager: manager, backends: backends, config: config}
	if config.ABSClient != nil && manager != nil && manager.Store() != nil {
		s.scanner = NewScanner(manager.Store().DB(), config.ABSClient)
	}
	return s
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/jobs", s.handleCreateJob)
	mux.HandleFunc("GET /api/jobs", s.handleListJobs)
	mux.HandleFunc("GET /api/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", s.handleCancelJob)
	mux.HandleFunc("POST /api/jobs/{id}/retry", s.handleRetryJob)
	mux.HandleFunc("GET /api/jobs/{id}/transcript", s.handleGetTranscript)
	mux.HandleFunc("GET /api/jobs/{id}/download/{format}", s.handleDownload)
	mux.HandleFunc("GET /api/jobs/{id}/files/{index}/download/{format}", s.handleDownloadFile)
	mux.HandleFunc("GET /api/jobs/{id}/files/{index}/audio", s.handleFileAudio)
	mux.HandleFunc("POST /api/jobs/{id}/publish", s.handlePublishJob)
	mux.HandleFunc("GET /api/jobs/{id}/chapters", s.handleGetChapters)
	mux.HandleFunc("POST /api/jobs/{id}/chapters/upload", s.handleUploadChapters)
	mux.HandleFunc("POST /api/jobs/{id}/chapters/detect", s.handleDetectChapters)
	mux.HandleFunc("POST /api/jobs/{id}/correct", s.handleCorrectJob)
	mux.HandleFunc("GET /api/jobs/{id}/corrections", s.handleGetCorrections)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("GET /api/settings", s.handleSettingsView)
	mux.HandleFunc("PATCH /api/settings", s.handleSettingsPatch)
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/backends", s.handleBackends)
	mux.HandleFunc("GET /api/version", s.handleVersion)
	mux.HandleFunc("GET /healthz", s.handleLiveness)
	mux.HandleFunc("GET /api/abs/status", s.handleABSStatus)
	mux.HandleFunc("GET /api/abs/libraries", s.handleABSLibraries)
	mux.HandleFunc("GET /api/abs/libraries/{id}/items", s.handleABSLibraryItems)
	mux.HandleFunc("GET /api/abs/chapter-hygiene", s.handleChapterHygiene)
	mux.HandleFunc("GET /api/abs/items/{id}/chapter-hygiene", s.handleGetChapterHygieneItem)
	mux.HandleFunc("POST /api/abs/items/{id}/chapter-lookup", s.handleChapterLookup)
	mux.HandleFunc("POST /api/abs/items/{id}/chapter-lookup/apply", s.handleApplyChapterLookup)
	mux.HandleFunc("POST /api/abs/items/{id}/chapter-validation", s.handleValidateChapters)
	mux.HandleFunc("POST /api/abs/items/{id}/chapter-validation/apply", s.handleApplyChapterValidation)
	mux.HandleFunc("GET /api/abs/items/{id}/chapter-backups", s.handleListChapterBackups)
	mux.HandleFunc("POST /api/abs/items/{id}/chapter-backups/{backupID}/restore", s.handleRestoreChapterBackup)
	mux.HandleFunc("POST /api/abs/items/{id}/scan", s.handleABSScanItem)
	mux.HandleFunc("POST /api/abs/items/{id}/match", s.handleABSMatchItem)
	mux.HandleFunc("GET /api/abs/items/{id}", s.handleABSItem)
	mux.HandleFunc("GET /api/abs/items/{id}/epub-match", s.handleABSEPUBMatch)
	mux.HandleFunc("POST /api/abs/items/{id}/epub-match", s.handleConfirmABSEPUB)
	mux.HandleFunc("GET /api/abs/items/{id}/cover", s.handleABSCover)
	mux.HandleFunc("POST /api/abs/items/{id}/transcribe", s.handleABSTranscribe)
	mux.HandleFunc("GET /api/inventory", s.handleInventory)
	mux.HandleFunc("POST /api/inventory/scan", s.handleInventoryScan)
	mux.HandleFunc("POST /api/inventory/batch-transcribe", s.handleBatchTranscribe)
	mux.HandleFunc("POST /api/inventory/items/{id}/exclude", s.handleInventoryExclude)
	mux.HandleFunc("GET /api/ebooks", s.handleListEbooks)
	mux.HandleFunc("GET /api/inventory/items/{id}/pair", s.handleGetPair)
	mux.HandleFunc("POST /api/inventory/items/{id}/pair", s.handleSetPair)

	staticFiles, err := fs.Sub(web.Static, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", spaHandler(http.FileServer(http.FS(staticFiles))))
	return mux
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, s.config.UploadMaxBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("expected multipart upload: %w", err))
		return
	}

	id, jobDir, err := s.manager.AllocateJob()
	if err != nil {
		writeError(w, http.StatusInternalServerError, s.redactConfiguredError(err))
		return
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(jobDir)
		}
	}()

	inputDir := filepath.Join(jobDir, "input")
	var files []AudioFile
	var jobName, model string

	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("read upload: %w", err))
			return
		}

		switch part.FormName() {
		case "name", "model":
			value, err := io.ReadAll(io.LimitReader(part, 4096))
			if err != nil {
				writeError(w, http.StatusBadRequest, err)
				return
			}
			if part.FormName() == "name" {
				jobName = strings.TrimSpace(string(value))
			} else {
				model = strings.TrimSpace(string(value))
			}
		case "file", "files":
			if part.FileName() == "" {
				continue
			}
			audioFile, err := saveUploadedAudio(part, inputDir, len(files)+1, s.config.AllowedExtensions)
			if err != nil {
				writeError(w, http.StatusUnsupportedMediaType, s.redactConfiguredError(err))
				return
			}
			files = append(files, audioFile)
		default:
			_, _ = io.Copy(io.Discard, part)
		}
	}

	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, errors.New("at least one audio file is required"))
		return
	}
	sort.Slice(files, func(i, j int) bool {
		return naturalLess(files[i].Name, files[j].Name)
	})
	if model == "" {
		model = s.config.DefaultModel
	}
	if jobName == "" {
		jobName = transcriptNameFromFile(files[0].Name)
		if len(files) > 1 {
			jobName += fmt.Sprintf(" (%d files)", len(files))
		}
	}

	job := &Job{
		ID:        id,
		Name:      jobName,
		Model:     model,
		Status:    StatusQueued,
		Message:   "waiting for worker",
		CreatedAt: time.Now(),
		Files:     files,
	}
	if err := s.manager.Submit(job); err != nil {
		writeError(w, http.StatusInternalServerError, s.redactConfiguredError(err))
		return
	}
	cleanup = false
	stored, _ := s.manager.Store().Get(id)
	writeJSON(w, http.StatusAccepted, publicJob(stored))
}

func saveUploadedAudio(part *multipart.Part, inputDir string, index int, allowedExtensions []string) (AudioFile, error) {
	name := safeFilename(part.FileName())
	ext := strings.ToLower(filepath.Ext(name))
	allowed := false
	for _, candidate := range allowedExtensions {
		if ext == candidate {
			allowed = true
			break
		}
	}
	if !allowed {
		return AudioFile{}, fmt.Errorf("%s: unsupported audio extension %q", name, ext)
	}

	storedName := fmt.Sprintf("%04d-%s", index, name)
	path := filepath.Join(inputDir, storedName)
	out, err := os.Create(path)
	if err != nil {
		return AudioFile{}, err
	}
	size, copyErr := io.Copy(out, part)
	closeErr := out.Close()
	if copyErr != nil {
		return AudioFile{}, fmt.Errorf("save %s: %w", name, copyErr)
	}
	if closeErr != nil {
		return AudioFile{}, closeErr
	}
	return AudioFile{Name: name, Path: path, Size: size, Status: StatusQueued}, nil
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if query.Get("summary") == "1" {
		offset, _ := strconv.Atoi(query.Get("offset"))
		limit, _ := strconv.Atoi(query.Get("limit"))
		if limit <= 0 {
			limit = 50
		}
		jobs, total, active := s.manager.Store().jobSummaries(max(0, offset), min(limit, 100))
		for i := range jobs {
			jobs[i].Job = s.publishAnnotatedJob(r.Context(), jobs[i].Job)
		}
		writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs, "total": total, "active": active})
		return
	}
	jobs := s.manager.Store().List()
	// Newest first for the UI.
	for i, j := 0, len(jobs)-1; i < j; i, j = i+1, j-1 {
		jobs[i], jobs[j] = jobs[j], jobs[i]
	}
	for i := range jobs {
		jobs[i] = s.publishAnnotatedJob(r.Context(), jobs[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, s.publishAnnotatedJob(r.Context(), job))
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.manager.Cancel(id); err != nil {
		status := http.StatusConflict
		if errors.Is(err, ErrJobNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, s.redactConfiguredError(err))
		return
	}
	job, _ := s.manager.Store().Get(id)
	writeJSON(w, http.StatusOK, publicJob(job))
}

func (s *Server) handleRetryJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.manager.Retry(id); err != nil {
		status := http.StatusConflict
		if errors.Is(err, ErrJobNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, s.redactConfiguredError(err))
		return
	}
	job, _ := s.manager.Store().Get(id)
	writeJSON(w, http.StatusAccepted, publicJob(job))
}

func (s *Server) handleGetTranscript(w http.ResponseWriter, r *http.Request) {
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if job.Status != StatusComplete {
		writeError(w, http.StatusConflict, errors.New("transcript is not complete yet"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	http.ServeFile(w, r, filepath.Join(s.manager.Store().JobDir(job.ID), "transcript.json"))
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if job.Status != StatusComplete {
		writeError(w, http.StatusConflict, errors.New("transcript is not complete yet"))
		return
	}

	format := r.PathValue("format")
	files := map[string][2]string{
		"json": {"transcript.json", "application/json"},
		"txt":  {"transcript.txt", "text/plain; charset=utf-8"},
		"srt":  {"transcript.srt", "application/x-subrip; charset=utf-8"},
		"vtt":  {"transcript.vtt", "text/vtt; charset=utf-8"},
	}
	output, ok := files[format]
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("unknown download format"))
		return
	}
	w.Header().Set("Content-Type", output[1])
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", output[0]))
	http.ServeFile(w, r, filepath.Join(s.manager.Store().JobDir(job.ID), output[0]))
}

func (s *Server) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if job.Status != StatusComplete {
		writeError(w, http.StatusConflict, errors.New("transcript is not complete yet"))
		return
	}

	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || index < 1 || index > len(job.Files) {
		writeError(w, http.StatusNotFound, errors.New("unknown transcript file index"))
		return
	}

	format := r.PathValue("format")
	contentTypes := map[string]string{
		"json": "application/json",
		"txt":  "text/plain; charset=utf-8",
		"srt":  "application/x-subrip; charset=utf-8",
		"vtt":  "text/vtt; charset=utf-8",
	}
	contentType, ok := contentTypes[format]
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("unknown download format"))
		return
	}

	sourceName := job.Files[index-1].Name
	stem := strings.TrimSuffix(sourceName, filepath.Ext(sourceName))
	downloadName := stem + "." + format
	artifactName := fmt.Sprintf("%03d.%s", index, format)
	artifactPath := filepath.Join(s.manager.Store().JobDir(job.ID), "files", artifactName)
	if _, err := os.Stat(artifactPath); err != nil {
		writeError(w, http.StatusNotFound, errors.New("per-file transcript artifact is unavailable"))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", downloadName))
	http.ServeFile(w, r, artifactPath)
}

// handleFileAudio streams one completed job input for browser playback and
// transcript synchronization. ServeFile provides HTTP range support, which is
// required for practical seeking in long audiobooks.
func (s *Server) handleFileAudio(w http.ResponseWriter, r *http.Request) {
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if job.Status != StatusComplete {
		writeError(w, http.StatusConflict, errors.New("audio playback is available after transcription completes"))
		return
	}
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || index < 1 || index > len(job.Files) {
		writeError(w, http.StatusNotFound, errors.New("unknown audio file index"))
		return
	}
	audioPath := s.playbackAudioPath(job, job.Files[index-1])
	if audioPath == "" {
		if job.Files[index-1].InputExpired {
			writeError(w, http.StatusGone, errors.New("cached audio expired; retry transcription to download it again"))
			return
		}
		writeError(w, http.StatusNotFound, errors.New("audio file is unavailable for playback"))
		return
	}
	w.Header().Set("Content-Type", audioContentType(audioPath))
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", job.Files[index-1].Name))
	http.ServeFile(w, r, audioPath)
}

// playbackAudioPath validates the two legitimate playback locations: the job's
// own input directory, or the currently validated direct ABS library path for
// an ABS-backed file. It deliberately does not trust arbitrary persisted paths
// elsewhere on disk because job metadata is long-lived local input.
func (s *Server) playbackAudioPath(job Job, audioFile AudioFile) string {
	candidate := filepath.Clean(audioFile.Path)
	inputRoot := filepath.Join(s.manager.Store().JobDir(job.ID), "input")
	if candidate != "." && pathInside(inputRoot, candidate) {
		if resolved, ok := containedRegularFile(inputRoot, candidate); ok {
			return resolved
		}
	}
	if audioFile.Source == nil || audioFile.Source.Type != "abs-file" || audioFile.Source.ServerPath == "" {
		return ""
	}
	direct := s.directAudioPath(audioFile.Source.ServerPath)
	if direct == "" {
		return ""
	}
	// If the persisted path came from direct-library import it must still match
	// the currently validated canonical path. If no path was persisted (for
	// example a job created before a mount appeared), the validated direct path
	// is still acceptable and avoids an unnecessary API-download copy.
	if audioFile.Path == "" || filepath.Clean(audioFile.Path) == direct || audioFile.InputExpired {
		return direct
	}
	return ""
}

func audioContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3":
		return "audio/mpeg"
	case ".m4a", ".m4b", ".mp4", ".aac":
		return "audio/mp4"
	case ".wav":
		return "audio/wav"
	case ".flac":
		return "audio/flac"
	case ".ogg", ".opus":
		return "audio/ogg"
	case ".wma":
		return "audio/x-ms-wma"
	default:
		return "application/octet-stream"
	}
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"abs_configured":      s.config.ABSClient != nil,
		"default_model":       s.config.DefaultModel,
		"allowed_extensions":  s.config.AllowedExtensions,
		"upload_max_bytes":    s.config.UploadMaxBytes,
		"lemonade_configured": s.config.LemonadeConfigured,
		"backend_count":       len(s.backends),
		"backends":            s.backends,
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, buildinfo.Current())
}

func (s *Server) handleLiveness(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleBackends exposes live capacity, health, and throughput metrics for
// each configured transcription backend.
func (s *Server) handleBackends(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"backends": s.manager.BackendPool().Status()})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	type backendHealth struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Model        string `json:"model"`
		OK           bool   `json:"ok"`
		LoadedModels int    `json:"loaded_models,omitempty"`
		Error        string `json:"error,omitempty"`
	}

	entries := make([]backendHealth, 0, len(s.backends))
	anyOK := false
	for _, backend := range s.backends {
		entry := backendHealth{ID: backend.ID, Name: backend.Name, Model: backend.Model}
		health, err := backend.Client.Health(ctx)
		if err != nil {
			entry.Error = err.Error()
		} else {
			entry.OK = true
			anyOK = true
			if loaded, ok := health["all_models_loaded"].([]any); ok {
				entry.LoadedModels = len(loaded)
			}
		}
		entries = append(entries, entry)
	}

	status := http.StatusOK
	if !anyOK {
		status = http.StatusBadGateway
	}
	writeJSON(w, status, map[string]any{"ok": anyOK, "backends": entries})
}

// publishAnnotatedJob is the single serialization path for job API responses:
// path redaction plus publish-staleness annotation. It must be used everywhere
// jobs are serialized because the pipeline renders summary-shaped jobs from
// the list endpoint, not just detail-endpoint jobs.
func (s *Server) publishAnnotatedJob(ctx context.Context, job Job) Job {
	public := publicJob(job)
	s.annotatePublishStaleness(ctx, &public)
	return public
}

func publicJob(job Job) Job {
	sensitivePaths := make([]string, 0, len(job.Files)*4)
	for _, file := range job.Files {
		if file.Path != "" {
			sensitivePaths = append(sensitivePaths, file.Path, transcriptSidecarPath(file.Path, "vtt"), transcriptSidecarPath(file.Path, "srt"))
		}
		if file.Source != nil && file.Source.ServerPath != "" {
			sensitivePaths = append(sensitivePaths, file.Source.ServerPath)
		}
	}
	job.Message = redactSensitivePaths(job.Message, sensitivePaths...)
	job.Error = redactSensitivePaths(job.Error, sensitivePaths...)
	for i := range job.Events {
		job.Events[i].Message = redactSensitivePaths(job.Events[i].Message, sensitivePaths...)
	}
	for i := range job.Files {
		job.Files[i].PublishError = redactSensitivePaths(job.Files[i].PublishError, sensitivePaths...)
		job.Files[i].Path = ""
		if job.Files[i].Source != nil {
			source := *job.Files[i].Source
			source.ServerPath = ""
			job.Files[i].Source = &source
		}
	}
	return job
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func spaHandler(files http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := path.Base(r.URL.Path)
		if !strings.Contains(base, ".") {
			r.URL.Path = "/"
		}
		if strings.HasSuffix(r.URL.Path, ".webmanifest") {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		files.ServeHTTP(w, r)
	})
}

func safeFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	var b strings.Builder
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-' || r == ' ' || r == '(' || r == ')' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	name = strings.TrimSpace(b.String())
	if name == "" || name == "." || name == ".." {
		name = "audio"
	}
	if len(name) > 140 {
		ext := filepath.Ext(name)
		name = name[:140-len(ext)] + ext
	}
	return name
}

// naturalLess compares digit runs numerically so part2.mp3 sorts before
// part10.mp3 while otherwise using case-insensitive lexical ordering.
func naturalLess(a, b string) bool {
	a = strings.ToLower(a)
	b = strings.ToLower(b)
	for len(a) > 0 && len(b) > 0 {
		if isDigit(a[0]) && isDigit(b[0]) {
			ai, bi := 0, 0
			for ai < len(a) && isDigit(a[ai]) {
				ai++
			}
			for bi < len(b) && isDigit(b[bi]) {
				bi++
			}
			anum := strings.TrimLeft(a[:ai], "0")
			bnum := strings.TrimLeft(b[:bi], "0")
			if anum == "" {
				anum = "0"
			}
			if bnum == "" {
				bnum = "0"
			}
			if len(anum) != len(bnum) {
				return len(anum) < len(bnum)
			}
			if anum != bnum {
				return anum < bnum
			}
			a, b = a[ai:], b[bi:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func transcriptNameFromFile(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	base = strings.TrimSpace(strings.ReplaceAll(base, "_", " "))
	if base == "" {
		return "Audiobook transcript"
	}
	return base
}
