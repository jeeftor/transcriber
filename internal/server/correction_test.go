package server

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jeeftor/transcriber/internal/transcribe"
)

func TestCompareEPUBCorrectionsCountsEachCueOnce(t *testing.T) {
	original := transcribe.Transcript{Duration: 120, Segments: []transcribe.Segment{
		{Start: 3, Text: "kivrin", Words: []transcribe.Word{{Word: "kivrin"}}},
		{Start: 53, Text: "word", Words: []transcribe.Word{{Word: "kivrin"}}},
		{Start: 112, Text: "unchanged"},
	}}
	corrected := transcribe.Transcript{Segments: []transcribe.Segment{
		{Start: 3, Text: "Kivrin", Words: []transcribe.Word{{Word: "Kivrin"}}},
		{Start: 53, Text: "word", Words: []transcribe.Word{{Word: "Kivrin"}}},
		{Start: 112, Text: "unchanged"},
	}}
	plain := compareEPUBCorrections(original, corrected, false)
	if plain.ChangedCues != 1 || plain.ChangedByTime[0] != 1 || plain.TotalCues != 3 {
		t.Fatalf("plain cue comparison = %+v", plain)
	}
	wordTimed := compareEPUBCorrections(original, corrected, true)
	if wordTimed.ChangedCues != 2 || wordTimed.ChangedByTime[0] != 1 || wordTimed.ChangedByTime[5] != 1 {
		t.Fatalf("word-timed cue comparison = %+v", wordTimed)
	}
}

// writeTestEPUB builds a minimal valid EPUB with the given body text.
func writeTestEPUB(t *testing.T, path, bodyText string) {
	t.Helper()
	files := map[string]string{
		"META-INF/container.xml": `<?xml version="1.0"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0">
  <rootfiles><rootfile full-path="content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`,
		"content.opf": `<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Test</dc:title></metadata>
  <manifest><item id="ch1" href="ch1.xhtml" media-type="application/xhtml+xml"/></manifest>
  <spine><itemref idref="ch1"/></spine>
</package>`,
		"ch1.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>` + bodyText + `</p></body></html>`,
	}
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	names := []string{"META-INF/container.xml", "content.opf", "ch1.xhtml"}
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, files[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestEbookCorrectionEndToEnd(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := map[string]any{
			"model": "fixture-model", "duration": 4,
			"text": "kivrin arrived",
			"segments": []map[string]any{
				{"id": 0, "start": 0, "end": 4, "text": " kivrin arrived"},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer backend.Close()

	backends, _ := NewBackends([]string{backend.URL}, "fixture-model", "")
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store, backends, 1, time.Minute, false)

	// Library layout: ebook file inside a mapped root.
	libDir := t.TempDir()
	ebookPath := filepath.Join(libDir, "book.epub")
	writeTestEPUB(t, ebookPath, "Kivrin walked. Kivrin talked. Kivrin listened.")
	manager.SetEbookResolver(func(serverPath string) string {
		if serverPath == "/data/books/book.epub" {
			return ebookPath
		}
		return ""
	})

	// Pairing rows: audiobook item audio-1 paired with ebook-1.
	if _, err := store.DB().Exec(`INSERT INTO ebook_items(item_id, library_id, title, author, format, server_path, last_scan)
		VALUES('ebook-1','books','Test Book','Author','epub','/data/books/book.epub',0)`); err != nil {
		t.Fatal(err)
	}
	if err := store.SetManualPair("audio-1", "ebook-1"); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	manager.Start(ctx)
	defer func() { cancel(); manager.Wait() }()

	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatal(err)
	}
	audioPath := filepath.Join(t.TempDir(), "audio.wav")
	if err := os.WriteFile(audioPath, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := &Job{
		ID: jobID, Name: "corrected book", Model: "fixture-model", Status: StatusQueued,
		CreatedAt: time.Now(),
		ABS:       &ABSJobSource{ItemID: "audio-1"},
		Files:     []AudioFile{{Name: "audio.wav", Path: audioPath, Status: StatusQueued}},
	}
	if err := manager.Submit(job); err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, store, jobID, StatusComplete)

	// Corrected artifacts exist; pristine artifacts are untouched.
	pristine, err := os.ReadFile(filepath.Join(jobDir, "transcript.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pristine), "kivrin") {
		t.Fatalf("pristine artifact mutated: %s", pristine)
	}
	corrected, err := os.ReadFile(filepath.Join(jobDir, "transcript.corrected.txt"))
	if err != nil {
		t.Fatalf("corrected artifact missing: %v", err)
	}
	if !strings.Contains(string(corrected), "Kivrin") {
		t.Fatalf("corrected text lacks correction: %q", corrected)
	}
	correctionsData, err := os.ReadFile(filepath.Join(jobDir, "corrections.json"))
	if err != nil {
		t.Fatalf("corrections.json missing: %v", err)
	}
	var artifact struct {
		TotalFixed  int `json:"total_replacements"`
		Corrections []struct {
			Before string `json:"before"`
			After  string `json:"after"`
		} `json:"corrections"`
	}
	if err := json.Unmarshal(correctionsData, &artifact); err != nil {
		t.Fatal(err)
	}
	if artifact.TotalFixed == 0 || len(artifact.Corrections) == 0 {
		t.Fatalf("no corrections recorded: %s", correctionsData)
	}
	// Per-file corrected sidecar exists for publishing preference.
	if _, err := os.Stat(filepath.Join(jobDir, "files", "001.corrected.vtt")); err != nil {
		t.Fatalf("corrected per-file sidecar missing: %v", err)
	}
	completeJob, _ := store.Get(jobID)
	if completeJob.CorrectionCount == 0 {
		t.Fatal("job correction count not recorded")
	}
	if manager.currentCorrection(ctx, completeJob) == nil {
		t.Fatal("complete correction set failed validation")
	}
	report := manager.currentCorrection(ctx, completeJob)
	if report.Comparison == nil || report.Comparison.ChangedCues != 1 {
		t.Fatalf("correction report comparison = %+v", report.Comparison)
	}
	found := false
	for _, event := range completeJob.Events {
		if event.Stage == "epub-compare" && strings.Contains(event.Message, "changed 1 of") {
			found = true
		}
	}
	if !found {
		t.Fatal("EPUB comparison missing from job activity")
	}
	if err := os.WriteFile(filepath.Join(jobDir, "files", "001.corrected.vtt"), []byte("different correction generation"), 0600); err != nil {
		t.Fatal(err)
	}
	if manager.currentCorrection(ctx, completeJob) != nil {
		t.Fatal("changed sidecar should invalidate the correction set")
	}
}
