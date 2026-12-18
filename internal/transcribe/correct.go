package transcribe

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jeeftor/transcriber/internal/epub"
)

// correctionAnchor is one vocabulary term prepared for matching.
type correctionAnchor struct {
	term           string
	lower          string
	count          int
	lowercaseCount int
}

// Correction describes one applied replacement rule. Count records how many
// token instances changed across the transcript.
type Correction struct {
	Before string `json:"before"`
	After  string `json:"after"`
	Kind   string `json:"kind"` // case, spelling
	Count  int    `json:"count"`
}

// CorrectTranscript applies conservative EPUB-vocabulary corrections to a
// transcript in place. Design contract:
//
//   - case: a transcript token equal to a vocabulary term ignoring case but
//     differing in capitalization adopts the book's canonical capitalization
//     (invented names are routinely lowercased by ASR).
//   - spelling: a transcript token within small edit distance of a frequent
//     vocabulary proper noun is replaced ONLY when the token never appears in
//     the ebook text itself. The book is its own ground-truth corpus: any
//     token the author actually used is English (or intentional) and must not
//     be "corrected"; a token absent from the book is an ASR artifact.
//
// Everything is deterministic and bounded; multiword phrases are corrected
// before single words so longer matches win.
func CorrectTranscript(transcript *Transcript, book *epub.Book, vocabulary []epub.Term) []Correction {
	if transcript == nil || book == nil || len(vocabulary) == 0 {
		return nil
	}
	frequencies, bookWords := bookWordFrequencies(book)

	anchors := make([]correctionAnchor, 0, len(vocabulary))
	for _, term := range vocabulary {
		if term.Count < 2 {
			continue
		}
		multiword := strings.ContainsRune(term.Text, ' ')
		if !multiword && len([]rune(term.Text)) < 5 {
			// Short tokens dominate correction noise in both directions: ASR
			// fragments (nes, ing, den) sit within edit distance of short
			// vocabulary junk (Yes, Inc, Ely) and neither side means anything.
			// Case correction of short words is also the sentence-start false
			// positive factory. Five characters is the practical floor.
			continue
		}
		if multiword {
			// Reject phrases where every constituent word is ordinary English
			// (and he, when I): they arise from sentence-start capitalization,
			// not proper nouns. Phrases with at least one genuinely
			// proper-noun component (The Middle Ages) survive.
			proper := false
			for _, word := range strings.Fields(term.Text) {
				if isProperNounAnchor(word, frequencies) {
					proper = true
					break
				}
			}
			if !proper {
				continue
			}
			// Phrases led by a conjunction are extraction artifacts of
			// sentence boundaries (and Kivrin, when I): correcting them
			// capitalizes function words mid-sentence. Articles are exempt
			// because proper titles legitimately lead with The.
			first := strings.ToLower(strings.Fields(term.Text)[0])
			switch first {
			case "and", "but", "if", "when", "as", "so", "or", "nor", "yet", "for":
				continue
			}
		} else {
			// The capitalization-ratio test is the critical correctness guard:
			// without it, sentence-start capitalized ordinary words (The,
			// And, Was) become false proper nouns and the case pass destroys
			// the transcript one common word at a time.
			if !isProperNounAnchor(term.Text, frequencies) {
				continue
			}
		}
		lowercaseCount := frequencies[strings.ToLower(term.Text)]
		anchors = append(anchors, correctionAnchor{
			term:           term.Text,
			lower:          strings.ToLower(term.Text),
			count:          term.Count,
			lowercaseCount: lowercaseCount,
		})
	}
	// Longest first so multiword phrases win over their component words.
	sort.SliceStable(anchors, func(i, j int) bool { return len(anchors[i].term) > len(anchors[j].term) })

	// Performance indexing matters at audiobook scale: a long transcript has
	// hundreds of thousands of tokens and a rich ebook yields thousands of
	// anchors. Edit distance is only defined within length ±2, so bucket
	// single-word anchors by rune length and compare each token only against
	// the handful of same-length-or-nearly buckets.
	index := buildCorrectionIndex(anchors)

	corrections := make(map[string]*Correction)
	for segmentIndex := range transcript.Segments {
		segment := &transcript.Segments[segmentIndex]
		segment.Text = correctText(segment.Text, anchors, index, bookWords, corrections)
		for wordIndex := range segment.Words {
			segment.Words[wordIndex].Word = correctText(segment.Words[wordIndex].Word, anchors, index, bookWords, corrections)
		}
	}
	// The top-level text is rendered independently of segments; correct it too.
	transcript.Text = correctText(transcript.Text, anchors, index, bookWords, corrections)

	result := make([]Correction, 0, len(corrections))
	for _, correction := range corrections {
		result = append(result, *correction)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Before < result[j].Before })
	return result
}

