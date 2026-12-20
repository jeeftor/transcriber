package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
)

func TestChapterUploadRejectsMountedReplacementBeforeRescan(t *testing.T) {
	library := t.TempDir()
	audio := filepath.Join(library, "book.mp3")
	if err := os.WriteFile(audio, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	job := Job{Files: []AudioFile{{Source: &AudioFileSource{ServerPath: audio, Ino: "original", Size: 3}}}}
	stale := &abs.LibraryItem{Media: abs.Media{AudioFiles: []abs.AudioFile{{
		LibraryFile: abs.LibraryFile{Ino: "original", Metadata: abs.FileMetadata{Path: audio, Size: 3}},
	}}}}
	api := NewServer(nil, nil, Config{ABSLibraryRoots: []string{library}})
	if err := api.validateChapterSource(job, stale); err == nil {
		t.Fatal("chapter upload accepted stale metadata after the mounted source was replaced")
	}
}

func TestCorrectionReportsCurrentPair(t *testing.T) {
	fake, store, api, _ := automationFixture(t)
	defer fake.Close()
	id, dir, err := api.manager.AllocateJob()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Add(&Job{ID: id, Status: StatusComplete, ABS: &ABSJobSource{ItemID: "item-auto"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "parts"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"transcript.json":  "{}",
		"corrections.json": `{"ebook_item_id":"old-ebook","total_replacements":4}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	api.Routes().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/jobs/"+id+"/correct", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("correction failed before checking the report: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "old-ebook") {
		t.Fatalf("correction returned an old report for a job without an active ebook pair: %s", w.Body)
	}
}

func TestChapterEndMustBeWithinDuration(t *testing.T) {
	if err := validateUploadChapters([]chapterUploadEntry{{Title: "Part 1", Start: 1, End: 999}}, 10); err == nil {
		t.Fatal("accepted a chapter ending far beyond the source audio")
	}
}

func TestArtifactLoaderUsesOnlyMergedFileParts(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "parts"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"001.json":        `{"text":"complete first file"}`,
		"001-c01.json":    `{"text":"only the first chunk"}`,
		"001-chunks.json": `{"version":1,"chunks":[]}`,
		"002.json":        `{"text":"complete second file"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "parts", name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	parts, err := readPartArtifacts(dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 || parts[0].Text != "complete first file" || parts[1].Text != "complete second file" {
		t.Fatalf("expected the two complete file transcripts, got %v", parts)
	}
}

func TestPublishRejectsChangedAudio(t *testing.T) {
	store := testStore(t)
	manager := NewManager(store, nil, 1, time.Hour, false)
	id, dir, err := manager.AllocateJob()
	if err != nil {
		t.Fatal(err)
	}
	library := t.TempDir()
	audio := filepath.Join(library, "audio.mp3")
	if err := os.WriteFile(audio, []byte("replacement audio"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files", "001.vtt"), []byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nOld audio\n"), 0600); err != nil {
		t.Fatal(err)
	}
	job := Job{ID: id, Status: StatusComplete, Files: []AudioFile{{
		Name: "audio.mp3", Status: StatusComplete, Size: 3,
		Source: &AudioFileSource{Type: "abs-file", ServerPath: audio, Size: 3},
	}}}
	api := NewServer(manager, nil, Config{ABSLibraryRoots: []string{library}})
	if _, _, err := api.publishOneFile(job, 0, []string{"vtt"}, false, false); err == nil {
		t.Fatal("sidecar published beside audio with a different size from the recorded source")
	}
}
