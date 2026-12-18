package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func findTestTools(t *testing.T) *Tools {
	t.Helper()
	tools, err := FindTools("")
	if err != nil {
		t.Skipf("ffmpeg/ffprobe unavailable: %v", err)
	}
	return tools
}

// generateToneFile builds a small wav with tone-silence-tone structure:
// 2s tone, 1s silence, 2s tone, 1s silence, 2s tone.
func generateToneFile(t *testing.T, tools *Tools) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.wav")
	cmd := exec.Command(tools.FFMPEG, "-v", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono:d=1",
		"-f", "lavfi", "-i", "sine=frequency=550:duration=2",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono:d=1",
		"-f", "lavfi", "-i", "sine=frequency=660:duration=2",
		"-filter_complex", "[0][1][2][3][4]concat=n=5:v=0:a=1",
		path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate sample: %v: %s", err, out)
	}
	return path
}

func TestProbeDuration(t *testing.T) {
	tools := findTestTools(t)
	path := generateToneFile(t, tools)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	duration, err := tools.ProbeDuration(ctx, path)
	if err != nil {
		t.Fatalf("ProbeDuration: %v", err)
	}
	if duration < 7.8 || duration > 8.2 {
		t.Fatalf("duration = %v, want ~8", duration)
	}
}

func TestDetectSilences(t *testing.T) {
	tools := findTestTools(t)
	path := generateToneFile(t, tools)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var lastPosition float64
	silences, err := tools.DetectSilences(ctx, path, 0, 8, func(seconds float64) {
		if seconds <= lastPosition || seconds > 8 {
			t.Errorf("scan progress went from %.3f to %.3f seconds", lastPosition, seconds)
		}
		lastPosition = seconds
	})
	if err != nil {
		t.Fatalf("DetectSilences: %v", err)
	}
	if len(silences) < 2 {
		t.Fatalf("silence count = %d, want at least 2: %+v", len(silences), silences)
	}
	if lastPosition < 7.8 {
		t.Errorf("last scan position = %.3f, want near the end of the file", lastPosition)
	}
	// First silence should sit near 2..3 seconds in the source.
	first := silences[0]
	if first.Start < 1.7 || first.Start > 2.3 {
		t.Errorf("first silence start = %v, want ~2", first.Start)
	}
	if first.End < 2.7 || first.End > 3.3 {
		t.Errorf("first silence end = %v, want ~3", first.End)
	}
	// Windowed scan: scanning only 4..8 must find the second silence near 5..6,
	// reported in absolute source-file coordinates.
	windowed, err := tools.DetectSilences(ctx, path, 4, 8, nil)
	if err != nil {
		t.Fatalf("DetectSilences windowed: %v", err)
	}
	if len(windowed) == 0 {
		t.Fatalf("no silences in 4..8 window")
	}
	if windowed[0].Midpoint() < 4.8 || windowed[0].Midpoint() > 6.2 {
		t.Errorf("windowed silence midpoint = %v, want ~5.5 absolute", windowed[0].Midpoint())
	}
}

func TestExtractChunk(t *testing.T) {
	tools := findTestTools(t)
	path := generateToneFile(t, tools)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dst := filepath.Join(t.TempDir(), "chunk.wav")
	if err := tools.ExtractChunk(ctx, path, dst, 3, 5); err != nil {
		t.Fatalf("ExtractChunk: %v", err)
	}
	stat, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stat chunk: %v", err)
	}
	if stat.Size() == 0 {
		t.Fatal("chunk is empty")
	}
	duration, err := tools.ProbeDuration(ctx, dst)
	if err != nil {
		t.Fatalf("ProbeDuration chunk: %v", err)
	}
	if duration < 1.8 || duration > 2.2 {
		t.Fatalf("chunk duration = %v, want ~2", duration)
	}
}
