// Package benchmark provides environment-neutral transcription benchmark
// result aggregation and rendering helpers.
package benchmark

import (
	"fmt"
	"io"
	"math"
	"sort"
	"time"
)

// Sample is one measured transcription run.
type Sample struct {
	Run                int           `json:"run"`
	Backend            string        `json:"backend"`
	Model              string        `json:"model"`
	AudioPath          string        `json:"audio_path"`
	AudioBytes         int64         `json:"audio_bytes"`
	AudioDuration      float64       `json:"audio_duration_seconds"`
	WallTime           time.Duration `json:"-"`
	WallTimeSeconds    float64       `json:"wall_time_seconds"`
	RealtimeFactor     float64       `json:"realtime_factor,omitempty"`
	Success            bool          `json:"success"`
	Error              string        `json:"error,omitempty"`
	TranscriptChars    int           `json:"transcript_chars,omitempty"`
	TranscriptSegments int           `json:"transcript_segments,omitempty"`
	WordErrorRate      float64       `json:"word_error_rate,omitempty"`
	WordErrorMeasured  bool          `json:"-"`
}

// Summary aggregates successful and failed samples.
type Summary struct {
	Runs                 int     `json:"runs"`
	Successes            int     `json:"successes"`
	Failures             int     `json:"failures"`
	MeanWallSeconds      float64 `json:"mean_wall_seconds,omitempty"`
	MinWallSeconds       float64 `json:"min_wall_seconds,omitempty"`
	MaxWallSeconds       float64 `json:"max_wall_seconds,omitempty"`
	MeanRealtimeFactor   float64 `json:"mean_realtime_factor,omitempty"`
	MedianRealtimeFactor float64 `json:"median_realtime_factor,omitempty"`
	MeanWordErrorRate    float64 `json:"mean_word_error_rate,omitempty"`
}

// Aggregate summarizes samples. Failed runs count in reliability but do not
// distort throughput statistics.
func Aggregate(samples []Sample) Summary {
	summary := Summary{Runs: len(samples)}
	var wallTotal, factorTotal, werTotal float64
	var werCount int
	factors := make([]float64, 0, len(samples))
	for index, sample := range samples {
		if !sample.Success {
			summary.Failures++
			continue
		}
		summary.Successes++
		wallTotal += sample.WallTimeSeconds
		if index == 0 || sample.WallTimeSeconds < summary.MinWallSeconds || summary.MinWallSeconds == 0 {
			summary.MinWallSeconds = sample.WallTimeSeconds
		}
		if sample.WallTimeSeconds > summary.MaxWallSeconds {
			summary.MaxWallSeconds = sample.WallTimeSeconds
		}
		if sample.RealtimeFactor > 0 {
			factorTotal += sample.RealtimeFactor
			factors = append(factors, sample.RealtimeFactor)
		}
		if sample.WordErrorMeasured {
			werTotal += sample.WordErrorRate
			werCount++
		}
	}
	if summary.Successes > 0 {
		summary.MeanWallSeconds = wallTotal / float64(summary.Successes)
	}
	if werCount > 0 {
		summary.MeanWordErrorRate = werTotal / float64(werCount)
	}
	if len(factors) > 0 {
		summary.MeanRealtimeFactor = factorTotal / float64(len(factors))
		sort.Float64s(factors)
		middle := len(factors) / 2
		if len(factors)%2 == 1 {
			summary.MedianRealtimeFactor = factors[middle]
		} else {
			summary.MedianRealtimeFactor = (factors[middle-1] + factors[middle]) / 2
		}
	}
	return summary
}

// WriteMarkdown renders a compact benchmark report.
func WriteMarkdown(w io.Writer, samples []Sample, summary Summary) error {
	if len(samples) == 0 {
		return nil
	}
	first := samples[0]
	if _, err := fmt.Fprintf(w, "# Transcription benchmark\n\nBackend: `%s`  \nModel: `%s`  \nAudio: `%s` (%d bytes)\n\n", first.Backend, first.Model, first.AudioPath, first.AudioBytes); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "| Metric | Value |\n|---|---:|\n| Runs | %d |\n| Successes | %d |\n| Failures | %d |\n| Mean wall time | %.3fs |\n| Min wall time | %.3fs |\n| Max wall time | %.3fs |\n| Mean realtime factor | %.2fx |\n| Median realtime factor | %.2fx |\n| Mean word error rate | %.4f |\n\n", summary.Runs, summary.Successes, summary.Failures, summary.MeanWallSeconds, summary.MinWallSeconds, summary.MaxWallSeconds, summary.MeanRealtimeFactor, summary.MedianRealtimeFactor, summary.MeanWordErrorRate); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "| Run | Wall time | Realtime factor | Segments | WER | Error |\n|---:|---:|---:|---:|---:|---|"); err != nil {
		return err
	}
	for _, sample := range samples {
		factor := ""
		if sample.RealtimeFactor > 0 {
			factor = fmt.Sprintf("%.2fx", sample.RealtimeFactor)
		}
		if _, err := fmt.Fprintf(w, "| %d | %.3fs | %s | %d | %.4f | %s |\n", sample.Run, sample.WallTimeSeconds, factor, sample.TranscriptSegments, sample.WordErrorRate, sample.Error); err != nil {
			return err
		}
	}
	return nil
}

// RoundFloat is a small helper for stable JSON output.
func RoundFloat(value float64, places int) float64 {
	scale := math.Pow10(places)
	return math.Round(value*scale) / scale
}
