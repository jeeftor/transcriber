// Package inventory classifies Audiobookshelf transcript sidecar coverage.
// It is pure metadata analysis: no filesystem or network access happens here.
package inventory

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/jeeftor/transcriber/internal/abs"
)

// FormatState describes whether one sidecar format exists for one audio file.
type FormatState struct {
	VTT bool `json:"vtt"`
	SRT bool `json:"srt"`
}

// FileCoverage describes transcript coverage for one audio file.
type FileCoverage struct {
	Ino            string      `json:"ino"`
	Filename       string      `json:"filename"`
	RelPath        string      `json:"rel_path,omitempty"`
	Formats        FormatState `json:"formats"`
	MissingFormats []string    `json:"missing_formats,omitempty"`
	Complete       bool        `json:"complete"`
}

// ItemCoverage summarizes coverage for one audiobook item.
type ItemCoverage struct {
	AudioFiles        int            `json:"audio_files"`
	CompleteFiles     int            `json:"complete_files"`
	MissingVTT        int            `json:"missing_vtt"`
	MissingSRT        int            `json:"missing_srt"`
	HasEbook          bool           `json:"has_ebook"`
	Files             []FileCoverage `json:"files"`
	RequiresAttention bool           `json:"requires_attention"`
}

// AnalyzeItem matches same-basename .vtt/.srt entries in libraryFiles to
// expanded audio files. Matching is path-aware when relPath is present and
// case-sensitive because sidecar consumers generally use exact filenames.
func AnalyzeItem(item abs.LibraryItem) ItemCoverage {
	sidecars := make(map[string]FormatState)
	for _, file := range item.LibraryFiles {
		key := sidecarKey(file.Metadata.RelPath, file.Metadata.Filename)
		switch strings.ToLower(filepath.Ext(file.Metadata.Filename)) {
		case ".vtt":
			if (file.Metadata.SizeKnown || file.Metadata.Size > 0) && file.Metadata.Size <= lenEmptyVTT {
				continue
			}
			state := sidecars[key]
			state.VTT = true
			sidecars[key] = state
		case ".srt":
			if file.Metadata.SizeKnown && file.Metadata.Size == 0 {
				continue
			}
			state := sidecars[key]
			state.SRT = true
			sidecars[key] = state
		}
	}

	coverage := ItemCoverage{HasEbook: item.Media.EbookFile != nil}
	for _, audio := range item.Media.AudioFiles {
		if audio.Exclude || audio.Invalid {
			continue
		}
		key := sidecarKey(audio.Metadata.RelPath, audio.Metadata.Filename)
		state := sidecars[key]
		file := FileCoverage{
			Ino:      audio.Ino,
			Filename: audio.Metadata.Filename,
			RelPath:  audio.Metadata.RelPath,
			Formats:  state,
		}
		if !state.VTT {
			file.MissingFormats = append(file.MissingFormats, "vtt")
			coverage.MissingVTT++
		}
		if !state.SRT {
			file.MissingFormats = append(file.MissingFormats, "srt")
			coverage.MissingSRT++
		}
		file.Complete = len(file.MissingFormats) == 0
		if file.Complete {
			coverage.CompleteFiles++
		}
		coverage.Files = append(coverage.Files, file)
	}
	coverage.AudioFiles = len(coverage.Files)
	coverage.RequiresAttention = coverage.AudioFiles == 0 || coverage.CompleteFiles < coverage.AudioFiles
	sort.Slice(coverage.Files, func(i, j int) bool { return coverage.Files[i].Filename < coverage.Files[j].Filename })
	return coverage
}

const lenEmptyVTT = int64(len("WEBVTT\n\n"))

func sidecarKey(relPath, filename string) string {
	name := relPath
	if name == "" {
		name = filename
	}
	name = strings.ReplaceAll(name, "\\", "/")
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext)
}
