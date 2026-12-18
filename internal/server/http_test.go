package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJobSummariesPageWithoutTimelines(t *testing.T) {
	store := testStore(t)
	for i, id := range []string{"older", "newer"} {
		job := &Job{ID: id, Status: StatusQueued, CreatedAt: time.Unix(int64(i), 0)}
		appendJobEvent(job, "queued", "waiting", 0, "")
		if err := store.Add(job); err != nil {
			t.Fatal(err)
		}
	}
	routes := NewServer(NewManager(store, nil, 1, time.Minute, false), nil, Config{}).Routes()
	w := httptest.NewRecorder()
	routes.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/jobs?summary=1&limit=1&offset=1", nil))
	var response struct {
		Jobs   []jobSummary
		Total  int
		Active int
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || response.Total != 2 || response.Active != 2 || len(response.Jobs) != 1 {
		t.Fatalf("summary response = %d %s", w.Code, w.Body)
	}
	if job := response.Jobs[0]; job.ID != "older" || job.EventCount != 1 || len(job.Events) != 0 {
		t.Fatalf("unexpected job summary: %+v", job)
	}
}

func TestNaturalLessOrdersDigitRuns(t *testing.T) {
	files := []string{"part10.mp3", "part2.mp3", "part1.mp3"}
	for i := 0; i < len(files); i++ {
		for j := i + 1; j < len(files); j++ {
			if naturalLess(files[j], files[i]) {
				files[i], files[j] = files[j], files[i]
			}
		}
	}
	want := []string{"part1.mp3", "part2.mp3", "part10.mp3"}
	for i := range want {
		if files[i] != want[i] {
			t.Fatalf("sorted files = %v, want %v", files, want)
		}
	}
}

func TestSafeFilename(t *testing.T) {
	got := safeFilename(`C:\\books\\Bad/Name: Chapter 1?.mp3`)
	if got != "Name_ Chapter 1_.mp3" {
		t.Fatalf("safeFilename = %q", got)
	}
}

func TestFileAudioEndpointStreamsCompletedInputWithRanges(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	id, err := NewJobID()
	if err != nil {
		t.Fatal(err)
	}
	inputDir := filepath.Join(store.JobDir(id), "input")
	if err := os.MkdirAll(inputDir, 0o755); err != nil {
		t.Fatal(err)
	}
	audioPath := filepath.Join(inputDir, "0001-part1.mp3")
	payload := []byte("0123456789abcdef")
	if err := os.WriteFile(audioPath, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	job := &Job{ID: id, Name: "playback", Status: StatusComplete, Files: []AudioFile{{Name: "part1.mp3", Path: audioPath, Size: int64(len(payload)), Status: StatusComplete}}}
	if err := store.Add(job); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(NewServer(manager, nil, Config{}).Routes())
	defer server.Close()

	url := server.URL + "/api/jobs/" + id + "/files/1/audio"
	response, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || string(body) != string(payload) {
		t.Fatalf("GET status/body = %d %q", response.StatusCode, body)
	}
	if got := response.Header.Get("Content-Type"); got != "audio/mpeg" {
		t.Fatalf("Content-Type = %q", got)
	}

	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Range", "bytes=2-5")
	rangeResponse, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	rangeBody, err := io.ReadAll(rangeResponse.Body)
	_ = rangeResponse.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if rangeResponse.StatusCode != http.StatusPartialContent || string(rangeBody) != "2345" {
		t.Fatalf("range status/body = %d %q", rangeResponse.StatusCode, rangeBody)
	}
}

func TestFileAudioEndpointRejectsArbitraryPersistedPath(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store, nil, 1, time.Second, false)
	id, err := NewJobID()
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.mp3")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := &Job{ID: id, Name: "playback", Status: StatusComplete, Files: []AudioFile{{Name: "outside.mp3", Path: outside, Status: StatusComplete}}}
	if err := store.Add(job); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(NewServer(manager, nil, Config{}).Routes())
	defer server.Close()
	response, err := http.Get(server.URL + "/api/jobs/" + id + "/files/1/audio")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", response.StatusCode)
	}
}

func TestStaticBrandAssetsAreServedWithUsefulTypes(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(NewServer(NewManager(store, nil, 1, time.Second, false), nil, Config{}).Routes())
	defer server.Close()

	for _, tc := range []struct {
		path        string
		contentType string
	}{
		{"/favicon.svg", "image/svg+xml"},
		{"/site.webmanifest", "application/manifest+json"},
	} {
		response, err := http.Get(server.URL + tc.path)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d", tc.path, response.StatusCode)
		}
		if got := response.Header.Get("Content-Type"); !strings.Contains(got, tc.contentType) {
			t.Fatalf("%s Content-Type = %q, want %q", tc.path, got, tc.contentType)
		}
	}
}
