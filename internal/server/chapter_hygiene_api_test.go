package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/transcribe"
)

type chapterFakeABS struct {
	server          *httptest.Server
	item            abs.LibraryItem
	updated         []abs.Chapter
	chapterPayloads []string
	scanned         bool
	matched         bool
	lookups         int
}

func newChapterFakeABS(t *testing.T) *chapterFakeABS {
	t.Helper()
	fake := &chapterFakeABS{}
	fake.item = abs.LibraryItem{
		ID: "item-1", LibraryID: "lib-1", MediaType: "book",
		Media: abs.Media{
			Metadata: abs.Metadata{Title: "Test Book", AuthorName: "Author", ASIN: "B012345678"},
			Duration: 300,
			Chapters: []abs.Chapter{
				{ID: 0, Title: "part1", Start: 0, End: 150},
				{ID: 1, Title: "part2", Start: 150, End: 300},
			},
			AudioFiles: []abs.AudioFile{
				{LibraryFile: abs.LibraryFile{Ino: "a1", Metadata: abs.FileMetadata{Filename: "part1.mp3", Size: 1, MtimeMs: 1}}, Index: 1, Duration: 150},
				{LibraryFile: abs.LibraryFile{Ino: "a2", Metadata: abs.FileMetadata{Filename: "part2.mp3", Size: 1, MtimeMs: 1}}, Index: 2, Duration: 150},
			},
		},
		LibraryFiles: []abs.LibraryFile{{Ino: "a1", Metadata: abs.FileMetadata{Filename: "part1.mp3"}}, {Ino: "a2", Metadata: abs.FileMetadata{Filename: "part2.mp3"}}},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/libraries", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"libraries": []abs.Library{{ID: "lib-1", Name: "Books", MediaType: "book"}}})
	})
	mux.HandleFunc("/api/libraries/lib-1/items", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(abs.LibraryItemsPage{Results: []abs.LibraryItem{{ID: "item-1"}}, Total: 1, Limit: 100})
	})
	mux.HandleFunc("/api/items/item-1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(fake.item)
	})
	mux.HandleFunc("/api/search/chapters", func(w http.ResponseWriter, r *http.Request) {
		fake.lookups++
		_ = json.NewEncoder(w).Encode(abs.ChapterLookup{
			ASIN: "B012345678", IsAccurate: true, RuntimeLengthMs: 300000, RuntimeLengthSec: 300,
			Chapters: []abs.LookupChapter{
				{Title: "Opening", StartOffsetMs: 0, StartOffsetSec: 0, LengthMs: 20000},
				{Title: "Chapter 1", StartOffsetMs: 20000, StartOffsetSec: 20, LengthMs: 130000},
				{Title: "Chapter 2", StartOffsetMs: 150000, StartOffsetSec: 150, LengthMs: 150000},
			},
		})
	})
	mux.HandleFunc("/api/items/item-1/chapters", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Chapters []abs.Chapter `json:"chapters"`
		}
		body, _ := io.ReadAll(r.Body)
		fake.chapterPayloads = append(fake.chapterPayloads, string(body))
		if err := json.Unmarshal(body, &payload); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		fake.updated = append([]abs.Chapter(nil), payload.Chapters...)
		fake.item.Media.Chapters = append([]abs.Chapter(nil), payload.Chapters...)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
	})
	mux.HandleFunc("/api/items/item-1/scan", func(w http.ResponseWriter, r *http.Request) {
		fake.scanned = true
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/items/item-1/match", func(w http.ResponseWriter, r *http.Request) {
		fake.matched = true
		fake.item.Media.Metadata.ASIN = "B012345678"
		_ = json.NewEncoder(w).Encode(map[string]any{"updated": true})
	})
	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func setupChapterHygieneAPI(t *testing.T, fake *chapterFakeABS) (*httptest.Server, *Store) {
	t.Helper()
	store := testStore(t)
	client, err := abs.NewClient(fake.server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	scanner := NewScanner(store.DB(), client)
	if err := scanner.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for scanner.Scanning() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	manager := NewManager(store, nil, 1, time.Hour, false)
	manager.SetABSClient(client)
	api := httptest.NewServer(NewServer(manager, nil, Config{ABSClient: client}).Routes())
	t.Cleanup(api.Close)
	return api, store
}

func TestChapterHygieneListLookupAndApply(t *testing.T) {
	fake := newChapterFakeABS(t)
	api, _ := setupChapterHygieneAPI(t, fake)

	response, err := http.Get(api.URL + "/api/abs/chapter-hygiene?filter=file")
	if err != nil {
		t.Fatal(err)
	}
	var list chapterHygieneListResponse
	if err := json.NewDecoder(response.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if len(list.Items) != 1 || list.Items[0].ChapterKind != "file" || list.Summary.File != 1 || list.Summary.LookupCandidates != 1 {
		t.Fatalf("unexpected list response: %+v", list)
	}

	request, _ := http.NewRequest(http.MethodPost, api.URL+"/api/abs/items/item-1/chapter-lookup", bytes.NewReader([]byte(`{"region":"us"}`)))
	lookupResponse, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var lookupPayload struct {
		Status string `json:"status"`
		Detail struct {
			LookupChapterCount int `json:"lookup_chapter_count"`
		} `json:"detail"`
	}
	if err := json.NewDecoder(lookupResponse.Body).Decode(&lookupPayload); err != nil {
		t.Fatal(err)
	}
	_ = lookupResponse.Body.Close()
	if lookupResponse.StatusCode != http.StatusOK || lookupPayload.Status != "found" {
		t.Fatalf("lookup response = %d body %+v", lookupResponse.StatusCode, lookupPayload)
	}
	// The nested detail shape is a full ChapterHygieneDetail; verify the cache
	// through the detail endpoint rather than relying on anonymous partial JSON.
	detailResponse, err := http.Get(api.URL + "/api/abs/items/item-1/chapter-hygiene")
	if err != nil {
		t.Fatal(err)
	}
	var detail ChapterHygieneDetail
	if err := json.NewDecoder(detailResponse.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	_ = detailResponse.Body.Close()
	if detail.Item.LookupStatus != "found" || len(detail.LookupChapters) != 3 || detail.LookupChapters[2].End != 300 {
		t.Fatalf("cached lookup detail wrong: %+v", detail)
	}

	applyResponse, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-lookup/apply", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	var applyPayload struct {
		Status   string `json:"status"`
		BackupID string `json:"backup_id"`
	}
	if err := json.NewDecoder(applyResponse.Body).Decode(&applyPayload); err != nil {
		t.Fatal(err)
	}
	_ = applyResponse.Body.Close()
	if applyResponse.StatusCode != http.StatusOK || applyPayload.Status != "applied" || applyPayload.BackupID == "" {
		body, _ := http.Get(api.URL + "/api/abs/items/item-1/chapter-hygiene")
		_ = body.Body.Close()
		t.Fatalf("apply response = %d payload %+v", applyResponse.StatusCode, applyPayload)
	}
	if len(fake.updated) != 3 || fake.updated[1].Start != 20 || fake.item.Media.Chapters[0].Title != "Opening" {
		t.Fatalf("ABS chapters not updated correctly: %+v", fake.updated)
	}
}

func TestChapterHygieneScanAndMatchActions(t *testing.T) {
	fake := newChapterFakeABS(t)
	api, _ := setupChapterHygieneAPI(t, fake)
	for _, path := range []string{"scan", "match"} {
		response, err := http.Post(api.URL+"/api/abs/items/item-1/"+path, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d", path, response.StatusCode)
		}
	}
	if !fake.scanned || !fake.matched {
		t.Fatalf("scan=%v match=%v", fake.scanned, fake.matched)
	}
}

func TestChapterValidationEndpointPersistsAndAppliesCorrections(t *testing.T) {
	fake := newChapterFakeABS(t)
	api, store := setupChapterHygieneAPI(t, fake)

	// Seed a durable completed transcription artifact for the ABS item. The
	// validation API intentionally depends on transcript evidence rather than
	// source audio, whose transient input cache may already be gone.
	job := &Job{ID: "job-validate", Name: "Oryx and Crake", Status: StatusComplete, CreatedAt: time.Now(), ABS: &ABSJobSource{ItemID: "item-1"}}
	if err := store.Add(job); err != nil {
		t.Fatal(err)
	}
	jobDir := store.JobDir(job.ID)
	if err := os.MkdirAll(jobDir, 0o755); err != nil {
		t.Fatal(err)
	}
	transcriptData, err := json.Marshal(validationTranscriptFixture())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobDir, "transcript.json"), transcriptData, 0o644); err != nil {
		t.Fatal(err)
	}

	lookupResponse, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-lookup", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = lookupResponse.Body.Close()
	if lookupResponse.StatusCode != http.StatusOK {
		t.Fatalf("lookup status = %d", lookupResponse.StatusCode)
	}

	validateResponse, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-validation", "application/json", strings.NewReader(`{"source":"auto"}`))
	if err != nil {
		t.Fatal(err)
	}
	var validatePayload struct {
		Status     string                    `json:"status"`
		Validation ChapterValidationArtifact `json:"validation"`
	}
	if err := json.NewDecoder(validateResponse.Body).Decode(&validatePayload); err != nil {
		t.Fatal(err)
	}
	_ = validateResponse.Body.Close()
	if validateResponse.StatusCode != http.StatusOK || validatePayload.Status != "corrections_suggested" {
		t.Fatalf("validation response = %d %+v", validateResponse.StatusCode, validatePayload)
	}
	if validatePayload.Validation.BaselineSource != "lookup" || validatePayload.Validation.CorrectionCount != 2 {
		t.Fatalf("unexpected validation artifact: %+v", validatePayload.Validation)
	}

	var cachedLookup string
	if err := store.DB().QueryRow(`SELECT lookup_chapters_json FROM chapter_hygiene_items WHERE item_id='item-1'`).Scan(&cachedLookup); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec(`UPDATE chapter_hygiene_items SET lookup_chapters_json='[]' WHERE item_id='item-1'`); err != nil {
		t.Fatal(err)
	}
	staleResponse, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-validation/apply", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = staleResponse.Body.Close()
	if staleResponse.StatusCode != http.StatusConflict {
		t.Fatalf("changed provider lookup should make validation application stale, status = %d", staleResponse.StatusCode)
	}
	if _, err := store.DB().Exec(`UPDATE chapter_hygiene_items SET lookup_chapters_json=? WHERE item_id='item-1'`, cachedLookup); err != nil {
		t.Fatal(err)
	}

	applyResponse, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-validation/apply", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var applyPayload struct {
		Status  string `json:"status"`
		Applied int    `json:"applied"`
	}
	if err := json.NewDecoder(applyResponse.Body).Decode(&applyPayload); err != nil {
		t.Fatal(err)
	}
	_ = applyResponse.Body.Close()
	if applyResponse.StatusCode != http.StatusOK || applyPayload.Applied != 2 {
		t.Fatalf("apply response = %d %+v", applyResponse.StatusCode, applyPayload)
	}
	if len(fake.updated) != 3 || fake.updated[1].Start != 10.5 || fake.updated[2].Start != 101.5 {
		t.Fatalf("corrected chapters wrong: %+v", fake.updated)
	}
}

