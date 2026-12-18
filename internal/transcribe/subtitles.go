package transcribe

import (
	"fmt"
	"math"
	"strings"
	"unicode"
)

// RenderOptions controls optional subtitle output features.
type RenderOptions struct {
	// WordTimestamps emits WebVTT inline timestamp tags when word timings are
	// available. SRT output is unaffected because SRT has no portable word
	// timestamp representation.
	WordTimestamps bool
}

func timestampParts(seconds float64) (int64, int64, int64, int64) {
	ms := timestampMilliseconds(seconds)
	h := ms / 3_600_000
	ms %= 3_600_000
	m := ms / 60_000
	ms %= 60_000
	s := ms / 1000
	ms %= 1000
	return h, m, s, ms
}

func timestampMilliseconds(seconds float64) int64 {
	if seconds < 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		seconds = 0
	}
	// Untrusted backend timings can be finite but far outside integer range.
	// Clamp before conversion rather than allowing platform-dependent overflow.
	const maxMilliseconds = maxTranscriptSeconds * 1000
	milliseconds := math.Round(seconds * 1000)
	if milliseconds >= maxMilliseconds {
		return int64(maxMilliseconds)
	}
	return int64(milliseconds)
}

// SRTTime formats seconds as HH:MM:SS,mmm.
func SRTTime(seconds float64) string {
	h, m, s, ms := timestampParts(seconds)
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
}

// VTTTime formats seconds as HH:MM:SS.mmm.
func VTTTime(seconds float64) string {
	h, m, s, ms := timestampParts(seconds)
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, ms)
}

// RenderSRT renders transcript segments as a SubRip subtitle document.
func RenderSRT(t Transcript) string {
	var b strings.Builder
	for i, segment := range t.Segments {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, SRTTime(segment.Start), SRTTime(segment.End), strings.TrimSpace(normalizeSubtitleText(segment.Text)))
	}
	return b.String()
}

// RenderVTT renders transcript segments as a cue-level WebVTT subtitle
// document.
func RenderVTT(t Transcript) string {
	return RenderVTTWithOptions(t, RenderOptions{})
}

// RenderVTTWithOptions renders transcript segments as WebVTT. When word
// timestamps are enabled and present, each word is preceded by a standards-
// compliant inline timestamp tag.
func RenderVTTWithOptions(t Transcript, options RenderOptions) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, segment := range t.Segments {
		text := strings.TrimSpace(segment.Text)
		if options.WordTimestamps && len(segment.Words) > 0 {
			text = renderWordTimedVTTLine(segment)
		} else {
			text = escapeVTTText(text)
		}
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", VTTTime(segment.Start), VTTTime(segment.End), text)
	}
	return b.String()
}

func renderWordTimedVTTLine(segment Segment) string {
	var b strings.Builder
	last := timestampMilliseconds(segment.Start)
	end := timestampMilliseconds(segment.End)
	for index, word := range segment.Words {
		wordText := normalizeSubtitleText(word.Word)
		leading, text := splitLeadingWhitespace(wordText)
		if strings.TrimSpace(text) == "" {
			b.WriteString(wordText)
			continue
		}
		// Whisper commonly includes the separating whitespace at the start of
		// the next word. WebVTT word-tag convention places that whitespace
		// before the next timestamp tag instead, producing <time>word <time>next.
		if index > 0 {
			b.WriteString(leading)
		}
		timestamp := timestampMilliseconds(word.Start)
		if timestamp > last && timestamp < end {
			fmt.Fprintf(&b, "<%s>", VTTTime(word.Start))
			last = timestamp
		}
		b.WriteString(escapeVTTText(text))
	}
	return strings.TrimSpace(b.String())
}

func splitLeadingWhitespace(text string) (string, string) {
	for index, r := range text {
		if !unicode.IsSpace(r) {
			return text[:index], text[index:]
		}
	}
	return text, ""
}

func normalizeSubtitleText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", " ")
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	return strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' {
			return ' '
		}
		return r
	}, text)
}

func escapeVTTText(text string) string {
	text = normalizeSubtitleText(text)
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
	)
	return replacer.Replace(text)
}

// RenderText returns a readable plain-text transcript. Segment text is used
// when available because merged transcripts are assembled segment-by-segment.
func RenderText(t Transcript) string {
	if len(t.Segments) == 0 {
		return strings.TrimSpace(t.Text) + "\n"
	}
	lines := make([]string, 0, len(t.Segments))
	for _, segment := range t.Segments {
		if text := strings.TrimSpace(segment.Text); text != "" {
			lines = append(lines, text)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}
