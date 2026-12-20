package chapters

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/jeeftor/transcriber/internal/transcribe"
)

// HeadingObservation is a spoken structural heading independently observed
// in the transcript. Unlike Candidate, it is optimized for reconciliation:
// precise marker/ordinal keys, phrase timing, and pause context are retained
// so an ABS chapter list can be aligned without trusting transcript text as
// the desired chapter title.
type HeadingObservation struct {
	Marker       string  `json:"marker"`
	Ordinal      int     `json:"ordinal,omitempty"`
	Text         string  `json:"text"`
	Start        float64 `json:"start"`
	End          float64 `json:"end"`
	PauseBefore  float64 `json:"pause_before"`
	PauseAfter   float64 `json:"pause_after"`
	SegmentIndex int     `json:"segment_index"`
	Confidence   float64 `json:"confidence"`
	Synthetic    bool    `json:"synthetic_timing,omitempty"`
}

// BaselineHeading is one existing or provider-supplied chapter being
// reconciled against the transcript.
type BaselineHeading struct {
	Index int     `json:"index"`
	Title string  `json:"title"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// HeadingMatch joins a baseline chapter to at most one spoken observation.
type HeadingMatch struct {
	BaselineIndex int                `json:"baseline_index"`
	Observation   HeadingObservation `json:"observation"`
	Score         float64            `json:"score"`
	TimeDelta     float64            `json:"time_delta"` // observation speech start - baseline start
	SequenceLocal bool               `json:"sequence_local"`
}

type timedWord struct {
	text         string
	normalized   string
	start        float64
	end          float64
	segmentIndex int
	wordIndex    int
	synthetic    bool
}

var baselineMarkerPattern = regexp.MustCompile(`(?i)^\s*(?:^|[\s\-–—:,.]*)(chapter|part|book|prologue|epilogue|interlude|preface|appendix|foreword|afterword|introduction|conclusion|acknowledgements?|dedication|epigraph|prelude|intermission|act|scene|section|volume)\b(?:[\s:.\-–—]+(` + spokenNumberPattern() + `))?`)

// flattenTranscriptWords preserves authoritative word timings when present.
// Older Lemonade responses commonly contain only segment timings; in that
// case tokens are distributed inside their segment solely so heading phrases
// can still be recognized. Synthetic observations receive lower confidence
// and their pause evidence is treated cautiously.
func flattenTranscriptWords(transcript transcribe.Transcript) []timedWord {
	words := make([]timedWord, 0)
	for segmentIndex, segment := range transcript.Segments {
		if len(segment.Words) > 0 {
			for wordIndex, word := range segment.Words {
				text := strings.TrimSpace(word.Word)
				if text == "" {
					continue
				}
				words = append(words, timedWord{text: text, normalized: normalizeToken(text), start: word.Start, end: word.End, segmentIndex: segmentIndex, wordIndex: wordIndex})
			}
			continue
		}
		fields := strings.Fields(segment.Text)
		if len(fields) == 0 {
			continue
		}
		duration := segment.End - segment.Start
		if duration <= 0 {
			duration = float64(len(fields)) * 0.3
		}
		step := duration / float64(len(fields))
		if step <= 0 {
			step = 0.25
		}
		for wordIndex, text := range fields {
			start := segment.Start + float64(wordIndex)*step
			words = append(words, timedWord{text: text, normalized: normalizeToken(text), start: start, end: start + math.Min(step, 0.5), segmentIndex: segmentIndex, wordIndex: wordIndex, synthetic: true})
		}
	}
	sort.SliceStable(words, func(i, j int) bool {
		if words[i].start == words[j].start {
			return words[i].segmentIndex < words[j].segmentIndex
		}
		return words[i].start < words[j].start
	})
	return words
}

func normalizeToken(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	text = strings.TrimFunc(text, func(r rune) bool {
		return unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
	return text
}

var headingMarkers = map[string]bool{
	"chapter": true, "part": true, "book": true, "prologue": true,
	"epilogue": true, "interlude": true, "preface": true, "appendix": true,
	"foreword": true, "afterword": true, "introduction": true, "conclusion": true,
	"acknowledgement": true, "acknowledgements": true, "dedication": true,
	"epigraph": true, "prelude": true, "intermission": true, "act": true,
	"scene": true, "section": true, "volume": true,
}

func isStructuralMarker(marker string) bool {
	switch marker {
	case "prologue", "epilogue", "interlude", "preface", "appendix", "foreword", "afterword", "introduction", "conclusion", "acknowledgement", "acknowledgements", "dedication", "epigraph", "prelude", "intermission":
		return true
	default:
		return false
	}
}

// ParseOrdinal interprets decimal digits, Roman numerals, and English number
// words through ninety-nine. It returns zero when a token is not numeric.
func ParseOrdinal(text string) int {
	text = normalizeToken(strings.ReplaceAll(text, "-", " "))
	if text == "" {
		return 0
	}
	if value, err := strconv.Atoi(text); err == nil && value > 0 {
		return value
	}
	if value := parseRoman(text); value > 0 {
		return value
	}
	units := map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9}
	teens := map[string]int{"ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15, "sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19}
	tens := map[string]int{"twenty": 20, "thirty": 30, "forty": 40, "fifty": 50, "sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90}
	parts := strings.Fields(text)
	if len(parts) == 1 {
		if value, ok := units[parts[0]]; ok {
			return value
		}
		if value, ok := teens[parts[0]]; ok {
			return value
		}
		if value, ok := tens[parts[0]]; ok {
			return value
		}
		return 0
	}
	if len(parts) == 2 {
		if ten, ok := tens[parts[0]]; ok {
			if unit, ok := units[parts[1]]; ok {
				return ten + unit
			}
		}
	}
	return 0
}

func parseRoman(text string) int {
	values := map[rune]int{'i': 1, 'v': 5, 'x': 10, 'l': 50, 'c': 100, 'd': 500, 'm': 1000}
	var total, previous int
	for _, r := range []rune(text) {
		value, ok := values[r]
		if !ok {
			return 0
		}
		if value > previous && previous > 0 {
			total += value - 2*previous
		} else {
			total += value
		}
		previous = value
	}
	if total <= 0 || total > 3999 {
		return 0
	}
	return total
}

// ObserveHeadings extracts conservative spoken-heading evidence. A chapter
// reference in ordinary narration usually fails because it is embedded in a
// dense segment and lacks pause context. Real announcements are typically at
// the beginning of a recognition segment or surrounded by measurable pauses.
func ObserveHeadings(transcript transcribe.Transcript) []HeadingObservation {
	words := flattenTranscriptWords(transcript)
	observations := make([]HeadingObservation, 0)
	for index, word := range words {
		marker := word.normalized
		if !headingMarkers[marker] {
			continue
		}
		ordinal := 0
		end := word.end
		phrase := word.text
		consumed := index
		if index+1 < len(words) && words[index+1].segmentIndex == word.segmentIndex {
			if value := ParseOrdinal(words[index+1].normalized); value > 0 {
				ordinal = value
				end = words[index+1].end
				phrase += " " + words[index+1].text
				consumed = index + 1
			}
		}
		// Hyphenated compounds can be tokenized as two words by some backends
		// ("twenty", "-one"). Consumption is deliberately limited to numeric
		// tokens so titles beginning with ordinary words are not swallowed.
		if ordinal >= 20 && consumed+1 < len(words) && words[consumed+1].segmentIndex == word.segmentIndex {
			if unit := ParseOrdinal(words[consumed+1].normalized); unit >= 1 && unit <= 9 && ordinal%10 == 0 {
				ordinal += unit
				end = words[consumed+1].end
				phrase += " " + words[consumed+1].text
				consumed++
			}
		}

		pauseBefore := 0.0
		wordsBefore := 0
		for before := index - 1; before >= 0; before-- {
			if words[before].segmentIndex != word.segmentIndex {
				pauseBefore = math.Max(0, word.start-words[before].end)
				break
			}
			wordsBefore++
		}
		if wordsBefore == 0 {
			for before := index - 1; before >= 0; before-- {
				if words[before].segmentIndex != word.segmentIndex {
					pauseBefore = math.Max(0, word.start-words[before].end)
					break
				}
			}
		}
		pauseAfter := 0.0
		if consumed+1 < len(words) {
			pauseAfter = math.Max(0, words[consumed+1].start-end)
		}

		confidence := 0.25
		if ordinal > 0 {
			confidence += 0.18
		} else if !isStructuralMarker(marker) {
			confidence -= 0.14
		}
		if isStructuralMarker(marker) {
			confidence += 0.1
		}
		if wordsBefore == 0 {
			confidence += 0.15
		} else {
			// Narrative references can occur only a word or two after verbs like
			// "said", so any same-segment lead-in is treated as negative rather
			// than neutral evidence. Genuine headings normally start a segment.
			confidence -= 0.12
			if wordsBefore > 2 {
				confidence -= 0.16
			}
		}
		confidence += math.Min(pauseBefore, 2) / 2 * 0.2
		confidence += math.Min(pauseAfter, 2) / 2 * 0.24
		if word.synthetic {
			confidence -= 0.08
		}
		if strings.Contains(strings.ToLower(strings.Join(tokensAround(words, index), " ")), marker+" of") {
			confidence -= 0.28
		}
		if confidence < 0.45 {
			continue
		}
		if confidence > 0.98 {
			confidence = 0.98
		}
		observations = append(observations, HeadingObservation{
			Marker: marker, Ordinal: ordinal, Text: phrase, Start: word.start, End: end,
			PauseBefore: pauseBefore, PauseAfter: pauseAfter, SegmentIndex: word.segmentIndex,
			Confidence: confidence, Synthetic: word.synthetic,
		})
	}
	sort.SliceStable(observations, func(i, j int) bool { return observations[i].Start < observations[j].Start })
	return observations
}

func tokensAround(words []timedWord, center int) []string {
	start := center - 2
	if start < 0 {
		start = 0
	}
	end := center + 3
	if end > len(words) {
		end = len(words)
	}
	out := make([]string, 0, end-start)
	for _, word := range words[start:end] {
		out = append(out, word.text)
	}
	return out
}

type baselineKey struct {
	marker    string
	ordinal   int
	structure bool
}

func keyForBaseline(title string) baselineKey {
	match := baselineMarkerPattern.FindStringSubmatch(title)
	if match != nil {
		marker := strings.ToLower(match[1])
		ordinal := 0
		if len(match) > 2 {
			ordinal = ParseOrdinal(match[2])
		}
		return baselineKey{marker: marker, ordinal: ordinal, structure: isStructuralMarker(marker)}
	}
	// Some metadata uses only "01" or "12 - Title". ABS file-fallback titles
	// also follow this shape, but validation only treats them as chapter keys
	// when the caller intentionally supplies them as the baseline.
	fields := strings.Fields(title)
	if len(fields) > 0 {
		if ordinal := ParseOrdinal(fields[0]); ordinal > 0 {
			return baselineKey{marker: "chapter", ordinal: ordinal}
		}
	}
	return baselineKey{}
}

func keyMatches(key baselineKey, observation HeadingObservation) bool {
	if key.marker == "" {
		return false
	}
	if key.marker != observation.Marker {
		return false
	}
	if key.ordinal > 0 {
		return key.ordinal == observation.Ordinal
	}
	return key.structure && observation.Ordinal == 0
}

// AlignHeadings conservatively joins baseline chapters to independently
// observed spoken headings. Reconciliation targets small metadata drift, so
// high-confidence local matches within three minutes are preferred. A second
// sequence pass allows sparse structural headings (Prologue/Epilogue) even
// when timing differs more substantially.
func AlignHeadings(baseline []BaselineHeading, observations []HeadingObservation) []HeadingMatch {
	matches := make([]HeadingMatch, 0)
	used := make(map[int]bool)
	previousObservationStart := -1.0
	for index, entry := range baseline {
		key := keyForBaseline(entry.Title)
		best := -1
		bestScore := 0.0
		bestDelta := 0.0
		for observationIndex, observation := range observations {
			if used[observationIndex] || !keyMatches(key, observation) {
				continue
			}
			if observation.Start <= previousObservationStart {
				continue
			}
			delta := observation.Start - entry.Start
			absDelta := math.Abs(delta)
			if absDelta > 180 {
				continue
			}
			score := observation.Confidence + math.Max(0, 1-absDelta/180)*0.18
			if score > bestScore {
				best = observationIndex
				bestScore = score
				bestDelta = delta
			}
		}
		if best >= 0 {
			used[best] = true
			observation := observations[best]
			previousObservationStart = observation.Start
			matches = append(matches, HeadingMatch{BaselineIndex: index, Observation: observation, Score: bestScore, TimeDelta: bestDelta, SequenceLocal: true})
		}
	}

	// Structural front/back matter often has no number and may be further
	// from a coarse metadata timestamp. Fill only still-unmatched baseline
	// entries, preserving monotonic order and never stealing a local match.
	matchedBaseline := make(map[int]bool)
	for _, match := range matches {
		matchedBaseline[match.BaselineIndex] = true
	}
	for index, entry := range baseline {
		if matchedBaseline[index] {
			continue
		}
		key := keyForBaseline(entry.Title)
		if !key.structure {
			continue
		}
		best := -1
		bestScore := 0.0
		for observationIndex, observation := range observations {
			if used[observationIndex] || !keyMatches(key, observation) {
				continue
			}
			score := observation.Confidence - math.Min(math.Abs(observation.Start-entry.Start)/3600, 0.2)
			if score > bestScore {
				best = observationIndex
				bestScore = score
			}
		}
		if best >= 0 && bestScore >= 0.55 {
			used[best] = true
			observation := observations[best]
			matches = append(matches, HeadingMatch{BaselineIndex: index, Observation: observation, Score: bestScore, TimeDelta: observation.Start - entry.Start})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].BaselineIndex < matches[j].BaselineIndex })
	return matches
}
