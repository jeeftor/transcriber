package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jeeftor/transcriber/internal/epub"
	"github.com/jeeftor/transcriber/internal/transcribe"
)

// correctionArtifact is the durable corrections.json record.
type correctionArtifact struct {
	EbookItemID string                   `json:"ebook_item_id"`
	EbookTitle  string                   `json:"ebook_title,omitempty"`
	EbookPath   string                   `json:"-"`
	Terms       int                      `json:"vocabulary_terms"`
	Corrections []transcribe.Correction  `json:"corrections"`
	TotalFixed  int                      `json:"total_replacements"`
	CorrectedAt time.Time                `json:"corrected_at"`
}

// applyEbookCorrection runs the conservative vocabulary-correction pass for
// paired jobs. It never modifies the pristine transcript artifacts: corrected
// variants are written alongside them and publishing prefers them. Every
// failure degrades silently — correction is an enhancement layer, never a
// reason to fail transcription.
func (m *Manager) applyEbookCorrection(ctx context.Context, id string, merged transcribe.Transcript, parts []transcribe.Transcript, job *Job) {
	if job.ABS == nil || job.ABS.ItemID == "" || m.ebookResolver == nil {
		return
	}
	pair, err := m.store.PairForItem(job.ABS.ItemID)
	if err != nil || pair == nil || pair.EbookItemID == "" {
		return
	}
	serverPath, err := m.store.EbookServerPath(pair.EbookItemID)
	if err != nil || serverPath == "" {
		return
	}
	localPath := m.ebookResolver(serverPath)
	if localPath == "" {
		m.addJobEvent(id, "correction", "backing ebook is not directly readable; correction skipped", 0, "")
		return
	}
	stat, err := os.Stat(localPath)
	if err != nil || stat.Size() == 0 || stat.Size() > 300<<20 {
		return
	}
	book, err := epub.Open(localPath)
	if err != nil {
		m.addJobEvent(id, "correction", fmt.Sprintf("ebook parse failed; correction skipped"), 0, "")
		return
	}
	vocabulary := epub.ExtractBookVocabulary(book, epub.DefaultVocabularyOptions())
	if len(vocabulary) == 0 {
		return
	}

	// Correct deep copies; pristine artifacts stay byte-identical.
	correctedMerged, err := copyTranscript(merged)
	if err != nil {
		return
	}
	corrections := transcribe.CorrectTranscript(&correctedMerged, book, vocabulary)
	if len(corrections) == 0 {
		return
	}
	correctedParts := make([]transcribe.Transcript, 0, len(parts))
	for _, part := range parts {
		copied, err := copyTranscript(part)
		if err != nil {
			return
		}
		transcribe.CorrectTranscript(&copied, book, vocabulary)
		correctedParts = append(correctedParts, copied)
	}

	jobDir := m.store.JobDir(id)
	total := 0
	for _, correction := range corrections {
		total += correction.Count
	}
	artifact := correctionArtifact{
		EbookItemID: pair.EbookItemID,
		EbookTitle:  pair.EbookTitle,
		Terms:       len(vocabulary),
		Corrections: corrections,
		TotalFixed:  total,
		CorrectedAt: time.Now().UTC(),
	}
	if data, err := json.MarshalIndent(artifact, "", "  "); err == nil {
		_ = writeFileAtomic(filepath.Join(jobDir, "corrections.json"), data, 0o644)
	}
	if err := writeCorrectedOutputs(jobDir, correctedMerged, correctedParts, job.Files, m.wordVTT); err != nil {
		m.addJobEvent(id, "correction", "corrected artifact write failed", 0, "")
		return
	}
	m.addJobEvent(id, "correction", fmt.Sprintf("applied %d vocabulary corrections (%d distinct) using backing ebook", total, len(corrections)), 0, "")
	_ = m.store.Update(id, func(j *Job) {
		j.CorrectionCount = total
	})
	_ = ctx
}

func copyTranscript(in transcribe.Transcript) (transcribe.Transcript, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return transcribe.Transcript{}, err
	}
	var out transcribe.Transcript
	if err := json.Unmarshal(data, &out); err != nil {
		return transcribe.Transcript{}, err
	}
	return out, nil
}

// writeCorrectedOutputs mirrors writeTranscriptOutputs for corrected variants.
func writeCorrectedOutputs(jobDir string, merged transcribe.Transcript, parts []transcribe.Transcript, files []AudioFile, wordVTT bool) error {
	renderOptions := transcribe.RenderOptions{WordTimestamps: wordVTT}
	jsonData, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return err
	}
	outputs := map[string][]byte{
		"transcript.corrected.json": jsonData,
		"transcript.corrected.txt":  []byte(transcribe.RenderText(merged)),
		"transcript.corrected.srt":  []byte(transcribe.RenderSRT(merged)),
		"transcript.corrected.vtt":  []byte(transcribe.RenderVTTWithOptions(merged, renderOptions)),
	}
	for name, data := range outputs {
		if err := writeFileAtomic(filepath.Join(jobDir, name), data, 0o644); err != nil {
			return err
		}
	}
	filesDir := filepath.Join(jobDir, "files")
	for index, part := range parts {
		if index >= len(files) {
			break
		}
		part = transcribe.NormalizeTimings(part)
		base := fmt.Sprintf("%03d", index+1)
		perFile := map[string][]byte{
			base + ".corrected.srt": []byte(transcribe.RenderSRT(part)),
			base + ".corrected.vtt": []byte(transcribe.RenderVTTWithOptions(part, renderOptions)),
		}
		for name, data := range perFile {
			if err := writeFileAtomic(filepath.Join(filesDir, name), data, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

// EbookServerPath returns the stored ABS-side path for an ebook item.
func (s *Store) EbookServerPath(ebookItemID string) (string, error) {
	var path string
	err := s.db.QueryRow(`SELECT COALESCE(server_path,'') FROM ebook_items WHERE item_id=?`, ebookItemID).Scan(&path)
	return path, err
}