func TestChapterBackupRestoreCreatesSafetyBackup(t *testing.T) {
	fake := newChapterFakeABS(t)
	api, _ := setupChapterHygieneAPI(t, fake)

	lookupResponse, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-lookup", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = lookupResponse.Body.Close()
	applyResponse, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-lookup/apply", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = applyResponse.Body.Close()
	if len(fake.item.Media.Chapters) != 3 {
		t.Fatalf("lookup apply did not update fixture: %+v", fake.item.Media.Chapters)
	}

	backupsResponse, err := http.Get(api.URL + "/api/abs/items/item-1/chapter-backups")
	if err != nil {
		t.Fatal(err)
	}
	var backupsPayload struct {
		Backups []ChapterBackup `json:"backups"`
	}
	if err := json.NewDecoder(backupsResponse.Body).Decode(&backupsPayload); err != nil {
		t.Fatal(err)
	}
	_ = backupsResponse.Body.Close()
	if len(backupsPayload.Backups) != 1 || len(backupsPayload.Backups[0].Chapters) != 2 {
		t.Fatalf("unexpected backup list: %+v", backupsPayload.Backups)
	}

	restoreResponse, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-backups/"+backupsPayload.Backups[0].ID+"/restore", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var restorePayload struct {
		Status         string `json:"status"`
		SafetyBackupID string `json:"safety_backup_id"`
	}
	if err := json.NewDecoder(restoreResponse.Body).Decode(&restorePayload); err != nil {
		t.Fatal(err)
	}
	_ = restoreResponse.Body.Close()
	if restoreResponse.StatusCode != http.StatusOK || restorePayload.Status != "restored" || restorePayload.SafetyBackupID == "" {
		t.Fatalf("restore response = %d %+v", restoreResponse.StatusCode, restorePayload)
	}
	if len(fake.item.Media.Chapters) != 2 || fake.item.Media.Chapters[0].Title != "part1" {
		t.Fatalf("restore did not reinstate original chapters: %+v", fake.item.Media.Chapters)
	}

	finalBackupsResponse, err := http.Get(api.URL + "/api/abs/items/item-1/chapter-backups")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(finalBackupsResponse.Body).Decode(&backupsPayload); err != nil {
		t.Fatal(err)
	}
	_ = finalBackupsResponse.Body.Close()
	if len(backupsPayload.Backups) != 2 || backupsPayload.Backups[0].Reason != "pre-restore safety backup" {
		t.Fatalf("expected pre-restore safety backup first: %+v", backupsPayload.Backups)
	}
}

