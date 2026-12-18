package chunk

import (
	"context"
	"testing"
)

func detectorFunc(intervals []Interval) Detector {
	return func(_ context.Context, start, end float64) ([]Interval, error) {
		var out []Interval
		for _, iv := range intervals {
			if iv.End > start && iv.Start < end {
				out = append(out, iv)
			}
		}
		return out, nil
	}
}

func TestPlanChunksShortFileSingleChunk(t *testing.T) {
	plan, err := PlanChunks(context.Background(), 600, 1200, detectorFunc(nil))
	if err != nil {
		t.Fatalf("PlanChunks: %v", err)
	}
	if len(plan.Chunks) != 1 || plan.Chunks[0].Start != 0 || plan.Chunks[0].End != 600 {
		t.Fatalf("unexpected chunks: %+v", plan.Chunks)
	}
}

func TestPlanChunksUsesSilenceMidpoints(t *testing.T) {
	// 60-minute file, 20-minute target → 3 chunks, ideal boundaries 1200/2400.
	duration := 3600.0
	silences := []Interval{
		{Start: 1190, End: 1192},   // midpoint 1191, near ideal 1200
		{Start: 2405, End: 2408.5}, // midpoint 2406.75, near ideal 2400
	}
	plan, err := PlanChunks(context.Background(), duration, 1200, detectorFunc(silences))
	if err != nil {
		t.Fatalf("PlanChunks: %v", err)
	}
	if len(plan.Chunks) != 3 {
		t.Fatalf("chunk count = %d, want 3: %+v", len(plan.Chunks), plan.Chunks)
	}
	if plan.Chunks[0].End != 1191 {
		t.Errorf("first boundary = %v, want silence midpoint 1191", plan.Chunks[0].End)
	}
	if plan.Chunks[1].End != 2406.75 {
		t.Errorf("second boundary = %v, want 2406.75", plan.Chunks[1].End)
	}
	if plan.Chunks[2].End != duration {
		t.Errorf("final chunk end = %v, want duration %v", plan.Chunks[2].End, duration)
	}
	for i := 1; i < len(plan.Chunks); i++ {
		if plan.Chunks[i].Start != plan.Chunks[i-1].End {
			t.Errorf("chunks %d/%d do not abut: %+v", i-1, i, plan.Chunks)
		}
		if plan.Chunks[i].HardCut {
			t.Errorf("chunk %d unexpectedly hard cut", i)
		}
	}
}

func TestPlanChunksWideningSearch(t *testing.T) {
	// Silence exists 200 seconds after the ideal boundary — outside the ±90s
	// initial window but inside the ±240s widened window.
	duration := 3600.0
	silences := []Interval{
		{Start: 1399, End: 1401}, // midpoint 1400, ideal+200 for first boundary
		{Start: 2599, End: 2601}, // midpoint 2600, ideal+200 for second boundary
	}
	plan, err := PlanChunks(context.Background(), duration, 1200, detectorFunc(silences))
	if err != nil {
		t.Fatalf("PlanChunks: %v", err)
	}
	if len(plan.Chunks) != 3 {
		t.Fatalf("chunk count = %d, want 3", len(plan.Chunks))
	}
	if plan.Chunks[0].End != 1400 || plan.Chunks[1].End != 2600 {
		t.Errorf("widened boundaries wrong: %+v", plan.Chunks)
	}
}

func TestPlanChunksHardCutFallback(t *testing.T) {
	plan, err := PlanChunks(context.Background(), 3600, 1200, detectorFunc(nil))
	if err != nil {
		t.Fatalf("PlanChunks: %v", err)
	}
	if len(plan.Chunks) != 3 {
		t.Fatalf("chunk count = %d, want 3", len(plan.Chunks))
	}
	if plan.Chunks[0].End != 1200 || !plan.Chunks[0].HardCut {
		t.Errorf("first chunk = %+v, want hard cut at 1200", plan.Chunks[0])
	}
	if plan.Chunks[1].End != 2400 || !plan.Chunks[1].HardCut {
		t.Errorf("second chunk = %+v, want hard cut at 2400", plan.Chunks[1])
	}
	if plan.Chunks[2].HardCut {
		t.Errorf("final chunk should not be marked hard cut: %+v", plan.Chunks[2])
	}
}

func TestPlanChunksMonotonicBoundaries(t *testing.T) {
	// Silences clustered so midpoints could overlap if not constrained.
	silences := []Interval{{Start: 1180, End: 1182}}
	plan, err := PlanChunks(context.Background(), 3600, 1200, detectorFunc(silences))
	if err != nil {
		t.Fatalf("PlanChunks: %v", err)
	}
	for i := 1; i < len(plan.Chunks); i++ {
		if plan.Chunks[i].Start < plan.Chunks[i-1].End {
			t.Fatalf("non-monotonic chunks: %+v", plan.Chunks)
		}
		if plan.Chunks[i].Duration() < minChunkSeconds {
			t.Fatalf("degenerate chunk: %+v", plan.Chunks[i])
		}
	}
}

func TestFingerprintStableAndSensitive(t *testing.T) {
	silences := []Interval{{Start: 1190, End: 1192}, {Start: 2405, End: 2408.5}}
	a, err := PlanChunks(context.Background(), 3600, 1200, detectorFunc(silences))
	if err != nil {
		t.Fatalf("PlanChunks a: %v", err)
	}
	b, err := PlanChunks(context.Background(), 3600, 1200, detectorFunc(silences))
	if err != nil {
		t.Fatalf("PlanChunks b: %v", err)
	}
	if a.Fingerprint() != b.Fingerprint() {
		t.Errorf("fingerprints differ for identical plans: %s vs %s", a.Fingerprint(), b.Fingerprint())
	}
	c, err := PlanChunks(context.Background(), 3600, 1100, detectorFunc(silences))
	if err != nil {
		t.Fatalf("PlanChunks c: %v", err)
	}
	if a.Fingerprint() == c.Fingerprint() {
		t.Errorf("fingerprint insensitive to target duration change")
	}
	d, err := PlanChunks(context.Background(), 3600, 1200, detectorFunc(nil))
	if err != nil {
		t.Fatalf("PlanChunks d: %v", err)
	}
	if a.Fingerprint() == d.Fingerprint() {
		t.Errorf("fingerprint insensitive to boundary change")
	}
}
