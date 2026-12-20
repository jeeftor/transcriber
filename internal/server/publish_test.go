package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/config"
)

func TestPublishJobPreflightFailureWritesNothingAndRedactsPaths(t *testing.T) {
	libraryRoot := t.TempDir()
	bookDir := filepath.Join(libraryRoot, "Author", "Book")
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir book: %v", err)
	}
	audioPath := filepath.Join(bookDir, "01.mp3")
	if err := os.WriteFile(audioPath, []byte("audio"), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	scanCount := 0
	absServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/items/item-1/scan" && r.Method == http.MethodPost {
			scanCount++
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer absServer.Close()
	absClient, err := abs.NewClient(absServer.URL, "token")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatalf("AllocateJob: %v", err)
	}
	serverPath := "/data/audiobooks/Author/Book/01.mp3"
	if err := store.Add(&Job{
		ID: jobID, Name: "Fixture", Model: "fixture", Status: StatusComplete, CreatedAt: time.Now(),
		ABS:   &ABSJobSource{ItemID: "item-1", LibraryID: "lib-1"},
		Files: []AudioFile{{Name: "01.mp3", Status: StatusComplete, Source: &AudioFileSource{Type: "abs-file", ItemID: "item-1", Ino: "11", ServerPath: serverPath}}},
	}); err != nil {
		t.Fatalf("Add job: %v", err)
	}
	artifactsDir := filepath.Join(jobDir, "files")
	if err := os.MkdirAll(artifactsDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(artifactsDir, "001.vtt"), []byte("WEBVTT\n"), 0o644); err != nil {
		t.Fatalf("write vtt artifact: %v", err)
	}
	// Deliberately omit 001.srt. Preflight validation must discover this
	// before either sidecar is written.
	api := httptest.NewServer(NewServer(manager, nil, Config{
		ABSClient:       absClient,
		ABSLibraryRoots: []string{libraryRoot},
		ABSPathMappings: []config.PathMapping{{Server: "/data/audiobooks", Local: libraryRoot}},
	}).Routes())
	defer api.Close()

	resp, err := http.Post(api.URL+"/api/jobs/"+jobID+"/publish", "application/json", strings.NewReader(`{"overwrite":true}`))
	if err != nil {
		t.Fatalf("publish request: %v", err)
	}
	defer resp.Body.Close()
	var publish publishResponse
	if err := json.NewDecoder(resp.Body).Decode(&publish); err != nil {
		t.Fatalf("decode publish response: %v", err)
	}
	if publish.Status != "failed" || len(publish.Files) != 1 || publish.Files[0].Status != "failed" || publish.Files[0].Partial {
		t.Fatalf("unexpected preflight failure response: %+v", publish)
	}
	if len(publish.Files[0].Formats) != 0 {
		t.Fatalf("preflight failure incorrectly recorded writes: %+v", publish.Files[0])
	}
	if publish.ScanTriggered || scanCount != 0 {
		t.Fatalf("preflight failure should not trigger scan: response=%+v count=%d", publish, scanCount)
	}
	if _, err := os.Stat(filepath.Join(bookDir, "01.vtt")); !os.IsNotExist(err) {
		t.Fatalf("vtt unexpectedly written despite preflight failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bookDir, "01.srt")); !os.IsNotExist(err) {
		t.Fatalf("srt unexpectedly exists: %v", err)
	}
	for _, leaked := range []string{jobDir, store.Dir(), libraryRoot} {
		if strings.Contains(publish.Files[0].Error, leaked) {
			t.Fatalf("publish error leaked local path %q: %q", leaked, publish.Files[0].Error)
		}
	}
	stored, err := store.Get(jobID)
	if err != nil {
		t.Fatalf("Get job: %v", err)
	}
	if stored.Files[0].PublishStatus != "failed" || len(stored.Files[0].PublishedFormats) != 0 || strings.Contains(stored.Files[0].PublishError, jobDir) {
		t.Fatalf("preflight failure state not persisted accurately/safely: %+v", stored.Files[0])
	}
}

