package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/inventory"
)

// InventoryItem is the stored coverage record for one Audiobookshelf item.
type InventoryItem struct {
	ItemID        string     `json:"item_id"`
	LibraryID     string     `json:"library_id"`
	LibraryName   string     `json:"library_name,omitempty"`
	Title         string     `json:"title"`
	Author        string     `json:"author,omitempty"`
	Duration      float64    `json:"duration"`
	AudioFiles    int        `json:"audio_files"`
	CompleteFiles int        `json:"complete_files"`
	MissingVTT    int        `json:"missing_vtt"`
	MissingSRT    int        `json:"missing_srt"`
	HasEbook      bool       `json:"has_ebook"`
	Fingerprint   string     `json:"-"`
	Coverage      string     `json:"coverage"` // missing, partial, complete, unsupported
	AutoAttempts  int        `json:"auto_attempts"`
	LastFailure   *time.Time `json:"last_failure,omitempty"`
	FailureReason string     `json:"failure_reason,omitempty"`
	Excluded      bool       `json:"excluded"`
	ActiveJobID   string     `json:"active_job_id,omitempty"`
	LastScan      time.Time  `json:"last_scan"`
	// Pairing is annotated at API time rather than scan time.
	PairedEbookID    string  `json:"paired_ebook_id,omitempty"`
	PairedEbookTitle string  `json:"paired_ebook_title,omitempty"`
	PairConfidence   float64 `json:"pair_confidence,omitempty"`
	PairManual       bool    `json:"pair_manual,omitempty"`
}

const inventorySchema = `
CREATE TABLE IF NOT EXISTS inventory_items (
    item_id TEXT PRIMARY KEY,
    library_id TEXT NOT NULL,
    library_name TEXT,
    title TEXT,
    author TEXT,
    duration REAL,
    audio_files INTEGER,
    complete_files INTEGER,
    missing_vtt INTEGER,
    missing_srt INTEGER,
    has_ebook INTEGER,
    fingerprint TEXT,
    coverage TEXT,
    auto_attempts INTEGER DEFAULT 0,
    auto_done_fingerprint TEXT,
    last_failure INTEGER,
    failure_reason TEXT,
    excluded INTEGER DEFAULT 0,
    last_scan INTEGER
);
CREATE INDEX IF NOT EXISTS inventory_coverage ON inventory_items(coverage);
CREATE INDEX IF NOT EXISTS inventory_library ON inventory_items(library_id);

CREATE TABLE IF NOT EXISTS automation_state (
    key TEXT PRIMARY KEY,
    value TEXT
);
`

