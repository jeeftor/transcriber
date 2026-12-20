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
				normalized := normalizeToken(text)
				// Whisper often emits punctuation as its own zero-length token.
				// It is not speech and must not erase a measured pause or make a
				// standalone heading look like a longer mixed segment.
				if text == "" || normalized == "" {
					continue
				}
				words = append(words, timedWord{text: text, normalized: normalized, start: word.Start, end: word.End, segmentIndex: segmentIndex, wordIndex: wordIndex})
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

// ObservationBoundary converts speech onset into a conservative navigation
// boundary. It uses at most half the measured preceding pause, capped at 1.5
// seconds, because audiobook chapter boundaries normally sit inside the pause
// before the spoken heading rather than on the first phoneme.
func ObservationBoundary(observation HeadingObservation) float64 {
	lead := 0.0
	// Segment-derived token timings are evenly spaced approximations, not
	// acoustic evidence; moving those boundaries backwards would manufacture
	// precision the backend never supplied.
	if !observation.Synthetic && observation.PauseBefore >= 0.6 {
		lead = math.Min(observation.PauseBefore/2, 1.5)
	}
	return math.Max(0, observation.Start-lead)
}

// PauseObservation is a measured gap between adjacent timestamped words. It
// is acoustic evidence inferred from recognition timing, not a semantic
// heading; reconciliation therefore treats it as positional corroboration.
type PauseObservation struct {
	Start    float64 `json:"start"`
	End      float64 `json:"end"`
	Duration float64 `json:"duration"`
}