func TestChapterBackupRestoreAllowsEmptyOriginalChapterList(t *testing.T) {
	fake := newChapterFakeABS(t)
	api, store := setupChapterHygieneAPI(t, fake)
	backupID, err := store.createChapterBackup("item-1", "empty pre-enrichment state", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-backups/"+backupID+"/restore", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || payload.Status != "restored" || len(fake.item.Media.Chapters) != 0 {
		t.Fatalf("empty restore response = %d %+v chapters %+v", response.StatusCode, payload, fake.item.Media.Chapters)
	}
	if len(fake.chapterPayloads) == 0 || !strings.Contains(fake.chapterPayloads[len(fake.chapterPayloads)-1], `"chapters":[]`) {
		t.Fatalf("empty restore did not send an explicit empty chapter array: %+v", fake.chapterPayloads)
	}
}

func TestChapterHygieneScanStaleness(t *testing.T) {
	fake := newChapterFakeABS(t)
	store := testStore(t)
	client, err := abs.NewClient(fake.server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	scanner := NewScanner(store.DB(), client)
	if err := scanner.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for scanner.Scanning() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	readStale := func(t *testing.T, interval time.Duration) (bool, string) {
		t.Helper()
		manager := NewManager(store, nil, 1, time.Hour, false)
		manager.SetABSClient(client)
		api := httptest.NewServer(NewServer(manager, nil, Config{ABSClient: client, ScanInterval: interval}).Routes())
		defer api.Close()
		response, err := http.Get(api.URL + "/api/abs/chapter-hygiene")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var list chapterHygieneListResponse
		if err := json.NewDecoder(response.Body).Decode(&list); err != nil {
			t.Fatal(err)
		}
		return list.ScanStale, list.LastScan
	}

	stale, lastScan := readStale(t, time.Nanosecond)
	if lastScan == "" {
		t.Fatal("expected last_scan to be reported after a scan")
	}
	if !stale {
		t.Fatal("scan older than the scan interval should report scan_stale")
	}
	stale, _ = readStale(t, time.Hour)
	if stale {
		t.Fatal("fresh scan must not report scan_stale")
	}
}

func TestChapterValidationUnavailableForUntimedTranscript(t *testing.T) {
	fake := newChapterFakeABS(t)
	api, store := setupChapterHygieneAPI(t, fake)

	// A completed job whose transcript carries no timing data, the shape a
	// timestamp-less backend produces.
	job := &Job{ID: "job-untimed", Name: "Untimed Book", Status: StatusComplete, CreatedAt: time.Now(), ABS: &ABSJobSource{ItemID: "item-1"}}
	if err := store.Add(job); err != nil {
		t.Fatal(err)
	}
	jobDir := store.JobDir(job.ID)
	if err := os.MkdirAll(jobDir, 0o755); err != nil {
		t.Fatal(err)
	}
	untimed, err := json.Marshal(transcribe.Transcript{Segments: []transcribe.Segment{{Start: 0, End: 0, Text: "chapter one"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobDir, "transcript.json"), untimed, 0o644); err != nil {
		t.Fatal(err)
	}

	response, err := http.Post(api.URL+"/api/abs/items/item-1/chapter-validation", "application/json", strings.NewReader(`{"source":"auto"}`))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || payload.Status != "unavailable" || payload.Error == "" {
		t.Fatalf("validation response = %d %+v", response.StatusCode, payload)
	}

	var status, summary string
	if err := store.DB().QueryRow(`SELECT validation_status, validation_summary FROM chapter_hygiene_items WHERE item_id='item-1'`).Scan(&status, &summary); err != nil {
		t.Fatal(err)
	}
	if status != "unavailable" || summary == "" {
		t.Fatalf("persisted validation state = %q %q", status, summary)
	}

	// The detail probe explains the limit before the operator clicks validate.
	detailResponse, err := http.Get(api.URL + "/api/abs/items/item-1/chapter-hygiene")
	if err != nil {
		t.Fatal(err)
	}
	var detail ChapterHygieneDetail
	if err := json.NewDecoder(detailResponse.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	_ = detailResponse.Body.Close()
	if detail.ValidationAvailable || detail.ValidationLimit == "" {
		t.Fatalf("detail probe = available:%v limit:%q", detail.ValidationAvailable, detail.ValidationLimit)
	}
}

func TestChapterHygieneNeedsValidationTracksBaselineDrift(t *testing.T) {
	fake := newChapterFakeABS(t)
	api, store := setupChapterHygieneAPI(t, fake)

	needsValidation := func() bool {
		t.Helper()
		response, err := http.Get(api.URL + "/api/abs/chapter-hygiene?filter=needs-validation")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var list chapterHygieneListResponse
		if err := json.NewDecoder(response.Body).Decode(&list); err != nil {
			t.Fatal(err)
		}
		return len(list.Items) == 1
	}

	// No completed job: never eligible regardless of validation state.
	if needsValidation() {
		t.Fatal("book without a completed transcript must not need validation")
	}

	job := &Job{ID: "job-drift", Name: "Drift Book", Status: StatusComplete, CreatedAt: time.Now(), ABS: &ABSJobSource{ItemID: "item-1"}}
	if err := store.Add(job); err != nil {
		t.Fatal(err)
	}
	if !needsValidation() {
		t.Fatal("unvalidated book with a transcript should need validation")
	}

	// A validation outcome keyed to the current baseline fingerprint clears the filter.
	var fingerprint string
	if err := store.DB().QueryRow(`SELECT chapter_fingerprint FROM chapter_hygiene_items WHERE item_id='item-1'`).Scan(&fingerprint); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec(`UPDATE chapter_hygiene_items SET validation_status='clean', validation_baseline_source='current', validation_baseline_fingerprint=? WHERE item_id='item-1'`, fingerprint); err != nil {
		t.Fatal(err)
	}
	if needsValidation() {
		t.Fatal("validation keyed to the current chapter list should not need a rerun")
	}

	// Chapters drifting afterward — an edit inside Audiobookshelf, a provider
	// apply, a restore — must surface the book again.
	if _, err := store.DB().Exec(`UPDATE chapter_hygiene_items SET chapter_fingerprint='drifted' WHERE item_id='item-1'`); err != nil {
		t.Fatal(err)
	}
	if !needsValidation() {
		t.Fatal("chapter drift after validation should need a rerun")
	}

	// Applied states are historical facts, not baseline claims: they never
	// flip back to needs-validation on their own.
	if _, err := store.DB().Exec(`UPDATE chapter_hygiene_items SET validation_status='applied' WHERE item_id='item-1'`); err != nil {
		t.Fatal(err)
	}
	if needsValidation() {
		t.Fatal("applied validation state must not need a rerun")
	}
}
