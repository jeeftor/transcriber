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

func TestObserveHeadingsUsesSameSegmentWordGap(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 20, Segments: []transcribe.Segment{
		{Start: 0, End: 10, Text: "end of prior sentence. Chapter Nine", Words: []transcribe.Word{
			{Word: "end", Start: 0, End: .3}, {Word: "sentence.", Start: .4, End: .8},
			{Word: "Chapter", Start: 3.2, End: 3.7}, {Word: "Nine", Start: 3.7, End: 4.2},
		}},
	}}
	observations := ObserveHeadings(transcript)
	if len(observations) != 1 {
		t.Fatalf("observations = %+v", observations)
	}
	if observations[0].PauseBefore < 2.3 {
		t.Fatalf("same-segment word gap was not preserved: %+v", observations[0])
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

func TestAlignHeadingsAllowsExactOrdinalProgressiveDrift(t *testing.T) {
	baseline := []BaselineHeading{
		{Index: 0, Title: "Chapter 1", Start: 100, End: 1000},
		{Index: 1, Title: "Chapter 2", Start: 1000, End: 2000},
		{Index: 2, Title: "Chapter 3", Start: 2000, End: 3000},
	}
	observations := []HeadingObservation{
		{Marker: "chapter", Ordinal: 1, Start: 105, Confidence: .95},
		{Marker: "chapter", Ordinal: 2, Start: 1150, Confidence: .95},
		{Marker: "chapter", Ordinal: 3, Start: 2400, Confidence: .95},
	}
	matches := AlignHeadings(baseline, observations)
	if len(matches) != 3 {
		t.Fatalf("progressive exact ordinal drift should align all chapters: %+v", matches)
	}
	if !matches[1].SequenceLocal || !matches[0].SequenceLocal || matches[2].SequenceLocal {
		t.Fatalf("local drift flags wrong: %+v", matches)
	}
}

func TestObserveHeadingsIgnoresStandalonePunctuationTokens(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 15, Segments: []transcribe.Segment{
		{Start: 0, End: 5, Text: "Chapter 26.", Words: []transcribe.Word{
			{Word: "Chapter", Start: 0, End: 1}, {Word: "26", Start: 1, End: 2}, {Word: ".", Start: 2, End: 2},
		}},
		{Start: 6, End: 8, Text: "Narration", Words: []transcribe.Word{{Word: "Narration", Start: 6, End: 7}}},
	}}
	observations := ObserveHeadings(transcript)
	if len(observations) != 1 || observations[0].PauseAfter < 3.9 || observations[0].Confidence < 0.9 {
		t.Fatalf("punctuation token distorted heading evidence: %+v", observations)
	}
}

func TestObserveHeadingsRejectsCrossSegmentDeterminerContext(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 10, Segments: []transcribe.Segment{
		{Start: 0, End: 2, Text: "trying to recall the", Words: []transcribe.Word{{Word: "trying", Start: 0, End: .4}, {Word: "the", Start: 1.5, End: 1.8}}},
		{Start: 3, End: 4, Text: "scene.", Words: []transcribe.Word{{Word: "scene", Start: 3, End: 3.4}, {Word: ".", Start: 3.4, End: 3.5}}},
		{Start: 6, End: 8, Text: "next", Words: []transcribe.Word{{Word: "next", Start: 6, End: 7}}},
	}}
	if observations := ObserveHeadings(transcript); len(observations) != 0 {
		t.Fatalf("cross-segment narrative object became heading: %+v", observations)
	}
}

func TestObserveHeadingsRejectsBareOrdinalNarration(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 30, Segments: []transcribe.Segment{
		{Start: 0, End: 8, Text: "prior narration", Words: []transcribe.Word{{Word: "prior", Start: 0, End: 3}, {Word: "narration", Start: 3, End: 8}}},
		{Start: 10, End: 11, Text: "One.", Words: []transcribe.Word{{Word: "One.", Start: 10, End: 11}}},
		{Start: 13, End: 18, Text: "the story continues", Words: []transcribe.Word{{Word: "the", Start: 13, End: 14}, {Word: "story", Start: 14, End: 18}}},
	}}
	// Bare ordinals are too ambiguous in ordinary narration ("one", the pronoun
	// "I", dates, quantities) to serve as standalone structural evidence. Books
	// whose provider titles are bare numbers should use provider metadata as the
	// baseline plus pause evidence, not invented transcript headings.
	if observations := ObserveHeadings(transcript); len(observations) != 0 {
		t.Fatalf("bare ordinal became heading evidence: %+v", observations)
	}
}

func TestObserveHeadingsJoinsSplitChapterOrdinal(t *testing.T) {
	transcript := transcribe.Transcript{Duration: 20, Segments: []transcribe.Segment{
		{Start: 0, End: 4, Text: "prior narration", Words: []transcribe.Word{{Word: "prior", Start: 0, End: 2}, {Word: "narration", Start: 2, End: 4}}},
		{Start: 6, End: 6.5, Text: "Chapter", Words: []transcribe.Word{{Word: "Chapter", Start: 6, End: 6.5}}},
		{Start: 6.8, End: 7.4, Text: "Twelve", Words: []transcribe.Word{{Word: "Twelve", Start: 6.8, End: 7.4}}},
		{Start: 9, End: 12, Text: "narration resumes", Words: []transcribe.Word{{Word: "narration", Start: 9, End: 10}, {Word: "resumes", Start: 10, End: 12}}},
	}}
	observations := ObserveHeadings(transcript)
	if len(observations) != 1 {
		t.Fatalf("split ordinal observations = %+v", observations)
	}
	if observations[0].Ordinal != 12 || observations[0].Text != "Chapter Twelve" || observations[0].End != 7.4 {
		t.Fatalf("split ordinal was not joined: %+v", observations[0])
	}
}
