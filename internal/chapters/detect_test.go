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

func TestDetectFrontBackMatterAndCompoundNumbers(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 200, Segments: []transcribe.Segment{
		{Start: 0, End: 1, Text: "Foreword"},
		{Start: 10, End: 11, Text: "Chapter Twenty-One"},
		{Start: 100, End: 101, Text: "Chapter thirty four"},
		{Start: 180, End: 181, Text: "Afterword"},
		{Start: 190, End: 191, Text: "Acknowledgements"},
	}}
	candidates := Detect(transcript)
	if len(candidates) != 5 {
		t.Fatalf("candidate count = %d: %+v", len(candidates), candidates)
	}
	for _, candidate := range candidates {
		if candidate.Confidence < 0.45 {
			t.Fatalf("unexpected low-confidence candidate: %+v", candidate)
		}
	}
	if candidates[1].Evidence == nil {
		t.Fatalf("compound number should carry evidence: %+v", candidates[1])
	}
}

func TestActAndSceneMarkers(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 100, Segments: []transcribe.Segment{
		{Start: 0, End: 2, Text: "Act One"},
		{Start: 50, End: 52, Text: "Scene Three"},
	}}
	candidates := Detect(transcript)
	if len(candidates) != 2 {
		t.Fatalf("candidate count = %d: %+v", len(candidates), candidates)
	}
}

func TestIdiomaticActUseIsLowConfidence(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 10, Segments: []transcribe.Segment{
		{Start: 0, End: 5, Text: "act of kindness was all she had left in this world"},
	}}
	if candidates := Detect(transcript); len(candidates) != 0 {
		t.Fatalf("idiomatic usage should not produce candidates: %+v", candidates)
	}
}

func TestDetectUsesHeadingPhraseInsteadOfLongSegmentText(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 100, Segments: []transcribe.Segment{
		{Start: 10, End: 12, Text: "previous narration", Words: []transcribe.Word{{Word: "previous", Start: 10, End: 11}, {Word: "narration", Start: 11, End: 12}}},
		{Start: 15, End: 40, Text: "Chapter Twelve. The snowman woke in a world he only half remembered.", Words: []transcribe.Word{
			{Word: "Chapter", Start: 15, End: 15.4}, {Word: "Twelve.", Start: 15.4, End: 15.9},
			{Word: "The", Start: 16.8, End: 17}, {Word: "snowman", Start: 17, End: 18},
		}},
	}}
	candidates := Detect(transcript)
	if len(candidates) != 1 {
		t.Fatalf("candidates = %+v", candidates)
	}
	if candidates[0].Title != "Chapter Twelve" || candidates[0].Start != 13.5 {
		t.Fatalf("long-segment heading candidate wrong: %+v", candidates[0])
	}
}
