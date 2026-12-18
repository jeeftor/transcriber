package chapters

import (
	"math"
	"testing"
)

func TestParseCueDoomsdayStyle(t *testing.T) {
	cue := `FILE "Book.mp3" WAVE
TRACK 1 AUDIO
  TITLE "Opening Credits"
  INDEX 01 0:0:00
TRACK 2 AUDIO
  TITLE "Book 1"
  INDEX 01 1:24:05
TRACK 3 AUDIO
  TITLE "Chapter 001"
  INDEX 01 44:14:55
`
	entries, err := ParseCue([]byte(cue))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	if entries[0].Title != "Opening Credits" || entries[0].Start != 0 {
		t.Fatalf("entry 0 wrong: %+v", entries[0])
	}
	// 1m24s + 5 frames = 84 + 5/75 ≈ 84.067
	if math.Abs(entries[1].Start-(84+5.0/75.0)) > 0.001 {
		t.Fatalf("entry 1 start = %v", entries[1].Start)
	}
	// 44m14s + 55 frames = 2654 + 0.733
	if math.Abs(entries[2].Start-(44*60+14+55.0/75.0)) > 0.001 {
		t.Fatalf("entry 2 start = %v", entries[2].Start)
	}
}

func TestParseCueToleratesOutOfRangeFrames(t *testing.T) {
	entries, err := ParseCue([]byte("TRACK 1 AUDIO\n  TITLE \"A\"\n  INDEX 01 1:55:82\n"))
	if err != nil {
		t.Fatal(err)
	}
	if entries[0].Start != 115+82.0/75.0 {
		t.Fatalf("start = %v", entries[0].Start)
	}
}

func TestParseCueRejectsEmpty(t *testing.T) {
	if _, err := ParseCue([]byte("nothing here")); err == nil {
		t.Fatal("expected error for trackless cue")
	}
}

func TestFromCueChainsEndTimes(t *testing.T) {
	entries := []CueEntry{{Index: 1, Title: "One", Start: 0}, {Index: 2, Title: "Two", Start: 100}}
	candidates := FromCue(entries, 250)
	if len(candidates) != 2 {
		t.Fatalf("candidates = %d", len(candidates))
	}
	if candidates[0].End != 100 || candidates[1].End != 250 {
		t.Fatalf("end chaining wrong: %+v", candidates)
	}
	if candidates[0].Confidence < 0.9 {
		t.Fatalf("cue confidence too low: %v", candidates[0].Confidence)
	}
}
