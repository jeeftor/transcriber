package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// handleListEbooks returns the ebook catalog for the pairing picker.
func (s *Server) handleListEbooks(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	items, err := s.manager.Store().ListEbooks()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if items == nil {
		items = []EbookItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleGetPair returns the pairing for one audiobook item.
func (s *Server) handleGetPair(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	pair, err := s.manager.Store().PairForItem(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"pair": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pair": pair})
}

// handleSetPair records a manual pairing override or clears it with an empty
// ebook id. Manual pairs are never overwritten by automatic rescans.
func (s *Server) handleSetPair(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	var request struct {
		EbookItemID string `json:"ebook_item_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("decode request: %w", err))
		return
	}
	s.manager.correctionMu.Lock()
	defer s.manager.correctionMu.Unlock()
	if err := s.manager.Store().SetManualPair(r.PathValue("id"), request.EbookItemID); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "paired"})
}

var errPairingDisabled = errors.New("pairing unavailable")