func ensureInventorySchema(db *sql.DB) error {
	if _, err := db.Exec(inventorySchema); err != nil {
		return err
	}
	// Lightweight migration: databases created before success tracking need
	// the column added in place. SQLite has no IF NOT EXISTS for columns, so
	// probe and alter only when absent.
	var count int
	row := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('inventory_items') WHERE name='auto_done_fingerprint'`)
	if err := row.Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err := db.Exec(`ALTER TABLE inventory_items ADD COLUMN auto_done_fingerprint TEXT`); err != nil {
			return err
		}
	}
	return nil
}

// inventoryFingerprint captures the audio-file identity used for staleness:
// any audio file change (size or mtime) changes the fingerprint.
func inventoryFingerprint(item abs.LibraryItem) string {
	h := sha256.New()
	files := append([]abs.AudioFile(nil), item.Media.AudioFiles...)
	sort.Slice(files, func(i, j int) bool { return files[i].Metadata.Filename < files[j].Metadata.Filename })
	for _, f := range files {
		fmt.Fprintf(h, "%s:%d:%d\n", f.Metadata.RelPath, f.Metadata.Size, f.Metadata.MtimeMs)
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func coverageClass(coverage inventory.ItemCoverage) string {
	if coverage.AudioFiles == 0 {
		return "unsupported"
	}
	missing := coverage.MissingVTT + coverage.MissingSRT
	switch {
	case missing == 0:
		return "complete"
	case missing == 2*coverage.AudioFiles:
		return "missing"
	default:
		return "partial"
	}
}

// Scanner performs read-only Audiobookshelf inventory scans into SQLite.
type Scanner struct {
	db        *sql.DB
	absClient *abs.Client
	mu        sync.Mutex
	scanning  bool
	lastError string
	lastScan  time.Time
}

func NewScanner(db *sql.DB, absClient *abs.Client) *Scanner {
	return &Scanner{db: db, absClient: absClient}
}

func (s *Scanner) Scanning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanning
}

func (s *Scanner) Status() (scanning bool, lastScan time.Time, lastError string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanning, s.lastScan, s.lastError
}

// Scan refreshes coverage for every book library visible to the ABS client.
// The caller's context is deliberately not propagated: scans outlive the
// request that triggered them.
// It is read-only against Audiobookshelf; only Transcriber's own database is
// written. Already-running scans collapse: callers get nil and the scan
// continues in the background.
func (s *Scanner) Scan(ctx context.Context) error {
	if s.absClient == nil {
		return fmt.Errorf("audiobookshelf is not configured")
	}
	s.mu.Lock()
	if s.scanning {
		s.mu.Unlock()
		return nil
	}
	s.scanning = true
	s.mu.Unlock()

	go func() {
		// The scan outlives the HTTP request that started it, so it must not
		// inherit the request context. Cancellation is a future control-plane
		// concern; for now scans are read-only and idempotent.
		err := s.scanAll(context.Background())
		s.mu.Lock()
		s.scanning = false
		s.lastScan = time.Now()
		if err != nil {
			s.lastError = err.Error()
		} else {
			s.lastError = ""
		}
		s.mu.Unlock()
	}()
	return nil
}

func (s *Scanner) scanAll(ctx context.Context) error {
	libraries, err := s.absClient.Libraries(ctx)
	if err != nil {
		return fmt.Errorf("list libraries: %w", err)
	}
	scanned := make(map[string]bool)
	failures := 0
	for _, library := range libraries {
		if library.MediaType != "book" {
			continue
		}
		summaries, err := s.absClient.AllLibraryItems(ctx, library.ID)
		if err != nil {
			return fmt.Errorf("list items for library %s: %w", library.Name, err)
		}
		for _, summary := range summaries {
			scanned[summary.ID] = true
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
			if err := s.scanItem(ctx, library, summary.ID); err != nil {
				failures++
			}
		}
	}
	// Items that disappeared from Audiobookshelf are dropped from inventory.
	if err := s.pruneMissing(scanned); err != nil {
		return err
	}
	// Recompute automatic ebook pairs against the fresh catalog. Manual pairs
	// survive by contract.
	if err := s.Repair(); err != nil {
		return fmt.Errorf("recompute ebook pairs: %w", err)
	}
	if failures > 0 {
		return fmt.Errorf("inventory partially refreshed: details unavailable for %d item(s)", failures)
	}
	return nil
}

func (s *Scanner) scanItem(ctx context.Context, library abs.Library, itemID string) error {
	item, err := s.absClient.Item(ctx, itemID)
	if err != nil {
		return err
	}
	if item.IsMissing || item.IsInvalid {
		return nil
	}
	// Ebook-only items (the separate Books library) feed the pairing catalog
	// instead of transcript coverage. Audiobook items with an attached ebook
	// also register that file so pairing can treat it as strong evidence.
	// Only ebook-only items enter the pairing catalog. An audiobook item with
	// an attached ebookFile is implicitly paired with itself and needs no
	// catalog entry; recording it would pollute the ebook picker with
	// audiobook items.
	if item.Media.EbookFile != nil && len(item.Media.AudioFiles) == 0 {
		format := strings.ToLower(strings.TrimPrefix(filepath.Ext(item.Media.EbookFile.Metadata.Filename), "."))
		if format == "" {
			format = "unknown"
		}
		if err := recordEbook(s.db, library, item, format, item.Media.EbookFile.Metadata.Filename, item.Media.EbookFile.Metadata.Path); err != nil {
			return err
		}
	}
	coverage := inventory.AnalyzeItem(*item)
	fingerprint := inventoryFingerprint(*item)
	class := coverageClass(coverage)
	hasEbook := 0
	if coverage.HasEbook {
		hasEbook = 1
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO inventory_items(item_id, library_id, library_name, title, author, duration,
			audio_files, complete_files, missing_vtt, missing_srt, has_ebook, fingerprint, coverage, last_scan)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(item_id) DO UPDATE SET
			library_id=excluded.library_id, library_name=excluded.library_name,
			title=excluded.title, author=excluded.author, duration=excluded.duration,
			audio_files=excluded.audio_files, complete_files=excluded.complete_files,
			missing_vtt=excluded.missing_vtt, missing_srt=excluded.missing_srt,
			has_ebook=excluded.has_ebook, fingerprint=excluded.fingerprint,
			coverage=excluded.coverage, last_scan=excluded.last_scan`,
		item.ID, library.ID, library.Name, item.Media.Metadata.Title, item.Media.Metadata.AuthorName, item.Media.Duration,
		coverage.AudioFiles, coverage.CompleteFiles, coverage.MissingVTT, coverage.MissingSRT, hasEbook,
		fingerprint, class, time.Now().Unix(),
	)
	if err != nil {
		return err
	}
	return recordChapterHygiene(ctx, s.db, library, item)
}

