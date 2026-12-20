// Package chapters derives audiobook chapter candidates from timestamped
// transcript text. Detection is heuristic and review-oriented; candidates are
// evidence-bearing data, not trusted final chapters.
package chapters

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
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

// Markers cover both numbered divisions (chapter/part/book/act/scene/section/
// volume) and the structural front/back matter narrators announce by name
// (prologue, foreword, afterword, …). Common-word markers like "part" and
// "act" rely on the confidence scoring — position and segment length — to
// keep idiomatic uses below the candidate threshold.
var markerPattern = regexp.MustCompile(`(?i)\b(chapter|part|book|prologue|epilogue|interlude|preface|appendix|foreword|afterword|introduction|conclusion|acknowledgements?|dedication|epigraph|prelude|intermission|act|scene|section|volume)\b(?:[\s:.-]+(` + spokenNumberPattern() + `))?\b`)

// Detect scans transcript segments for likely chapter announcements. End is
// filled from the next candidate start, or transcript duration for the final
// candidate. Confidence is intentionally transparent and heuristic.
func Detect(transcript transcribe.Transcript) []Candidate {
	candidates := make([]Candidate, 0)
	for segmentIndex, segment := range transcript.Segments {
		text := strings.TrimSpace(segment.Text)
		if text == "" {
			continue
		}
		match := markerPattern.FindStringSubmatchIndex(text)
		if match == nil {
			continue
		}
		marker := strings.ToLower(text[match[2]:match[3]])
		number := ""
		if match[4] >= 0 {
			number = strings.ToLower(text[match[4]:match[5]])
		}
		confidence, evidence := score(text, match[0], match[1], marker, number)
		if confidence < 0.45 {
			continue
		}
		candidates = append(candidates, Candidate{
			Title:        cleanTitle(text),
			Start:        segment.Start,
			SegmentIndex: segmentIndex,
			Marker:       marker,
			Confidence:   confidence,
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

func score(text string, matchStart, matchEnd int, marker, number string) (float64, []string) {
	confidence := 0.35
	evidence := []string{"marker:" + marker}
	words := len(strings.Fields(text))
	if matchStart <= leadingWhitespaceLen(text) {
		confidence += 0.25
		evidence = append(evidence, "marker near segment start")
	}
	if words <= 10 {
		confidence += 0.2
		evidence = append(evidence, "short standalone segment")
	} else if words <= 20 {
		confidence += 0.1
		evidence = append(evidence, "compact segment")
	}
	if number != "" {
		confidence += 0.15
		evidence = append(evidence, "explicit number:"+number)
	}
	switch marker {
	case "prologue", "epilogue", "interlude", "preface", "appendix",
		"foreword", "afterword", "introduction", "conclusion",
		"acknowledgement", "acknowledgements", "dedication", "epigraph",
		"prelude", "intermission":
		confidence += 0.1
		evidence = append(evidence, "structural section marker")
	}
	if strings.Contains(strings.ToLower(text), marker+" of") {
		// "Part of me", "act of kindness": idiomatic uses can sit at a
		// segment start with few words, so the penalty must outweigh the
		// position and brevity bonuses combined.
		confidence -= 0.35
		evidence = append(evidence, "possible idiomatic use")
	}
	if confidence > 0.95 {
		confidence = 0.95
	}
	return confidence, evidence
}

func leadingWhitespaceLen(text string) int {
	for index, r := range text {
		if !unicode.IsSpace(r) {
			return index
		}
	}
	return len(text)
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
