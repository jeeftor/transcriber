package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jeeftor/transcriber/internal/config"
)

func (s *Server) handleSettingsView(w http.ResponseWriter, _ *http.Request) {
	if s.config.Settings == nil {
		writeError(w, http.StatusNotFound, errors.New("settings editor is unavailable"))
		return
	}
	view, err := s.config.Settings.View()
	if err != nil {
		s.settingsFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSettingsPatch(w http.ResponseWriter, r *http.Request) {
	if s.config.Settings == nil {
		writeError(w, http.StatusNotFound, errors.New("settings editor is unavailable"))
		return
	}
	var patch map[string]any
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	view, err := s.config.Settings.Patch(patch)
	if err != nil {
		s.settingsFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) settingsFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, config.ErrLocked) {
		writeError(w, http.StatusConflict, s.redactConfiguredError(err))
		return
	}
	var invalid *config.ValidationError
	if errors.As(err, &invalid) {
		writeError(w, http.StatusBadRequest, s.redactConfiguredError(err))
		return
	}
	writeError(w, http.StatusInternalServerError, s.redactConfiguredError(err))
}
