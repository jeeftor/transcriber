package lemonade

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTranscribeFileRejectsTextWithoutTimings(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"text":"words without timestamps"}`)
	}))
	defer backend.Close()
	path := filepath.Join(t.TempDir(), "input.wav")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, err := NewClient(backend.URL, "test-model", "").TranscribeFile(context.Background(), path, "input.wav", "")
	if err == nil || !strings.Contains(err.Error(), "without segment timestamps") {
		t.Fatalf("transcription error = %v", err)
	}
}

func TestMultipartBookendsProduceValidMultipartBody(t *testing.T) {
	header, trailer := multipartBookends("test-boundary", "Whisper-Large-v3-Turbo", `chapter "one".mp3`)
	body := io.MultiReader(bytes.NewReader(header), bytes.NewBufferString("audio-bytes"), bytes.NewReader(trailer))
	reader := multipart.NewReader(body, "test-boundary")

	part, err := reader.NextPart()
	if err != nil {
		t.Fatalf("first part: %v", err)
	}
	value, _ := io.ReadAll(part)
	if part.FormName() != "model" || string(value) != "Whisper-Large-v3-Turbo" {
		t.Fatalf("model part = %q %q", part.FormName(), value)
	}

	part, err = reader.NextPart()
	if err != nil {
		t.Fatalf("second part: %v", err)
	}
	value, _ = io.ReadAll(part)
	if part.FormName() != "response_format" || string(value) != "verbose_json" {
		t.Fatalf("format part = %q %q", part.FormName(), value)
	}

	part, err = reader.NextPart()
	if err != nil {
		t.Fatalf("file part: %v", err)
	}
	value, _ = io.ReadAll(part)
	if part.FormName() != "file" || part.FileName() != `chapter "one".mp3` || string(value) != "audio-bytes" {
		t.Fatalf("file part = %q %q %q", part.FormName(), part.FileName(), value)
	}
	if _, err = reader.NextPart(); err != io.EOF {
		t.Fatalf("expected EOF, got %v", err)
	}
}

func TestTranscribeFileRejectsMultipartNewlineInjection(t *testing.T) {
	client := NewClient("http://example.invalid", "model", "")
	for _, tc := range []struct {
		name        string
		model       string
		displayName string
	}{
		{name: "model", model: "model\r\ninjected", displayName: "ok.mp3"},
		{name: "filename", model: "model", displayName: "bad\nname.mp3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := client.TranscribeFile(context.Background(), "missing.mp3", tc.displayName, tc.model)
			if err == nil || !strings.Contains(err.Error(), "newline") {
				t.Fatalf("error = %v, want newline rejection", err)
			}
		})
	}
}
