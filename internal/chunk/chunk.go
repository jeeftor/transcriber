// Package chunk plans silence-aware chunk boundaries for long audio files.
// The planner is pure logic: silence detection is injected so tests do not
// need ffmpeg.
package chunk

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
)

// Interval is a detected silence in absolute source-file seconds.
type Interval struct {
	Start float64
	End   float64
}

// Midpoint returns the center of the silence interval.
func (s Interval) Midpoint() float64 { return (s.Start + s.End) / 2 }

// Detector scans the half-open source window [start,end) and returns silence
// intervals in absolute source-file seconds.
type Detector func(ctx context.Context, start, end float64) ([]Interval, error)

// Chunk is one half-open source interval [Start,End) to transcribe.
type Chunk struct {
	Index   int     `json:"index"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	HardCut bool    `json:"hard_cut,omitempty"`
}

// Duration returns the nominal chunk length in seconds.
func (c Chunk) Duration() float64 { return c.End - c.Start }

const (
	// initialWindow is the half-width of the first silence search window
	// around each ideal boundary.
	initialWindow = 90.0
	// maxWindow is the largest half-width searched before a hard cut.
	maxWindow = 480.0
	// minChunkSeconds keeps degenerate tiny chunks from being planned when a
	// silence midpoint lands very close to the previous boundary.
	minChunkSeconds = 30.0
)

// Plan describes how one source file is split for chunked transcription.
type Plan struct {
	SourceDuration float64 `json:"source_duration"`
	TargetDuration float64 `json:"target_duration"`
	Chunks         []Chunk `json:"chunks"`
}

// Fingerprint returns a stable hex fingerprint of the plan parameters and
// boundaries. Resume logic compares it to decide whether durable per-chunk
// artifacts still match the current plan.
func (p Plan) Fingerprint() string {
	h := sha256.New()
	write := func(v float64) {
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], math.Float64bits(math.Round(v*1000)/1000))
		h.Write(buf[:])
	}
	write(p.SourceDuration)
	write(p.TargetDuration)
	for _, c := range p.Chunks {
		write(c.Start)
		write(c.End)
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:32]
}

// PlanChunks splits a file of the given duration into chunks near
// targetDuration, placing each interior boundary at the silence midpoint
// closest to the evenly-spaced ideal boundary time. When no silence exists
// even in the widest search window, the boundary is a documented hard cut.
func PlanChunks(ctx context.Context, duration, target float64, detect Detector) (Plan, error) {
	plan := Plan{SourceDuration: duration, TargetDuration: target}
	if duration <= 0 {
		return plan, fmt.Errorf("invalid source duration %.3f", duration)
	}
	if target <= 0 {
		return plan, fmt.Errorf("invalid target chunk duration %.3f", target)
	}
	count := int(math.Ceil(duration / target))
	if count < 2 {
		plan.Chunks = []Chunk{{Index: 1, Start: 0, End: duration}}
		return plan, nil
	}

	idealStep := duration / float64(count)
	boundaries := make([]float64, 0, count-1)
	hardCuts := make(map[int]bool)
	previous := 0.0
	for k := 1; k < count; k++ {
		ideal := idealStep * float64(k)
		// Never search before the previous boundary; chunks must stay ordered
		// and non-degenerate.
		lowBound := math.Max(previous+minChunkSeconds, 1)
		if ideal < lowBound {
			ideal = lowBound
		}
		boundary, hard, err := pickBoundary(ctx, detect, ideal, lowBound, duration)
		if err != nil {
			return plan, err
		}
		if boundary <= previous {
			// Extremely unlikely overlap of forced clamping; skip this
			// boundary rather than produce an empty/invalid chunk.
			continue
		}
		boundaries = append(boundaries, boundary)
		if hard {
			hardCuts[len(boundaries)-1] = true
		}
		previous = boundary
	}

	plan.Chunks = make([]Chunk, 0, len(boundaries)+1)
	start := 0.0
	for i, boundary := range boundaries {
		plan.Chunks = append(plan.Chunks, Chunk{
			Index:   len(plan.Chunks) + 1,
			Start:   start,
			End:     boundary,
			HardCut: hardCuts[i],
		})
		start = boundary
	}
	plan.Chunks = append(plan.Chunks, Chunk{Index: len(plan.Chunks) + 1, Start: start, End: duration})
	return plan, nil
}

// pickBoundary searches progressively wider windows around ideal for silence
// and returns the midpoint closest to ideal.
func pickBoundary(ctx context.Context, detect Detector, ideal, lowBound, duration float64) (float64, bool, error) {
	for _, half := range []float64{initialWindow, 240, maxWindow} {
		lo := math.Max(ideal-half, lowBound)
		hi := math.Min(ideal+half, duration-minChunkSeconds)
		if hi <= lo {
			continue
		}
		silences, err := detect(ctx, lo, hi)
		if err != nil {
			return 0, false, err
		}
		candidates := make([]float64, 0, len(silences))
		for _, silence := range silences {
			mid := silence.Midpoint()
			if mid >= lo && mid <= hi {
				candidates = append(candidates, mid)
			}
		}
		if len(candidates) > 0 {
			sort.Slice(candidates, func(i, j int) bool {
				return math.Abs(candidates[i]-ideal) < math.Abs(candidates[j]-ideal)
			})
			return candidates[0], false, nil
		}
	}
	// Hard cut fallback at the ideal time, clamped into the valid region so
	// the final chunk never becomes degenerate.
	cut := math.Min(math.Max(ideal, lowBound), duration-minChunkSeconds)
	return cut, true, nil
}
