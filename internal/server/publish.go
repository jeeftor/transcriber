package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type publishRequest struct {
	Formats   []string `json:"formats"`
	Overwrite bool     `json:"overwrite"`
	Scan      *bool    `json:"scan"`
}

type publishFileResult struct {
	Index   int      `json:"index"`
	Name    string   `json:"name"`
	Status  string   `json:"status"`
	Partial bool     `json:"partial,omitempty"`
	Formats []string `json:"formats,omitempty"`
	Error   string   `json:"error,omitempty"`
}

type publishResponse struct {
	JobID         string              `json:"job_id"`
	Status        string              `json:"status"`
	Files         []publishFileResult `json:"files"`
	ScanTriggered bool                `json:"scan_triggered"`
	ScanError     string              `json:"scan_error,omitempty"`
	StateError    string              `json:"state_error,omitempty"`
}

// handlePublishJob writes completed per-file transcript artifacts beside the
// original Audiobookshelf audio files. It deliberately supports only VTT/SRT
// sidecars, requires validated direct library access, and never modifies or
// deletes source media.
func (s *Server) handlePublishJob(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	if s.manager == nil {
		writeError(w, http.StatusInternalServerError, errors.New("job manager is unavailable"))
		return
	}
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if job.Status != StatusComplete {
		writeError(w, http.StatusConflict, errors.New("only complete jobs can be published"))
		return
	}
	if job.ABS == nil || job.ABS.ItemID == "" {
		writeError(w, http.StatusConflict, errors.New("job is not linked to an Audiobookshelf item"))
		return
	}

	request := publishRequest{Formats: []string{"vtt", "srt"}}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, fmt.Errorf("decode request: %w", err))
			return
		}
	}
	formats, err := normalizePublishFormats(request.Formats)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	scan := true
	if request.Scan != nil {
		scan = *request.Scan
	}

	response := s.publishJobSidecars(r.Context(), job, formats, request.Overwrite, scan)
	writeJSON(w, http.StatusOK, response)
}

// publishJobSidecars performs the publish workflow outside HTTP handling so
// the automation scheduler can use exactly the same conservative path. It
// persists per-file state on the job and optionally triggers an ABS rescan.
func (s *Server) publishJobSidecars(ctx context.Context, job Job, formats []string, overwrite, scan bool) publishResponse {
	// Publish writes into shared library directories and then records state on
	// the job. Serialize operations so concurrent publishers (human or
	// automation) cannot interleave overwrite decisions and persisted results.
	s.publishMu.Lock()
	defer s.publishMu.Unlock()
	s.manager.correctionMu.Lock()
	defer s.manager.correctionMu.Unlock()
	current, err := s.manager.Store().Get(job.ID)
	if err != nil || current.Status != StatusComplete {
		return publishResponse{JobID: job.ID, Status: "failed", StateError: "job is no longer complete"}
	}
	job = current
	corrected := s.manager.currentCorrection(ctx, job) != nil
	results := make([]publishFileResult, 0, len(job.Files))
	anyWritten := false
	anyFailed := false
	var stateError error
	for index, audioFile := range job.Files {
		result := publishFileResult{Index: index + 1, Name: audioFile.Name}
		formatsWritten, contentSHA, err := s.publishOneFile(job, index, formats, overwrite, corrected)
		if err != nil {
			// publishOneFile returns formats that were successfully renamed before
			// the failure. Do not erase that evidence: silently omitting it would
			// make a partially written file look completely unpublished. Keep the
			// established status vocabulary intact and mark the partial case
			// explicitly for API clients.
			result.Status = "failed"
			result.Error = err.Error()
			result.Formats = formatsWritten
			if len(formatsWritten) > 0 {
				result.Partial = true
				result.Error = "partially published before failure: " + result.Error
				anyWritten = true
			}
			anyFailed = true
		} else if len(formatsWritten) == 0 {
			result.Status = "skipped"
			result.Error = "sidecar already exists and overwrite is false"
		} else {
			result.Status = "published"
			result.Formats = formatsWritten
			anyWritten = true
		}
		results = append(results, result)
		if updateErr := s.manager.Store().Update(job.ID, func(j *Job) {
			if index >= len(j.Files) {
				return
			}
			j.Files[index].PublishStatus = result.Status
			j.Files[index].PublishedFormats = append([]string(nil), result.Formats...)
			j.Files[index].PublishError = result.Error
			if result.Status == "published" || result.Partial {
				publishedAt := time.Now()
				j.Files[index].PublishedAt = &publishedAt
				j.Files[index].PublishedSHA = contentSHA
			}
		}); updateErr != nil && stateError == nil {
			stateError = updateErr
		}
	}

	responseStatus := "complete"
	if anyFailed {
		if anyWritten {
			responseStatus = "partial"
		} else {
			responseStatus = "failed"
		}
	}
	response := publishResponse{JobID: job.ID, Status: responseStatus, Files: results}
	if stateError != nil {
		response.StateError = "publish state persistence failed: " + s.redactConfiguredError(stateError).Error()
	}
	if anyWritten && scan {
		if err := s.config.ABSClient.ScanItem(ctx, job.ABS.ItemID); err != nil {
			response.ScanError = s.redactConfiguredError(err).Error()
		} else {
			response.ScanTriggered = true
		}
	}
	return response
}

