package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/chapters"
)

// Chapter hygiene is deliberately separate from transcript coverage: a book
// can have perfect VTT/SRT sidecars while its Audiobookshelf chapter list is
// still only the scanner-generated one-chapter-per-file fallback.
const chapterHygieneSchema = `
CREATE TABLE IF NOT EXISTS chapter_hygiene_items (
    item_id TEXT PRIMARY KEY,
    library_id TEXT NOT NULL,
    asin TEXT,
    isbn TEXT,
    duration REAL,
    audio_files INTEGER,
    chapter_count INTEGER,
    chapter_kind TEXT,
    chapter_fingerprint TEXT,
    chapters_json TEXT,
    lookup_status TEXT NOT NULL DEFAULT 'not_checked',
    lookup_checked_at INTEGER,
    lookup_chapter_count INTEGER DEFAULT 0,
    lookup_is_accurate INTEGER DEFAULT 0,
    lookup_runtime_seconds REAL DEFAULT 0,
    lookup_chapters_json TEXT,
    lookup_error TEXT,
    validation_status TEXT NOT NULL DEFAULT 'not_run',
    validation_checked_at INTEGER,
    validation_job_id TEXT,
    validation_json TEXT,
    validation_summary TEXT,
    validation_baseline_source TEXT,
    validation_baseline_fingerprint TEXT,
    last_action TEXT,
    last_action_at INTEGER,
    last_backup_id TEXT,
    updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS chapter_hygiene_kind ON chapter_hygiene_items(chapter_kind);
CREATE INDEX IF NOT EXISTS chapter_hygiene_lookup ON chapter_hygiene_items(lookup_status);
CREATE INDEX IF NOT EXISTS chapter_hygiene_validation ON chapter_hygiene_items(validation_status);

CREATE TABLE IF NOT EXISTS chapter_backups (
    id TEXT PRIMARY KEY,
    item_id TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    reason TEXT NOT NULL,
    chapters_json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS chapter_backups_item ON chapter_backups(item_id, created_at);
`

