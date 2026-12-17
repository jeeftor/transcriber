package server

import (
	"context"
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

func TestABSImportEndToEndUsesAPIDownloadFallback(t *testing.T) {
	const audioOne = "audio one bytes"
	const audioTwo = "audio two bytes"
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/items/item-1" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "item-1", "libraryId": "lib-1", "mediaType": "book",
				"media": map[string]any{
					"metadata": map[string]any{"title": "Fixture Book", "authorName": "Fixture Author"},
					"audioFiles": []map[string]any{
						{"ino": "12", "index": 2, "duration": 10, "metadata": map[string]any{"filename": "part2.mp3", "path": "/srv/private/book/part2.mp3", "relPath": "part2.mp3", "size": len(audioTwo), "mtimeMs": 22}},
						{"ino": "11", "index": 1, "duration": 10, "metadata": map[string]any{"filename": "part1.mp3", "path": "/srv/private/book/part1.mp3", "relPath": "part1.mp3", "size": len(audioOne), "mtimeMs": 11}},
					},
				},
			})
		case r.URL.Path == "/api/items/item-1/file/11":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte(audioOne))
		case r.URL.Path == "/api/items/item-1/file/12":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte(audioTwo))
		case r.URL.Path == "/v1/audio/transcriptions":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_, header, err := r.FormFile("file")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			text := "unknown"
			if header.Filename == "part1.mp3" {
				text = "first part"
			} else if header.Filename == "part2.mp3" {
				text = "second part"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "fixture", "duration": 10, "text": text,
				"segments": []map[string]any{{"id": 0, "start": 1, "end": 3, "text": " " + text}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()

	absClient, err := abs.NewClient(backend.URL, "token")
	if err != nil {
		t.Fatalf("abs.NewClient: %v", err)
	}
	backends, err := NewBackends([]string{backend.URL}, "fixture", "")
	if err != nil {
		t.Fatalf("NewBackends: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, backends, 1, 5*time.Second, false)
	manager.SetABSClient(absClient)
	ctx, cancel := context.WithCancel(context.Background())
	manager.Start(ctx)
	defer func() {
		cancel()
		manager.Wait()
	}()

	api := httptest.NewServer(NewServer(manager, backends, Config{DefaultModel: "fixture", ABSClient: absClient}).Routes())
	defer api.Close()
	resp, err := http.Post(api.URL+"/api/abs/items/item-1/transcribe", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("POST transcribe: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST status = %s", resp.Status)
	}
	var job Job
	if err := json.NewDecoder(resp.Body).Decode(&job); err != nil {
		t.Fatalf("decode job: %v", err)
	}
	if job.ABS == nil || job.ABS.ItemID != "item-1" || len(job.Files) != 2 {
		t.Fatalf("unexpected job response: %+v", job)
	}
	if job.Files[0].Name != "part1.mp3" || job.Files[1].Name != "part2.mp3" {
		t.Fatalf("audio files not sorted by ABS index: %+v", job.Files)
	}
	encoded, _ := json.Marshal(job)
	if strings.Contains(string(encoded), "/srv/private") || strings.Contains(string(encoded), "server_path") {
		t.Fatalf("public job leaked server path: %s", encoded)
	}

	waitForJobStatus(t, store, job.ID, StatusComplete)
	complete, err := store.Get(job.ID)
	if err != nil {
		t.Fatalf("Get complete: %v", err)
	}
	if complete.Duration != 20 || complete.SegmentCount != 2 {
		t.Fatalf("unexpected complete stats: %+v", complete)
	}
	for _, file := range complete.Files {
		if file.Path == "" || !strings.HasPrefix(file.Path, store.JobDir(job.ID)) {
			t.Fatalf("file was not materialized in job store: %+v", file)
		}
	}
}

func TestDirectAudioPathMappingAndContainment(t *testing.T) {
	root := t.TempDir()
	bookDir := filepath.Join(root, "Author", "Book")
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	audioPath := filepath.Join(bookDir, "01.mp3")
	if err := os.WriteFile(audioPath, []byte("audio"), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	server := &Server{config: Config{
		ABSLibraryRoots: []string{root},
		ABSPathMappings: []config.PathMapping{{Server: "/data/audiobooks", Local: root}},
	}}
	if got := server.directAudioPath("/data/audiobooks/Author/Book/01.mp3"); got != audioPath {
		t.Fatalf("directAudioPath = %q, want %q", got, audioPath)
	}
	if got := server.directAudioPath("/data/audiobooks/../outside.mp3"); got != "" {
		t.Fatalf("traversal unexpectedly resolved: %q", got)
	}
	if got := server.directAudioPath("/data/audiobooks/missing.mp3"); got != "" {
		t.Fatalf("missing file unexpectedly resolved: %q", got)
	}

	outside := filepath.Join(t.TempDir(), "outside.mp3")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	linkPath := filepath.Join(bookDir, "linked.mp3")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	if got := server.directAudioPath("/data/audiobooks/Author/Book/linked.mp3"); got != "" {
		t.Fatalf("symlink escape unexpectedly resolved: %q", got)
	}
}

func TestABSImportFiltersExcludedAndInvalidAudioFiles(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/items/item-1" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "item-1", "libraryId": "lib-1", "mediaType": "book",
			"media": map[string]any{
				"metadata": map[string]any{"title": "Fixture Book"},
				"audioFiles": []map[string]any{
					{"ino": "99", "index": -1, "exclude": true, "metadata": map[string]any{"filename": "excluded.mp3", "path": "/srv/book/excluded.mp3"}},
					{"ino": "98", "index": 0, "invalid": true, "metadata": map[string]any{"filename": "invalid.mp3", "path": "/srv/book/invalid.mp3"}},
					{"ino": "12", "index": 2, "metadata": map[string]any{"filename": "part2.mp3", "path": "/srv/book/part2.mp3"}},
					{"ino": "11", "index": 1, "metadata": map[string]any{"filename": "part1.mp3", "path": "/srv/book/part1.mp3"}},
				},
			},
		})
	}))
	defer backend.Close()
	absClient, err := abs.NewClient(backend.URL, "token")
	if err != nil {
		t.Fatalf("abs.NewClient: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	api := httptest.NewServer(NewServer(manager, nil, Config{DefaultModel: "fixture", ABSClient: absClient}).Routes())
	defer api.Close()

	resp, err := http.Post(api.URL+"/api/abs/items/item-1/transcribe", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("POST transcribe: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST status = %s", resp.Status)
	}
	var job Job
	if err := json.NewDecoder(resp.Body).Decode(&job); err != nil {
		t.Fatalf("decode job: %v", err)
	}
	if len(job.Files) != 2 || job.Files[0].Name != "part1.mp3" || job.Files[1].Name != "part2.mp3" {
		t.Fatalf("excluded/invalid files perturbed import order: %+v", job.Files)
	}

	resp, err = http.Post(api.URL+"/api/abs/items/item-1/transcribe", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("second POST transcribe: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second import status = %s, want conflict", resp.Status)
	}
}
