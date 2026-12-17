package config

import "testing"

func TestParseAndApplyPathMappings(t *testing.T) {
	mappings, err := ParsePathMappings("/data/audiobooks=/mnt/nas/audiobooks, /data/kids=/mnt/nas/kids")
	if err != nil {
		t.Fatalf("ParsePathMappings: %v", err)
	}
	got := ApplyPathMappings("/data/audiobooks/Author/Book/01.mp3", mappings)
	want := "/mnt/nas/audiobooks/Author/Book/01.mp3"
	if got != want {
		t.Fatalf("mapped path = %q, want %q", got, want)
	}
	unchanged := ApplyPathMappings("/data/audiobooks-other/01.mp3", mappings)
	if unchanged != "/data/audiobooks-other/01.mp3" {
		t.Fatalf("prefix boundary violated: %q", unchanged)
	}
}

func TestParsePathMappingsRejectsInvalid(t *testing.T) {
	for _, value := range []string{"relative=/tmp/x", "/tmp/x=relative", "/tmp/x"} {
		if _, err := ParsePathMappings(value); err == nil {
			t.Fatalf("expected error for %q", value)
		}
	}
}
