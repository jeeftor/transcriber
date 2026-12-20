package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return store
}

func TestRetentionSweepRemovesOnlyTransientDirs(t *testing.T) {
	store := newTestStore(t)
	old := time.Now().Add(-10 * 24 * time.Hour)

	makeJob := func(id string, status JobStatus, completed *time.Time) *Job {
		job := &Job{ID: id, Name: id, Status: status, CreatedAt: old, CompletedAt: completed}
		if err := store.Add(job); err != nil {
			t.Fatal(err)
		}
		dir := store.JobDir(id)
		for _, sub := range []string{"input", "chunks"} {
			if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, sub, "audio.wav"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "transcript.txt"), []byte("keep me"), 0o644); err != nil {
			t.Fatal(err)
		}
		return job
	}

	completeOld := makeJob("complete-old", StatusComplete, &old)
	makeJob("upload-old", StatusComplete, &old)
	if err := store.Update(completeOld.ID, func(job *Job) {
		job.Files = []AudioFile{{
			Path:   filepath.Join(store.JobDir(job.ID), "input", "audio.wav"),
			Source: &AudioFileSource{Type: "abs-file", ItemID: "book", Ino: "audio"},
		}}
	}); err != nil {
		t.Fatal(err)
	}
	recent := time.Now().Add(-time.Hour)
	makeJob("complete-recent", StatusComplete, &recent)
	makeJob("running", StatusRunning, nil)

	runRetentionSweep(store, 7, 7, 0)

	dir := store.JobDir(completeOld.ID)
	if _, err := os.Stat(filepath.Join(dir, "input")); !os.IsNotExist(err) {
		t.Error("old complete job input should be removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "chunks")); !os.IsNotExist(err) {
		t.Error("old complete job chunks should be removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "transcript.txt")); err != nil {
		t.Error("transcript must never be removed")
	}
	if _, err := os.Stat(filepath.Join(store.JobDir("upload-old"), "input", "audio.wav")); err != nil {
		t.Fatal("uploaded original must be retained", err)
	}
	stored, err := store.Get(completeOld.ID)
	if err != nil || !stored.Files[0].InputExpired {
		t.Fatal("downloaded input expiry must be visible", err)
	}

	dirRecent := store.JobDir("complete-recent")
	if _, err := os.Stat(filepath.Join(dirRecent, "input")); err != nil {
		t.Error("recent job input must be kept")
	}
	dirRunning := store.JobDir("running")
	if _, err := os.Stat(filepath.Join(dirRunning, "input")); err != nil {
		t.Error("running job input must never be touched")
	}
}

func TestRetentionSweepDisabled(t *testing.T) {
	store := newTestStore(t)
	old := time.Now().Add(-30 * 24 * time.Hour)
	job := &Job{ID: "x", Name: "x", Status: StatusComplete, CreatedAt: old, CompletedAt: &old}
	if err := store.Add(job); err != nil {
		t.Fatal(err)
	}
	dir := store.JobDir(job.ID)
	if err := os.MkdirAll(filepath.Join(dir, "input"), 0o755); err != nil {
		t.Fatal(err)
	}
	runRetentionSweep(store, 0, 0, 0)
	if _, err := os.Stat(filepath.Join(dir, "input")); err != nil {
		t.Error("zero retention config must disable cleanup entirely")
	}
}

func TestRetentionIndependentWindows(t *testing.T) {
	store := newTestStore(t)
	old := time.Now().Add(-10 * 24 * time.Hour)
	job := &Job{ID: "y", Name: "y", Status: StatusComplete, CreatedAt: old, CompletedAt: &old}
	if err := store.Add(job); err != nil {
		t.Fatal(err)
	}
	dir := store.JobDir(job.ID)
	for _, sub := range []string{"input", "chunks"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Chunks cleaned, inputs kept.
	runRetentionSweep(store, 0, 7, 0)
	if _, err := os.Stat(filepath.Join(dir, "chunks")); !os.IsNotExist(err) {
		t.Error("chunks should be removed when only chunk_keep_days is set")
	}
	if _, err := os.Stat(filepath.Join(dir, "input")); err != nil {
		t.Error("input should be kept when input_keep_days is zero")
	}
}

func backupCount(t *testing.T, store *Store, itemID string) int {
	t.Helper()
	var count int
	query := `SELECT COUNT(*) FROM chapter_backups`
	args := []any{}
	if itemID != "" {
		query += ` WHERE item_id=?`
		args = append(args, itemID)
	}
	if err := store.DB().QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestRetentionPrunesChapterBackupsPerBook(t *testing.T) {
	store := testStore(t)
	if _, err := store.DB().Exec(`INSERT INTO inventory_items(item_id, library_id, title, coverage, duration, last_scan, audio_files, complete_files, missing_vtt, missing_srt, has_ebook, auto_attempts, excluded)
		VALUES('item-keep','lib-1','Book','missing',3600,0,1,0,1,1,0,0,0)`); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 30; index++ {
		if _, err := store.createChapterBackup("item-keep", "test", nil); err != nil {
			t.Fatal(err)
		}
		// Distinct timestamps keep newest-first ordering deterministic.
		if _, err := store.DB().Exec(`UPDATE chapter_backups SET created_at=? WHERE created_at=(SELECT MAX(created_at) FROM chapter_backups)`, 1000+index); err != nil {
			t.Fatal(err)
		}
	}
	pruneChapterBackups(store, 25)
	if count := backupCount(t, store, "item-keep"); count != 25 {
		t.Fatalf("expected 25 backups after pruning, got %d", count)
	}
	// The survivors are the newest ones.
	var oldest int64
	if err := store.DB().QueryRow(`SELECT MIN(created_at) FROM chapter_backups WHERE item_id='item-keep'`).Scan(&oldest); err != nil {
		t.Fatal(err)
	}
	if oldest != 1005 {
		t.Fatalf("oldest survivor created_at = %d, want 1005", oldest)
	}
	// Zero disables pruning entirely.
	for index := 0; index < 3; index++ {
		if _, err := store.createChapterBackup("item-keep", "test", nil); err != nil {
			t.Fatal(err)
		}
	}
	pruneChapterBackups(store, 0)
	if count := backupCount(t, store, "item-keep"); count != 28 {
		t.Fatalf("zero keep must not prune, got %d", count)
	}
}

func TestRetentionPrunesOrphanedChapterBackups(t *testing.T) {
	store := testStore(t)
	if _, err := store.DB().Exec(`INSERT INTO inventory_items(item_id, library_id, title, coverage, duration, last_scan, audio_files, complete_files, missing_vtt, missing_srt, has_ebook, auto_attempts, excluded)
		VALUES('item-present','lib-1','Book','missing',3600,0,1,0,1,1,0,0,0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.createChapterBackup("item-present", "test", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.createChapterBackup("item-gone", "test", nil); err != nil {
		t.Fatal(err)
	}
	pruneChapterBackups(store, 25)
	if count := backupCount(t, store, "item-gone"); count != 0 {
		t.Fatalf("orphaned backups should be pruned, got %d", count)
	}
	if count := backupCount(t, store, "item-present"); count != 1 {
		t.Fatalf("present book backups should survive, got %d", count)
	}

	// An empty inventory means scanning has never succeeded — nothing may be
	// treated as orphaned.
	store2 := testStore(t)
	if _, err := store2.createChapterBackup("item-never-scanned", "test", nil); err != nil {
		t.Fatal(err)
	}
	pruneChapterBackups(store2, 25)
	if count := backupCount(t, store2, "item-never-scanned"); count != 1 {
		t.Fatalf("empty inventory must protect all backups, got %d", count)
	}
}
