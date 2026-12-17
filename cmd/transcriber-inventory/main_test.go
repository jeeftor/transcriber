package main

import (
	"testing"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/inventory"
)

func TestFilterLibrariesByNameOrID(t *testing.T) {
	libraries := []abs.Library{
		{ID: "one", Name: "Audiobooks", MediaType: "book"},
		{ID: "two", Name: "Kids Audiobooks", MediaType: "book"},
	}
	filtered := filterLibraries(libraries, "kids audiobooks")
	if len(filtered) != 1 || filtered[0].ID != "two" {
		t.Fatalf("unexpected filter result: %+v", filtered)
	}
	filtered = filterLibraries(libraries, "one")
	if len(filtered) != 1 || filtered[0].Name != "Audiobooks" {
		t.Fatalf("unexpected ID filter result: %+v", filtered)
	}
}

func TestBuildReportTotals(t *testing.T) {
	result := buildReport([]itemReport{
		{ItemID: "a", LibraryID: "lib", Library: "Library", Coverage: inventory.ItemCoverage{AudioFiles: 2, CompleteFiles: 1, MissingVTT: 1, MissingSRT: 2, HasEbook: true, RequiresAttention: true}},
		{ItemID: "b", LibraryID: "lib", Library: "Library", Coverage: inventory.ItemCoverage{AudioFiles: 1, CompleteFiles: 1}},
		{ItemID: "c", LibraryID: "lib", Library: "Library", Error: "lookup failed"},
	})
	if result.Summary.Items != 3 || result.Summary.Errors != 1 || result.Summary.ItemsNeedingAttention != 1 || result.Summary.ItemsComplete != 1 {
		t.Fatalf("unexpected summary counts: %+v", result.Summary)
	}
	if result.Summary.AudioFiles != 3 || result.Summary.CompleteFiles != 2 || result.Summary.MissingVTTFiles != 1 || result.Summary.MissingSRTFiles != 2 || result.Summary.ItemsWithEbook != 1 {
		t.Fatalf("unexpected coverage totals: %+v", result.Summary)
	}
}

func TestTruncateUnicode(t *testing.T) {
	if got := truncate("Reykjavík", 5); got != "Reyk…" {
		t.Fatalf("unicode truncation = %q", got)
	}
	if got := truncate("abc", 5); got != "abc" {
		t.Fatalf("short truncation = %q", got)
	}
}