func correctText(text string, anchors []correctionAnchor, index *correctionIndex, bookWords map[string]bool, corrections map[string]*Correction) string {
	for _, anchor := range anchors {
		if strings.ContainsRune(anchor.term, ' ') {
			text = correctPhrase(text, anchor, corrections)
		}
	}
	// Single-token corrections operate word by word to avoid substring damage
	// inside larger words.
	var out strings.Builder
	out.Grow(len(text))
	var token strings.Builder
	flushToken := func() {
		if token.Len() == 0 {
			return
		}
		word := token.String()
		out.WriteString(correctToken(word, index, bookWords, corrections))
		token.Reset()
	}
	for _, r := range text {
		if unicode.IsLetter(r) || r == '\'' || r == '-' {
			// Leading apostrophes/hyphens are quote artifacts ('Kivrin as a
			// quoted utterance), not part of the word. Interior ones are
			// contractions/hyphenation and stay.
			if token.Len() == 0 && (r == '\'' || r == '-') {
				out.WriteRune(r)
				continue
			}
			token.WriteRune(r)
		} else {
			flushToken()
			out.WriteRune(r)
		}
	}
	flushToken()
	return out.String()
}

func correctToken(word string, index *correctionIndex, bookWords map[string]bool, corrections map[string]*Correction) string {
	if len(word) < 3 {
		return word
	}
	first, _ := utf8.DecodeRuneInString(word)
	capitalized := unicode.IsUpper(first)
	lower := strings.ToLower(word)
	if canonical, ok := index.exact[lower]; ok {
		// Never re-case a token ASR already capitalized: the capitalization
		// is deliberate evidence, and overriding it re-introduces frontmatter
		// noise (title-page TRANSCRIPT) over natural text.
		if capitalized {
			return word
		}
		if word != canonical {
			// Case correction is only safe when the lowercase form is rare in
			// the book itself. Kivrin never appears lowercase, so a lowercase
			// kivrin is certainly an ASR artifact; lady appears lowercase
			// constantly as an ordinary noun, so correcting it would destroy
			// valid English. The 5% test is deliberately strict: corrections
			// must be nearly free of false-positive risk.
			lowerCount := index.exactLowerCount[lower]
			capitalizedCount := index.exactCapitalizedCount[lower]
			if float64(lowerCount) <= 0.05*float64(capitalizedCount+1) {
				recordCorrection(corrections, word, canonical, "case")
				return canonical
			}
		}
		return word
	}
	// Spelling: only consider tokens the book never uses. The book is the
	// ground-truth corpus — anything the author wrote is intentional.
	if bookWords[lower] {
		return word
	}
	// Possessive forms are legitimate English inflections, not mishearings:
	// correcting Dunworthy's to Dunworthy would destroy the grammar. Skip
	// them entirely rather than risk possessive destruction.
	if strings.HasSuffix(lower, "'s") {
		return word
	}
	wordLen := len([]rune(word))
	for length := wordLen - 2; length <= wordLen+2; length++ {
		for _, anchor := range index.byLength[length] {
			distance := editDistanceBounded(lower, anchor.lower, maxDistance(len(anchor.lower)))
			if distance > 0 {
				recordCorrection(corrections, word, anchor.term, "spelling")
				return anchor.term
			}
		}
	}
	return word
}

// correctionIndex indexes single-word anchors for fast token lookup.
type correctionIndex struct {
	exact                  map[string]string
	exactLowerCount        map[string]int
	exactCapitalizedCount  map[string]int
	byLength               map[int][]correctionAnchor
}

func buildCorrectionIndex(anchors []correctionAnchor) *correctionIndex {
	index := &correctionIndex{
		exact:                 make(map[string]string),
		exactLowerCount:       make(map[string]int),
		exactCapitalizedCount: make(map[string]int),
		byLength:              make(map[int][]correctionAnchor),
	}
	for _, anchor := range anchors {
		if strings.ContainsRune(anchor.term, ' ') {
			continue
		}
		index.exact[anchor.lower] = anchor.term
		index.exactLowerCount[anchor.lower] = anchor.lowercaseCount
		index.exactCapitalizedCount[anchor.lower] = anchor.count
		length := len([]rune(anchor.term))
		index.byLength[length] = append(index.byLength[length], anchor)
	}
	// Sort buckets by descending frequency so the most-established term wins
	// when several anchors sit within edit distance of the same token.
	for length := range index.byLength {
		bucket := index.byLength[length]
		sort.SliceStable(bucket, func(i, j int) bool { return bucket[i].count > bucket[j].count })
	}
	return index
}

func correctPhrase(text string, anchor correctionAnchor, corrections map[string]*Correction) string {
	// Multiword phrases: case-insensitive exact match only. Edit distance on
	// phrases is combinatorially noisy; case fixes dominate real-world value.
	lower := strings.ToLower(text)
	index := 0
	var out strings.Builder
	for {
		pos := strings.Index(lower[index:], anchor.lower)
		if pos < 0 {
			out.WriteString(text[index:])
			break
		}
		start := index + pos
		end := start + len(anchor.lower)
		// Word boundaries: the match must not be embedded in larger words.
		if start > 0 && isTokenRune(rune(text[start-1])) {
			out.WriteString(text[index:end])
			index = end
			continue
		}
		if end < len(text) && isTokenRune(rune(text[end])) {
			out.WriteString(text[index:end])
			index = end
			continue
		}
		out.WriteString(text[index:start])
		if text[start:end] != anchor.term {
			recordCorrection(corrections, text[start:end], anchor.term, "case")
		}
		out.WriteString(anchor.term)
		index = end
	}
	return out.String()
}

