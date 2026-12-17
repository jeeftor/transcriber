package transcribe

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderSRT(t *testing.T) {
	transcript := Transcript{Segments: []Segment{{Start: 1.2, End: 3.456, Text: " hello "}}}
	got := RenderSRT(transcript)
	want := "1\n00:00:01,200 --> 00:00:03,456\nhello\n\n"
	if got != want {
		t.Fatalf("RenderSRT() = %q, want %q", got, want)
	}
}

func TestRenderVTT(t *testing.T) {
	transcript := Transcript{Segments: []Segment{{Start: 3661.5, End: 3662, Text: "chapter one"}}}
	got := RenderVTT(transcript)
	if !strings.HasPrefix(got, "WEBVTT\n\n01:01:01.500 --> 01:01:02.000\nchapter one\n\n") {
		t.Fatalf("unexpected VTT: %q", got)
	}
}

func TestSRTTimeClampsHugeFiniteValues(t *testing.T) {
	if got, want := SRTTime(1e300), "277777777:46:40,000"; got != want {
		t.Fatalf("SRTTime(1e300) = %q, want %q", got, want)
	}
}

func TestMergeOffsetsSegmentsAndWords(t *testing.T) {
	parts := []Transcript{
		{Duration: 10, Text: "first", Segments: []Segment{{Start: 1, End: 2, Text: "first", Words: []Word{{Start: 1, End: 2, Word: "first"}}}}},
		{Duration: 20, Text: "second", Segments: []Segment{{Start: 1, End: 3, Text: "second", Words: []Word{{Start: 1, End: 3, Word: "second"}}}}},
	}
	got := Merge(parts)
	if got.Duration != 30 {
		t.Fatalf("duration = %v, want 30", got.Duration)
	}
	if got.Segments[1].Start != 11 || got.Segments[1].End != 13 {
		t.Fatalf("second segment not offset: %+v", got.Segments[1])
	}
	if got.Segments[1].Words[0].End != 13 {
		t.Fatalf("word timing not offset: %+v", got.Segments[1].Words[0])
	}
	if parts[1].Segments[0].Words[0].End != 3 {
		t.Fatalf("merge mutated source word timing: %+v", parts[1].Segments[0].Words[0])
	}
	if got.Text != "first\nsecond" {
		t.Fatalf("text = %q", got.Text)
	}
}

func TestMergeSanitizesInvalidBackendTimes(t *testing.T) {
	got := Merge([]Transcript{
		{Duration: math.NaN(), Segments: []Segment{{Start: -2, End: 2, Text: "first"}}},
		{Duration: -10, Segments: []Segment{{Start: 5, End: 3, Text: "second", Words: []Word{{Start: math.Inf(1), End: -1, Word: "second"}}}}},
	})
	if got.Duration != 7 {
		t.Fatalf("sanitized merged duration = %v, want 7", got.Duration)
	}
	first := got.Segments[0]
	if first.Start != 0 || first.End != 2 {
		t.Fatalf("first segment not clamped to nonnegative finite times: %+v", first)
	}
	second := got.Segments[1]
	if second.Start != 7 || second.End != 7 {
		t.Fatalf("inverted second segment not clamped after merge offset: %+v", second)
	}
	word := second.Words[0]
	if math.IsNaN(word.Start) || math.IsInf(word.Start, 0) || math.IsNaN(word.End) || math.IsInf(word.End, 0) || word.End < word.Start {
		t.Fatalf("invalid word timing survived merge: %+v", word)
	}
}

func TestRenderVTTGoldenOutputs(t *testing.T) {
	transcript := Transcript{Segments: []Segment{{
		Start: 1,
		End:   3,
		Text:  "hello & everyone <friends>",
		Words: []Word{
			{Start: 1, End: 1.4, Word: "hello"},
			{Start: 1.5, End: 2, Word: " there"},
			{Start: 2.2, End: 3, Word: " & everyone"},
		},
	}}}

	cueGolden, err := os.ReadFile(filepath.Join("testdata", "cue_level.vtt.golden"))
	if err != nil {
		t.Fatalf("read cue golden: %v", err)
	}
	// The cue-level renderer uses segment text, which intentionally differs
	// from the word fixture only by the literal angle-bracket suffix.
	if got := RenderVTT(transcript); got != string(cueGolden) {
		t.Fatalf("cue VTT mismatch\n--- got ---\n%s\n--- want ---\n%s", got, cueGolden)
	}

	wordFixture := transcript
	wordFixture.Segments[0].Text = "hello there & everyone"
	wordGolden, err := os.ReadFile(filepath.Join("testdata", "word_timestamps.vtt.golden"))
	if err != nil {
		t.Fatalf("read word golden: %v", err)
	}
	if got := RenderVTTWithOptions(wordFixture, RenderOptions{WordTimestamps: true}); got != string(wordGolden) {
		t.Fatalf("word VTT mismatch\n--- got ---\n%s\n--- want ---\n%s", got, wordGolden)
	}
}

func TestSubtitleRenderersNormalizeCueBreaks(t *testing.T) {
	transcript := Transcript{Segments: []Segment{{Start: 0, End: 1, Text: "hello\n\ninjected cue", Words: []Word{{Start: 0, End: 1, Word: "hello\n\ninjected cue"}}}}}
	if got := RenderSRT(transcript); strings.Contains(got, "hello\n\ninjected") {
		t.Fatalf("SRT contains an injected cue break: %q", got)
	}
	if got := RenderVTTWithOptions(transcript, RenderOptions{WordTimestamps: true}); strings.Contains(got, "hello\n\ninjected") {
		t.Fatalf("VTT contains an injected cue break: %q", got)
	}
}

func TestMergedSRTGoldenOutput(t *testing.T) {
	transcript := Merge([]Transcript{
		{Duration: 10, Segments: []Segment{{Start: 1, End: 3, Text: "hello everyone"}}},
		{Duration: 10, Segments: []Segment{{Start: 1, End: 3, Text: "second file"}}},
	})
	golden, err := os.ReadFile(filepath.Join("testdata", "merged.srt.golden"))
	if err != nil {
		t.Fatalf("read merged golden: %v", err)
	}
	if got := RenderSRT(transcript); got != string(golden) {
		t.Fatalf("merged SRT mismatch\n--- got ---\n%s\n--- want ---\n%s", got, golden)
	}
}
