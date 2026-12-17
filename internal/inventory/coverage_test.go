package inventory

import (
	"testing"

	"github.com/jeeftor/transcriber/internal/abs"
)

func TestAnalyzeItemCoverage(t *testing.T) {
	item := abs.LibraryItem{
		Media: abs.Media{
			EbookFile: &abs.EbookFile{},
			AudioFiles: []abs.AudioFile{
				{LibraryFile: abs.LibraryFile{Ino: "1", Metadata: abs.FileMetadata{Filename: "01 - One.mp3", RelPath: "01 - One.mp3"}}},
				{LibraryFile: abs.LibraryFile{Ino: "2", Metadata: abs.FileMetadata{Filename: "02 - Two.mp3", RelPath: "02 - Two.mp3"}}},
			},
		},
		LibraryFiles: []abs.LibraryFile{
			{Metadata: abs.FileMetadata{Filename: "01 - One.vtt", RelPath: "01 - One.vtt"}},
			{Metadata: abs.FileMetadata{Filename: "01 - One.srt", RelPath: "01 - One.srt"}},
			{Metadata: abs.FileMetadata{Filename: "02 - Two.vtt", RelPath: "02 - Two.vtt"}},
		},
	}
	coverage := AnalyzeItem(item)
	if coverage.AudioFiles != 2 || coverage.CompleteFiles != 1 || !coverage.RequiresAttention {
		t.Fatalf("unexpected coverage summary: %+v", coverage)
	}
	if !coverage.Files[0].Complete {
		t.Fatalf("first file should be complete: %+v", coverage.Files[0])
	}
	if coverage.Files[1].Formats.VTT != true || coverage.Files[1].Formats.SRT != false {
		t.Fatalf("second file formats incorrect: %+v", coverage.Files[1])
	}
	if len(coverage.Files[1].MissingFormats) != 1 || coverage.Files[1].MissingFormats[0] != "srt" {
		t.Fatalf("missing formats incorrect: %+v", coverage.Files[1])
	}
	if !coverage.HasEbook {
		t.Fatal("ebook presence not detected")
	}
}

func TestAnalyzeItemNestedRelativePaths(t *testing.T) {
	item := abs.LibraryItem{
		Media: abs.Media{AudioFiles: []abs.AudioFile{{LibraryFile: abs.LibraryFile{Ino: "1", Metadata: abs.FileMetadata{Filename: "01.mp3", RelPath: "disc1/01.mp3"}}}}},
		LibraryFiles: []abs.LibraryFile{
			{Metadata: abs.FileMetadata{Filename: "01.vtt", RelPath: "disc1/01.vtt"}},
			{Metadata: abs.FileMetadata{Filename: "01.srt", RelPath: "disc2/01.srt"}},
		},
	}
	coverage := AnalyzeItem(item)
	if !coverage.Files[0].Formats.VTT || coverage.Files[0].Formats.SRT {
		t.Fatalf("nested path matching incorrect: %+v", coverage.Files[0])
	}
}
