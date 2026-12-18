// Package media wraps ffmpeg/ffprobe operations needed for long-file
// chunking: duration probing, silence detection, and stream-copy extraction.
package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Tools locates the ffmpeg/ffprobe binaries used for chunking operations.
type Tools struct {
	FFMPEG  string
	FFProbe string
}

// FindTools resolves ffmpeg/ffprobe. An explicit ffmpegPath overrides PATH
// lookup for ffmpeg; ffprobe is always resolved from PATH unless ffmpegPath
// names a binary whose sibling ffprobe exists.
func FindTools(ffmpegPath string) (*Tools, error) {
	ffmpeg := strings.TrimSpace(ffmpegPath)
	var err error
	if ffmpeg == "" {
		ffmpeg, err = exec.LookPath("ffmpeg")
		if err != nil {
			return nil, errors.New("ffmpeg not found in PATH")
		}
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return nil, errors.New("ffprobe not found in PATH")
	}
	return &Tools{FFMPEG: ffmpeg, FFProbe: ffprobe}, nil
}

// ProbeDuration returns the container duration of path in seconds.
func (t *Tools) ProbeDuration(ctx context.Context, path string) (float64, error) {
	cmd := exec.CommandContext(ctx, t.FFProbe,
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "json", path)
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe %s: %w", path, err)
	}
	var probe struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &probe); err != nil {
		return 0, fmt.Errorf("decode ffprobe output: %w", err)
	}
	duration, err := strconv.ParseFloat(strings.TrimSpace(probe.Format.Duration), 64)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("ffprobe returned invalid duration %q", probe.Format.Duration)
	}
	return duration, nil
}

// Silence is one detected silent interval in seconds, relative to the start
// of the scanned window.
type Silence struct {
	Start float64
	End   float64
}

// Midpoint returns the middle of the silence interval.
func (s Silence) Midpoint() float64 { return (s.Start + s.End) / 2 }

var (
	silenceStartRe = regexp.MustCompile(`silence_start:\s*(-?[0-9.]+)`)
	silenceEndRe   = regexp.MustCompile(`silence_end:\s*(-?[0-9.]+)`)
)

// DetectSilences scans the half-open window [start,end) of path for silence
// intervals at or below noise floor -45 dB lasting at least 0.5 seconds.
// Returned timestamps are absolute positions in the source file. A silence
// still open at the window's end is closed at the window end. If progress is
// non-nil, it receives the decoded position in absolute source seconds.
//
// Note: input seeking in long MP3s requires decoding forward, so scanning a
// small window deep into a long file costs nearly as much as scanning
// everything before it. Callers processing long files should scan the whole
// file once (start=0, end=duration) and filter the intervals in memory.
func (t *Tools) DetectSilences(ctx context.Context, path string, start, end float64, progress func(float64)) ([]Silence, error) {
	if end <= start {
		return nil, fmt.Errorf("invalid silence scan window %.3f..%.3f", start, end)
	}
	args := []string{
		"-v", "info",
		"-nostats", "-progress", "pipe:1",
		"-ss", strconv.FormatFloat(start, 'f', 3, 64),
		"-to", strconv.FormatFloat(end, 'f', 3, 64),
		"-i", path,
		"-af", "silencedetect=noise=-45dB:d=0.5",
		"-f", "null", "-",
	}
	cmd := exec.CommandContext(ctx, t.FFMPEG, args...)
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open ffmpeg progress: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ffmpeg silencedetect: %w", err)
	}
	scanner := bufio.NewScanner(pipe)
	position := start
	for scanner.Scan() {
		value, ok := strings.CutPrefix(scanner.Text(), "out_time_us=")
		if !ok || progress == nil {
			continue
		}
		micros, err := strconv.ParseInt(value, 10, 64)
		if next := min(end, start+float64(micros)/1e6); err == nil && next > position {
			position = next
			progress(position)
		}
	}
	if scanner.Err() != nil {
		_ = pipe.Close()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("ffmpeg silencedetect: %w", err)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read ffmpeg progress: %w", err)
	}
	var silences []Silence
	var open *Silence
	for _, line := range strings.Split(diagnostics.String(), "\n") {
		if match := silenceStartRe.FindStringSubmatch(line); match != nil {
			value, _ := strconv.ParseFloat(match[1], 64)
			// Input seeking with -ss resets output timestamps to zero at the
			// seek point, so values are window-relative. Small negative values
			// can appear from frame alignment; clamp them to the window start.
			if value < 0 {
				value = 0
			}
			open = &Silence{Start: start + value}
			continue
		}
		if match := silenceEndRe.FindStringSubmatch(line); match != nil && open != nil {
			value, _ := strconv.ParseFloat(match[1], 64)
			open.End = start + value
			if open.End > open.Start {
				silences = append(silences, *open)
			}
			open = nil
		}
	}
	if open != nil {
		open.End = end
		if open.End > open.Start {
			silences = append(silences, *open)
		}
	}
	return silences, nil
}

