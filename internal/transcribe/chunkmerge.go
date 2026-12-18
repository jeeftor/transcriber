package transcribe

import "strings"

// ChunkPart pairs one chunk transcript with its nominal start time in the
// source file. Rebasing uses nominal offsets rather than cumulative backend
// durations so per-chunk timing jitter cannot accumulate across a long book.
type ChunkPart struct {
	Offset     float64
	Transcript Transcript
}

// MergeChunks combines chunk transcripts from one source file. Unlike Merge,
// which offsets parts by cumulative backend durations for sequentially-played
// independent files, chunk timestamps rebase by their nominal source-file
// offsets. Chunks abut at silence midpoints, so no overlap deduplication is
// required. The returned duration is the probed source duration supplied by
// the caller rather than any backend-reported value.
func MergeChunks(parts []ChunkPart, sourceDuration float64) Transcript {
	merged := Transcript{Task: "transcribe", Duration: cleanTranscriptTime(sourceDuration)}
	var textParts []string

	for _, part := range parts {
		transcript := NormalizeTimings(part.Transcript)
		offset := cleanTranscriptTime(part.Offset)
		if merged.Model == "" {
			merged.Model = transcript.Model
		}
		if merged.Language == "" {
			merged.Language = transcript.Language
		}
		if merged.DetectedLanguage == "" {
			merged.DetectedLanguage = transcript.DetectedLanguage
		}
		if merged.LanguageProbabilities == nil && len(transcript.LanguageProbabilities) > 0 {
			merged.LanguageProbabilities = transcript.LanguageProbabilities
		}

		for _, segment := range transcript.Segments {
			segment.Words = append([]Word(nil), segment.Words...)
			segment.ID = len(merged.Segments)
			segment.Start += offset
			segment.End += offset
			for i := range segment.Words {
				segment.Words[i].Start += offset
				segment.Words[i].End += offset
			}
			merged.Segments = append(merged.Segments, segment)
			if text := strings.TrimSpace(segment.Text); text != "" {
				textParts = append(textParts, text)
			}
		}
		if len(transcript.Segments) == 0 && strings.TrimSpace(transcript.Text) != "" {
			textParts = append(textParts, strings.TrimSpace(transcript.Text))
		}
	}

	if len(textParts) > 0 {
		merged.Text = strings.Join(textParts, "\n")
	}
	return merged
}
