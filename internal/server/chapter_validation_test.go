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

func TestValidateChapterBaselineLeavesUnmatchedChaptersAlone(t *testing.T) {
	baseline := []abs.Chapter{
		{ID: 0, Title: "Chapter 1", Start: 10.5, End: 101.5},
		{ID: 1, Title: "Chapter 99", Start: 101.5, End: 180},
	}
	artifact := validateChapterBaseline("item", "job", validationTranscriptFixture(), baseline, "current", 180)
	if artifact.CorrectionCount != 0 || artifact.MissingCount != 1 {
		t.Fatalf("unexpected artifact counts: %+v", artifact)
	}
	if artifact.ProposedChapters[1].Start != baseline[1].Start {
		t.Fatalf("unmatched chapter changed: %+v", artifact.ProposedChapters)
	}
}
