package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/chapters"
)

type chapterHygieneListResponse struct {
	Summary   ChapterHygieneSummary `json:"summary"`
	Items     []ChapterHygieneItem  `json:"items"`
	Scanning  bool                  `json:"scanning"`
	ScanStale bool                  `json:"scan_stale,omitempty"`
	LastScan  string                `json:"last_scan,omitempty"`
	LastError string                `json:"last_error,omitempty"`
}

func (s *Server) annotateChapterHygiene(items []ChapterHygieneItem) {
	base := ""
	if s.config.ABSClient != nil {
		base = strings.TrimRight(s.config.ABSClient.BaseURL(), "/")
	}
	for index := range items {
		if base != "" {
			items[index].ABSURL = base + "/audiobook/" + items[index].ItemID
		}
	}
}

func (s *Server) handleChapterHygiene(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	items, summary, err := s.manager.Store().ListChapterHygiene(r.URL.Query().Get("filter"), r.URL.Query().Get("library"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.annotateChapterHygiene(items)
	if items == nil {
		items = []ChapterHygieneItem{}
	}
	scanning, lastScan, lastError := s.scannerStatus()
	response := chapterHygieneListResponse{Summary: summary, Items: items, Scanning: scanning, LastError: lastError}
	if !lastScan.IsZero() {
		response.LastScan = lastScan.UTC().Format("2006-01-02T15:04:05Z")
		// Snapshots older than the scan interval mean the periodic scheduler is
		// not keeping up — usually because the server was restarted recently or
		// the interval is misconfigured — so the dashboard may be missing
		// chapter changes made inside Audiobookshelf.
		if s.config.ScanInterval > 0 && time.Since(lastScan) > s.config.ScanInterval {
			response.ScanStale = true
		}
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) chapterHygieneDetail(w http.ResponseWriter, r *http.Request, itemID string) (*ChapterHygieneDetail, bool) {
	detail, err := s.manager.Store().GetChapterHygieneDetail(itemID)
	if err != nil && s.scanner != nil {
		// The dashboard action endpoints are also useful before the first full
		// inventory scan. Refreshing inserts both coverage and chapter rows.
		if refreshErr := s.scanner.RefreshItem(r.Context(), itemID); refreshErr == nil {
			detail, err = s.manager.Store().GetChapterHygieneDetail(itemID)
		}
	}
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return nil, false
	}
	s.annotateChapterHygieneDetail(detail)
	return detail, true
}

func (s *Server) annotateChapterHygieneDetail(detail *ChapterHygieneDetail) {
	if detail == nil {
		return
	}
	items := []ChapterHygieneItem{detail.Item}
	s.annotateChapterHygiene(items)
	detail.Item = items[0]
	s.probeValidationAvailability(detail)
}

// probeValidationAvailability inspects the newest completed transcript once so
// the inspector can explain what validation can and cannot do before the
// operator clicks. A missing transcript artifact is reported as a limit rather
// than an error: the probe describes capability, not health.
func (s *Server) probeValidationAvailability(detail *ChapterHygieneDetail) {
	jobID := detail.Item.CompleteJobID
	if jobID == "" {
		detail.ValidationLimit = "no completed transcription — transcribe this book before validating its chapters"
		return
	}
	transcript, err := loadValidationTranscript(s.manager.Store().JobDir(jobID))
	if err != nil {
		detail.ValidationLimit = "the newest transcript artifact is missing or unreadable"
		return
	}
	usable, degraded, reason := validationTranscriptUsability(transcript)
	detail.ValidationAvailable = usable
	detail.ValidationDegraded = degraded
	if !usable {
		detail.ValidationLimit = reason
	} else if degraded {
		detail.ValidationLimit = "the newest transcript has no word-level timings — validation uses spoken headings only, pause evidence unavailable"
	}
}

func (s *Server) handleGetChapterHygieneItem(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	detail, ok := s.chapterHygieneDetail(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) refreshAfterChapterMutation(r *http.Request, itemID string) error {
	if s.scanner == nil {
		return errors.New("inventory scanner is not configured")
	}
	return s.scanner.RefreshItem(r.Context(), itemID)
}

// handleChapterLookup performs the provider lookup through Audiobookshelf and
// caches the complete response locally. Provider "not found" outcomes are
// successful API responses because they are durable hygiene facts that prevent
// pointless repeated external requests.
func (s *Server) handleChapterLookup(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	itemID := r.PathValue("id")
	if _, ok := s.chapterHygieneDetail(w, r, itemID); !ok {
		return
	}
	var request struct {
		Region string `json:"region"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&request)
	}
	item, err := s.config.ABSClient.Item(r.Context(), itemID)
	if err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	if strings.TrimSpace(item.Media.Metadata.ASIN) == "" {
		_, _ = s.manager.Store().DB().ExecContext(r.Context(), `UPDATE chapter_hygiene_items SET lookup_status='no_asin', lookup_checked_at=?, lookup_error='item has no ASIN' WHERE item_id=?`, time.Now().Unix(), itemID)
		detail, _ := s.manager.Store().GetChapterHygieneDetail(itemID)
		writeJSON(w, http.StatusOK, map[string]any{"status": "no_asin", "detail": detail})
		return
	}
	lookup, lookupErr := s.config.ABSClient.SearchChapters(r.Context(), item.Media.Metadata.ASIN, request.Region)
	if recordErr := recordChapterLookup(r.Context(), s.manager.Store().DB(), itemID, lookup, lookupErr); recordErr != nil {
		writeError(w, http.StatusInternalServerError, recordErr)
		return
	}
	detail, detailErr := s.manager.Store().GetChapterHygieneDetail(itemID)
	if detailErr != nil {
		writeError(w, http.StatusInternalServerError, detailErr)
		return
	}
	s.annotateChapterHygieneDetail(detail)
	status := "found"
	message := ""
	if lookupErr != nil {
		status = "not_found"
		message = lookupErr.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "error": message, "detail": detail})
}

func uploadEntriesFromABS(entries []abs.Chapter) []chapterUploadEntry {
	out := make([]chapterUploadEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, chapterUploadEntry{Title: entry.Title, Start: entry.Start, End: entry.End})
	}
	return out
}

func absChaptersFromUpload(entries []chapterUploadEntry) []abs.Chapter {
	out := make([]abs.Chapter, 0, len(entries))
	for index, entry := range entries {
		out = append(out, abs.Chapter{ID: index, Title: entry.Title, Start: entry.Start, End: entry.End})
	}
	return out
}

func sameNativeChapters(a, b []abs.Chapter) bool {
	return chapters.FingerprintChapterBoundaries(absChapterBoundaries(a)) == chapters.FingerprintChapterBoundaries(absChapterBoundaries(b))
}

func validateProviderChaptersForBook(entries []abs.Chapter, bookDuration, providerRuntime float64) error {
	if len(entries) == 0 {
		return errors.New("provider lookup contains no chapters")
	}
	if err := validateUploadChapters(uploadEntriesFromABS(entries), bookDuration); err != nil {
		return err
	}
	if providerRuntime > 0 && bookDuration > 0 {
		mismatch := math.Abs(providerRuntime - bookDuration)
		limit := math.Max(120, bookDuration*0.01)
		if mismatch > limit {
			return fmt.Errorf("provider runtime differs from book duration by %.0f seconds; refusing edition mismatch", mismatch)
		}
	}
	return nil
}

// handleApplyChapterLookup replaces ABS chapters with the cached provider
// lookup after validating edition plausibility. The current list is always
// backed up in SQLite before mutation, including when ABS accepts the write
// but the follow-up refresh fails.
func (s *Server) handleApplyChapterLookup(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	itemID := r.PathValue("id")
	detail, ok := s.chapterHygieneDetail(w, r, itemID)
	if !ok {
		return
	}
	if detail.Lookup == nil || len(detail.LookupChapters) == 0 {
		writeError(w, http.StatusConflict, errors.New("no cached provider chapter lookup; run lookup first"))
		return
	}
	item, err := s.config.ABSClient.Item(r.Context(), itemID)
	if err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	runtime := detail.Lookup.RuntimeLengthSec
	if runtime <= 0 {
		runtime = detail.Lookup.RuntimeLengthMs / 1000
	}
	if err := validateProviderChaptersForBook(detail.LookupChapters, item.Media.Duration, runtime); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	native := absNativeChapters(detail.LookupChapters)
	if sameNativeChapters(native, item.Media.Chapters) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "unchanged", "detail": detail})
		return
	}
	backupID, err := s.manager.Store().createChapterBackup(itemID, "apply provider chapter lookup", item.Media.Chapters)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("write chapter backup: %w", err))
		return
	}
	if err := s.config.ABSClient.UpdateChapters(r.Context(), itemID, native); err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	_ = s.manager.Store().recordChapterAction(itemID, "lookup_applied", backupID)
	if err := s.refreshAfterChapterMutation(r, itemID); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Errorf("chapters applied, but refresh failed: %w", s.redactConfiguredError(err)))
		return
	}
	updated, err := s.manager.Store().GetChapterHygieneDetail(itemID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.annotateChapterHygieneDetail(updated)
	writeJSON(w, http.StatusOK, map[string]any{"status": "applied", "backup_id": backupID, "detail": updated})
}

// handleABSScanItem exposes Audiobookshelf's item rescan as an explicit
// chapter-hygiene action. ABS rebuilds its internal chapter list from embedded
// metadata or file structure during that scan.
func (s *Server) handleABSScanItem(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	itemID := r.PathValue("id")
	if err := s.config.ABSClient.ScanItem(r.Context(), itemID); err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	if err := s.refreshAfterChapterMutation(r, itemID); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Errorf("Audiobookshelf scan completed, but inventory refresh failed: %w", s.redactConfiguredError(err)))
		return
	}
	_ = s.manager.Store().recordChapterAction(itemID, "rescanned", "")
	detail, err := s.manager.Store().GetChapterHygieneDetail(itemID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.annotateChapterHygieneDetail(detail)
	writeJSON(w, http.StatusOK, map[string]any{"status": "scanned", "detail": detail})
}

// handleABSMatchItem runs Audiobookshelf's quick metadata match. This is how
// books without identifiers normally acquire an ASIN, after which provider
// chapter lookup becomes possible.
func (s *Server) handleABSMatchItem(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	itemID := r.PathValue("id")
	var request struct {
		Provider        string `json:"provider"`
		OverrideCover   bool   `json:"override_cover"`
		OverrideDetails bool   `json:"override_details"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil && err.Error() != "EOF" {
			writeError(w, http.StatusBadRequest, fmt.Errorf("decode request: %w", err))
			return
		}
	}
	result, err := s.config.ABSClient.MatchItem(r.Context(), itemID, request.Provider, request.OverrideCover, request.OverrideDetails)
	if err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	if err := s.refreshAfterChapterMutation(r, itemID); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Errorf("metadata match completed, but inventory refresh failed: %w", s.redactConfiguredError(err)))
		return
	}
	if result.Updated {
		_ = s.manager.Store().recordChapterAction(itemID, "metadata_matched", "")
	}
	detail, detailErr := s.manager.Store().GetChapterHygieneDetail(itemID)
	if detailErr != nil {
		writeError(w, http.StatusInternalServerError, detailErr)
		return
	}
	s.annotateChapterHygieneDetail(detail)
	writeJSON(w, http.StatusOK, map[string]any{"status": "matched", "updated": result.Updated, "warning": result.Warning, "detail": detail})
}

// handleValidateChapters runs transcript-backed reconciliation for the newest
// completed transcription of this ABS item and stores the complete evidence
// artifact. It never mutates Audiobookshelf.
func (s *Server) handleValidateChapters(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	itemID := r.PathValue("id")
	if _, ok := s.chapterHygieneDetail(w, r, itemID); !ok {
		return
	}
	var request struct {
		Source string `json:"source"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&request)
	}
	// Refresh first so "current" means the live ABS list rather than whatever
	// happened to be present at the last library scan.
	if err := s.refreshAfterChapterMutation(r, itemID); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Errorf("refresh Audiobookshelf item: %w", s.redactConfiguredError(err)))
		return
	}
	detail, err := s.manager.Store().GetChapterHygieneDetail(itemID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	baseline, source, err := chooseValidationBaseline(detail, request.Source)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	job, err := s.manager.Store().LatestCompleteJobForItem(itemID)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	transcript, err := loadValidationTranscript(s.manager.Store().JobDir(job.ID))
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	// A completed job does not imply a usable transcript: backends without
	// timestamp support produce text with no timing evidence at all. Record
	// the negative answer persistently so the row explains itself instead of
	// erroring identically on every attempt, and answer success-shaped so
	// batch validation reports it as a definitive result rather than a failure.
	usable, degraded, reason := validationTranscriptUsability(transcript)
	if !usable {
		if err := recordChapterValidationUnavailable(r.Context(), s.manager.Store().DB(), itemID, job.ID, reason); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		updated, err := s.manager.Store().GetChapterHygieneDetail(itemID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		s.annotateChapterHygieneDetail(updated)
		writeJSON(w, http.StatusOK, map[string]any{"status": "unavailable", "error": reason, "detail": updated})
		return
	}
	artifact := validateChapterBaseline(itemID, job.ID, transcript, baseline, source, detail.Item.Duration)
	if degraded {
		artifact.Summary += "; no word-level timings — pause evidence unavailable"
	}
	if err := recordChapterValidation(r.Context(), s.manager.Store().DB(), itemID, job.ID, artifact); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	updated, err := s.manager.Store().GetChapterHygieneDetail(itemID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.annotateChapterHygieneDetail(updated)
	writeJSON(w, http.StatusOK, map[string]any{"status": artifact.Status, "validation": artifact, "detail": updated})
}

// handleApplyChapterValidation applies user-selected correction rows from the
// persisted validation artifact. Reusing the artifact rather than a raw client
// timestamp list is deliberate: the server can verify the baseline fingerprint,
// ordering, duration, and backup in one auditable write path.
func (s *Server) handleApplyChapterValidation(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	itemID := r.PathValue("id")
	detail, ok := s.chapterHygieneDetail(w, r, itemID)
	if !ok {
		return
	}
	if len(detail.Validation) == 0 {
		writeError(w, http.StatusConflict, errors.New("no persisted chapter validation; run validation first"))
		return
	}
	var artifact ChapterValidationArtifact
	if err := json.Unmarshal(detail.Validation, &artifact); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("decode persisted validation: %w", err))
		return
	}
	if artifact.ItemID != itemID || len(artifact.Entries) == 0 {
		writeError(w, http.StatusConflict, errors.New("persisted validation does not belong to this item"))
		return
	}
	var request struct {
		Indexes []int `json:"indexes"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil && err.Error() != "EOF" {
			writeError(w, http.StatusBadRequest, fmt.Errorf("decode request: %w", err))
			return
		}
	}
	selected := make(map[int]bool)
	if len(request.Indexes) == 0 {
		for _, entry := range artifact.Entries {
			if entry.Status == "correction" {
				selected[entry.Index] = true
			}
		}
	} else {
		for _, index := range request.Indexes {
			selected[index] = true
		}
	}
	item, err := s.config.ABSClient.Item(r.Context(), itemID)
	if err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	switch artifact.BaselineSource {
	case "current":
		if validationFingerprint(item.Media.Chapters) != artifact.BaselineFingerprint {
			writeError(w, http.StatusConflict, errors.New("Audiobookshelf chapters changed after validation; rerun validation before applying"))
			return
		}
	case "lookup":
		if validationFingerprint(detail.LookupChapters) != artifact.BaselineFingerprint {
			writeError(w, http.StatusConflict, errors.New("provider chapter lookup changed after validation; rerun validation before applying"))
			return
		}
	}

	starts := make([]float64, len(artifact.Entries))
	applied := 0
	for index, entry := range artifact.Entries {
		starts[index] = entry.CurrentStart
		if selected[index] {
			if entry.Status != "correction" {
				writeError(w, http.StatusConflict, fmt.Errorf("chapter row %d is not a high-confidence correction", index+1))
				return
			}
			starts[index] = entry.SuggestedStart
			applied++
		}
	}
	if applied == 0 {
		writeError(w, http.StatusConflict, errors.New("no correction rows selected"))
		return
	}
	proposed := make([]abs.Chapter, 0, len(artifact.Entries))
	for index, entry := range artifact.Entries {
		end := item.Media.Duration
		if index+1 < len(artifact.Entries) {
			end = starts[index+1]
		}
		proposed = append(proposed, abs.Chapter{ID: index, Title: entry.Title, Start: starts[index], End: end})
	}
	if err := validateUploadChapters(uploadEntriesFromABS(proposed), item.Media.Duration); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	if sameNativeChapters(proposed, item.Media.Chapters) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "unchanged", "detail": detail})
		return
	}
	backupID, err := s.manager.Store().createChapterBackup(itemID, "apply transcript chapter validation", item.Media.Chapters)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("write chapter backup: %w", err))
		return
	}
	if err := s.config.ABSClient.UpdateChapters(r.Context(), itemID, proposed); err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	_ = s.manager.Store().recordChapterAction(itemID, "refinement_applied", backupID)
	correctionTotal := 0
	for _, entry := range artifact.Entries {
		if entry.Status == "correction" {
			correctionTotal++
		}
	}
	validationStatus := "applied"
	if applied < correctionTotal {
		validationStatus = "partially_applied"
	}
	_, _ = s.manager.Store().DB().ExecContext(r.Context(), `UPDATE chapter_hygiene_items SET validation_status=?, validation_summary=? WHERE item_id=?`,
		validationStatus, fmt.Sprintf("%d of %d suggested corrections applied", applied, correctionTotal), itemID)
	if err := s.refreshAfterChapterMutation(r, itemID); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Errorf("chapters applied, but refresh failed: %w", s.redactConfiguredError(err)))
		return
	}
	updated, err := s.manager.Store().GetChapterHygieneDetail(itemID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.annotateChapterHygieneDetail(updated)
	writeJSON(w, http.StatusOK, map[string]any{"status": validationStatus, "applied": applied, "backup_id": backupID, "detail": updated})
}

