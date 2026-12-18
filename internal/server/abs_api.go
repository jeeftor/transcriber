package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/config"
)

type absLibraryPublic struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	MediaType string            `json:"media_type"`
	Folders   []absFolderPublic `json:"folders,omitempty"`
}

type absFolderPublic struct {
	ID string `json:"id"`
	// Folder paths are omitted entirely: Audiobookshelf versions/deployments
	// have represented the server-local library path as either path or
	// fullPath, and neither form is needed by the browser UI.
}

type absItemSummary struct {
	ID             string  `json:"id"`
	LibraryID      string  `json:"library_id"`
	Title          string  `json:"title"`
	Subtitle       string  `json:"subtitle,omitempty"`
	Author         string  `json:"author,omitempty"`
	Series         string  `json:"series,omitempty"`
	SeriesSequence string  `json:"series_sequence,omitempty"`
	Duration       float64 `json:"duration,omitempty"`
	Size           int64   `json:"size,omitempty"`
	NumAudioFiles  int     `json:"num_audio_files,omitempty"`
	HasEbook       bool    `json:"has_ebook,omitempty"`
	IsMissing      bool    `json:"is_missing,omitempty"`
	IsInvalid      bool    `json:"is_invalid,omitempty"`
}

type absItemDetail struct {
	absItemSummary
	AudioFiles   []absAudioFilePublic   `json:"audio_files"`
	LibraryFiles []absLibraryFilePublic `json:"library_files,omitempty"`
	Ebook        *absLibraryFilePublic  `json:"ebook,omitempty"`
	EbookPair    *EbookPair             `json:"ebook_pair,omitempty"`
	ChapterCount int                    `json:"chapter_count,omitempty"`
}

