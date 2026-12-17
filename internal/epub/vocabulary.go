package epub

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TermKind describes why a vocabulary candidate was selected. It is a bitmask
// because a term can be both capitalized and non-ASCII.
type TermKind uint8

const (
	TermCapitalized TermKind = 1 << iota
	TermMultiword
	TermNonASCII
)

// Term is a deterministic vocabulary candidate extracted from book text.
type Term struct {
	Text  string
	Count int
	Kind  TermKind
}

// VocabularyOptions controls candidate extraction.
type VocabularyOptions struct {
	// IncludeSingleCapitalized controls whether one-word capitalized names are
	// returned in addition to multiword capitalized sequences. Use
	// DefaultVocabularyOptions for the package default, which includes them
	// because fantasy names are often one word.
	IncludeSingleCapitalized bool
	// MinCount drops terms occurring fewer than MinCount times. Zero means one.
	MinCount int
}

// DefaultVocabularyOptions is intentionally explicit so callers can rely on a
// stable default even if fields are added later.
func DefaultVocabularyOptions() VocabularyOptions {
	return VocabularyOptions{IncludeSingleCapitalized: true, MinCount: 1}
}

// ExtractVocabulary extracts capitalized/multiword proper-noun candidates and
// tokens containing non-ASCII letters. It preserves Unicode spelling exactly.
// The result is sorted lexicographically and is deterministic.
func ExtractVocabulary(texts ...string) []Term {
	return ExtractVocabularyWithOptions(DefaultVocabularyOptions(), texts...)
}

// ExtractBookVocabulary extracts vocabulary candidates from all parsed spine
// documents in reading order.
func ExtractBookVocabulary(book *Book, opts VocabularyOptions) []Term {
	if book == nil {
		return nil
	}
	texts := make([]string, 0, len(book.Documents))
	for _, doc := range book.Documents {
		texts = append(texts, doc.Text)
	}
	return ExtractVocabularyWithOptions(opts, texts...)
}

// ExtractVocabularyWithOptions is the configurable form of ExtractVocabulary.
func ExtractVocabularyWithOptions(opts VocabularyOptions, texts ...string) []Term {
	if opts.MinCount <= 0 {
		opts.MinCount = 1
	}
	counts := make(map[string]int)
	kinds := make(map[string]TermKind)

	for _, text := range texts {
		tokens := scanTokens(text)
		for _, tok := range tokens {
			// Capitalized tokens are counted once in the proper-noun pass below;
			// non-ASCII spelling is ORed into their kind when terms are materialized.
			if hasNonASCIILetter(tok.text) && !isCapitalizedToken(tok.text) {
				addTerm(counts, kinds, tok.text, TermNonASCII)
			}
		}

		for i, tok := range tokens {
			if !isCapitalizedToken(tok.text) {
				continue
			}
			if opts.IncludeSingleCapitalized {
				addTerm(counts, kinds, tok.text, TermCapitalized)
			}

			parts := []string{tok.text}
			end := i
			for end+1 < len(tokens) {
				next := tokens[end+1]
				gap := text[tokens[end].end:next.start]
				if !whitespaceOnly(gap) {
					break
				}
				if isCapitalizedToken(next.text) {
					parts = append(parts, next.text)
					end++
					continue
				}
				// Keep small connective words only when followed by another
				// capitalized token: "Minister of Magic", not trailing "of".
				if isConnector(next.text) && end+2 < len(tokens) {
					after := tokens[end+2]
					gap2 := text[next.end:after.start]
					if whitespaceOnly(gap2) && isCapitalizedToken(after.text) {
						parts = append(parts, next.text, after.text)
						end += 2
						continue
					}
				}
				break
			}
			if len(parts) > 1 {
				addTerm(counts, kinds, strings.Join(parts, " "), TermCapitalized|TermMultiword)
			}
		}
	}

	terms := make([]Term, 0, len(counts))
	for text, count := range counts {
		if count < opts.MinCount {
			continue
		}
		kind := kinds[text]
		if hasNonASCIILetter(text) {
			kind |= TermNonASCII
		}
		terms = append(terms, Term{Text: text, Count: count, Kind: kind})
	}
	sort.Slice(terms, func(i, j int) bool {
		return terms[i].Text < terms[j].Text
	})
	return terms
}

func addTerm(counts map[string]int, kinds map[string]TermKind, text string, kind TermKind) {
	counts[text]++
	kinds[text] |= kind
}

type vocabToken struct {
	text       string
	start, end int
}

// scanTokens extracts Unicode letter/digit tokens. Apostrophes and hyphens are
// retained only inside words, so possessives and hyphenated fantasy names stay
// together without absorbing punctuation.
func scanTokens(s string) []vocabToken {
	var out []vocabToken
	start := -1
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			if start >= 0 {
				out = append(out, vocabToken{text: s[start:i], start: start, end: i})
				start = -1
			}
			i++
			continue
		}
		isWord := unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
		if !isWord && start >= 0 && (r == '\'' || r == '’' || r == '-') {
			// Include only when another word character follows.
			if i+size < len(s) {
				nr, _ := utf8.DecodeRuneInString(s[i+size:])
				isWord = unicode.IsLetter(nr) || unicode.IsDigit(nr) || unicode.IsMark(nr)
			} else {
				isWord = false
			}
		}
		if isWord {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			out = append(out, vocabToken{text: s[start:i], start: start, end: i})
			start = -1
		}
		i += size
	}
	if start >= 0 {
		out = append(out, vocabToken{text: s[start:], start: start, end: len(s)})
	}
	return out
}

func isCapitalizedToken(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r) || unicode.IsTitle(r)
}

func hasNonASCIILetter(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII && unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func whitespaceOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func isConnector(s string) bool {
	switch strings.ToLower(s) {
	case "a", "an", "and", "as", "at", "bin", "by", "da", "de", "del", "der", "di", "du", "et", "for", "in", "la", "le", "mac", "of", "the", "und", "van", "von", "y":
		return true
	default:
		return false
	}
}
