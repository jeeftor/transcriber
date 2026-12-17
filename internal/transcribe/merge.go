package transcribe

import (
	"math"
	"strings"
)

// NormalizeTimings returns a copy of one backend transcript with untrusted
// timing metadata constrained to finite, nonnegative, non-inverted values.
// Raw backend JSON is still retained separately by the job pipeline; this
// normalized form is used for user-facing artifacts and merge arithmetic.
func NormalizeTimings(part Transcript) Transcript {
	normalized := part
	normalized.Duration = cleanTranscriptTime(part.Duration)
	deriveDuration := normalized.Duration == 0
	normalized.Segments = append([]Segment(nil), part.Segments...)
	for index := range normalized.Segments {
		segment := &normalized.Segments[index]
		segment.Words = append([]Word(nil), segment.Words...)
		segment.Start = cleanTranscriptTime(segment.Start)
		segment.End = cleanTranscriptTime(segment.End)
		if segment.End < segment.Start {
			segment.End = segment.Start
		}
		for wordIndex := range segment.Words {
			word := &segment.Words[wordIndex]
			word.Start = cleanTranscriptTime(word.Start)
			word.End = cleanTranscriptTime(word.End)
			if word.End < word.Start {
				word.End = word.Start
			}
		}
		if deriveDuration && segment.End > normalized.Duration {
			normalized.Duration = segment.End
		}
	}
	return normalized
}

// Merge combines transcripts from sequentially-played audio files. Each
// part's timestamps are shifted by the cumulative duration of prior parts.
func Merge(parts []Transcript) Transcript {
	merged := Transcript{Task: "transcribe"}
	var offset float64
	var textParts []string

	for _, part := range parts {
		part = NormalizeTimings(part)
		if merged.Model == "" {
			merged.Model = part.Model
		}
		if merged.Language == "" {
			merged.Language = part.Language
		}
		if merged.DetectedLanguage == "" {
			merged.DetectedLanguage = part.DetectedLanguage
		}
		if merged.LanguageProbabilities == nil && len(part.LanguageProbabilities) > 0 {
			merged.LanguageProbabilities = part.LanguageProbabilities
		}

		partDuration := part.Duration

		for _, segment := range part.Segments {
			segment.Words = append([]Word(nil), segment.Words...)
			segment.ID = len(merged.Segments)
			segment.Start = cleanTranscriptTime(segment.Start)
			segment.End = cleanTranscriptTime(segment.End)
			if segment.End < segment.Start {
				segment.End = segment.Start
			}
			segment.Start += offset
			segment.End += offset
			for i := range segment.Words {
				start := cleanTranscriptTime(segment.Words[i].Start)
				end := cleanTranscriptTime(segment.Words[i].End)
				if end < start {
					end = start
				}
				segment.Words[i].Start = start + offset
				segment.Words[i].End = end + offset
			}
			merged.Segments = append(merged.Segments, segment)
			if text := strings.TrimSpace(segment.Text); text != "" {
				textParts = append(textParts, text)
			}
		}

		offset += partDuration
	}

	merged.Duration = offset
	if len(textParts) > 0 {
		merged.Text = strings.Join(textParts, "\n")
	} else {
		for _, part := range parts {
			if text := strings.TrimSpace(part.Text); text != "" {
				textParts = append(textParts, text)
			}
		}
		merged.Text = strings.Join(textParts, "\n")
	}
	return merged
}

const maxTranscriptSeconds = 1e12 // comfortably above any real audiobook, but safe for timestamp arithmetic

// cleanTranscriptTime confines untrusted backend timing metadata to a finite
// nonnegative range before it is used for cumulative merge offsets.
func cleanTranscriptTime(value float64) float64 {
	if value < 0 || math.IsNaN(value) {
		return 0
	}
	if math.IsInf(value, 0) || value > maxTranscriptSeconds {
		return maxTranscriptSeconds
	}
	return value
}
