// Package abs implements the small Audiobookshelf API surface needed by
// Transcriber. It intentionally treats Audiobookshelf metadata as untrusted
// input and keeps local filesystem policy outside this package.
package abs

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Library is an Audiobookshelf library.
type Library struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	MediaType string   `json:"mediaType"`
	Folders   []Folder `json:"folders,omitempty"`
}

// Folder is an Audiobookshelf library folder. FullPath is server-local and
// must never be exposed through Transcriber's public API responses.
type Folder struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	FullPath string `json:"fullPath,omitempty"`
}

// LibraryItemsPage is one page of library item results.
type LibraryItemsPage struct {
	Results []LibraryItem `json:"results"`
	Total   int           `json:"total"`
	Limit   int           `json:"limit"`
	Page    int           `json:"page"`
}

// LibraryItem is an audiobook item with the fields needed for transcription
// import, transcript coverage detection, and future publishing.
type LibraryItem struct {
	ID           string        `json:"id"`
	LibraryID    string        `json:"libraryId"`
	FolderID     string        `json:"folderId,omitempty"`
	Path         string        `json:"path,omitempty"`
	RelPath      string        `json:"relPath,omitempty"`
	IsMissing    bool          `json:"isMissing,omitempty"`
	IsInvalid    bool          `json:"isInvalid,omitempty"`
	MediaType    string        `json:"mediaType,omitempty"`
	Media        Media         `json:"media"`
	LibraryFiles []LibraryFile `json:"libraryFiles,omitempty"`
	Size         int64         `json:"size,omitempty"`
	Duration     float64       `json:"duration,omitempty"`
}

// Media is the item's book media payload.
type Media struct {
	ID            string      `json:"id,omitempty"`
	Metadata      Metadata    `json:"metadata"`
	AudioFiles    []AudioFile `json:"audioFiles,omitempty"`
	Tracks        []Track     `json:"tracks,omitempty"`
	EbookFile     *EbookFile  `json:"ebookFile,omitempty"`
	Duration      float64     `json:"duration,omitempty"`
	Size          int64       `json:"size,omitempty"`
	NumAudioFiles int         `json:"numAudioFiles,omitempty"`
	NumChapters   int         `json:"numChapters,omitempty"`
	Chapters      []Chapter   `json:"chapters,omitempty"`
}

// Metadata contains display metadata for a book.
type Metadata struct {
	Title          string `json:"title"`
	Subtitle       string `json:"subtitle,omitempty"`
	AuthorName     string `json:"authorName,omitempty"`
	AuthorNameLF   string `json:"authorNameLF,omitempty"`
	SeriesName     string `json:"seriesName,omitempty"`
	SeriesSequence string `json:"seriesSequence,omitempty"`
	NarratorName   string `json:"narratorName,omitempty"`
	Language       string `json:"language,omitempty"`
	ASIN           string `json:"asin,omitempty"`
	ISBN           string `json:"isbn,omitempty"`
}

// LibraryFile is Audiobookshelf's generic file representation.
type LibraryFile struct {
	Ino      string       `json:"ino"`
	Metadata FileMetadata `json:"metadata"`
	FileType string       `json:"fileType,omitempty"`
}

// FileMetadata identifies a file as Audiobookshelf sees it.
type FileMetadata struct {
	Filename  string `json:"filename"`
	Path      string `json:"path,omitempty"`
	RelPath   string `json:"relPath,omitempty"`
	Size      int64  `json:"size,omitempty"`
	SizeKnown bool   `json:"-"`
	MtimeMs   int64  `json:"mtimeMs,omitempty"`
}

// UnmarshalJSON distinguishes an empty file from metadata that omits size.
func (f *FileMetadata) UnmarshalJSON(data []byte) error {
	type fileMetadata FileMetadata
	var decoded struct {
		fileMetadata
		Size *int64 `json:"size"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*f = FileMetadata(decoded.fileMetadata)
	if decoded.Size != nil {
		f.Size = *decoded.Size
		f.SizeKnown = true
	}
	return nil
}

// AudioFile is an audio library file with playback metadata.
type AudioFile struct {
	LibraryFile
	Index    int     `json:"index,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Bitrate  int     `json:"bitRate,omitempty"`
	Codec    string  `json:"codec,omitempty"`
	Exclude  bool    `json:"exclude,omitempty"`
	Invalid  bool    `json:"invalid,omitempty"`
}

// EbookFile is a backing ebook library file.
type EbookFile struct {
	LibraryFile
}

// Track is Audiobookshelf's playback track mapping.
type Track struct {
	Index       int     `json:"index"`
	StartOffset float64 `json:"startOffset"`
	Duration    float64 `json:"duration"`
	Title       string  `json:"title,omitempty"`
	ContentURL  string  `json:"contentUrl,omitempty"`
}

// Chapter is Audiobookshelf's native chapter representation.
type Chapter struct {
	ID    int     `json:"id"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Title string  `json:"title"`
}

// LookupChapter is one chapter returned by Audiobookshelf's Audible chapter
// lookup endpoint. Audnexus reports millisecond and second forms; both are
// retained because older Audiobookshelf versions have differed in precision.
type LookupChapter struct {
	LengthMs       float64 `json:"lengthMs"`
	StartOffsetMs  float64 `json:"startOffsetMs"`
	StartOffsetSec float64 `json:"startOffsetSec"`
	Title          string  `json:"title"`
}

// ChapterLookup is the provider response proxied by Audiobookshelf at
// /api/search/chapters. Audiobookshelf returns HTTP 200 with an error field
// when the provider has no chapter data, so Error is part of the model.
type ChapterLookup struct {
	ASIN                 string          `json:"asin"`
	BrandIntroDurationMs float64         `json:"brandIntroDurationMs"`
	BrandOutroDurationMs float64         `json:"brandOutroDurationMs"`
	Chapters             []LookupChapter `json:"chapters"`
	IsAccurate           bool            `json:"isAccurate"`
	Region               string          `json:"region"`
	RuntimeLengthMs      float64         `json:"runtimeLengthMs"`
	RuntimeLengthSec     float64         `json:"runtimeLengthSec"`
	Error                string          `json:"error,omitempty"`
	StringKey            string          `json:"stringKey,omitempty"`
}

// NativeChapters converts provider offsets into Audiobookshelf's native chapter
// representation. Missing second-precision offsets fall back to milliseconds.
func (l *ChapterLookup) NativeChapters() []Chapter {
	if l == nil {
		return nil
	}
	chapters := make([]Chapter, 0, len(l.Chapters))
	for index, entry := range l.Chapters {
		start := entry.StartOffsetSec
		if start == 0 && entry.StartOffsetMs > 0 {
			start = entry.StartOffsetMs / 1000
		}
		end := start + entry.LengthMs/1000
		if index+1 < len(l.Chapters) {
			next := l.Chapters[index+1].StartOffsetSec
			if next == 0 && l.Chapters[index+1].StartOffsetMs > 0 {
				next = l.Chapters[index+1].StartOffsetMs / 1000
			}
			if next > start {
				end = next
			}
		}
		title := strings.TrimSpace(entry.Title)
		if title == "" {
			title = "Chapter " + strconv.Itoa(index+1)
		}
		chapters = append(chapters, Chapter{ID: index, Title: title, Start: start, End: end})
	}
	return chapters
}

// MatchResult is the subset of Audiobookshelf's quick-match response needed
// for operator feedback. The expanded library item is intentionally not
// duplicated here; callers refresh the item through the normal endpoint.
type MatchResult struct {
	Updated bool   `json:"updated"`
	Warning string `json:"warning,omitempty"`
}
