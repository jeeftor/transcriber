// Package textalign provides Unicode-aware text normalization and comparison
// helpers for transcript correction and benchmark quality measurements.
package textalign

import (
	"strings"
	"unicode"
)

// Tokens normalizes text into lowercase Unicode word tokens. Letters, marks,
// and digits are retained; punctuation becomes token boundaries except for
// apostrophes inside words. It deliberately does not strip accents because
// proper-noun spelling differences are often the signal we care about.
func Tokens(text string) []string {
	var tokens []string
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	var previousApostrophe bool
	for _, r := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
			current.WriteRune(r)
			previousApostrophe = false
		case r == '\'' || r == '’':
			// Keep apostrophes only inside a word; leading/trailing apostrophes
			// are discarded when the next token boundary flushes.
			if current.Len() > 0 && !previousApostrophe {
				current.WriteRune(r)
				previousApostrophe = true
			}
		default:
			flush()
			previousApostrophe = false
		}
	}
	flush()
	for i, token := range tokens {
		tokens[i] = strings.Trim(token, "'’")
	}
	return tokens
}

// WordErrorRate computes token Levenshtein distance divided by reference
// length. It returns 0 for two empty inputs and 1 when reference is empty but
// hypothesis is not.
func WordErrorRate(reference, hypothesis string) float64 {
	referenceTokens := Tokens(reference)
	hypothesisTokens := Tokens(hypothesis)
	if len(referenceTokens) == 0 {
		if len(hypothesisTokens) == 0 {
			return 0
		}
		return 1
	}
	distance := LevenshteinTokens(referenceTokens, hypothesisTokens)
	return float64(distance) / float64(len(referenceTokens))
}

// LevenshteinTokens computes edit distance between token sequences in O(n*m)
// time and O(min(n,m)) memory.
func LevenshteinTokens(a, b []string) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	if len(b) > len(a) {
		a, b = b, a
	}
	previous := make([]int, len(b)+1)
	for j := range previous {
		previous[j] = j
	}
	for i, av := range a {
		current := make([]int, len(b)+1)
		current[0] = i + 1
		for j, bv := range b {
			cost := 0
			if av != bv {
				cost = 1
			}
			current[j+1] = min3(current[j]+1, previous[j+1]+1, previous[j]+cost)
		}
		previous = current
	}
	return previous[len(b)]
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