// ObservePauses extracts gaps from authoritative word timings. Synthetic
// word timings are evenly spaced approximations and deliberately produce no
// pause evidence.
func ObservePauses(transcript transcribe.Transcript) []PauseObservation {
	words := flattenTranscriptWords(transcript)
	pauses := make([]PauseObservation, 0)
	for index := 1; index < len(words); index++ {
		previous, next := words[index-1], words[index]
		if previous.synthetic || next.synthetic {
			continue
		}
		gap := next.start - previous.end
		if gap < 0.4 || gap > 30 {
			continue
		}
		pauses = append(pauses, PauseObservation{Start: previous.end, End: next.start, Duration: gap})
	}
	return pauses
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

func firstWordInSegment(words []timedWord, index int) bool {
	if index <= 0 || index >= len(words) {
		return true
	}
	return words[index-1].segmentIndex != words[index].segmentIndex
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
		if index+1 < len(words) {
			next := words[index+1]
			splitGap := next.start - word.end
			// Recognizers sometimes split "Chapter" and "Twelve" into adjacent
			// segments. Join that shape only when the ordinal opens the next
			// segment and the acoustic gap is plausibly inside one announcement.
			adjacentOrdinalSegment := firstWordInSegment(words, index+1) && splitGap >= 0 && splitGap <= 2
			if next.segmentIndex == word.segmentIndex || adjacentOrdinalSegment {
				if value := ParseOrdinal(next.normalized); value > 0 {
					ordinal = value
					end = next.end
					phrase += " " + next.text
					consumed = index + 1
				}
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
		// Numbered division nouns are noisy in ordinary narration ("the scene",
		// "that book"). Without an ordinal they are not useful structural
		// evidence at all; unlike prologue/epilogue, a bare "chapter" or "book"
		// is almost never an actual announced heading.
		if ordinal == 0 && !isStructuralMarker(marker) {
			continue
		}

		pauseBefore := 0.0
		if index > 0 {
			// Word timings inside one Whisper segment are still acoustic evidence:
			// narrators often pause before a heading without the recognizer opening
			// a new segment. Count same-segment lead-in separately as negative
			// evidence, but do not throw away the measured gap itself.
			pauseBefore = math.Max(0, word.start-words[index-1].end)
		}
		wordsBefore := 0
		for before := index - 1; before >= 0; before-- {
			if words[before].segmentIndex != word.segmentIndex {
				break
			}
			wordsBefore++
		}
		pauseAfter := 0.0
		if consumed+1 < len(words) {
			pauseAfter = math.Max(0, words[consumed+1].start-end)
		}
		standalone := true
		for _, segmentWord := range words {
			if segmentWord.segmentIndex != word.segmentIndex {
				continue
			}
			if segmentWord.wordIndex < word.wordIndex || segmentWord.wordIndex > words[consumed].wordIndex {
				standalone = false
				break
			}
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
		if standalone {
			confidence += 0.25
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
		if index > 0 {
			switch words[index-1].normalized {
			case "the", "a", "an", "this", "that", "these", "those", "same", "his", "her", "its", "their", "our", "my":
				// Whisper often isolates the object of an ordinary sentence into
				// its own segment ("recall the" / "scene."), making it look like a
				// standalone heading if cross-segment lexical context is ignored.
				confidence -= 0.3
			}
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
	// Chunk boundaries can duplicate the same heading once at the end of one
	// recognition segment and again at the start of the next. Collapse exact
	// duplicate keys within a few seconds, retaining the stronger observation.
	deduped := make([]HeadingObservation, 0, len(observations))
	for _, observation := range observations {
		if len(deduped) > 0 {
			previous := &deduped[len(deduped)-1]
			if previous.Marker == observation.Marker && previous.Ordinal == observation.Ordinal && math.Abs(previous.Start-observation.Start) < 5 {
				if observation.Confidence > previous.Confidence {
					*previous = observation
				}
				continue
			}
		}
		deduped = append(deduped, observation)
	}
	return deduped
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
// observed spoken headings. It is a monotonic sequence alignment rather than
// independent nearest-neighbor matching: one observation cannot be consumed
// twice and matches cannot cross. Exact ordinal headings retain a small score
// even beyond three minutes because edition/runtime differences accumulate
// into large offsets by the end of a long audiobook; low-confidence distant
// observations still fail validation's application thresholds.
func AlignHeadings(baseline []BaselineHeading, observations []HeadingObservation) []HeadingMatch {
	if len(baseline) == 0 || len(observations) == 0 {
		return nil
	}
	scores := make([][]float64, len(baseline))
	for index, entry := range baseline {
		scores[index] = make([]float64, len(observations))
		key := keyForBaseline(entry.Title)
		for observationIndex, observation := range observations {
			if !keyMatches(key, observation) {
				continue
			}
			absDelta := math.Abs(observation.Start - entry.Start)
			timeScore := 0.0
			switch {
			case absDelta <= 180:
				timeScore = math.Max(0, 1-absDelta/180) * 0.18
			case key.ordinal > 0 && key.ordinal == observation.Ordinal && observation.Confidence >= 0.75:
				// Do not impose a hard cutoff on exact numbered headings. A tiny
				// edition mismatch becomes minutes of drift after twenty hours.
				timeScore = 0.08
			case key.structure && absDelta <= 3600:
				timeScore = (1 - absDelta/3600) * 0.08
			default:
				continue
			}
			scores[index][observationIndex] = observation.Confidence + timeScore
		}
	}

	// LCS-style dynamic programming over the two ordered sequences. Skipping a
	// baseline or observation is free; evidence thresholds are applied later so
	// weak matches remain visible as weak rows rather than being hidden here.
	dp := make([][]float64, len(baseline)+1)
	for i := range dp {
		dp[i] = make([]float64, len(observations)+1)
	}
	for i := len(baseline) - 1; i >= 0; i-- {
		for j := len(observations) - 1; j >= 0; j-- {
			best := dp[i+1][j]
			if dp[i][j+1] > best {
				best = dp[i][j+1]
			}
			if scores[i][j] > 0 && dp[i+1][j+1]+scores[i][j] > best {
				best = dp[i+1][j+1] + scores[i][j]
			}
			dp[i][j] = best
		}
	}

	matches := make([]HeadingMatch, 0)
	for i, j := 0, 0; i < len(baseline) && j < len(observations); {
		if scores[i][j] > 0 && dp[i][j] == dp[i+1][j+1]+scores[i][j] {
			observation := observations[j]
			matches = append(matches, HeadingMatch{
				BaselineIndex: i, Observation: observation, Score: scores[i][j],
				TimeDelta: observation.Start - baseline[i].Start, SequenceLocal: math.Abs(observation.Start-baseline[i].Start) <= 180,
			})
			i++
			j++
			continue
		}
		if dp[i+1][j] >= dp[i][j+1] {
			i++
		} else {
			j++
		}
	}
	return matches
}