func TestPublishJobReportsPartialAcrossFilesAndScans(t *testing.T) {
	libraryRoot := t.TempDir()
	bookDir := filepath.Join(libraryRoot, "Book")
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir book: %v", err)
	}
	for _, name := range []string{"01.mp3", "02.mp3"} {
		if err := os.WriteFile(filepath.Join(bookDir, name), []byte("audio"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	scanCount := 0
	absServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/items/item-1/scan" && r.Method == http.MethodPost {
			scanCount++
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer absServer.Close()
	absClient, err := abs.NewClient(absServer.URL, "token")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatalf("AllocateJob: %v", err)
	}
	files := make([]AudioFile, 0, 2)
	for index, name := range []string{"01.mp3", "02.mp3"} {
		files = append(files, AudioFile{
			Name: name, Status: StatusComplete,
			Source: &AudioFileSource{Type: "abs-file", ItemID: "item-1", Ino: []string{"11", "12"}[index], ServerPath: "/data/audiobooks/Book/" + name},
		})
	}
	if err := store.Add(&Job{
		ID: jobID, Name: "Fixture", Status: StatusComplete, CreatedAt: time.Now(),
		ABS: &ABSJobSource{ItemID: "item-1", LibraryID: "lib-1"}, Files: files,
	}); err != nil {
		t.Fatalf("Add job: %v", err)
	}
	artifactsDir := filepath.Join(jobDir, "files")
	if err := os.MkdirAll(artifactsDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	for _, artifact := range []string{"001.vtt", "001.srt", "002.vtt"} {
		if err := os.WriteFile(filepath.Join(artifactsDir, artifact), []byte("artifact"), 0o644); err != nil {
			t.Fatalf("write artifact %s: %v", artifact, err)
		}
	}
	// 002.srt is missing, so file two fails in preflight after file one has
	// legitimately published. That is an operation-level partial result.
	api := httptest.NewServer(NewServer(manager, nil, Config{
		ABSClient:       absClient,
		ABSLibraryRoots: []string{libraryRoot},
		ABSPathMappings: []config.PathMapping{{Server: "/data/audiobooks", Local: libraryRoot}},
	}).Routes())
	defer api.Close()

	resp, err := http.Post(api.URL+"/api/jobs/"+jobID+"/publish", "application/json", strings.NewReader(`{"overwrite":true}`))
	if err != nil {
		t.Fatalf("publish request: %v", err)
	}
	defer resp.Body.Close()
	var publish publishResponse
	if err := json.NewDecoder(resp.Body).Decode(&publish); err != nil {
		t.Fatalf("decode publish response: %v", err)
	}
	if publish.Status != "partial" || len(publish.Files) != 2 || publish.Files[0].Status != "published" || publish.Files[1].Status != "failed" {
		t.Fatalf("unexpected multi-file partial response: %+v", publish)
	}
	if !publish.ScanTriggered || scanCount != 1 {
		t.Fatalf("successful file should trigger one scan despite later failure: %+v count=%d", publish, scanCount)
	}
	for _, sidecar := range []string{"01.vtt", "01.srt"} {
		if _, err := os.Stat(filepath.Join(bookDir, sidecar)); err != nil {
			t.Fatalf("first-file sidecar %s missing: %v", sidecar, err)
		}
	}
	if _, err := os.Stat(filepath.Join(bookDir, "02.vtt")); !os.IsNotExist(err) {
		t.Fatalf("second-file vtt written despite preflight failure: %v", err)
	}
}

func TestPublishReportsStatePersistenceFailureWithoutExposingPaths(t *testing.T) {
	libraryRoot := t.TempDir()
	audioPath := filepath.Join(libraryRoot, "01.mp3")
	if err := os.WriteFile(audioPath, []byte("audio"), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	absServer := httptest.NewServer(http.NotFoundHandler())
	defer absServer.Close()
	absClient, err := abs.NewClient(absServer.URL, "token")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatalf("AllocateJob: %v", err)
	}
	if err := store.Add(&Job{
		ID: jobID, Name: "Fixture", Status: StatusComplete, CreatedAt: time.Now(),
		ABS: &ABSJobSource{ItemID: "item-1", LibraryID: "lib-1"},
		Files: []AudioFile{{
			Name: "01.mp3", Status: StatusComplete,
			Source: &AudioFileSource{Type: "abs-file", ItemID: "item-1", Ino: "11", ServerPath: "/data/audiobooks/01.mp3"},
		}},
	}); err != nil {
		t.Fatalf("Add job: %v", err)
	}
	artifactsDir := filepath.Join(jobDir, "files")
	if err := os.MkdirAll(artifactsDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	for _, format := range []string{"vtt", "srt"} {
		if err := os.WriteFile(filepath.Join(artifactsDir, "001."+format), []byte("artifact"), 0o644); err != nil {
			t.Fatalf("write artifact: %v", err)
		}
	}
	// Make the next job persistence operation fail while leaving the
	// transcript artifacts readable. Closing the store database exercises the
	// publish-state error path against the SQLite backend.
	if err := store.db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	api := httptest.NewServer(NewServer(manager, nil, Config{
		ABSClient:       absClient,
		ABSLibraryRoots: []string{libraryRoot},
		ABSPathMappings: []config.PathMapping{{Server: "/data/audiobooks", Local: libraryRoot}},
	}).Routes())
	defer api.Close()
	resp, err := http.Post(api.URL+"/api/jobs/"+jobID+"/publish", "application/json", strings.NewReader(`{"scan":false}`))
	if err != nil {
		t.Fatalf("publish request: %v", err)
	}
	defer resp.Body.Close()
	var publish publishResponse
	if err := json.NewDecoder(resp.Body).Decode(&publish); err != nil {
		t.Fatalf("decode publish response: %v", err)
	}
	if publish.Status != "complete" || publish.StateError == "" {
		t.Fatalf("publish persistence failure not reported separately: %+v", publish)
	}
	if strings.Contains(publish.StateError, store.Dir()) {
		t.Fatalf("state error leaked job store path: %q", publish.StateError)
	}
	stored, err := store.Get(jobID)
	if err != nil {
		t.Fatalf("Get job: %v", err)
	}
	if stored.Files[0].PublishStatus != "" {
		t.Fatalf("unpersisted publish state unexpectedly visible: %+v", stored.Files[0])
	}
}

func TestPublishNonOverwriteDoesNotReplaceDanglingSymlink(t *testing.T) {
	libraryRoot := t.TempDir()
	audioPath := filepath.Join(libraryRoot, "01.mp3")
	if err := os.WriteFile(audioPath, []byte("audio"), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	if err := os.Symlink(filepath.Join(libraryRoot, "missing-target.vtt"), filepath.Join(libraryRoot, "01.vtt")); err != nil {
		t.Fatalf("create dangling symlink: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatalf("AllocateJob: %v", err)
	}
	serverPath := "/data/audiobooks/01.mp3"
	if err := store.Add(&Job{
		ID: jobID, Name: "Fixture", Status: StatusComplete, CreatedAt: time.Now(),
		ABS:   &ABSJobSource{ItemID: "item-1", LibraryID: "lib-1"},
		Files: []AudioFile{{Name: "01.mp3", Status: StatusComplete, Source: &AudioFileSource{Type: "abs-file", ItemID: "item-1", Ino: "11", ServerPath: serverPath}}},
	}); err != nil {
		t.Fatalf("Add job: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(jobDir, "files"), 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	// The existing symlink must be skipped before the artifact is read; no
	// artifact is required when overwrite=false decides there is nothing to do.
	absServer := httptest.NewServer(http.NotFoundHandler())
	defer absServer.Close()
	absClient, err := abs.NewClient(absServer.URL, "token")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	api := httptest.NewServer(NewServer(manager, nil, Config{
		ABSClient:       absClient,
		ABSLibraryRoots: []string{libraryRoot},
		ABSPathMappings: []config.PathMapping{{Server: "/data/audiobooks", Local: libraryRoot}},
	}).Routes())
	defer api.Close()

	resp, err := http.Post(api.URL+"/api/jobs/"+jobID+"/publish", "application/json", strings.NewReader(`{"formats":["vtt"],"overwrite":false,"scan":false}`))
	if err != nil {
		t.Fatalf("publish request: %v", err)
	}
	defer resp.Body.Close()
	var publish publishResponse
	if err := json.NewDecoder(resp.Body).Decode(&publish); err != nil {
		t.Fatalf("decode publish response: %v", err)
	}
	if len(publish.Files) != 1 || publish.Files[0].Status != "skipped" {
		t.Fatalf("dangling symlink was not treated as an existing sidecar: %+v", publish)
	}
	if info, err := os.Lstat(filepath.Join(libraryRoot, "01.vtt")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("dangling symlink was replaced despite overwrite=false: info=%v err=%v", info, err)
	}
}

func TestPublishJobWritesExactSidecarsAndScansItem(t *testing.T) {
	libraryRoot := t.TempDir()
	bookDir := filepath.Join(libraryRoot, "Author", "Book")
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir book: %v", err)
	}
	audioPath := filepath.Join(bookDir, "01 - Chapter.mp3")
	audioBytes := []byte("original audio must not change")
	if err := os.WriteFile(audioPath, audioBytes, 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}

	scanCount := 0
	absServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/items/item-1/scan" && r.Method == http.MethodPost {
			scanCount++
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer absServer.Close()
	absClient, err := abs.NewClient(absServer.URL, "token")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatalf("AllocateJob: %v", err)
	}
	serverPath := "/data/audiobooks/Author/Book/01 - Chapter.mp3"
	job := &Job{
		ID: jobID, Name: "Fixture", Model: "fixture", Status: StatusComplete, CreatedAt: time.Now(),
		ABS: &ABSJobSource{ItemID: "item-1", LibraryID: "lib-1", Title: "Fixture"},
		Files: []AudioFile{{
			Name: "01 - Chapter.mp3", Status: StatusComplete,
			Source: &AudioFileSource{Type: "abs-file", ItemID: "item-1", Ino: "11", ServerPath: serverPath, RelPath: "01 - Chapter.mp3"},
		}},
	}
	if err := store.Add(job); err != nil {
		t.Fatalf("Add job: %v", err)
	}
	artifactsDir := filepath.Join(jobDir, "files")
	if err := os.MkdirAll(artifactsDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	vtt := "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nhello\n\n"
	srt := "1\n00:00:01,000 --> 00:00:02,000\nhello\n\n"
	if err := os.WriteFile(filepath.Join(artifactsDir, "001.vtt"), []byte(vtt), 0o644); err != nil {
		t.Fatalf("write vtt artifact: %v", err)
	}
	if err := os.WriteFile(filepath.Join(artifactsDir, "001.srt"), []byte(srt), 0o644); err != nil {
		t.Fatalf("write srt artifact: %v", err)
	}

	api := httptest.NewServer(NewServer(manager, nil, Config{
		ABSClient:       absClient,
		ABSLibraryRoots: []string{libraryRoot},
		ABSPathMappings: []config.PathMapping{{Server: "/data/audiobooks", Local: libraryRoot}},
	}).Routes())
	defer api.Close()

	resp, err := http.Post(api.URL+"/api/jobs/"+jobID+"/publish", "application/json", strings.NewReader(`{"formats":["vtt","srt"],"overwrite":true}`))
	if err != nil {
		t.Fatalf("publish request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("publish status = %s", resp.Status)
	}
	var publish publishResponse
	if err := json.NewDecoder(resp.Body).Decode(&publish); err != nil {
		t.Fatalf("decode publish response: %v", err)
	}
	if !publish.ScanTriggered || len(publish.Files) != 1 || publish.Files[0].Status != "published" {
		t.Fatalf("unexpected publish response: %+v", publish)
	}

	for format, want := range map[string]string{"vtt": vtt, "srt": srt} {
		path := filepath.Join(bookDir, "01 - Chapter."+format)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read published %s: %v", format, err)
		}
		if string(data) != want {
			t.Fatalf("published %s mismatch: %q", format, data)
		}
	}
	if scanCount != 1 {
		t.Fatalf("scan count = %d, want 1", scanCount)
	}
	currentAudio, err := os.ReadFile(audioPath)
	if err != nil || string(currentAudio) != string(audioBytes) {
		t.Fatalf("audio file changed: %v %q", err, currentAudio)
	}

	stored, err := store.Get(jobID)
	if err != nil {
		t.Fatalf("Get job: %v", err)
	}
	if stored.Files[0].PublishStatus != "published" || stored.Files[0].PublishedAt == nil || len(stored.Files[0].PublishedFormats) != 2 {
		t.Fatalf("publish state not recorded: %+v", stored.Files[0])
	}

	// A second non-overwrite publish must not replace existing sidecars or scan again.
	resp, err = http.Post(api.URL+"/api/jobs/"+jobID+"/publish", "application/json", strings.NewReader(`{"overwrite":false}`))
	if err != nil {
		t.Fatalf("second publish request: %v", err)
	}
	defer resp.Body.Close()
	var second publishResponse
	if err := json.NewDecoder(resp.Body).Decode(&second); err != nil {
		t.Fatalf("decode second response: %v", err)
	}
	if len(second.Files) != 1 || second.Files[0].Status != "skipped" || second.ScanTriggered {
		t.Fatalf("unexpected non-overwrite response: %+v", second)
	}
	if scanCount != 1 {
		t.Fatalf("scan count after skipped publish = %d, want 1", scanCount)
	}
}

func TestPublishStalenessTracksArtifactContent(t *testing.T) {
	libraryRoot := t.TempDir()
	bookDir := filepath.Join(libraryRoot, "Author", "Book")
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir book: %v", err)
	}
	audioPath := filepath.Join(bookDir, "01.mp3")
	if err := os.WriteFile(audioPath, []byte("audio bytes"), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	absServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/items/item-1/scan" && r.Method == http.MethodPost {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer absServer.Close()
	absClient, err := abs.NewClient(absServer.URL, "token")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	jobID, jobDir, err := manager.AllocateJob()
	if err != nil {
		t.Fatalf("AllocateJob: %v", err)
	}
	serverPath := "/data/audiobooks/Author/Book/01.mp3"
	if err := store.Add(&Job{
		ID: jobID, Name: "Fixture", Model: "fixture", Status: StatusComplete, CreatedAt: time.Now(),
		ABS:   &ABSJobSource{ItemID: "item-1", LibraryID: "lib-1"},
		Files: []AudioFile{{Name: "01.mp3", Status: StatusComplete, Source: &AudioFileSource{Type: "abs-file", ItemID: "item-1", Ino: "11", ServerPath: serverPath}}},
	}); err != nil {
		t.Fatalf("Add job: %v", err)
	}
	artifactsDir := filepath.Join(jobDir, "files")
	if err := os.MkdirAll(artifactsDir, 0o755); err != nil {
		t.Fatalf("mkdir artifacts: %v", err)
	}
	vtt := "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nhello\n\n"
	srt := "1\n00:00:01,000 --> 00:00:02,000\nhello\n\n"
	for name, data := range map[string]string{"001.vtt": vtt, "001.srt": srt} {
		if err := os.WriteFile(filepath.Join(artifactsDir, name), []byte(data), 0o644); err != nil {
			t.Fatalf("write artifact %s: %v", name, err)
		}
	}
	api := httptest.NewServer(NewServer(manager, nil, Config{
		ABSClient:       absClient,
		ABSLibraryRoots: []string{libraryRoot},
		ABSPathMappings: []config.PathMapping{{Server: "/data/audiobooks", Local: libraryRoot}},
	}).Routes())
	defer api.Close()

	resp, err := http.Post(api.URL+"/api/jobs/"+jobID+"/publish", "application/json", strings.NewReader(`{"overwrite":true}`))
	if err != nil {
		t.Fatalf("publish request: %v", err)
	}
	resp.Body.Close()

	stale := func() bool {
		t.Helper()
		resp, err := http.Get(api.URL + "/api/jobs/" + jobID)
		if err != nil {
			t.Fatalf("get job: %v", err)
		}
		defer resp.Body.Close()
		var detail Job
		if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
			t.Fatalf("decode job: %v", err)
		}
		if len(detail.Files) != 1 {
			t.Fatalf("detail files = %+v", detail.Files)
		}
		return detail.Files[0].PublishStale
	}

	stored, err := store.Get(jobID)
	if err != nil {
		t.Fatalf("Get job: %v", err)
	}
	if stored.Files[0].PublishedSHA == "" {
		t.Fatalf("publish did not record the artifact fingerprint: %+v", stored.Files[0])
	}
	if stale() {
		t.Fatal("fresh publish incorrectly flagged stale")
	}

	// A retranscription rewriting the artifacts with different content after
	// the publish must flag the library sidecars as stale.
	if err := os.WriteFile(filepath.Join(artifactsDir, "001.vtt"), []byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nhello corrected world\n\n"), 0o644); err != nil {
		t.Fatalf("rewrite vtt: %v", err)
	}
	completedAt := time.Now().Add(time.Second)
	if err := store.Update(jobID, func(j *Job) { j.CompletedAt = &completedAt }); err != nil {
		t.Fatalf("update completion: %v", err)
	}
	if !stale() {
		t.Fatal("rewritten artifact after publish was not flagged stale")
	}

	// A byte-identical rebuild must not flag: timestamps alone are not proof
	// the library content diverged.
	if err := os.WriteFile(filepath.Join(artifactsDir, "001.vtt"), []byte(vtt), 0o644); err != nil {
		t.Fatalf("restore vtt: %v", err)
	}
	if stale() {
		t.Fatal("byte-identical artifact rebuild incorrectly flagged stale")
	}
}
