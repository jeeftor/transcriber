package chapters

import (
	"testing"

	"github.com/jeeftor/transcriber/internal/transcribe"
)

func TestParseOrdinal(t *testing.T) {
	for input, want := range map[string]int{
		"12": 12, "twelve": 12, "Twenty-One": 21, "thirty four": 34, "IV": 4, "xix": 19,
	} {
		if got := ParseOrdinal(input); got != want {
			t.Fatalf("ParseOrdinal(%q) = %d, want %d", input, got, want)
		}
	}
	if ParseOrdinal("banana") != 0 {
		t.Fatal("non-number parsed as ordinal")
	}
}

func TestObserveHeadingsUsesWordPauses(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 30, Segments: []transcribe.Segment{
		{Start: 0, End: 2, Text: "opening words", Words: []transcribe.Word{{Word: "opening", Start: 0, End: .5}, {Word: "words", Start: .5, End: 1}}},
		{Start: 4, End: 7, Text: "Chapter Twelve", Words: []transcribe.Word{{Word: "Chapter", Start: 4, End: 4.4}, {Word: "Twelve", Start: 4.4, End: 4.9}}},
		{Start: 7.8, End: 10, Text: "narration", Words: []transcribe.Word{{Word: "narration", Start: 7.8, End: 8.4}}},
	}}
	observations := ObserveHeadings(transcript)
	if len(observations) != 1 {
		t.Fatalf("observations = %+v", observations)
	}
	observation := observations[0]
	if observation.Marker != "chapter" || observation.Ordinal != 12 || observation.Start != 4 {
		t.Fatalf("unexpected observation: %+v", observation)
	}
	if observation.PauseBefore < 2.9 || observation.PauseAfter < 2.8 || observation.Confidence < 0.8 {
		t.Fatalf("pause/confidence evidence wrong: %+v", observation)
	}
}

func TestObserveHeadingsRejectsEmbeddedMention(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 10, Segments: []transcribe.Segment{
		{Start: 0, End: 8, Text: "He said chapter twelve was his favorite part of the story.", Words: []transcribe.Word{
			{Word: "He", Start: 0, End: .2}, {Word: "said", Start: .2, End: .4},
			{Word: "chapter", Start: .4, End: .7}, {Word: "twelve", Start: .7, End: 1},
			{Word: "was", Start: 1, End: 1.2}, {Word: "his", Start: 1.2, End: 1.4},
		}},
	}}
	if observations := ObserveHeadings(transcript); len(observations) != 0 {
		t.Fatalf("embedded mention should not be an observation: %+v", observations)
	}
}

func TestAlignHeadingsFindsSmallOffsets(t *testing.T) {
	baseline := []BaselineHeading{
		{Index: 0, Title: "Chapter 1", Start: 10, End: 100},
		{Index: 1, Title: "Chapter 2", Start: 100, End: 200},
	}
	observations := []HeadingObservation{
		{Marker: "chapter", Ordinal: 1, Start: 12, End: 13, Confidence: .9},
		{Marker: "chapter", Ordinal: 2, Start: 103, End: 104, Confidence: .9},
	}
	matches := AlignHeadings(baseline, observations)
	if len(matches) != 2 || matches[0].TimeDelta != 2 || matches[1].TimeDelta != 3 {
		t.Fatalf("matches = %+v", matches)
	}
}

func TestBaselineKeys(t *testing.T) {
	for title, wantOrdinal := range map[string]int{"Chapter 12 - Snow": 12, "12. Snow": 12, "Part IV": 4} {
		key := keyForBaseline(title)
		if key.ordinal != wantOrdinal {
			t.Fatalf("keyForBaseline(%q) = %+v, want ordinal %d", title, key, wantOrdinal)
		}
	}
}
