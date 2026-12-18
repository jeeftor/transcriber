package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/jeeftor/transcriber/internal/transcribe"
)

// handleDetectChapters re-runs chapter evidence collection for a completed
// job. Detection is deterministic and artifact-driven, so rerunning is safe:
// it overwrites chapters.json but never touches transcript artifacts, the
// library, or Audiobookshelf.
func (s *Server) handleDetectChapters(w http.ResponseWriter, r *http.Request) {
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if job.Status != StatusComplete {
		writeError(w, http.StatusConflict, errors.New("chapters can only be detected for complete jobs"))
		return
	}
	jobDir := s.manager.Store().JobDir(job.ID)
	mergedData, err := os.ReadFile(filepath.Join(jobDir, "transcript.json"))
	if err != nil {
		writeError(w, http.StatusConflict, errors.New("merged transcript artifact is missing"))
		return
	}
	var merged transcribe.Transcript
	if err := json.Unmarshal(mergedData, &merged); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("decode merged transcript: %w", err))
		return
	}
	parts, err := readPartArtifacts(jobDir, len(job.Files))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.manager.detectJobChapters(r.Context(), job.ID, merged, parts, &job)
	artifact, err := readChapterArtifact(jobDir)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "none", "candidates": 0})
		return
	}
	writeJSON(w, http.StatusOK, artifact)
}

// readPartArtifacts reconstructs per-file transcripts from the durable parts
// directory. Chunked files store their merged per-file result in the same
// part artifact as whole-file transcription, so this is format-neutral.
func readPartArtifacts(jobDir string, fileCount int) ([]transcribe.Transcript, error) {
	partsDir := filepath.Join(jobDir, "parts")
	parts := make([]transcribe.Transcript, 0, fileCount)
	for i := range fileCount {
		name := fmt.Sprintf("%03d.json", i+1)
		data, err := os.ReadFile(filepath.Join(partsDir, name))
		if err != nil {
			return nil, fmt.Errorf("read transcript part %s: %w", name, redactFilesystemError(err))
		}
		var part transcribe.Transcript
		if err := json.Unmarshal(data, &part); err != nil {
			return nil, fmt.Errorf("decode part %s: %w", name, err)
		}
		parts = append(parts, part)
	}
	return parts, nil
}

// handleCorrectJob applies EPUB vocabulary correction to a completed job on
// demand. Like detection, correction is deterministic and additive: pristine
// artifacts are never modified, so rerunning is idempotent.
func (s *Server) handleCorrectJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if job.Status != StatusComplete {
		writeError(w, http.StatusConflict, errors.New("correction requires a complete job"))
		return
	}
	jobDir := s.manager.Store().JobDir(job.ID)
	mergedData, err := os.ReadFile(filepath.Join(jobDir, "transcript.json"))
	if err != nil {
		writeError(w, http.StatusConflict, errors.New("merged transcript artifact is missing"))
		return
	}
	var merged transcribe.Transcript
	if err := json.Unmarshal(mergedData, &merged); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("decode merged transcript: %w", err))
		return
	}
	parts, err := readPartArtifacts(jobDir, len(job.Files))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	artifact := s.manager.applyEbookCorrection(r.Context(), job.ID, merged, parts, &job)
	if artifact == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "none", "corrections": 0})
		return
	}
	writeJSON(w, http.StatusOK, artifact)
}

// handleGetCorrections returns the correction artifact for review.
func (s *Server) handleGetCorrections(w http.ResponseWriter, r *http.Request) {
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	artifact := s.manager.currentCorrection(r.Context(), job)
	if artifact == nil {
		writeError(w, http.StatusNotFound, errors.New("no corrections for this job"))
		return
	}
	writeJSON(w, http.StatusOK, artifact)
}