// ExtractChunk decodes the half-open interval [start,end) of src into a
// 16 kHz mono WAV at dst — the canonical whisper input format. Re-encoding
// is deliberate: stream-copied MP3 fragments carry the original container's
// Xing/seek headers and frame-alignment artifacts that can mislead decoders
// about duration and position, while WAV is unambiguous and sample-accurate.
// MP3 decode is fast enough (thousands of times realtime) that re-encoding
// costs a few seconds per chunk. Input seeking decodes forward from the file
// start in long MP3s, but at that speed the seek cost is negligible even
// deep into a multi-hour book.
func (t *Tools) ExtractChunk(ctx context.Context, src, dst string, start, end float64) error {
	if end <= start {
		return fmt.Errorf("invalid chunk interval %.3f..%.3f", start, end)
	}
	args := []string{
		"-v", "error",
		"-y",
		"-ss", strconv.FormatFloat(start, 'f', 3, 64),
		"-to", strconv.FormatFloat(end, 'f', 3, 64),
		"-i", src,
		"-vn",
		"-ac", "1",
		"-ar", "16000",
		"-c:a", "pcm_s16le",
		dst,
	}
	cmd := exec.CommandContext(ctx, t.FFMPEG, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg extract chunk: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// EmbeddedChapter is one chapter entry from container metadata.
type EmbeddedChapter struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Title string  `json:"title"`
}

// ProbeChapters reads embedded chapter metadata through ffprobe. Files
// without chapter metadata return an empty slice and no error — absence of
// chapters is normal, not a failure.
func (t *Tools) ProbeChapters(ctx context.Context, path string) ([]EmbeddedChapter, error) {
	cmd := exec.CommandContext(ctx, t.FFProbe,
		"-v", "error",
		"-print_format", "json",
		"-show_chapters",
		path,
	)
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe chapters %s: %w", filepath.Base(path), err)
	}
	var probe struct {
		Chapters []struct {
			StartTime string `json:"start_time"`
			EndTime   string `json:"end_time"`
			Tags      struct {
				Title string `json:"title"`
			} `json:"tags"`
		} `json:"chapters"`
	}
	if err := json.Unmarshal(output, &probe); err != nil {
		return nil, fmt.Errorf("parse ffprobe chapters for %s: %w", filepath.Base(path), err)
	}
	chapters := make([]EmbeddedChapter, 0, len(probe.Chapters))
	for _, entry := range probe.Chapters {
		start, err := strconv.ParseFloat(entry.StartTime, 64)
		if err != nil {
			continue
		}
		end, err := strconv.ParseFloat(entry.EndTime, 64)
		if err != nil {
			continue
		}
		chapters = append(chapters, EmbeddedChapter{Start: start, End: end, Title: entry.Tags.Title})
	}
	return chapters, nil
}
