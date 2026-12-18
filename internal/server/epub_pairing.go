package server

import (
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jeeftor/transcriber/internal/abs"
)

// EbookItem is a scanned ebook-only library entry (the separate Books
// library) or an ebook file attached to an audiobook item.
type EbookItem struct {
	ItemID      string    `json:"item_id"`
	LibraryID   string    `json:"library_id"`
	LibraryName string    `json:"library_name,omitempty"`
	Title       string    `json:"title"`
	Author      string    `json:"author,omitempty"`
	Format      string    `json:"format"` // epub, pdf, etc.
	Filename    string    `json:"filename,omitempty"`
	ServerPath  string    `json:"-"`
	LastScan    time.Time `json:"last_scan"`
}

// EbookPair links an audiobook item to a backing ebook item.
type EbookPair struct {
	AudioItemID string  `json:"audio_item_id"`
	EbookItemID string  `json:"ebook_item_id"`
	Confidence  float64 `json:"confidence"`
	Manual      bool    `json:"manual"`
	AudioTitle  string  `json:"audio_title,omitempty"`
	EbookTitle  string  `json:"ebook_title,omitempty"`
}

const ebookSchema = `
CREATE TABLE IF NOT EXISTS ebook_items (
    item_id TEXT PRIMARY KEY,
    library_id TEXT NOT NULL,
    library_name TEXT,
    title TEXT,
    author TEXT,
    format TEXT,
    filename TEXT,
    server_path TEXT,
    last_scan INTEGER
);
CREATE TABLE IF NOT EXISTS ebook_pairs (
    audio_item_id TEXT PRIMARY KEY,
    ebook_item_id TEXT,
    confidence REAL,
    manual INTEGER DEFAULT 0,
    paired_at INTEGER
);
`

func ensureEbookSchema(db *sql.DB) error {
	_, err := db.Exec(ebookSchema)
	return err
}

// recordEbook upserts one ebook-only item during scanning.
func recordEbook(db *sql.DB, library abs.Library, item *abs.LibraryItem, format, filename, serverPath string) error {
	_, err := db.Exec(`
		INSERT INTO ebook_items(item_id, library_id, library_name, title, author, format, filename, server_path, last_scan)
		VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(item_id) DO UPDATE SET
			library_id=excluded.library_id, library_name=excluded.library_name,
			title=excluded.title, author=excluded.author, format=excluded.format,
			filename=excluded.filename, server_path=excluded.server_path, last_scan=excluded.last_scan`,
		item.ID, library.ID, library.Name, item.Media.Metadata.Title, item.Media.Metadata.AuthorName,
		format, filename, serverPath, time.Now().Unix())
	return err
}

// normalizedTitle produces the comparison key for cross-library matching:
// lowercase, series/parenthetical/bracket noise removed, non-alphanumeric
// collapsed. Unicode letters are preserved.
var nonAlphanumeric = regexp.MustCompile(`[^\p{L}\p{N}]+`)

const minimumEbookMatchConfidence = 0.75

func normalizedTitle(title string) string {
	title = strings.ToLower(title)
	// Drop bracketed annotations: [B09W38M1DR], (Unabridged), {series}.
	for _, pair := range [][2]string{{"[", "]"}, {"(", ")"}, {"{", "}"}} {
		for {
			start := strings.Index(title, pair[0])
			end := strings.Index(title, pair[1])
			if start < 0 || end <= start {
				break
			}
			title = title[:start] + title[end+1:]
		}
	}
	// Drop everything after a colon or dash-separated series suffix only when
	// what follows looks like series bookkeeping rather than the title.
	title = nonAlphanumeric.ReplaceAllString(title, " ")
	return strings.Join(strings.Fields(title), " ")
}

func normalizedAuthor(author string) string {
	author = strings.ToLower(author)
	author = nonAlphanumeric.ReplaceAllString(author, " ")
	fields := strings.Fields(author)
	// Sort name parts so "Willis, Connie" and "Connie Willis" compare equal.
	sort.Strings(fields)
	return strings.Join(fields, " ")
}

// MatchConfidence scores a candidate pairing. It is deliberately transparent:
// exact normalized title dominates; containment handles subtitle variations;
// author agreement raises confidence but never creates a match alone.
func MatchConfidence(audioTitle, audioAuthor, ebookTitle, ebookAuthor string) float64 {
	at := normalizedTitle(audioTitle)
	et := normalizedTitle(ebookTitle)
	if at == "" || et == "" {
		return 0
	}
	var confidence float64
	switch {
	case at == et:
		confidence = 0.85
	case strings.Contains(at, et) || strings.Contains(et, at):
		shorter := len(at)
		if len(et) < shorter {
			shorter = len(et)
		}
		longer := len(at)
		if len(et) > longer {
			longer = len(et)
		}
		// A short title contained in a much longer one is weak evidence.
		ratio := float64(shorter) / float64(longer)
		if ratio < 0.4 {
			return 0
		}
		confidence = 0.5 + 0.25*ratio
	default:
		return 0
	}
	aa := normalizedAuthor(audioAuthor)
	ea := normalizedAuthor(ebookAuthor)
	if aa != "" && ea != "" {
		if aa == ea {
			confidence += 0.15
		} else if strings.Contains(aa, ea) || strings.Contains(ea, aa) {
			confidence += 0.08
		} else {
			// Same title but clearly different authors is suspicious.
			confidence -= 0.2
		}
	}
	if confidence > 1 {
		confidence = 1
	}
	if confidence < 0 {
		confidence = 0
	}
	return roundConfidence(confidence)
}

func roundConfidence(value float64) float64 {
	return float64(int(value*100+0.5)) / 100
}