func isTokenRune(r rune) bool {
	return unicode.IsLetter(r) || r == '\'' || r == '-'
}

func recordCorrection(corrections map[string]*Correction, before, after, kind string) {
	key := before + "→" + after
	if existing, ok := corrections[key]; ok {
		existing.Count++
		return
	}
	corrections[key] = &Correction{Before: before, After: after, Kind: kind, Count: 1}
}

// maxDistance bounds edit distance by term length: short words tolerate one
// edit, longer words two. Anything more is noise, not correction.
func maxDistance(length int) int {
	if length >= 8 {
		return 2
	}
	return 1
}

// editDistanceBounded returns the Levenshtein distance when it is positive
// and at most limit, or zero when identical or beyond limit. Insertions/
// deletions/substitutions cost 1; case differences cost 1 like any
// substitution, which is fine because exact-case matches never reach here.
func editDistanceBounded(a, b string, limit int) int {
	if a == b {
		return 0
	}
	ar := []rune(a)
	br := []rune(b)
	if len(ar) > len(br) {
		ar, br = br, ar
	}
	if len(br)-len(ar) > limit {
		return 0
	}
	previous := make([]int, len(ar)+1)
	for i := range previous {
		previous[i] = i
	}
	for j := 1; j <= len(br); j++ {
		current := make([]int, len(ar)+1)
		current[0] = j
		rowMin := current[0]
		for i := 1; i <= len(ar); i++ {
			cost := 0
			if ar[i-1] != br[j-1] {
				cost = 1
			}
			current[i] = min3(current[i-1]+1, previous[i]+1, previous[i-1]+cost)
			if current[i] < rowMin {
				rowMin = current[i]
			}
		}
		if rowMin > limit {
			return 0
		}
		previous = current
	}
	if d := previous[len(ar)]; d > 0 && d <= limit {
		return d
	}
	return 0
}

func min3(a, b, c int) int {
	if a < b {
		if a < c {
			return a
		}
		return c
	}
	if b < c {
		return b
	}
	return c
}

// bookWordSet collects lowercase word forms present in the ebook. It is the
// ground-truth corpus for the spelling guard.
func bookWordSet(book *epub.Book) map[string]bool {
	frequencies, presence := bookWordFrequencies(book)
	_ = frequencies
	return presence
}

// bookWordFrequencies counts exact-case token frequencies across the ebook.
// The count shapes matter for proper-noun detection: a genuine proper noun
// (Kivrin, Dunworthy) is capitalized every time it appears, while an ordinary
// word (the, was, her) is overwhelmingly lowercase except at sentence starts.
// Sentence-start capitalization is exactly what makes naive vocabulary
// extraction dangerous, and this frequency ratio is the defense.
func bookWordFrequencies(book *epub.Book) (map[string]int, map[string]bool) {
	frequencies := make(map[string]int)
	presence := make(map[string]bool)
	for _, doc := range book.Documents {
		var token strings.Builder
		flush := func() {
			if token.Len() >= 1 {
				word := token.String()
				frequencies[word]++
				presence[strings.ToLower(word)] = true
			}
			token.Reset()
		}
		for _, r := range doc.Text {
			if unicode.IsLetter(r) || r == '\'' || r == '-' {
				token.WriteRune(r)
			} else {
				flush()
			}
		}
		flush()
	}
	return frequencies, presence
}

// isProperNounAnchor applies the capitalization-ratio test: the term's
// capitalized form must dominate its lowercase form in the book corpus.
// Ordinary words capitalized only at sentence starts fail this test even
// when their absolute capitalized count is large.
func isProperNounAnchor(term string, frequencies map[string]int) bool {
	if len([]rune(term)) < 2 {
		// Single letters are always capitalized in English (I) or are
		// extraction noise; they prove nothing about proper nouns.
		return false
	}
	r, _ := utf8.DecodeRuneInString(term)
	if !unicode.IsUpper(r) {
		// Terms must be capitalized to be proper nouns at all.
		return false
	}
	capitalized := frequencies[term]
	lowercase := frequencies[strings.ToLower(term)]
	total := capitalized + lowercase
	if total == 0 {
		return false
	}
	// A term that never or rarely appears lowercase is a proper noun. The 60%
	// threshold tolerates occasional lowercase uses (dialect, emphasis,
	// typographic noise) while excluding every ordinary English word, which
	// sits below 10% capitalized in practice.
	return float64(capitalized)/float64(total) >= 0.6
}

var _ = utf8.RuneLen // reserved: Unicode correction metrics
