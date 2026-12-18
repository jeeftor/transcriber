package transcribe

import (
	"strings"
	"testing"

	"github.com/jeeftor/transcriber/internal/epub"
)

func testBook(texts ...string) *epub.Book {
	book := &epub.Book{}
	for i, text := range texts {
		book.Documents = append(book.Documents, epub.Document{Text: text, Index: i})
	}
	return book
}

func TestCorrectionFixesCaseOfInventedNames(t *testing.T) {
	// Kivrin is the Doomsday Book protagonist; ASR lowercases invented names.
	book := testBook("Kivrin pushed through the crowd. Kivrin ran. The historian Kivrin.")
	vocabulary := epub.ExtractBookVocabulary(book, epub.DefaultVocabularyOptions())
	transcript := &Transcript{
		Text: "and kivrin pushed through the crowd",
		Segments: []Segment{
			{Start: 0, End: 2, Text: " and kivrin pushed through the crowd"},
		},
	}
	corrections := CorrectTranscript(transcript, book, vocabulary)
	if len(corrections) == 0 {
		t.Fatal("no corrections applied")
	}
	if !strings.Contains(transcript.Segments[0].Text, "Kivrin") {
		t.Fatalf("segment not corrected: %q", transcript.Segments[0].Text)
	}
	if corrections[0].Before != "kivrin" || corrections[0].After != "Kivrin" || corrections[0].Kind != "case" {
		t.Fatalf("unexpected correction record: %+v", corrections[0])
	}
}

func TestCorrectionFixesSpellingOfUnknownTokens(t *testing.T) {
	book := testBook("Mr. Dunworthy nodded. Dunworthy sighed. Dunworthy left.")
	vocabulary := epub.ExtractBookVocabulary(book, epub.DefaultVocabularyOptions())
	transcript := &Transcript{
		Segments: []Segment{
			{Start: 0, End: 2, Text: " then dunworthee nodded"},
		},
	}
	corrections := CorrectTranscript(transcript, book, vocabulary)
	if len(corrections) == 0 {
		t.Fatal("no corrections applied")
	}
	if !strings.Contains(transcript.Segments[0].Text, "Dunworthy") {
		t.Fatalf("spelling not corrected: %q", transcript.Segments[0].Text)
	}
	if corrections[0].Kind != "spelling" {
		t.Fatalf("kind = %q", corrections[0].Kind)
	}
}

func TestCorrectionNeverTouchesRealEnglishWords(t *testing.T) {
	// "heard" is ordinary English present in the book; even though it is one
	// edit from the invented name "Heara", it must survive untouched.
	book := testBook("Heara heard the bell. Heara heard it again. Heara heard.")
	vocabulary := epub.ExtractBookVocabulary(book, epub.DefaultVocabularyOptions())
	transcript := &Transcript{
		Segments: []Segment{{Start: 0, End: 1, Text: " she heard the bell"}},
	}
	corrections := CorrectTranscript(transcript, book, vocabulary)
	if len(corrections) != 0 {
		t.Fatalf("real english word corrupted: %+v", corrections)
	}
	if transcript.Segments[0].Text != " she heard the bell" {
		t.Fatalf("text mutated: %q", transcript.Segments[0].Text)
	}
}

func TestCorrectionSkipsRareAnchors(t *testing.T) {
	// A name occurring once in the ebook is too weak to correct toward.
	book := testBook("Xzylphonia appeared once in a dream.")
	vocabulary := epub.ExtractBookVocabulary(book, epub.DefaultVocabularyOptions())
	transcript := &Transcript{
		Segments: []Segment{{Start: 0, End: 1, Text: " xzylphonia was spoken"}},
	}
	corrections := CorrectTranscript(transcript, book, vocabulary)
	if len(corrections) != 0 {
		t.Fatalf("rare anchor used: %+v", corrections)
	}
}

func TestCorrectionDoesNotEmbedInLargerWords(t *testing.T) {
	book := testBook("Kivrin ran. Kivrin sat. Kivrin ate.")
	vocabulary := epub.ExtractBookVocabulary(book, epub.DefaultVocabularyOptions())
	transcript := &Transcript{
		Segments: []Segment{{Start: 0, End: 1, Text: " the kivrinlike statue kivrin"}},
	}
	CorrectTranscript(transcript, book, vocabulary)
	// kivrinlike must not become Kivrinlike; standalone kivrin corrects.
	if strings.Contains(transcript.Segments[0].Text, "Kivrinlike") {
		t.Fatalf("embedded token corrupted: %q", transcript.Segments[0].Text)
	}
	if !strings.HasSuffix(strings.TrimSpace(transcript.Segments[0].Text), "Kivrin") {
		t.Fatalf("standalone token not corrected: %q", transcript.Segments[0].Text)
	}
}

func TestEditDistanceBounded(t *testing.T) {
	if d := editDistanceBounded("kivrin", "kivren", 1); d != 1 {
		t.Fatalf("distance = %d, want 1", d)
	}
	if d := editDistanceBounded("abc", "xyz", 2); d != 0 {
		t.Fatalf("beyond-limit distance = %d, want 0", d)
	}
	if d := editDistanceBounded("same", "same", 1); d != 0 {
		t.Fatalf("identical = %d, want 0", d)
	}
}

// TestCorrectionIgnoresSentenceStartCapitals is the regression test for the
// live-validation failure: ordinary words capitalized at sentence starts must
// never become correction anchors.
func TestCorrectionIgnoresSentenceStartCapitals(t *testing.T) {
	book := testBook("The quick brown fox. The dog barked. Was it the end? The answer was yes. And the crowd cheered. Her coat was red. She left. Was the door open? the end.")
	vocabulary := epub.ExtractBookVocabulary(book, epub.DefaultVocabularyOptions())
	transcript := &Transcript{
		Segments: []Segment{{Start: 0, End: 1, Text: " the answer was yes and she left"}},
	}
	corrections := CorrectTranscript(transcript, book, vocabulary)
	if len(corrections) != 0 {
		t.Fatalf("ordinary words corrupted: %+v", corrections)
	}
	if transcript.Segments[0].Text != " the answer was yes and she left" {
		t.Fatalf("text mutated: %q", transcript.Segments[0].Text)
	}
}

// TestProperNounRatioTest directly exercises the guard.
func TestProperNounRatioTest(t *testing.T) {
	frequencies := map[string]int{
		"Kivrin": 50, "The": 100, "the": 2000, "Dunworthy": 30, "dunworthy": 1,
	}
	if !isProperNounAnchor("Kivrin", frequencies) {
		t.Error("Kivrin should be a proper noun anchor")
	}
	if isProperNounAnchor("The", frequencies) {
		t.Error("The must not be a proper noun anchor")
	}
	if !isProperNounAnchor("Dunworthy", frequencies) {
		t.Error("Dunworthy with rare lowercase use should still anchor")
	}
}
