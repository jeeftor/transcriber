package chapters

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
)

// ChapterBoundary is the minimal chapter shape needed for provenance
// classification. It deliberately mirrors Audiobookshelf's native chapter
// representation without making the chapters package depend on the ABS client.
type ChapterBoundary struct {
	Title string
	Start float64
	End   float64
}

// AudioFileBoundary is one playable audio file in playback order.
type AudioFileBoundary struct {
	Filename string
	Duration float64
}

// Chapter provenance classes used by the hygiene inventory. Audiobookshelf
// does not record where its chapter list came from, so classification is a
// transparent structural heuristic rather than a claim of certainty.
const (
	ChapterKindNone     = "none"
	ChapterKindSingle   = "single"
	ChapterKindFile     = "file"
	ChapterKindMetadata = "metadata"
	ChapterKindInvalid  = "invalid"
)

// ClassifyChapterProvenance identifies ABS's generated chapter-per-file
// fallback. That fallback is structurally exact: one chapter per playable
// audio file, starts at cumulative file offsets, and ends at cumulative file
// ends. Anything more granular is treated as metadata even though its upstream
// source (embedded, Overdrive, manual, or provider lookup) is not recorded by
// Audiobookshelf.
func ClassifyChapterProvenance(entries []ChapterBoundary, files []AudioFileBoundary, bookDuration float64) string {
	if len(entries) == 0 {
		return ChapterKindNone
	}
	ordered := append([]ChapterBoundary(nil), entries...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Start < ordered[j].Start })
	for _, entry := range ordered {
		if entry.Start < 0 || entry.End <= entry.Start {
			return ChapterKindInvalid
		}
	}
	if len(ordered) == 1 {
		duration := bookDuration
		if duration <= 0 && len(files) > 0 {
			for _, file := range files {
				duration += file.Duration
			}
		}
		if duration <= 0 || ordered[0].End-ordered[0].Start >= duration*0.9 {
			return ChapterKindSingle
		}
	}
	if len(files) <= 1 || len(ordered) != len(files) {
		return ChapterKindMetadata
	}

	aligned := 0
	var offset float64
	for index, file := range files {
		if file.Duration <= 0 || index >= len(ordered) {
			continue
		}
		entry := ordered[index]
		// The scanner-derived fallback uses exact cumulative offsets. Allow a
		// second of container/probing slack without admitting hand-authored
		// boundaries that merely happen to be close to a track boundary.
		if math.Abs(entry.Start-offset) <= 0.75 && math.Abs(entry.End-(offset+file.Duration)) <= 1.0 {
			aligned++
		}
		offset += file.Duration
	}
	if len(files) > 0 && aligned == len(files) {
		return ChapterKindFile
	}
	return ChapterKindMetadata
}

// FingerprintChapterBoundaries identifies a chapter list independently of
// Audiobookshelf's mutable numeric IDs. Millisecond rounding avoids unstable
// floating-point text while preserving meaningful timing differences.
func FingerprintChapterBoundaries(entries []ChapterBoundary) string {
	ordered := append([]ChapterBoundary(nil), entries...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Start < ordered[j].Start })
	h := sha256.New()
	for _, entry := range ordered {
		fmt.Fprintf(h, "%s|%d|%d\n", entry.Title, int64(math.Round(entry.Start*1000)), int64(math.Round(entry.End*1000)))
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}
