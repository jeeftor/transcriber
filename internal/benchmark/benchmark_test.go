package benchmark

import (
	"strings"
	"testing"
)

func TestAggregateIgnoresFailuresForThroughput(t *testing.T) {
	summary := Aggregate([]Sample{
		{Success: true, WallTimeSeconds: 10, RealtimeFactor: 2},
		{Success: true, WallTimeSeconds: 20, RealtimeFactor: 4},
		{Success: false, WallTimeSeconds: 999, Error: "failed"},
	})
	if summary.Runs != 3 || summary.Successes != 2 || summary.Failures != 1 {
		t.Fatalf("unexpected counts: %+v", summary)
	}
	if summary.MeanWallSeconds != 15 || summary.MinWallSeconds != 10 || summary.MaxWallSeconds != 20 {
		t.Fatalf("unexpected wall summary: %+v", summary)
	}
	if summary.MeanRealtimeFactor != 3 || summary.MedianRealtimeFactor != 3 {
		t.Fatalf("unexpected factor summary: %+v", summary)
	}
}

func TestWriteMarkdown(t *testing.T) {
	samples := []Sample{{Run: 1, Backend: "http://backend", Model: "model", AudioPath: "fixture.wav", AudioBytes: 10, Success: true, WallTimeSeconds: 1, RealtimeFactor: 2}}
	var out strings.Builder
	if err := WriteMarkdown(&out, samples, Aggregate(samples)); err != nil {
		t.Fatalf("WriteMarkdown: %v", err)
	}
	if !strings.Contains(out.String(), "Mean realtime factor") || !strings.Contains(out.String(), "fixture.wav") {
		t.Fatalf("unexpected markdown: %s", out.String())
	}
}