func (s *Server) handleListChapterBackups(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	backups, err := s.manager.Store().ListChapterBackups(r.PathValue("id"), 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if backups == nil {
		backups = []ChapterBackup{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"backups": backups})
}

// handleRestoreChapterBackup is itself backup-first: the list being replaced
// is preserved before the older list is restored, so an accidental restore is
// reversible too.
func (s *Server) handleRestoreChapterBackup(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	itemID := r.PathValue("id")
	backup, err := s.manager.Store().GetChapterBackup(itemID, r.PathValue("backupID"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	item, err := s.config.ABSClient.Item(r.Context(), itemID)
	if err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	restored := absNativeChapters(backup.Chapters)
	// Empty backups are meaningful: they represent the pre-enrichment state of
	// a book whose ABS chapter list was empty, so restore must be able to ask
	// ABS to clear the list rather than being rejected as an upload candidate.
	if len(restored) > 0 {
		if err := validateUploadChapters(uploadEntriesFromABS(restored), item.Media.Duration); err != nil {
			writeError(w, http.StatusConflict, fmt.Errorf("stored backup no longer fits current audiobook: %w", err))
			return
		}
	}
	if sameNativeChapters(restored, item.Media.Chapters) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "unchanged"})
		return
	}
	safetyID, err := s.manager.Store().createChapterBackup(itemID, "pre-restore safety backup", item.Media.Chapters)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("write pre-restore backup: %w", err))
		return
	}
	if err := s.config.ABSClient.UpdateChapters(r.Context(), itemID, restored); err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	_ = s.manager.Store().recordChapterAction(itemID, "backup_restored", backup.ID)
	if err := s.refreshAfterChapterMutation(r, itemID); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Errorf("backup restored, but refresh failed: %w", s.redactConfiguredError(err)))
		return
	}
	detail, err := s.manager.Store().GetChapterHygieneDetail(itemID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.annotateChapterHygieneDetail(detail)
	writeJSON(w, http.StatusOK, map[string]any{"status": "restored", "restored_backup_id": backup.ID, "safety_backup_id": safetyID, "detail": detail})
}
