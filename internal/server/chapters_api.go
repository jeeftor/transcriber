package server

import (
	"errors"
	"net/http"
	"os"
)

// handleGetChapters returns the detected chapter artifact for a job. The
// artifact is evidence-bearing review data, not yet applied anywhere.
func (s *Server) handleGetChapters(w http.ResponseWriter, r *http.Request) {
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	artifact, err := readChapterArtifact(s.manager.Store().JobDir(job.ID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, errors.New("no chapter artifact for this job"))
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, artifact)
}
