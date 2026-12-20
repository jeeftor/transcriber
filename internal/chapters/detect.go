// Package chapters derives audiobook chapter candidates from timestamped
// transcript text. Detection is heuristic and review-oriented; candidates are
// evidence-bearing data, not trusted final chapters.
package chapters

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jeeftor/transcriber/internal/transcribe"
)

// Candidate is one possible chapter boundary.
type Candidate struct {
	Index        int      `json:"index"`
	Title        string   `json:"title"`
	Start        float64  `json:"start"`
	End          float64  `json:"end"`
	SegmentIndex int      `json:"segment_index"`
	Marker       string   `json:"marker"`
	Confidence   float64  `json:"confidence"`
	Evidence     []string `json:"evidence"`
}

// Spoken chapter numbers reach well past twenty in real audiobooks, so the
// word forms are generated rather than listed: units, teens, and tens with
// an optional hyphenated or spaced unit suffix ("twenty-one", "thirty four").
var (
	numberUnits = []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
	numberTeens = []string{"ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"}
	numberTens  = []string{"twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}
)

func spokenNumberPattern() string {
	units := strings.Join(numberUnits, "|")
	tens := "(?:" + strings.Join(numberTens, "|") + `)(?:[- ](?:` + units + `))?`
	return `(?:\d+|[ivxlcdm]+|` + tens + `|` + strings.Join(numberTeens, "|") + `|` + units + `)`
}

// Detect scans transcript segments for likely chapter announcements. End is
// filled from the next candidate start, or transcript duration for the final
// candidate. Detection is backed by the same word/pause observation pipeline
// used for Audiobookshelf reconciliation, so headings embedded in long narrative
// segments do not become entire-paragraph titles or imprecise segment-start
// boundaries merely because Whisper failed to split the audio there.
func Detect(transcript transcribe.Transcript) []Candidate {
	observations := ObserveHeadings(transcript)
	candidates := make([]Candidate, 0, len(observations))
	for index, observation := range observations {
		// The observation layer intentionally retains weak evidence for
		// reconciliation display. Standalone detection is stricter because
		// candidates may be uploaded after only a quick user review.
		if observation.Confidence < 0.65 {
			continue
		}
		evidence := []string{"marker:" + observation.Marker}
		if observation.Ordinal > 0 {
			evidence = append(evidence, "explicit number")
		}
		if observation.PauseBefore >= 0.6 {
			evidence = append(evidence, "pause before heading")
		}
		if observation.PauseAfter >= 0.6 {
			evidence = append(evidence, "pause after heading")
		}
		if observation.Synthetic {
			evidence = append(evidence, "segment-derived timing")
		}
		candidates = append(candidates, Candidate{
			Index:        index + 1,
			Title:        cleanTitle(observation.Text),
			Start:        ObservationBoundary(observation),
			SegmentIndex: observation.SegmentIndex,
			Marker:       observation.Marker,
			Confidence:   observation.Confidence,
			Evidence:     evidence,
		})
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].Start < candidates[j].Start })
	for i := range candidates {
		candidates[i].Index = i + 1
		if i+1 < len(candidates) {
			candidates[i].End = candidates[i+1].Start
		} else {
			candidates[i].End = transcript.Duration
		}
	}
	return candidates
}

func cleanTitle(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	text = strings.Trim(text, " \t\r\n-—:;,.")
	if utf8.RuneCountInString(text) > 90 {
		runes := []rune(text)
		text = strings.TrimSpace(string(runes[:90])) + "…"
	}
	if text == "" {
		return "Untitled chapter"
	}
	return text
}