type absAudioFilePublic struct {
	Ino      string  `json:"ino"`
	Index    int     `json:"index,omitempty"`
	Filename string  `json:"filename"`
	RelPath  string  `json:"rel_path,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Size     int64   `json:"size,omitempty"`
	Codec    string  `json:"codec,omitempty"`
	Exclude  bool    `json:"exclude,omitempty"`
	Invalid  bool    `json:"invalid,omitempty"`
}

type absLibraryFilePublic struct {
	Ino      string `json:"ino"`
	FileType string `json:"file_type,omitempty"`
	Filename string `json:"filename"`
	RelPath  string `json:"rel_path,omitempty"`
	Size     int64  `json:"size,omitempty"`
}

func (s *Server) requireABS(w http.ResponseWriter) bool {
	if s.config.ABSClient == nil {
		writeError(w, http.StatusConflict, errors.New("Audiobookshelf integration is not configured"))
		return false
	}
	return true
}

func (s *Server) redactConfiguredError(err error) error {
	if err == nil {
		return nil
	}
	paths := make([]string, 0, len(s.config.ABSLibraryRoots)+len(s.config.ABSPathMappings)*2+1)
	paths = append(paths, s.config.ABSLibraryRoots...)
	for _, mapping := range s.config.ABSPathMappings {
		paths = append(paths, mapping.Server, mapping.Local)
	}
	if s.manager != nil && s.manager.Store() != nil {
		paths = append(paths, filepath.Clean(s.manager.Store().Dir()))
	}
	if s.config.Settings != nil {
		paths = append(paths, filepath.Clean(s.config.Settings.Path()))
	}
	return errors.New(redactSensitivePaths(err.Error(), paths...))
}

func (s *Server) handleABSStatus(w http.ResponseWriter, r *http.Request) {
	if s.config.ABSClient == nil {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false, "ok": false})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	me, err := s.config.ABSClient.Me(ctx)
	response := map[string]any{
		"configured":            true,
		"server":                s.config.ABSClient.BaseURL(),
		"library_root_count":    len(s.config.ABSLibraryRoots),
		"direct_library_access": len(s.config.ABSLibraryRoots) > 0,
	}
	if err != nil {
		response["ok"] = false
		response["error"] = s.redactConfiguredError(err).Error()
	} else {
		response["ok"] = true
		response["user"] = map[string]any{
			"id":       me["id"],
			"username": me["username"],
			"type":     me["type"],
		}
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleABSLibraries(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	libraries, err := s.config.ABSClient.Libraries(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	public := make([]absLibraryPublic, 0, len(libraries))
	for _, library := range libraries {
		folders := make([]absFolderPublic, 0, len(library.Folders))
		for _, folder := range library.Folders {
			folders = append(folders, absFolderPublic{ID: folder.ID})
		}
		public = append(public, absLibraryPublic{ID: library.ID, Name: library.Name, MediaType: library.MediaType, Folders: folders})
	}
	writeJSON(w, http.StatusOK, map[string]any{"libraries": public})
}

func (s *Server) handleABSLibraryItems(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	libraryID := r.PathValue("id")
	if query := r.URL.Query().Get("q"); query != "" {
		items, err := s.config.ABSClient.SearchLibrary(r.Context(), libraryID, query)
		if err != nil {
			writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
			return
		}
		summaries := make([]absItemSummary, 0, len(items))
		for _, item := range items {
			summaries = append(summaries, summarizeABSItem(item))
		}
		writeJSON(w, http.StatusOK, map[string]any{"results": summaries})
		return
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	result, err := s.config.ABSClient.LibraryItems(r.Context(), libraryID, limit, page)
	if err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	summaries := make([]absItemSummary, 0, len(result.Results))
	for _, item := range result.Results {
		summaries = append(summaries, summarizeABSItem(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": summaries,
		"total":   result.Total,
		"limit":   result.Limit,
		"page":    result.Page,
	})
}

func (s *Server) handleABSItem(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	item, err := s.config.ABSClient.Item(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	detail := absItemDetail{
		absItemSummary: summarizeABSItem(*item),
		ChapterCount:   item.Media.NumChapters,
	}
	for _, audio := range item.Media.AudioFiles {
		detail.AudioFiles = append(detail.AudioFiles, absAudioFilePublic{
			Ino:      audio.Ino,
			Index:    audio.Index,
			Filename: audio.Metadata.Filename,
			RelPath:  audio.Metadata.RelPath,
			Duration: audio.Duration,
			Size:     audio.Metadata.Size,
			Codec:    audio.Codec,
			Exclude:  audio.Exclude,
			Invalid:  audio.Invalid,
		})
	}
	for _, file := range item.LibraryFiles {
		detail.LibraryFiles = append(detail.LibraryFiles, publicLibraryFile(file.Ino, file.FileType, file.Metadata))
	}
	if item.Media.EbookFile != nil {
		ebook := publicLibraryFile(item.Media.EbookFile.Ino, item.Media.EbookFile.FileType, item.Media.EbookFile.Metadata)
		detail.Ebook = &ebook
	}
	if s.manager != nil {
		if pair, err := s.manager.Store().PairForItem(item.ID); err == nil && pair.EbookItemID != "" {
			detail.EbookPair = pair
		}
	}
	writeJSON(w, http.StatusOK, detail)
}

type absTranscribeRequest struct {
	Model string `json:"model"`
}

// handleABSTranscribe imports an expanded Audiobookshelf item as a normal
// asynchronous transcription job. Audio is read directly from validated
// library roots when available and otherwise materialized lazily through the
// Audiobookshelf file API by the worker.
//
// submitABSItem imports one expanded Audiobookshelf item as a job. It is
// shared by the interactive transcribe endpoint, batch submission, and the
// automation scheduler. The returned job is the stored copy after submission.
func (s *Server) submitABSItem(ctx context.Context, itemID, model string, automated bool) (*Job, error) {
	item, err := s.config.ABSClient.Item(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if len(item.Media.AudioFiles) == 0 {
		return nil, errors.New("Audiobookshelf item has no audio files")
	}
	playableAudioFiles := make([]abs.AudioFile, 0, len(item.Media.AudioFiles))
	for _, audio := range item.Media.AudioFiles {
		// Audiobookshelf returns excluded and scan-invalid entries in media.
		// They are not part of playback order and often cannot be downloaded or
		// meaningfully transcribed, so they must not perturb imported part order.
		if audio.Exclude || audio.Invalid {
			continue
		}
		playableAudioFiles = append(playableAudioFiles, audio)
	}
	if len(playableAudioFiles) == 0 {
		return nil, errors.New("Audiobookshelf item has no playable audio files")
	}
	audioFiles := playableAudioFiles
	sortABSFiles(audioFiles)

	jobID, jobDir, err := s.manager.AllocateJob()
	if err != nil {
		return nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(jobDir)
		}
	}()

	files := make([]AudioFile, 0, len(audioFiles))
	for index, audio := range audioFiles {
		name := audio.Metadata.Filename
		if name == "" {
			name = fmt.Sprintf("track-%03d.audio", index+1)
		}
		source := &AudioFileSource{
			Type:       "abs-file",
			ItemID:     item.ID,
			Ino:        audio.Ino,
			ServerPath: audio.Metadata.Path,
			RelPath:    audio.Metadata.RelPath,
			Size:       audio.Metadata.Size,
			MtimeMs:    audio.Metadata.MtimeMs,
		}
		files = append(files, AudioFile{
			Name:   name,
			Path:   s.directAudioPath(audio.Metadata.Path),
			Size:   audio.Metadata.Size,
			Status: StatusQueued,
			Source: source,
		})
	}

	metadata := item.Media.Metadata
	jobName := metadata.Title
	if jobName == "" {
		jobName = "Audiobookshelf item " + item.ID
	}
	if metadata.AuthorName != "" {
		jobName += " — " + metadata.AuthorName
	}
	if model == "" {
		model = s.config.DefaultModel
	}
	job := &Job{
		ID:         jobID,
		Name:       jobName,
		Model:      model,
		ABS:        &ABSJobSource{ItemID: item.ID, LibraryID: item.LibraryID, Title: metadata.Title, Author: metadata.AuthorName, Fingerprint: inventoryFingerprint(*item)},
		Automation: automated,
		Status:     StatusQueued,
		Message:    "waiting for worker",
		CreatedAt:  time.Now(),
		Files:      files,
	}
	if err := s.manager.SubmitABSJob(job); err != nil {
		return nil, err
	}
	cleanup = false
	stored, _ := s.manager.Store().Get(jobID)
	return &stored, nil
}

func (s *Server) handleABSTranscribe(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	if s.manager == nil {
		writeError(w, http.StatusInternalServerError, errors.New("job manager is unavailable"))
		return
	}
	var request absTranscribeRequest
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, fmt.Errorf("decode request: %w", err))
			return
		}
	}
	job, err := s.submitABSItem(r.Context(), r.PathValue("id"), strings.TrimSpace(request.Model), false)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errActiveABSJobExists) {
			status = http.StatusConflict
		}
		if strings.Contains(err.Error(), "no audio files") || strings.Contains(err.Error(), "no playable audio files") {
			status = http.StatusConflict
		}
		writeError(w, status, s.redactConfiguredError(err))
		return
	}
	writeJSON(w, http.StatusAccepted, publicJob(*job))
}

// directAudioPath maps an Audiobookshelf server path into Transcriber's local
// filesystem only when the result is a regular file inside a configured root.
// Any failure falls back to API download rather than leaking or trusting an
// unvalidated path.
func (s *Server) directAudioPath(serverPath string) string {
	return ResolveDirectPath(serverPath, s.config.ABSLibraryRoots, s.config.ABSPathMappings)
}

// ResolveDirectPath maps an Audiobookshelf server path into Transcriber's
// local filesystem only when the result is a regular file inside a configured
// root. Shared by audio import, publishing, and ebook acquisition.
func ResolveDirectPath(serverPath string, roots []string, mappings []config.PathMapping) string {
	if serverPath == "" || len(roots) == 0 {
		return ""
	}
	candidate := config.ApplyPathMappings(serverPath, mappings)
	for _, root := range roots {
		if resolved, ok := containedRegularFile(root, candidate); ok {
			return resolved
		}
	}
	return ""
}

func containedRegularFile(root, candidate string) (string, bool) {
	root = filepath.Clean(root)
	candidate = filepath.Clean(candidate)
	if !pathInside(root, candidate) {
		return "", false
	}
	rootStat, err := os.Stat(root)
	if err != nil || !rootStat.IsDir() {
		return "", false
	}
	stat, err := os.Stat(candidate)
	if err != nil || !stat.Mode().IsRegular() {
		return "", false
	}
	// Fail closed if either path cannot be resolved. Ignoring an evaluation
	// error here would turn a filesystem race or symlink problem into an
	// unvalidated direct read/publish path.
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	resolvedCandidate, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", false
	}
	if !pathInside(resolvedRoot, resolvedCandidate) {
		return "", false
	}
	return resolvedCandidate, true
}

func pathInside(root, candidate string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(candidate))
	if err != nil || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func summarizeABSItem(item abs.LibraryItem) absItemSummary {
	metadata := item.Media.Metadata
	numAudioFiles := item.Media.NumAudioFiles
	if numAudioFiles == 0 {
		numAudioFiles = len(item.Media.AudioFiles)
	}
	duration := item.Media.Duration
	if duration == 0 {
		duration = item.Duration
	}
	size := item.Media.Size
	if size == 0 {
		size = item.Size
	}
	return absItemSummary{
		ID:             item.ID,
		LibraryID:      item.LibraryID,
		Title:          metadata.Title,
		Subtitle:       metadata.Subtitle,
		Author:         metadata.AuthorName,
		Series:         metadata.SeriesName,
		SeriesSequence: metadata.SeriesSequence,
		Duration:       duration,
		Size:           size,
		NumAudioFiles:  numAudioFiles,
		HasEbook:       item.Media.EbookFile != nil,
		IsMissing:      item.IsMissing,
		IsInvalid:      item.IsInvalid,
	}
}

func publicLibraryFile(ino, fileType string, metadata abs.FileMetadata) absLibraryFilePublic {
	return absLibraryFilePublic{
		Ino:      ino,
		FileType: fileType,
		Filename: metadata.Filename,
		RelPath:  metadata.RelPath,
		Size:     metadata.Size,
	}
}

func sortABSFiles(audioFiles []abs.AudioFile) {
	sort.SliceStable(audioFiles, func(i, j int) bool {
		left, right := audioFiles[i], audioFiles[j]
		if left.Index != right.Index {
			// Positive Audiobookshelf indexes define playback order. Missing or
			// non-positive values are unknown/inactive metadata and sort after
			// real tracks rather than before part one.
			if left.Index <= 0 && right.Index > 0 {
				return false
			}
			if right.Index <= 0 && left.Index > 0 {
				return true
			}
			return left.Index < right.Index
		}
		return naturalLess(left.Metadata.Filename, right.Metadata.Filename)
	})
}