func ensureChapterHygieneSchema(db *sql.DB) error {
	if _, err := db.Exec(chapterHygieneSchema); err != nil {
		return err
	}
	// Lightweight migration: databases created before baseline tracking need
	// the columns added in place. SQLite has no IF NOT EXISTS for columns.
	var count int
	row := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('chapter_hygiene_items') WHERE name='validation_baseline_source'`)
	if err := row.Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err := db.Exec(`ALTER TABLE chapter_hygiene_items ADD COLUMN validation_baseline_source TEXT`); err != nil {
			return err
		}
		if _, err := db.Exec(`ALTER TABLE chapter_hygiene_items ADD COLUMN validation_baseline_fingerprint TEXT`); err != nil {
			return err
		}
	}
	return nil
}

func absChapterBoundaries(entries []abs.Chapter) []chapters.ChapterBoundary {
	boundaries := make([]chapters.ChapterBoundary, 0, len(entries))
	for _, entry := range entries {
		boundaries = append(boundaries, chapters.ChapterBoundary{Title: entry.Title, Start: entry.Start, End: entry.End})
	}
	return boundaries
}

func absAudioBoundaries(files []abs.AudioFile) []chapters.AudioFileBoundary {
	playable := make([]abs.AudioFile, 0, len(files))
	for _, file := range files {
		if file.Exclude || file.Invalid {
			continue
		}
		playable = append(playable, file)
	}
	sort.SliceStable(playable, func(i, j int) bool {
		leftIndexed, rightIndexed := playable[i].Index > 0, playable[j].Index > 0
		switch {
		case leftIndexed && rightIndexed && playable[i].Index != playable[j].Index:
			return playable[i].Index < playable[j].Index
		case leftIndexed != rightIndexed:
			return leftIndexed
		default:
			return naturalLess(playable[i].Metadata.Filename, playable[j].Metadata.Filename)
		}
	})
	boundaries := make([]chapters.AudioFileBoundary, 0, len(playable))
	for _, file := range playable {
		boundaries = append(boundaries, chapters.AudioFileBoundary{Filename: file.Metadata.Filename, Duration: file.Duration})
	}
	return boundaries
}

func absNativeChapters(entries []abs.Chapter) []abs.Chapter {
	// Preserve a non-nil empty slice: Audiobookshelf treats a JSON null chapter
	// payload as invalid, while an empty array is the meaningful "clear
	// chapters" state used when restoring pre-enrichment backups.
	out := append([]abs.Chapter{}, entries...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	for i := range out {
		out[i].ID = i
	}
	return out
}

// recordChapterHygiene snapshots the chapter-relevant subset of an expanded
// ABS item. Lookup and validation columns survive upserts; only the current
// Audiobookshelf chapter snapshot is replaced.
func recordChapterHygiene(ctx context.Context, db *sql.DB, library abs.Library, item *abs.LibraryItem) error {
	if item == nil || item.ID == "" || len(item.Media.AudioFiles) == 0 {
		return nil
	}
	native := absNativeChapters(item.Media.Chapters)
	boundaries := absChapterBoundaries(native)
	files := absAudioBoundaries(item.Media.AudioFiles)
	duration := item.Media.Duration
	if duration <= 0 {
		for _, file := range item.Media.AudioFiles {
			if !file.Exclude && !file.Invalid {
				duration += file.Duration
			}
		}
	}
	chapterJSON, err := json.Marshal(native)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO chapter_hygiene_items(item_id, library_id, asin, isbn, duration, audio_files,
			chapter_count, chapter_kind, chapter_fingerprint, chapters_json, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(item_id) DO UPDATE SET
			library_id=excluded.library_id, asin=excluded.asin, isbn=excluded.isbn,
			duration=excluded.duration, audio_files=excluded.audio_files,
			chapter_count=excluded.chapter_count, chapter_kind=excluded.chapter_kind,
			chapter_fingerprint=excluded.chapter_fingerprint, chapters_json=excluded.chapters_json,
			updated_at=excluded.updated_at`,
		item.ID, library.ID, item.Media.Metadata.ASIN, item.Media.Metadata.ISBN, duration, len(files),
		len(native), chapters.ClassifyChapterProvenance(boundaries, files, duration),
		chapters.FingerprintChapterBoundaries(boundaries), string(chapterJSON), time.Now().Unix(),
	)
	return err
}

