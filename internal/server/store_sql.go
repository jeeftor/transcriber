package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Schema notes:
//
// jobs.data holds the job JSON *without* its events array; events live in the
// append-only events table keyed by (job_id, seq) where seq is the event's
// position in the job's history. Events are never edited or deleted, which
// makes writes idempotent: re-inserting the same event position is a no-op.
const storeSchema = `
CREATE TABLE IF NOT EXISTS jobs (
    id TEXT PRIMARY KEY,
    status TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    abs_item_id TEXT,
    data TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS jobs_status ON jobs(status);
CREATE INDEX IF NOT EXISTS jobs_created ON jobs(created_at);
CREATE INDEX IF NOT EXISTS jobs_abs_item ON jobs(abs_item_id);

CREATE TABLE IF NOT EXISTS events (
    job_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    time INTEGER NOT NULL,
    stage TEXT NOT NULL,
    message TEXT NOT NULL,
    file_index INTEGER NOT NULL DEFAULT 0,
    file_name TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (job_id, seq)
) WITHOUT ROWID;
`

func openStoreDB(dir string) (*sql.DB, error) {
	path := filepath.Join(dir, "transcriber.db")
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// Embedded single-process store: one connection avoids SQLITE_BUSY
	// gymnastics with little cost at our write rates.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(storeSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create store schema: %w", err)
	}
	if err := ensureInventorySchema(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create inventory schema: %w", err)
	}
	if err := ensureEbookSchema(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create ebook schema: %w", err)
	}
	if err := ensureChapterHygieneSchema(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create chapter hygiene schema: %w", err)
	}
	return db, nil
}

// jobRowData serializes the job with events stripped; events persist in their
// own table.
func jobRowData(job *Job) (string, error) {
	copy := *job
	copy.Events = nil
	data, err := json.Marshal(copy)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func absItemID(job *Job) any {
	if job.ABS == nil || job.ABS.ItemID == "" {
		return nil
	}
	return job.ABS.ItemID
}

func insertJobSQL(db *sql.DB, job *Job) error {
	data, err := jobRowData(job)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(
		`INSERT INTO jobs(id, status, created_at, abs_item_id, data) VALUES(?,?,?,?,?)`,
		job.ID, string(job.Status), job.CreatedAt.Unix(), absItemID(job), data,
	); err != nil {
		return fmt.Errorf("insert job %s: %w", job.ID, err)
	}
	if err := insertEventsTx(tx, job.ID, job.Events, 0); err != nil {
		return err
	}
	return tx.Commit()
}

// insertEventsTx appends events starting at sequence startSeq. Events are
// immutable so existing rows are simply skipped.
func insertEventsTx(tx *sql.Tx, jobID string, events []JobEvent, startSeq int) error {
	for i, event := range events {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO events(job_id, seq, time, stage, message, file_index, file_name)
			 VALUES(?,?,?,?,?,?,?)`,
			jobID, startSeq+i, event.Time.UnixNano(), event.Stage, event.Message, event.FileIndex, event.FileName,
		); err != nil {
			return fmt.Errorf("insert event for job %s: %w", jobID, err)
		}
	}
	return nil
}

func updateJobSQL(db *sql.DB, job *Job, eventsBefore int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := updateJobTx(tx, job, eventsBefore); err != nil {
		return err
	}
	return tx.Commit()
}

func updateJobTx(tx *sql.Tx, job *Job, eventsBefore int) error {
	data, err := jobRowData(job)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		`UPDATE jobs SET status=?, data=? WHERE id=?`,
		string(job.Status), data, job.ID,
	); err != nil {
		return fmt.Errorf("update job %s: %w", job.ID, err)
	}
	// Events are append-only and untrimmed, so everything at or beyond the
	// pre-mutation count is new.
	if len(job.Events) > eventsBefore {
		if err := insertEventsTx(tx, job.ID, job.Events[eventsBefore:], eventsBefore); err != nil {
			return err
		}
	}
	return nil
}

func loadEventsSQL(db *sql.DB, jobID string) ([]JobEvent, error) {
	rows, err := db.Query(
		`SELECT seq, time, stage, message, file_index, file_name FROM events WHERE job_id=? ORDER BY seq`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []JobEvent
	for rows.Next() {
		var event JobEvent
		var seq int
		var nanos int64
		if err := rows.Scan(&seq, &nanos, &event.Stage, &event.Message, &event.FileIndex, &event.FileName); err != nil {
			return nil, err
		}
		event.Time = time.Unix(0, nanos)
		events = append(events, event)
	}
	return events, rows.Err()
}

func loadJobsSQL(db *sql.DB) (map[string]*Job, error) {
	rows, err := db.Query(`SELECT id, data FROM jobs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := make(map[string]*Job)
	var ids []string
	for rows.Next() {
		var id, data string
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		var job Job
		if err := json.Unmarshal([]byte(data), &job); err != nil {
			return nil, fmt.Errorf("decode job %s from database: %w", id, err)
		}
		if job.ID != id || !validJobID(job.ID) {
			return nil, fmt.Errorf("database job has mismatched or unsafe ID %q", job.ID)
		}
		jobs[id] = &job
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		events, err := loadEventsSQL(db, id)
		if err != nil {
			return nil, err
		}
		jobs[id].Events = events
	}
	return jobs, nil
}

// migrateLegacyJSON imports job.json files from the legacy per-job directory
// layout. Artifact files are never moved or modified; already-imported jobs
// are skipped so the migration is idempotent and legacy files can remain in
// place as a debugging aid.
func migrateLegacyJSON(db *sql.DB, dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	migrated := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		if !validJobID(id) {
			continue
		}
		var exists int
		if err := db.QueryRow(`SELECT COUNT(1) FROM jobs WHERE id=?`, id).Scan(&exists); err != nil {
			return migrated, err
		}
		if exists > 0 {
			continue
		}
		jobPath := filepath.Join(dir, id, "job.json")
		data, err := os.ReadFile(jobPath)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return migrated, fmt.Errorf("read legacy %s: %w", jobPath, err)
		}
		var job Job
		if err := json.Unmarshal(data, &job); err != nil {
			return migrated, fmt.Errorf("decode legacy %s: %w", jobPath, err)
		}
		if job.ID != id || !validJobID(job.ID) {
			return migrated, fmt.Errorf("legacy job %s has mismatched or unsafe ID %q", id, job.ID)
		}
		if err := insertJobSQL(db, &job); err != nil {
			return migrated, fmt.Errorf("migrate legacy job %s: %w", id, err)
		}
		migrated++
	}
	return migrated, nil
}
