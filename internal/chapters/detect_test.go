package chapters

import (
	"testing"

	"github.com/jeeftor/transcriber/internal/transcribe"
)

func TestDetectNumberedChapters(t *testing.T) {
	transcript := transcribe.Transcript{
		Duration: 100,
		Segments: []transcribe.Segment{
			{Start: 1, End: 3, Text: "Chapter One"},
			{Start: 3, End: 20, Text: "The story begins with a long narrative."},
			{Start: 20, End: 22, Text: "Chapter 2"},
			{Start: 22, End: 100, Text: "More narration."},
		},
	}
	candidates := Detect(transcript)
	if len(candidates) != 2 {
		t.Fatalf("candidate count = %d: %+v", len(candidates), candidates)
	}
	if candidates[0].Start != 1 || candidates[0].End != 20 || candidates[1].End != 100 {
		t.Fatalf("timings incorrect: %+v", candidates)
	}
	if candidates[0].Confidence < 0.8 {
		t.Fatalf("standalone chapter confidence too low: %+v", candidates[0])
	}
	if candidates[0].Title != "Chapter One" {
		t.Fatalf("title = %q", candidates[0].Title)
	}
}

func TestDetectStructuralMarkersAndRomanNumerals(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 50, Segments: []transcribe.Segment{
		{Start: 0, End: 1, Text: "Prologue"},
		{Start: 10, End: 11, Text: "Chapter IV"},
		{Start: 40, End: 41, Text: "Epilogue"},
	}}
	candidates := Detect(transcript)
	if len(candidates) != 3 {
		t.Fatalf("candidate count = %d: %+v", len(candidates), candidates)
	}
	if candidates[1].Marker != "chapter" {
		t.Fatalf("unexpected marker: %+v", candidates[1])
	}
}

func TestIdiomaticChapterUseIsLowConfidence(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 10, Segments: []transcribe.Segment{
		{Start: 0, End: 5, Text: "This was a difficult chapter of his life and he rarely discussed it."},
	}}
	if candidates := Detect(transcript); len(candidates) != 0 {
		t.Fatalf("idiomatic usage should not produce candidates: %+v", candidates)
	}
}
