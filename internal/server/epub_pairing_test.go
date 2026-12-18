package server

import (
	"testing"
)

func TestMatchConfidenceExactTitle(t *testing.T) {
	confidence := MatchConfidence("Doomsday Book", "Connie Willis", "Doomsday Book", "Connie Willis")
	if confidence < 0.95 {
		t.Fatalf("exact match confidence = %v", confidence)
	}
}

func TestMatchConfidenceSubtitleContainment(t *testing.T) {
	confidence := MatchConfidence("The Legend of Zero", "Sara King", "Forging Zero: The Legend of Zero, Book 1", "Sara King")
	if confidence < 0.6 {
		t.Fatalf("containment confidence = %v", confidence)
	}
}

func TestMatchConfidenceIgnoresBracketsAndCase(t *testing.T) {
	confidence := MatchConfidence("Forging Zero [B09W38M1DR]", "Sara King", "forging zero", "sara king")
	if confidence < 0.9 {
		t.Fatalf("normalized confidence = %v", confidence)
	}
}

func TestMatchConfidenceRejectsDifferentBooks(t *testing.T) {
	if confidence := MatchConfidence("Doomsday Book", "Connie Willis", "The Shining", "Stephen King"); confidence != 0 {
		t.Fatalf("unrelated confidence = %v", confidence)
	}
	// Same title, clearly different authors is penalized.
	if confidence := MatchConfidence("Meridian", "Alice Walker", "Meridian", "Stephen King"); confidence > 0.75 {
		t.Fatalf("author-mismatch confidence = %v", confidence)
	}
}

func TestMatchConfidenceAuthorNameOrder(t *testing.T) {
	confidence := MatchConfidence("Doomsday Book", "Connie Willis", "Doomsday Book", "Willis, Connie")
	if confidence < 0.95 {
		t.Fatalf("name-order confidence = %v", confidence)
	}
}

func TestRepairComputesPairsAndPreservesManual(t *testing.T) {
	store := testStore(t)
	// Audiobook row.
	if _, err := store.DB().Exec(`INSERT INTO inventory_items(item_id, library_id, title, author, coverage, duration, last_scan, audio_files, complete_files, missing_vtt, missing_srt, has_ebook)
		VALUES('audio-1','lib','Doomsday Book','Connie Willis','missing',3600,0,1,0,1,1,0)`); err != nil {
		t.Fatal(err)
	}
	// Ebook catalog rows.
	if _, err := store.DB().Exec(`INSERT INTO ebook_items(item_id, library_id, title, author, format, last_scan)
		VALUES('ebook-1','books','Doomsday Book','Connie Willis','epub',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec(`INSERT INTO ebook_items(item_id, library_id, title, author, format, last_scan)
		VALUES('ebook-2','books','Blackout','Connie Willis','epub',0)`); err != nil {
		t.Fatal(err)
	}
	scanner := NewScanner(store.DB(), nil)
	if err := scanner.Repair(); err != nil {
		t.Fatal(err)
	}
	pair, err := store.PairForItem("audio-1")
	if err != nil {
		t.Fatal(err)
	}
	if pair.EbookItemID != "ebook-1" || pair.Confidence < 0.9 || pair.Manual {
		t.Fatalf("unexpected pair: %+v", pair)
	}
	// Manual override survives repair.
	if err := store.SetManualPair("audio-1", "ebook-2"); err != nil {
		t.Fatal(err)
	}
	if err := scanner.Repair(); err != nil {
		t.Fatal(err)
	}
	pair, _ = store.PairForItem("audio-1")
	if pair.EbookItemID != "ebook-2" || !pair.Manual {
		t.Fatalf("manual pair overwritten: %+v", pair)
	}
	// Clearing the manual pair allows recomputation.
	if err := store.SetManualPair("audio-1", ""); err != nil {
		t.Fatal(err)
	}
	if err := scanner.Repair(); err != nil {
		t.Fatal(err)
	}
	pair, err = store.PairForItem("audio-1")
	if err != nil || pair.EbookItemID != "ebook-1" {
		t.Fatalf("re-pair after clear failed: %+v %v", pair, err)
	}
}