// ChapterHygieneItem is the API row for the Audiobookshelf hygiene dashboard.
type ChapterHygieneItem struct {
	ItemID               string     `json:"item_id"`
	LibraryID            string     `json:"library_id"`
	LibraryName          string     `json:"library_name,omitempty"`
	Title                string     `json:"title"`
	Author               string     `json:"author,omitempty"`
	ABSURL               string     `json:"abs_url,omitempty"`
	Coverage             string     `json:"coverage,omitempty"`
	Excluded             bool       `json:"excluded,omitempty"`
	ActiveJobID          string     `json:"active_job_id,omitempty"`
	CompleteJobID        string     `json:"complete_job_id,omitempty"`
	ASIN                 string     `json:"asin,omitempty"`
	ISBN                 string     `json:"isbn,omitempty"`
	Duration             float64    `json:"duration"`
	AudioFiles           int        `json:"audio_files"`
	ChapterCount         int        `json:"chapter_count"`
	ChapterKind          string     `json:"chapter_kind"`
	ChapterFingerprint   string     `json:"chapter_fingerprint"`
	LookupStatus         string     `json:"lookup_status"`
	LookupCheckedAt      *time.Time `json:"lookup_checked_at,omitempty"`
	LookupChapterCount   int        `json:"lookup_chapter_count,omitempty"`
	LookupIsAccurate     bool       `json:"lookup_is_accurate,omitempty"`
	LookupRuntimeSeconds float64    `json:"lookup_runtime_seconds,omitempty"`
	LookupError          string     `json:"lookup_error,omitempty"`
	ValidationStatus     string     `json:"validation_status"`
	ValidationCheckedAt  *time.Time `json:"validation_checked_at,omitempty"`
	ValidationJobID      string     `json:"validation_job_id,omitempty"`
	ValidationSummary    string     `json:"validation_summary,omitempty"`
	// ValidationNeedsRerun is derived at read time: the persisted validation
	// was keyed to the live chapter list, and that list has changed since —
	// so its outcome no longer describes reality. Lookup-baseline artifacts
	// are excluded because they never claimed to describe current chapters,
	// and applied states are historical facts rather than baseline claims.
	ValidationNeedsRerun bool       `json:"validation_needs_rerun,omitempty"`
	LastAction           string     `json:"last_action,omitempty"`
	LastActionAt         *time.Time `json:"last_action_at,omitempty"`
	LastBackupID         string     `json:"last_backup_id,omitempty"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

// ChapterHygieneSummary powers the top-level dashboard counts. Lookup
// candidates are books with an ASIN whose current chapter list is absent or
// structurally file-generated and whose lookup has not already succeeded.
type ChapterHygieneSummary struct {
	Total             int `json:"total"`
	None              int `json:"none"`
	Single            int `json:"single"`
	File              int `json:"file"`
	Metadata          int `json:"metadata"`
	Invalid           int `json:"invalid"`
	WithASIN          int `json:"with_asin"`
	LookupCandidates  int `json:"lookup_candidates"`
	LookupFound       int `json:"lookup_found"`
	LookupMissing     int `json:"lookup_missing"`
	ValidationRun     int `json:"validation_run"`
	ValidationApplied int `json:"validation_applied"`
	NeedsAttention    int `json:"needs_attention"`
}

func nullableUnix(value sql.NullInt64) *time.Time {
	if !value.Valid {
		return nil
	}
	t := time.Unix(value.Int64, 0)
	return &t
}

func scanChapterHygieneRows(rows *sql.Rows) ([]ChapterHygieneItem, error) {
	items := make([]ChapterHygieneItem, 0)
	for rows.Next() {
		var item ChapterHygieneItem
		var libraryName, title, author, coverage sql.NullString
		var asin, isbn, kind, fingerprint sql.NullString
		var lookupStatus, lookupError, validationStatus, validationJobID, validationSummary sql.NullString
		var validationBaselineSource, validationBaselineFingerprint sql.NullString
		var lastAction, lastBackupID sql.NullString
		var excluded int
		var lookupChecked, validationChecked, lastActionAt sql.NullInt64
		var updatedAt sql.NullInt64
		var duration, lookupRuntime sql.NullFloat64
		var audioFiles, chapterCount, lookupChapterCount sql.NullInt64
		var lookupAccurate sql.NullBool
		if err := rows.Scan(
			&item.ItemID, &item.LibraryID, &libraryName, &title, &author, &coverage, &excluded,
			&asin, &isbn, &duration, &audioFiles, &chapterCount, &kind, &fingerprint,
			&lookupStatus, &lookupChecked, &lookupChapterCount, &lookupAccurate,
			&lookupRuntime, &lookupError,
			&validationStatus, &validationChecked, &validationJobID, &validationSummary,
			&validationBaselineSource, &validationBaselineFingerprint,
			&lastAction, &lastActionAt, &lastBackupID, &updatedAt,
		); err != nil {
			return nil, err
		}
		item.LibraryName = libraryName.String
		item.Title = title.String
		item.Author = author.String
		item.Coverage = coverage.String
		item.Excluded = excluded != 0
		item.Duration = duration.Float64
		item.AudioFiles = int(audioFiles.Int64)
		item.ChapterCount = int(chapterCount.Int64)
		item.LookupChapterCount = int(lookupChapterCount.Int64)
		item.LookupIsAccurate = lookupAccurate.Bool
		item.LookupRuntimeSeconds = lookupRuntime.Float64
		item.ASIN = asin.String
		item.ISBN = isbn.String
		item.ChapterKind = kind.String
		if item.ChapterKind == "" {
			item.ChapterKind = chapters.ChapterKindNone
		}
		item.ChapterFingerprint = fingerprint.String
		item.LookupStatus = lookupStatus.String
		if item.LookupStatus == "" {
			item.LookupStatus = "not_checked"
		}
		item.LookupCheckedAt = nullableUnix(lookupChecked)
		item.LookupError = lookupError.String
		item.ValidationStatus = validationStatus.String
		if item.ValidationStatus == "" {
			item.ValidationStatus = "not_run"
		}
		item.ValidationCheckedAt = nullableUnix(validationChecked)
		item.ValidationJobID = validationJobID.String
		item.ValidationSummary = validationSummary.String
		switch item.ValidationStatus {
		case "clean", "corrections_suggested", "insufficient_evidence":
			item.ValidationNeedsRerun = validationBaselineSource.String == "current" &&
				validationBaselineFingerprint.String != "" &&
				validationBaselineFingerprint.String != item.ChapterFingerprint
		}
		item.LastAction = lastAction.String
		item.LastActionAt = nullableUnix(lastActionAt)
		item.LastBackupID = lastBackupID.String
		if updatedAt.Valid {
			item.UpdatedAt = time.Unix(updatedAt.Int64, 0)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ListChapterHygiene joins the chapter snapshot to the user-facing inventory
// row. Filtering intentionally happens in memory: library sizes are in the low
// thousands, and the filter combinations are easier to keep correct in one
// place than as dynamically generated SQL.
func (s *Store) ListChapterHygiene(filter, libraryID string) ([]ChapterHygieneItem, ChapterHygieneSummary, error) {
	rows, err := s.db.Query(`
		SELECT i.item_id, i.library_id, i.library_name, i.title, i.author, i.coverage, i.excluded,
			c.asin, c.isbn, c.duration, c.audio_files, c.chapter_count, c.chapter_kind, c.chapter_fingerprint,
			c.lookup_status, c.lookup_checked_at, c.lookup_chapter_count, c.lookup_is_accurate,
			c.lookup_runtime_seconds, c.lookup_error,
			c.validation_status, c.validation_checked_at, c.validation_job_id, c.validation_summary,
			c.validation_baseline_source, c.validation_baseline_fingerprint,
			c.last_action, c.last_action_at, c.last_backup_id, c.updated_at
		FROM inventory_items i
		LEFT JOIN chapter_hygiene_items c ON c.item_id=i.item_id
		WHERE COALESCE(i.coverage, '') != 'unsupported'
		ORDER BY i.author, i.title`)
	if err != nil {
		return nil, ChapterHygieneSummary{}, err
	}
	defer rows.Close()
	items, err := scanChapterHygieneRows(rows)
	if err != nil {
		return nil, ChapterHygieneSummary{}, err
	}

	active := s.activeABSJobs()
	complete := s.latestCompleteABSJobs()
	var summary ChapterHygieneSummary
	filtered := make([]ChapterHygieneItem, 0, len(items))
	for _, item := range items {
		summary.Total++
		switch item.ChapterKind {
		case chapters.ChapterKindNone:
			summary.None++
		case chapters.ChapterKindSingle:
			summary.Single++
		case chapters.ChapterKindFile:
			summary.File++
		case chapters.ChapterKindMetadata:
			summary.Metadata++
		case chapters.ChapterKindInvalid:
			summary.Invalid++
		}
		if item.ASIN != "" {
			summary.WithASIN++
		}
		weakChapters := item.ChapterKind == chapters.ChapterKindNone || item.ChapterKind == chapters.ChapterKindSingle || item.ChapterKind == chapters.ChapterKindFile
		lookupCandidate := item.ASIN != "" && weakChapters && item.LookupStatus != "found"
		if lookupCandidate {
			summary.LookupCandidates++
		}
		if item.LookupStatus == "found" {
			summary.LookupFound++
		} else if item.LookupStatus == "not_found" || item.LookupStatus == "error" || item.LookupStatus == "no_asin" {
			summary.LookupMissing++
		}
		if item.ValidationStatus != "" && item.ValidationStatus != "not_run" {
			summary.ValidationRun++
		}
		if item.LastAction == "refinement_applied" || item.LastAction == "lookup_applied" {
			summary.ValidationApplied++
		}
		if weakChapters || item.ChapterKind == chapters.ChapterKindInvalid {
			summary.NeedsAttention++
		}

		item.ActiveJobID = active[item.ItemID]
		item.CompleteJobID = complete[item.ItemID]
		if libraryID != "" && item.LibraryID != libraryID {
			continue
		}
		if chapterHygieneFilterMatches(item, filter, lookupCandidate) {
			filtered = append(filtered, item)
		}
	}
	return filtered, summary, nil
}

func chapterHygieneFilterMatches(item ChapterHygieneItem, filter string, lookupCandidate bool) bool {
	switch filter {
	case "", "all":
		return true
	case "attention":
		return item.ChapterKind == chapters.ChapterKindNone || item.ChapterKind == chapters.ChapterKindSingle || item.ChapterKind == chapters.ChapterKindFile || item.ChapterKind == chapters.ChapterKindInvalid
	case "none":
		return item.ChapterKind == chapters.ChapterKindNone
	case "file":
		return item.ChapterKind == chapters.ChapterKindFile || item.ChapterKind == chapters.ChapterKindSingle
	case "metadata":
		return item.ChapterKind == chapters.ChapterKindMetadata
	case "lookup-candidates":
		return lookupCandidate
	case "lookup-found":
		return item.LookupStatus == "found"
	case "needs-validation":
		return item.CompleteJobID != "" && (item.ValidationStatus == "" || item.ValidationStatus == "not_run" || item.ValidationNeedsRerun)
	case "validation":
		return item.ValidationStatus != "" && item.ValidationStatus != "not_run"
	default:
		return false
	}
}

func (s *Store) latestCompleteABSJobs() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	latest := make(map[string]Job)
	for _, job := range s.jobs {
		if job.ABS == nil || job.Status != StatusComplete {
			continue
		}
		current, ok := latest[job.ABS.ItemID]
		if !ok || job.CreatedAt.After(current.CreatedAt) {
			latest[job.ABS.ItemID] = *job
		}
	}
	ids := make(map[string]string, len(latest))
	for itemID, job := range latest {
		ids[itemID] = job.ID
	}
	return ids
}

// ChapterHygieneDetail is the expensive per-row payload: current chapter
// arrays, cached provider lookup, validation artifact, and recent backups.
type ChapterHygieneDetail struct {
	Item             ChapterHygieneItem `json:"item"`
	Chapters         []abs.Chapter      `json:"chapters"`
	Lookup           *abs.ChapterLookup `json:"lookup,omitempty"`
	LookupChapters   []abs.Chapter      `json:"lookup_chapters,omitempty"`
	Validation       json.RawMessage    `json:"validation,omitempty"`
	ValidationStale  bool               `json:"validation_stale,omitempty"`
	RecentBackupIDs  []string           `json:"recent_backup_ids,omitempty"`
	DurationMismatch float64            `json:"lookup_duration_mismatch,omitempty"`
	// ValidationProbe describes what validation could do with the newest
	// completed transcript right now, so the inspector can explain limits
	// before the operator clicks validate.
	ValidationAvailable bool   `json:"validation_available"`
	ValidationDegraded  bool   `json:"validation_degraded,omitempty"`
	ValidationLimit     string `json:"validation_limit,omitempty"`
}

// GetChapterHygieneDetail loads one row plus JSON artifacts. The list API is
// intentionally compact; detail parsing happens only for the open row.
func (s *Store) GetChapterHygieneDetail(itemID string) (*ChapterHygieneDetail, error) {
	rows, err := s.db.Query(`
		SELECT i.item_id, i.library_id, i.library_name, i.title, i.author, i.coverage, i.excluded,
			c.asin, c.isbn, c.duration, c.audio_files, c.chapter_count, c.chapter_kind, c.chapter_fingerprint,
			c.lookup_status, c.lookup_checked_at, c.lookup_chapter_count, c.lookup_is_accurate,
			c.lookup_runtime_seconds, c.lookup_error,
			c.validation_status, c.validation_checked_at, c.validation_job_id, c.validation_summary,
			c.validation_baseline_source, c.validation_baseline_fingerprint,
			c.last_action, c.last_action_at, c.last_backup_id, c.updated_at
		FROM inventory_items i
		LEFT JOIN chapter_hygiene_items c ON c.item_id=i.item_id
		WHERE i.item_id=?`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, err := scanChapterHygieneRows(rows)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("chapter hygiene item not found")
	}
	item := items[0]
	item.ActiveJobID = s.ActiveJobForItem(itemID)
	if complete := s.latestCompleteABSJobs()[itemID]; complete != "" {
		item.CompleteJobID = complete
	}
	detail := &ChapterHygieneDetail{Item: item, Chapters: []abs.Chapter{}}

	var chaptersJSON, lookupJSON, validationJSON sql.NullString
	var currentFingerprint sql.NullString
	if err := s.db.QueryRow(`SELECT chapters_json, lookup_chapters_json, validation_json, chapter_fingerprint FROM chapter_hygiene_items WHERE item_id=?`, itemID).
		Scan(&chaptersJSON, &lookupJSON, &validationJSON, &currentFingerprint); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if chaptersJSON.Valid && chaptersJSON.String != "" {
		if err := json.Unmarshal([]byte(chaptersJSON.String), &detail.Chapters); err != nil {
			return nil, fmt.Errorf("decode stored chapters: %w", err)
		}
	}
	if lookupJSON.Valid && lookupJSON.String != "" {
		var lookup abs.ChapterLookup
		if err := json.Unmarshal([]byte(lookupJSON.String), &lookup); err == nil {
			detail.Lookup = &lookup
			detail.LookupChapters = lookup.NativeChapters()
			runtime := lookup.RuntimeLengthSec
			if runtime <= 0 {
				runtime = lookup.RuntimeLengthMs / 1000
			}
			if runtime > 0 && item.Duration > 0 {
				detail.DurationMismatch = runtime - item.Duration
			}
		}
	}
	if validationJSON.Valid && validationJSON.String != "" {
		detail.Validation = json.RawMessage(validationJSON.String)
		var validation struct {
			BaselineFingerprint string `json:"baseline_fingerprint"`
			BaselineSource      string `json:"baseline_source"`
		}
		if err := json.Unmarshal([]byte(validationJSON.String), &validation); err == nil && validation.BaselineFingerprint != "" {
			switch validation.BaselineSource {
			case "lookup":
				detail.ValidationStale = validationFingerprint(detail.LookupChapters) != validation.BaselineFingerprint
			default:
				detail.ValidationStale = validation.BaselineFingerprint != item.ChapterFingerprint
			}
		}
	}
	backupRows, err := s.db.Query(`SELECT id FROM chapter_backups WHERE item_id=? ORDER BY created_at DESC LIMIT 5`, itemID)
	if err == nil {
		defer backupRows.Close()
		for backupRows.Next() {
			var id string
			if backupRows.Scan(&id) == nil {
				detail.RecentBackupIDs = append(detail.RecentBackupIDs, id)
			}
		}
	}
	return detail, nil
}

// LatestCompleteJobForItem returns the newest completed transcription for an
// ABS item, if any. Validation uses the transcript artifact but does not care
// whether transient input audio is still cached.
func (s *Store) LatestCompleteJobForItem(itemID string) (Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var best *Job
	for _, job := range s.jobs {
		if job.ABS == nil || job.ABS.ItemID != itemID || job.Status != StatusComplete {
			continue
		}
		if best == nil || job.CreatedAt.After(best.CreatedAt) {
			copy := copyJob(job)
			best = &copy
		}
	}
	if best == nil {
		return Job{}, errors.New("no completed transcription job for this Audiobookshelf item")
	}
	return *best, nil
}

func (s *Store) createChapterBackup(itemID, reason string, entries []abs.Chapter) (string, error) {
	id, err := NewJobID()
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return "", err
	}
	if reason == "" {
		reason = "chapter mutation"
	}
	_, err = s.db.Exec(`INSERT INTO chapter_backups(id, item_id, created_at, reason, chapters_json) VALUES(?,?,?,?,?)`,
		id, itemID, time.Now().Unix(), reason, string(data))
	return id, err
}

// ChapterBackup is a browser-safe backup record. Chapter arrays are small
// enough to return in the detail endpoint and are required for meaningful
// review before restore.
type ChapterBackup struct {
	ID        string        `json:"id"`
	ItemID    string        `json:"item_id"`
	CreatedAt time.Time     `json:"created_at"`
	Reason    string        `json:"reason"`
	Chapters  []abs.Chapter `json:"chapters"`
}

func scanChapterBackup(row interface{ Scan(...any) error }) (*ChapterBackup, error) {
	var backup ChapterBackup
	var created int64
	var chapterJSON string
	if err := row.Scan(&backup.ID, &backup.ItemID, &created, &backup.Reason, &chapterJSON); err != nil {
		return nil, err
	}
	backup.CreatedAt = time.Unix(created, 0)
	if err := json.Unmarshal([]byte(chapterJSON), &backup.Chapters); err != nil {
		return nil, fmt.Errorf("decode chapter backup: %w", err)
	}
	return &backup, nil
}

func (s *Store) ListChapterBackups(itemID string, limit int) ([]ChapterBackup, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.Query(`SELECT id,item_id,created_at,reason,chapters_json FROM chapter_backups WHERE item_id=? ORDER BY created_at DESC LIMIT ?`, itemID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	backups := make([]ChapterBackup, 0)
	for rows.Next() {
		backup, err := scanChapterBackup(rows)
		if err != nil {
			return nil, err
		}
		backups = append(backups, *backup)
	}
	return backups, rows.Err()
}

func (s *Store) GetChapterBackup(itemID, backupID string) (*ChapterBackup, error) {
	return scanChapterBackup(s.db.QueryRow(`SELECT id,item_id,created_at,reason,chapters_json FROM chapter_backups WHERE item_id=? AND id=?`, itemID, backupID))
}

func (s *Store) recordChapterAction(itemID, action, backupID string) error {
	_, err := s.db.Exec(`UPDATE chapter_hygiene_items SET last_action=?, last_action_at=?, last_backup_id=? WHERE item_id=?`,
		action, time.Now().Unix(), backupID, itemID)
	return err
}

func chapterLibraryForItem(ctx context.Context, client *abs.Client, item *abs.LibraryItem) abs.Library {
	libraries, err := client.Libraries(ctx)
	if err == nil {
		for _, library := range libraries {
			if library.ID == item.LibraryID {
				return library
			}
		}
	}
	return abs.Library{ID: item.LibraryID, Name: item.LibraryID, MediaType: "book"}
}

// RefreshItem re-fetches one expanded item and updates both coverage and
// chapter hygiene snapshots. It is used after explicit item-level mutations so
// the dashboard does not require a full library rescan.
func (s *Scanner) RefreshItem(ctx context.Context, itemID string) error {
	item, err := s.absClient.Item(ctx, itemID)
	if err != nil {
		return err
	}
	library := chapterLibraryForItem(ctx, s.absClient, item)
	if err := s.scanItem(ctx, library, itemID); err != nil {
		return err
	}
	return nil
}

func lookupCacheJSON(lookup *abs.ChapterLookup) (string, int, bool, float64, error) {
	if lookup == nil {
		return "", 0, false, 0, errors.New("no chapter lookup")
	}
	data, err := json.Marshal(lookup)
	if err != nil {
		return "", 0, false, 0, err
	}
	runtime := lookup.RuntimeLengthSec
	if runtime <= 0 {
		runtime = lookup.RuntimeLengthMs / 1000
	}
	return string(data), len(lookup.Chapters), lookup.IsAccurate, runtime, nil
}

func recordChapterLookup(ctx context.Context, db *sql.DB, itemID string, lookup *abs.ChapterLookup, lookupErr error) error {
	now := time.Now().Unix()
	if lookupErr != nil {
		status := "error"
		if strings.Contains(strings.ToLower(lookupErr.Error()), "not found") || strings.Contains(strings.ToLower(lookupErr.Error()), "no chapters") {
			status = "not_found"
		}
		_, err := db.ExecContext(ctx, `UPDATE chapter_hygiene_items SET lookup_status=?, lookup_checked_at=?, lookup_error=? WHERE item_id=?`,
			status, now, lookupErr.Error(), itemID)
		return err
	}
	data, count, accurate, runtime, err := lookupCacheJSON(lookup)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE chapter_hygiene_items SET lookup_status='found', lookup_checked_at=?, lookup_chapter_count=?, lookup_is_accurate=?, lookup_runtime_seconds=?, lookup_chapters_json=?, lookup_error=NULL WHERE item_id=?`,
		now, count, accurate, runtime, data, itemID)
	return err
}