func (s *Scanner) pruneMissing(scanned map[string]bool) error {
	if len(scanned) == 0 {
		// Never prune everything on an empty scan — that indicates an upstream
		// failure rather than an empty library.
		return nil
	}
	rows, err := s.db.Query(`SELECT item_id FROM inventory_items UNION SELECT item_id FROM ebook_items`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var stale []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if !scanned[id] {
			stale = append(stale, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range stale {
		if _, err := tx.Exec(`DELETE FROM inventory_items WHERE item_id=?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM ebook_items WHERE item_id=?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM chapter_hygiene_items WHERE item_id=?`, id); err != nil {
			return err
		}
		// Backups for a removed book are unreachable through every UI and API
		// path; keeping them would be unbounded dead weight, not safety.
		if _, err := tx.Exec(`DELETE FROM chapter_backups WHERE item_id=?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListInventory returns stored coverage rows, optionally filtered.
func (s *Store) ListInventory(coverageFilter, libraryID string) ([]InventoryItem, error) {
	query := `SELECT item_id, library_id, library_name, title, author, duration,
		audio_files, complete_files, missing_vtt, missing_srt, has_ebook, fingerprint, coverage,
		auto_attempts, last_failure, failure_reason, excluded, last_scan
		FROM inventory_items`
	var clauses []string
	var args []any
	if coverageFilter != "" {
		clauses = append(clauses, "coverage=?")
		args = append(args, coverageFilter)
	}
	if libraryID != "" {
		clauses = append(clauses, "library_id=?")
		args = append(args, libraryID)
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY author, title"
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanInventoryRows(rows)
}

func scanInventoryRows(rows *sql.Rows) ([]InventoryItem, error) {
	var items []InventoryItem
	for rows.Next() {
		var item InventoryItem
		var hasEbook, excluded int
		var lastFailure, lastScan sql.NullInt64
		var failureReason, fingerprint sql.NullString
		var libraryName, title, author sql.NullString
		if err := rows.Scan(&item.ItemID, &item.LibraryID, &libraryName, &title, &author, &item.Duration,
			&item.AudioFiles, &item.CompleteFiles, &item.MissingVTT, &item.MissingSRT, &hasEbook, &fingerprint,
			&item.Coverage, &item.AutoAttempts, &lastFailure, &failureReason, &excluded, &lastScan); err != nil {
			return nil, err
		}
		item.Title = title.String
		item.Author = author.String
		item.HasEbook = hasEbook != 0
		item.Excluded = excluded != 0
		item.LibraryName = libraryName.String
		item.Fingerprint = fingerprint.String
		item.FailureReason = failureReason.String
		if lastFailure.Valid {
			t := time.Unix(lastFailure.Int64, 0)
			item.LastFailure = &t
		}
		if lastScan.Valid {
			item.LastScan = time.Unix(lastScan.Int64, 0)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// InventorySummary aggregates coverage counts for the UI dashboard.
type InventorySummary struct {
	TotalItems    int `json:"total_items"`
	Complete      int `json:"complete"`
	Partial       int `json:"partial"`
	Missing       int `json:"missing"`
	Unsupported   int `json:"unsupported"`
	CompleteFiles int `json:"complete_files"`
	TotalFiles    int `json:"total_files"`
	ActiveJobs    int `json:"active_jobs"`
}

func (s *Store) InventorySummary() (InventorySummary, error) {
	var summary InventorySummary
	rows, err := s.db.Query(`SELECT coverage, COUNT(1), SUM(audio_files), SUM(complete_files) FROM inventory_items GROUP BY coverage`)
	if err != nil {
		return summary, err
	}
	defer rows.Close()
	for rows.Next() {
		var coverage string
		var count, files, complete sql.NullInt64
		if err := rows.Scan(&coverage, &count, &files, &complete); err != nil {
			return summary, err
		}
		summary.TotalItems += int(count.Int64)
		summary.TotalFiles += int(files.Int64)
		summary.CompleteFiles += int(complete.Int64)
		switch coverage {
		case "complete":
			summary.Complete = int(count.Int64)
		case "partial":
			summary.Partial = int(count.Int64)
		case "missing":
			summary.Missing = int(count.Int64)
		case "unsupported":
			summary.Unsupported = int(count.Int64)
		}
	}
	for _, job := range s.List() {
		if job.Status == StatusQueued || job.Status == StatusRunning {
			summary.ActiveJobs++
		}
	}
	return summary, rows.Err()
}

// RecordAutomationFailure increments backoff state for an automated item.
func (s *Store) RecordAutomationFailure(itemID, reason string) {
	_, _ = s.db.Exec(`UPDATE inventory_items SET auto_attempts=auto_attempts+1, last_failure=?, failure_reason=? WHERE item_id=?`,
		time.Now().Unix(), reason, itemID)
}

// RecordAutomationSuccess resets backoff state and records the fingerprint
// automation transcribed. The fingerprint is the anti-loop guarantee: without
// it, successful-but-unpublished transcriptions would be picked up as
// "missing" forever and re-transcribed indefinitely. An audio change (new
// fingerprint) legitimately re-qualifies the item because the old transcript
// is stale.
func (s *Store) RecordAutomationSuccess(itemID, fingerprint string) {
	_, _ = s.db.Exec(`UPDATE inventory_items SET auto_attempts=0, auto_done_fingerprint=?, last_failure=NULL, failure_reason=NULL WHERE item_id=?`, fingerprint, itemID)
}

func (s *Store) recordAutomationResult(job Job, publishStatus string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.jobs[job.ID]
	if current == nil || current.Status != job.Status || current.CompletedAt != nil && job.CompletedAt != nil && !current.CompletedAt.Equal(*job.CompletedAt) || current.AutomationProcessed {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if job.Status == StatusComplete {
		_, err = tx.Exec(`UPDATE inventory_items SET auto_attempts=0, auto_done_fingerprint=?, last_failure=NULL, failure_reason=NULL WHERE item_id=?`, job.ABS.Fingerprint, job.ABS.ItemID)
	} else {
		reason := job.Error
		if reason == "" {
			reason = string(job.Status)
		}
		_, err = tx.Exec(`UPDATE inventory_items SET auto_attempts=auto_attempts+1, last_failure=?, failure_reason=? WHERE item_id=?`, time.Now().Unix(), reason, job.ABS.ItemID)
	}
	if err != nil {
		return err
	}
	updated := copyJob(current)
	updated.AutomationProcessed = true
	updated.AutomationPublish = publishStatus
	if publishStatus != "" {
		appendJobEvent(&updated, "publish", "automatic sidecar publication: "+publishStatus, 0, "")
	}
	if err := updateJobTx(tx, &updated, len(current.Events)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.jobs[job.ID] = &updated
	return nil
}

// AutomationEnabledItems returns candidates for automatic transcription:
// non-excluded items with missing coverage that have not exhausted backoff.
func (s *Store) AutomationCandidates(maxAttempts int, cooldown time.Duration, limit int) ([]InventoryItem, error) {
	rows, err := s.db.Query(`
		SELECT item_id, library_id, library_name, title, author, duration,
			audio_files, complete_files, missing_vtt, missing_srt, has_ebook, fingerprint, coverage,
			auto_attempts, last_failure, failure_reason, excluded, last_scan
		FROM inventory_items
		WHERE coverage IN ('missing','partial') AND excluded=0 AND auto_attempts < ?
			AND (last_failure IS NULL OR last_failure < ?)
			AND (auto_done_fingerprint IS NULL OR auto_done_fingerprint != fingerprint)
		ORDER BY duration ASC
		LIMIT ?`, maxAttempts, time.Now().Add(-cooldown).Unix(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanInventoryRows(rows)
}

// SetInventoryExcluded marks an item as excluded/included for automation.
func (s *Store) SetInventoryExcluded(itemID string, excluded bool) error {
	value := 0
	if excluded {
		value = 1
	}
	result, err := s.db.Exec(`UPDATE inventory_items SET excluded=? WHERE item_id=?`, value, itemID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("inventory item %s not found", itemID)
	}
	return nil
}

// ActiveJobForItem returns the id of any queued/running job for an ABS item.
func (s *Store) ActiveJobForItem(itemID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, job := range s.jobs {
		if job.ABS != nil && job.ABS.ItemID == itemID && (job.Status == StatusQueued || job.Status == StatusRunning) {
			return job.ID
		}
	}
	return ""
}

func (s *Store) activeABSJobs() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	active := make(map[string]string)
	for _, job := range s.jobs {
		if job.ABS != nil && (job.Status == StatusQueued || job.Status == StatusRunning) {
			active[job.ABS.ItemID] = job.ID
		}
	}
	return active
}
