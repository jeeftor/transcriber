package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// inventoryResponse is the API payload for the coverage browser.
type inventoryResponse struct {
	Summary   InventorySummary `json:"summary"`
	Items     []InventoryItem  `json:"items"`
	Scanning  bool             `json:"scanning"`
	LastScan  string           `json:"last_scan,omitempty"`
	LastError string           `json:"last_error,omitempty"`
}

func (s *Server) handleInventory(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	coverage := r.URL.Query().Get("coverage")
	libraryID := r.URL.Query().Get("library")
	items, err := s.manager.Store().ListInventory(coverage, libraryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	summary, err := s.manager.Store().InventorySummary()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if items == nil {
		items = []InventoryItem{}
	}
	active := s.manager.Store().activeABSJobs()
	pairs, err := s.manager.Store().inventoryPairs()
	if err != nil {
		writeError(w, http.StatusInternalServerError, errors.New("could not load EPUB pairings"))
		return
	}
	for index := range items {
		items[index].ActiveJobID = active[items[index].ItemID]
		if pair, ok := pairs[items[index].ItemID]; ok {
			items[index].PairedEbookID = pair.EbookItemID
			items[index].PairedEbookTitle = pair.EbookTitle
			items[index].PairConfidence = pair.Confidence
			items[index].PairManual = pair.Manual
		}
	}
	scanning, lastScan, lastError := s.scannerStatus()
	response := inventoryResponse{Summary: summary, Items: items, Scanning: scanning, LastError: lastError}
	if !lastScan.IsZero() {
		response.LastScan = lastScan.UTC().Format("2006-01-02T15:04:05Z")
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleInventoryScan(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	if s.scanner == nil {
		writeError(w, http.StatusConflict, errors.New("inventory scanner is not configured"))
		return
	}
	if err := s.scanner.Scan(r.Context()); err != nil {
		writeError(w, http.StatusConflict, s.redactConfiguredError(err))
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "scan started"})
}

// batchTranscribeRequest selects inventory items for import.
type batchTranscribeRequest struct {
	ItemIDs []string `json:"item_ids"`
	Model   string   `json:"model"`
}

type batchTranscribeResult struct {
	ItemID string `json:"item_id"`
	JobID  string `json:"job_id,omitempty"`
	Status string `json:"status"` // queued, skipped, failed
	Error  string `json:"error,omitempty"`
}

func (s *Server) handleBatchTranscribe(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	var request batchTranscribeRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("decode request: %w", err))
		return
	}
	if len(request.ItemIDs) == 0 {
		writeError(w, http.StatusBadRequest, errors.New("no items selected"))
		return
	}
	if len(request.ItemIDs) > 100 {
		writeError(w, http.StatusBadRequest, errors.New("batch size limited to 100 items"))
		return
	}
	results := make([]batchTranscribeResult, 0, len(request.ItemIDs))
	for _, itemID := range request.ItemIDs {
		itemID = strings.TrimSpace(itemID)
		if itemID == "" {
			continue
		}
		result := batchTranscribeResult{ItemID: itemID}
		if active := s.manager.Store().ActiveJobForItem(itemID); active != "" {
			result.Status = "skipped"
			result.JobID = active
			result.Error = "item already has an active job"
			results = append(results, result)
			continue
		}
		job, err := s.submitABSItem(r.Context(), itemID, strings.TrimSpace(request.Model), false)
		switch {
		case err == nil:
			result.Status = "queued"
			result.JobID = job.ID
		case errors.Is(err, errActiveABSJobExists):
			result.Status = "skipped"
			result.Error = "item already has an active job"
		default:
			result.Status = "failed"
			result.Error = err.Error()
		}
		results = append(results, result)
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

// handleInventoryExclude toggles automation exclusion for one item.
func (s *Server) handleInventoryExclude(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	var request struct {
		Excluded bool `json:"excluded"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("decode request: %w", err))
		return
	}
	if err := s.manager.Store().SetInventoryExcluded(r.PathValue("id"), request.Excluded); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"excluded": request.Excluded})
}

func (s *Server) scannerStatus() (bool, time.Time, string) {
	if s.scanner == nil {
		return false, time.Time{}, ""
	}
	scanning, lastScan, lastError := s.scanner.Status()
	// In-memory scan state is lost on restart, but every inventory row carries
	// its scan time. Falling back to the newest persisted row keeps the
	// reported scan age truthful across restarts.
	if lastScan.IsZero() && s.manager != nil {
		var maxScan int64
		row := s.manager.Store().DB().QueryRow(`SELECT COALESCE(MAX(last_scan),0) FROM inventory_items`)
		if err := row.Scan(&maxScan); err == nil && maxScan > 0 {
			lastScan = time.Unix(maxScan, 0)
		}
	}
	return scanning, lastScan, lastError
}