// Repair computes automatic pairs for all scanned audiobook items against
// all scanned ebooks. Manual pairs are never overwritten. Called after scans.
func (s *Scanner) Repair() error {
	audioRows, err := s.db.Query(`SELECT item_id, title, author FROM inventory_items WHERE audio_files > 0`)
	if err != nil {
		return err
	}
	type audioRow struct{ id, title, author string }
	var audios []audioRow
	for audioRows.Next() {
		var row audioRow
		var title, author sql.NullString
		if err := audioRows.Scan(&row.id, &title, &author); err != nil {
			audioRows.Close()
			return err
		}
		row.title, row.author = title.String, author.String
		audios = append(audios, row)
	}
	audioRows.Close()

	ebookRows, err := s.db.Query(`SELECT item_id, title, author FROM ebook_items WHERE lower(format)='epub'`)
	if err != nil {
		return err
	}
	type ebookRow struct{ id, title, author string }
	var ebooks []ebookRow
	for ebookRows.Next() {
		var row ebookRow
		var title, author sql.NullString
		if err := ebookRows.Scan(&row.id, &title, &author); err != nil {
			ebookRows.Close()
			return err
		}
		row.title, row.author = title.String, author.String
		ebooks = append(ebooks, row)
	}
	ebookRows.Close()

	for _, audio := range audios {
		best := 0.0
		bestID := ""
		ambiguous := false
		for _, ebook := range ebooks {
			confidence := MatchConfidence(audio.title, audio.author, ebook.title, ebook.author)
			if confidence > best {
				best = confidence
				bestID = ebook.id
				ambiguous = false
			} else if confidence == best && confidence > 0 && ebook.id != bestID {
				ambiguous = true
			}
		}
		if best < minimumEbookMatchConfidence || ambiguous {
			bestID = ""
			best = 0
		}
		_, err := s.db.Exec(`
			INSERT INTO ebook_pairs(audio_item_id, ebook_item_id, confidence, manual, paired_at)
			VALUES(?,?,?,0,?)
			ON CONFLICT(audio_item_id) DO UPDATE SET
				ebook_item_id=excluded.ebook_item_id, confidence=excluded.confidence, paired_at=excluded.paired_at
			WHERE ebook_pairs.manual=0`,
			audio.id, bestID, best, time.Now().Unix())
		if err != nil {
			return err
		}
	}
	return nil
}

// PairForItem returns the stored pair for one audiobook item, if any.
func (s *Store) PairForItem(audioItemID string) (*EbookPair, error) {
	row := s.db.QueryRow(`
		SELECT p.audio_item_id, p.ebook_item_id, p.confidence, p.manual, e.title
		FROM ebook_pairs p LEFT JOIN ebook_items e ON e.item_id=p.ebook_item_id
		WHERE p.audio_item_id=?`, audioItemID)
	var pair EbookPair
	var ebookID, ebookTitle sql.NullString
	var confidence sql.NullFloat64
	var manual int
	if err := row.Scan(&pair.AudioItemID, &ebookID, &confidence, &manual, &ebookTitle); err != nil {
		return nil, err
	}
	pair.EbookItemID = ebookID.String
	pair.Confidence = confidence.Float64
	pair.Manual = manual != 0
	pair.EbookTitle = ebookTitle.String
	return &pair, nil
}

func (s *Store) inventoryPairs() (map[string]EbookPair, error) {
	rows, err := s.db.Query(`
		SELECT p.audio_item_id, p.ebook_item_id, COALESCE(p.confidence,0), COALESCE(p.manual,0), COALESCE(e.title,'')
		FROM ebook_pairs p JOIN ebook_items e ON e.item_id=p.ebook_item_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pairs := make(map[string]EbookPair)
	for rows.Next() {
		var pair EbookPair
		if err := rows.Scan(&pair.AudioItemID, &pair.EbookItemID, &pair.Confidence, &pair.Manual, &pair.EbookTitle); err != nil {
			return nil, err
		}
		pairs[pair.AudioItemID] = pair
	}
	return pairs, rows.Err()
}

// SetManualPair records or clears a human-chosen pairing.
func (s *Store) SetManualPair(audioItemID, ebookItemID string) error {
	if ebookItemID == "" {
		_, err := s.db.Exec(`DELETE FROM ebook_pairs WHERE audio_item_id=?`, audioItemID)
		return err
	}
	var exists int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM ebook_items WHERE item_id=? AND lower(format)='epub'`, ebookItemID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return fmt.Errorf("ebook item %s not found", ebookItemID)
	}
	_, err := s.db.Exec(`
		INSERT INTO ebook_pairs(audio_item_id, ebook_item_id, confidence, manual, paired_at)
		VALUES(?,?,1,1,?)
		ON CONFLICT(audio_item_id) DO UPDATE SET ebook_item_id=excluded.ebook_item_id, confidence=1, manual=1, paired_at=excluded.paired_at`,
		audioItemID, ebookItemID, time.Now().Unix())
	return err
}

// ListEbooks returns all scanned ebook items for the pairing picker.
func (s *Store) ListEbooks() ([]EbookItem, error) {
	rows, err := s.db.Query(`SELECT item_id, library_id, library_name, title, author, format, filename, last_scan FROM ebook_items ORDER BY author, title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []EbookItem
	for rows.Next() {
		var item EbookItem
		var libraryName, title, author, format, filename sql.NullString
		var lastScan sql.NullInt64
		if err := rows.Scan(&item.ItemID, &item.LibraryID, &libraryName, &title, &author, &format, &filename, &lastScan); err != nil {
			return nil, err
		}
		item.LibraryName = libraryName.String
		item.Title = title.String
		item.Author = author.String
		item.Format = format.String
		item.Filename = filename.String
		if lastScan.Valid {
			item.LastScan = time.Unix(lastScan.Int64, 0)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

var _ = unicode.IsLetter // retained for normalization helpers
