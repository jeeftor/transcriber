package server

import (
	"testing"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/transcribe"
)

func validationTranscriptFixture() transcribe.Transcript {
	return transcribe.Transcript{Duration: 180, Segments: []transcribe.Segment{
		{Start: 0, End: 8, Text: "opening narration", Words: []transcribe.Word{{Word: "opening", Start: 0, End: 1}, {Word: "narration", Start: 1, End: 8}}},
		{Start: 12, End: 13, Text: "Chapter One", Words: []transcribe.Word{{Word: "Chapter", Start: 12, End: 12.4}, {Word: "One", Start: 12.4, End: 13}}},
		{Start: 14, End: 98, Text: "first chapter narration", Words: []transcribe.Word{{Word: "first", Start: 14, End: 50}, {Word: "chapter", Start: 50, End: 90}, {Word: "narration", Start: 90, End: 98}}},
		{Start: 103, End: 104, Text: "Chapter Two", Words: []transcribe.Word{{Word: "Chapter", Start: 103, End: 103.4}, {Word: "Two", Start: 103.4, End: 104}}},
		{Start: 105, End: 180, Text: "second chapter narration", Words: []transcribe.Word{{Word: "second", Start: 105, End: 150}, {Word: "chapter", Start: 150, End: 170}, {Word: "narration", Start: 170, End: 180}}},
	}}
}

func TestValidateChapterBaselineSuggestsConservativeCorrections(t *testing.T) {
	baseline := []abs.Chapter{
		{ID: 0, Title: "Chapter 1", Start: 8, End: 98},
		{ID: 1, Title: "Chapter 2", Start: 98, End: 180},
	}
	artifact := validateChapterBaseline("item", "job", validationTranscriptFixture(), baseline, "current", 180)
	if artifact.MatchedCount != 2 {
		t.Fatalf("matched count = %d, artifact %+v", artifact.MatchedCount, artifact)
	}
	if artifact.CorrectionCount != 2 {
		t.Fatalf("correction count = %d, entries %+v", artifact.CorrectionCount, artifact.Entries)
	}
	first := artifact.Entries[0]
	if first.Status != "correction" || first.EvidenceStart != 12 || first.SuggestedStart != 10.5 || first.Delta != 2.5 {
		t.Fatalf("first entry wrong: %+v", first)
	}
	if artifact.ProposedChapters[0].Start != 10.5 || artifact.ProposedChapters[1].Start != 101.5 {
		t.Fatalf("proposed chapters wrong: %+v", artifact.ProposedChapters)
	}
	if artifact.Status != "corrections_suggested" {
		t.Fatalf("status = %q, want corrections_suggested", artifact.Status)
	}
}

func TestValidateChapterBaselineAppliesVeryStrongPauseEvidence(t *testing.T) {
	baseline := []abs.Chapter{
		{ID: 0, Title: "Chapter 1", Start: 10.5, End: 101.5},
		{ID: 1, Title: "Chapter 99", Start: 101.5, End: 180},
	}
	artifact := validateChapterBaseline("item", "job", validationTranscriptFixture(), baseline, "current", 180)
	if artifact.CorrectionCount != 1 || artifact.WeakMatchCount != 0 || artifact.PauseEvidenceCount != 1 {
		t.Fatalf("unexpected artifact counts: %+v", artifact)
	}
	if artifact.Entries[1].EvidenceKind != "pause" || artifact.ProposedChapters[1].Start != 103 {
		t.Fatalf("strong pause correction wrong: %+v", artifact.Entries[1])
	}
}

func TestValidateChapterBaselineKeepsOrdinaryIsolatedPauseWeak(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 40, Segments: []transcribe.Segment{
		{Start: 0, End: 18, Text: "before", Words: []transcribe.Word{{Word: "before", Start: 0, End: 18}}},
		{Start: 20, End: 40, Text: "after", Words: []transcribe.Word{{Word: "after", Start: 20, End: 40}}},
	}}
	baseline := []abs.Chapter{{ID: 0, Title: "Chapter 1", Start: 18.2, End: 40}}
	artifact := validateChapterBaseline("item", "job", transcript, baseline, "current", 40)
	if artifact.CorrectionCount != 0 || artifact.WeakMatchCount != 1 || artifact.PauseEvidenceCount != 1 {
		t.Fatalf("ordinary isolated pause should stay weak: %+v", artifact)
	}
	if artifact.ProposedChapters[0].Start != baseline[0].Start {
		t.Fatalf("weak pause changed proposal: %+v", artifact.ProposedChapters)
	}
}

func TestValidateChapterBaselineBoostsConsistentPauseOffsets(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 172, Segments: []transcribe.Segment{
		{Start: 0, End: 170, Text: "narration", Words: []transcribe.Word{
			{Word: "a", Start: 0, End: 10}, {Word: "b", Start: 12, End: 48},
			{Word: "c", Start: 50, End: 88}, {Word: "d", Start: 90, End: 128},
			{Word: "e", Start: 130, End: 170},
		}},
	}}
	baseline := []abs.Chapter{
		{ID: 0, Title: "Chapter 1", Start: 10, End: 48},
		{ID: 1, Title: "Chapter 2", Start: 48, End: 88},
		{ID: 2, Title: "Chapter 3", Start: 88, End: 128},
		{ID: 3, Title: "Chapter 4", Start: 128, End: 172},
	}
	artifact := validateChapterBaseline("item", "job", transcript, baseline, "current", 172)
	if artifact.CorrectionCount != 4 {
		t.Fatalf("consistent pause offsets should produce 4 corrections: %+v", artifact.Entries)
	}
	for index, entry := range artifact.Entries {
		want := baseline[index].Start + 2
		if entry.Status != "correction" || entry.EvidenceKind != "pause" || entry.SuggestedStart != want {
			t.Fatalf("entry %d wrong: %+v", index, entry)
		}
	}
}

func TestValidationTranscriptUsability(t *testing.T) {
	usable, degraded, _ := validationTranscriptUsability(validationTranscriptFixture())
	if !usable || degraded {
		t.Fatalf("word-timed transcript should be fully usable, got usable=%v degraded=%v", usable, degraded)
	}

	// Segment-only timings: headings can still be observed, pause evidence cannot.
	segmentsOnly := transcribe.Transcript{Duration: 10, Segments: []transcribe.Segment{{Start: 0, End: 5, Text: "chapter one"}}}
	usable, degraded, _ = validationTranscriptUsability(segmentsOnly)
	if !usable || !degraded {
		t.Fatalf("segment-only transcript should be usable but degraded, got usable=%v degraded=%v", usable, degraded)
	}

	// No timing data at all: validation cannot learn anything.
	untimed := transcribe.Transcript{Duration: 0, Segments: []transcribe.Segment{{Start: 0, End: 0, Text: "chapter one"}}}
	usable, _, reason := validationTranscriptUsability(untimed)
	if usable || reason == "" {
		t.Fatalf("untimed transcript should be unusable with an explanation, got usable=%v reason=%q", usable, reason)
	}
	empty := transcribe.Transcript{}
	usable, _, reason = validationTranscriptUsability(empty)
	if usable || reason == "" {
		t.Fatalf("empty transcript should be unusable with an explanation, got usable=%v reason=%q", usable, reason)
	}
}
