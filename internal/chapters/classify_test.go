package chapters

import "testing"

func TestClassifyChapterProvenance(t *testing.T) {
	files := []AudioFileBoundary{{Filename: "01.mp3", Duration: 100}, {Filename: "02.mp3", Duration: 200}}
	fileChapters := []ChapterBoundary{
		{Title: "01", Start: 0, End: 100},
		{Title: "02", Start: 100, End: 300},
	}
	if got := ClassifyChapterProvenance(fileChapters, files, 300); got != ChapterKindFile {
		t.Fatalf("file-generated chapters classified as %q", got)
	}

	metadata := []ChapterBoundary{
		{Title: "Chapter 1", Start: 0, End: 80},
		{Title: "Chapter 2", Start: 80, End: 160},
		{Title: "Chapter 3", Start: 160, End: 300},
	}
	if got := ClassifyChapterProvenance(metadata, files, 300); got != ChapterKindMetadata {
		t.Fatalf("granular chapters classified as %q", got)
	}
	if got := ClassifyChapterProvenance(nil, files, 300); got != ChapterKindNone {
		t.Fatalf("empty chapters classified as %q", got)
	}
	if got := ClassifyChapterProvenance([]ChapterBoundary{{Title: "Book", Start: 0, End: 300}}, files, 300); got != ChapterKindSingle {
		t.Fatalf("single book-wide chapter classified as %q", got)
	}
}

func TestFingerprintChapterBoundariesIgnoresOrderButNotTiming(t *testing.T) {
	a := []ChapterBoundary{{Title: "one", Start: 0, End: 10}, {Title: "two", Start: 10, End: 20}}
	b := []ChapterBoundary{{Title: "two", Start: 10, End: 20}, {Title: "one", Start: 0, End: 10}}
	if FingerprintChapterBoundaries(a) != FingerprintChapterBoundaries(b) {
		t.Fatal("ordering changed fingerprint")
	}
	b[0].Start = 10.01
	if FingerprintChapterBoundaries(a) == FingerprintChapterBoundaries(b) {
		t.Fatal("timing change did not change fingerprint")
	}
}