func normalizePublishFormats(formats []string) ([]string, error) {
	if len(formats) == 0 {
		formats = []string{"vtt", "srt"}
	}
	seen := make(map[string]bool)
	result := make([]string, 0, len(formats))
	for _, format := range formats {
		format = strings.ToLower(strings.TrimSpace(format))
		if format != "vtt" && format != "srt" {
			return nil, fmt.Errorf("unsupported publish format %q; only vtt and srt are allowed", format)
		}
		if !seen[format] {
			seen[format] = true
			result = append(result, format)
		}
	}
	return result, nil
}

// publishArtifactPath selects the artifact a publish would copy for one file
// and format: the EPUB-corrected variant when a valid correction exists, the
// pristine transcription artifact otherwise.
func publishArtifactPath(jobDir string, index int, format string, corrected bool) string {
	if corrected {
		return filepath.Join(jobDir, "files", fmt.Sprintf("%03d.corrected.%s", index+1, format))
	}
	return filepath.Join(jobDir, "files", fmt.Sprintf("%03d.%s", index+1, format))
}

// hashArtifactPairs fingerprints the exact artifact bytes behind one
// published sidecar set. Format names are part of the input so a format mixup
// can never collide with different content, and iteration order is sorted so
// the hash is independent of request ordering.
func hashArtifactPairs(pairs map[string][]byte) string {
	formats := make([]string, 0, len(pairs))
	for format := range pairs {
		formats = append(formats, format)
	}
	sort.Strings(formats)
	h := sha256.New()
	for _, format := range formats {
		h.Write([]byte(format))
		h.Write([]byte{0})
		h.Write(pairs[format])
		h.Write([]byte{0})
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// currentPublishArtifactSHA re-reads the artifacts a publish would use today
// and fingerprints them with the same function recorded at publish time.
func currentPublishArtifactSHA(jobDir string, index int, formats []string, corrected bool) (string, error) {
	pairs := make(map[string][]byte, len(formats))
	for _, format := range formats {
		data, err := os.ReadFile(publishArtifactPath(jobDir, index, format, corrected))
		if err != nil {
			return "", err
		}
		pairs[format] = data
	}
	return hashArtifactPairs(pairs), nil
}

func (s *Server) publishOneFile(job Job, index int, formats []string, overwrite, corrected bool) ([]string, string, error) {
	if index < 0 || index >= len(job.Files) {
		return nil, "", errors.New("invalid file index")
	}
	audioFile := job.Files[index]
	if audioFile.Source == nil || audioFile.Source.ServerPath == "" {
		return nil, "", errors.New("file has no Audiobookshelf source path")
	}
	audioPath := s.directAudioPath(audioFile.Source.ServerPath)
	if audioPath == "" {
		return nil, "", errors.New("direct library file is unavailable; configure/mount ABS library roots")
	}
	if err := s.validateMountedAudio(job, index, audioPath); err != nil {
		return nil, "", err
	}

	type pendingWrite struct {
		format string
		target string
		data   []byte
	}

	pending := make([]pendingWrite, 0, len(formats))
	var skipped bool
	// Validate every target and read every local artifact before the first
	// rename. This avoids the common partial-publish case where a missing
	// artifact or invalid second target is discovered only after the first
	// sidecar has already been written. It also ensures overwrite=false skips
	// an existing sidecar without requiring its artifact to be readable.
	for _, format := range formats {
		target := transcriptSidecarPath(audioPath, format)
		// Lstat is deliberate. A dangling symlink is still an existing filesystem
		// entry for overwrite policy, and rename will replace the link itself
		// rather than following it when overwrite is enabled.
		targetInfo, err := os.Lstat(target)
		if err == nil {
			nonRegularCollision := targetInfo.IsDir() || !targetInfo.Mode().IsRegular() && targetInfo.Mode()&os.ModeSymlink == 0
			if nonRegularCollision {
				return nil, "", fmt.Errorf("%s sidecar path is occupied by a non-regular file", format)
			}
			if !overwrite {
				skipped = true
				continue
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, "", fmt.Errorf("stat %s sidecar: %v", format, redactFilesystemError(err))
		}

		// EPUB-corrected sidecars supersede pristine ones when present: every
		// replacement is recorded in corrections.json and the pristine artifact
		// remains on disk for audit.
		data, err := os.ReadFile(publishArtifactPath(s.manager.Store().JobDir(job.ID), index, format, corrected))
		if err != nil {
			return nil, "", fmt.Errorf("read %s artifact: %v", format, redactFilesystemError(err))
		}
		pending = append(pending, pendingWrite{format: format, target: target, data: data})
	}
	if len(pending) == 0 && skipped {
		return nil, "", nil
	}

	written := make([]string, 0, len(pending))
	pairs := make(map[string][]byte, len(pending))
	for _, write := range pending {
		if err := writeFileAtomic(write.target, write.data, 0o644); err != nil {
			return written, hashArtifactPairs(pairs), fmt.Errorf("write %s sidecar: %v", write.format, err)
		}
		written = append(written, write.format)
		pairs[write.format] = write.data
	}
	return written, hashArtifactPairs(pairs), nil
}

// annotatePublishStaleness marks files whose library sidecars no longer match
// the artifacts a publish would write today. Two artifact-write events can
// stale a publish: retranscription completing and EPUB corrections rebuilding.
// Both are rare after publishing, so the expensive part — re-reading and
// hashing current artifacts — runs only when a timestamp says the artifact
// lineage is actually suspect. Skipped files count too: a no-overwrite
// publish attempt rewrites their status but leaves the older library sidecar
// in place. Files published before hashing existed carry no fingerprint and
// are never flagged; one republish migrates them.
func (s *Server) annotatePublishStaleness(ctx context.Context, job *Job) {
	if job == nil || s.manager == nil {
		return
	}
	jobDir := s.manager.Store().JobDir(job.ID)
	correctionsPath := filepath.Join(jobDir, "corrections.json")
	for index := range job.Files {
		file := &job.Files[index]
		if file.PublishedSHA == "" || file.PublishedAt == nil {
			continue
		}
		if file.PublishStatus != "published" && file.PublishStatus != "skipped" {
			continue
		}
		suspect := job.CompletedAt != nil && job.CompletedAt.After(*file.PublishedAt)
		if !suspect {
			// corrections.json is rewritten on every correction pass and its
			// mtime tracks the artifact build closely enough to gate on; the
			// precise validity/content evaluation below decides the result.
			if stat, err := os.Stat(correctionsPath); err == nil && stat.ModTime().After(*file.PublishedAt) {
				suspect = true
			}
		}
		if !suspect {
			continue
		}
		formats := file.PublishedFormats
		if len(formats) == 0 {
			formats = []string{"vtt", "srt"}
		}
		corrected := s.manager.currentCorrection(ctx, *job) != nil
		current, err := currentPublishArtifactSHA(jobDir, index, formats, corrected)
		if err != nil {
			// Missing artifacts cannot be republished anyway, so there is no
			// actionable staleness to report.
			continue
		}
		file.PublishStale = current != file.PublishedSHA
	}
}

func transcriptSidecarPath(audioPath, format string) string {
	ext := filepath.Ext(audioPath)
	return strings.TrimSuffix(audioPath, ext) + "." + format
}

// validateMountedAudio compares a mounted source with the import and transcription records.
func (s *Server) validateMountedAudio(job Job, index int, audioPath string) error {
	file := job.Files[index]
	fingerprint, err := fingerprintAudioFile(audioPath)
	if err != nil {
		return redactFilesystemError(err)
	}
	if (file.Source.Size > 0 && file.Source.Size != fingerprint.Size) ||
		(file.Source.MtimeMs > 0 && file.Source.MtimeMs != fingerprint.ModTime.UnixMilli()) {
		return errors.New("Audiobookshelf source audio changed since import; transcribe it again")
	}
	if file.Path == audioPath {
		recorded, err := os.ReadFile(filepath.Join(s.manager.Store().JobDir(job.ID), "parts", fmt.Sprintf("%03d.fingerprint", index+1)))
		if err == nil && string(recorded) != formatAudioFingerprint(fingerprint) {
			return errors.New("Audiobookshelf source audio changed since transcription; transcribe it again")
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read source fingerprint: %w", redactFilesystemError(err))
		}
	}
	return nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	return redactFilesystemError(writeFileAtomicInternal(path, data, perm))
}

func writeFileAtomicInternal(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	tmp, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	// Directory sync is best-effort durability hardening. A filesystem that does
	// not support it has still completed the atomic write/rename correctly.
	if dirHandle, err := os.Open(dir); err == nil {
		_ = dirHandle.Sync()
		_ = dirHandle.Close()
	}
	return nil
}

// redactFilesystemError preserves the operation and errno while removing local
// filesystem paths that would otherwise be exposed in API responses and
// persisted publish/job errors.
func redactFilesystemError(err error) error {
	if err == nil {
		return nil
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return fmt.Errorf("%s: %w", linkErr.Op, linkErr.Err)
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return fmt.Errorf("%s: %w", pathErr.Op, pathErr.Err)
	}
	return err
}
