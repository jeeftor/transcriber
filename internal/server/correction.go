package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jeeftor/transcriber/internal/epub"
	"github.com/jeeftor/transcriber/internal/transcribe"
)

// correctionArtifact is the durable corrections.json record.
type correctionArtifact struct {
	EbookItemID   string                  `json:"ebook_item_id"`
	EbookTitle    string                  `json:"ebook_title,omitempty"`
	EbookVersion  string                  `json:"ebook_version,omitempty"`
	TranscriptSHA string                  `json:"transcript_sha256,omitempty"`
	SidecarSHA    map[string]string       `json:"sidecar_sha256,omitempty"`
	Terms         int                     `json:"vocabulary_terms"`
	Corrections   []transcribe.Correction `json:"corrections"`
	TotalFixed    int                     `json:"total_replacements"`
	CorrectedAt   time.Time               `json:"corrected_at"`
	Comparison    *epubComparison         `json:"comparison,omitempty"`
}

type epubComparison struct {
	Duration      float64 `json:"duration_seconds"`
	TotalCues     int     `json:"total_cues"`
	ChangedCues   int     `json:"changed_cues"`
	ChangedByTime [12]int `json:"changed_by_time"`
}

func compareEPUBCorrections(original, corrected transcribe.Transcript, wordVTT bool) *epubComparison {
	comparison := &epubComparison{Duration: original.Duration, TotalCues: len(original.Segments)}
	for i, cue := range original.Segments {
		updated := corrected.Segments[i]
		if cue.Text == updated.Text && (!wordVTT || slices.Equal(cue.Words, updated.Words)) {
			continue
		}
		comparison.ChangedCues++
		if comparison.Duration > 0 {
			count := len(comparison.ChangedByTime)
			position := min(1, max(0, cue.Start)/comparison.Duration)
			bucket := min(count-1, int(position*float64(count)))
			comparison.ChangedByTime[bucket]++
		}
	}
	return comparison
}

// applyEbookCorrection runs the conservative vocabulary-correction pass for
// paired jobs. It never modifies the pristine transcript artifacts: corrected
// variants are written alongside them and publishing prefers them. Every
// failure degrades silently — correction is an enhancement layer, never a
// reason to fail transcription.
const maxCorrectionEPUBSize = 300 << 20

type correctionInput struct {
	itemID  string
	title   string
	ino     string
	path    string
	version string
}

func (m *Manager) correctionSource(ctx context.Context, job Job) *correctionInput {
	if job.ABS == nil || job.ABS.ItemID == "" {
		return nil
	}
	pair, _ := m.store.PairForItem(job.ABS.ItemID)
	itemID := job.ABS.ItemID
	if pair != nil && pair.Manual {
		itemID = pair.EbookItemID
	}
	if m.absClient == nil {
		if pair == nil || pair.EbookItemID == "" {
			return nil
		}
		serverPath, err := m.store.EbookServerPath(pair.EbookItemID)
		if err != nil {
			return nil
		}
		source := &correctionInput{itemID: pair.EbookItemID, title: pair.EbookTitle}
		m.resolveCorrectionPath(source, serverPath)
		if source.path == "" {
			return nil
		}
		return source
	}
	item, err := m.absClient.Item(ctx, itemID)
	if err == nil && itemEPUB(item) == nil && pair != nil && pair.EbookItemID != "" && pair.EbookItemID != itemID {
		item, err = m.absClient.Item(ctx, pair.EbookItemID)
	}
	if err != nil {
		return nil
	}
	file := itemEPUB(item)
	if file == nil || file.Metadata.Size > maxCorrectionEPUBSize {
		return nil
	}
	source := &correctionInput{
		itemID: item.ID, title: item.Media.Metadata.Title, ino: file.Ino,
		version: fmt.Sprintf("%s:%d:%d", file.Ino, file.Metadata.Size, file.Metadata.MtimeMs),
	}
	m.resolveCorrectionPath(source, file.Metadata.Path)
	if source.path == "" && source.ino == "" {
		return nil
	}
	return source
}

func (m *Manager) resolveCorrectionPath(source *correctionInput, serverPath string) {
	if m.ebookResolver == nil || serverPath == "" {
		return
	}
	path := m.ebookResolver(serverPath)
	fingerprint, err := fingerprintAudioFile(path)
	if err == nil && fingerprint.Size > 0 && fingerprint.Size <= maxCorrectionEPUBSize {
		source.path = path
		source.version += ":" + formatAudioFingerprint(fingerprint)
	}
}

func (m *Manager) loadCorrectionBook(ctx context.Context, source *correctionInput, dir string) (*epub.Book, error) {
	if source.path != "" {
		return epub.Open(source.path)
	}
	body, size, err := m.absClient.DownloadFile(ctx, source.itemID, source.ino)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	if size > maxCorrectionEPUBSize {
		return nil, errors.New("EPUB download exceeds the correction size limit")
	}
	file, err := os.CreateTemp(dir, ".ebook-*.epub")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	written, err := io.Copy(file, io.LimitReader(body, maxCorrectionEPUBSize+1))
	if err != nil {
		return nil, err
	}
	if written > maxCorrectionEPUBSize {
		return nil, errors.New("EPUB download exceeds the correction size limit")
	}
	return epub.Parse(file, written)
}

func (m *Manager) applyEbookCorrection(ctx context.Context, id string, merged transcribe.Transcript, parts []transcribe.Transcript, job *Job) *correctionArtifact {
	m.correctionMu.Lock()
	defer m.correctionMu.Unlock()
	if ctx.Err() != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	source := m.correctionSource(ctx, *job)
	if source == nil {
		return nil
	}
	jobDir := m.store.JobDir(id)
	transcriptSHA, err := artifactSHA(filepath.Join(jobDir, "transcript.json"))
	if err != nil {
		return nil
	}
	book, err := m.loadCorrectionBook(ctx, source, jobDir)
	if err != nil {
		m.addJobEvent(id, "correction", "EPUB could not be read; correction skipped", 0, "")
		return nil
	}
	vocabulary := epub.ExtractBookVocabulary(book, epub.DefaultVocabularyOptions())
	if len(vocabulary) == 0 {
		return nil
	}

	// Correct deep copies; pristine artifacts stay byte-identical.
	correctedMerged, err := copyTranscript(merged)
	if err != nil {
		return nil
	}
	corrections := transcribe.CorrectTranscript(&correctedMerged, book, vocabulary)
	if len(corrections) == 0 {
		m.addJobEvent(id, "epub-compare", fmt.Sprintf("EPUB vocabulary comparison changed 0 of %d transcript cues", len(merged.Segments)), 0, "")
		return nil
	}
	correctedParts := make([]transcribe.Transcript, 0, len(parts))
	for _, part := range parts {
		copied, err := copyTranscript(part)
		if err != nil {
			return nil
		}
		transcribe.CorrectTranscript(&copied, book, vocabulary)
		correctedParts = append(correctedParts, copied)
	}

	current := m.correctionSource(ctx, *job)
	if ctx.Err() != nil || current == nil || current.itemID != source.itemID || current.version != source.version {
		return nil
	}
	total := 0
	for _, correction := range corrections {
		total += correction.Count
	}
	artifact := correctionArtifact{
		EbookItemID:   source.itemID,
		EbookTitle:    source.title,
		EbookVersion:  source.version,
		TranscriptSHA: transcriptSHA,
		Terms:         len(vocabulary),
		Corrections:   corrections,
		TotalFixed:    total,
		CorrectedAt:   time.Now().UTC(),
		Comparison:    compareEPUBCorrections(merged, correctedMerged, m.wordVTT),
	}
	if err := writeCorrectedOutputs(jobDir, correctedMerged, correctedParts, job.Files, m.wordVTT); err != nil {
		m.addJobEvent(id, "correction", "corrected artifact write failed", 0, "")
		return nil
	}
	artifact.SidecarSHA, err = correctedSidecarSHAs(jobDir, len(job.Files))
	if err != nil {
		return nil
	}
	data, err := json.MarshalIndent(artifact, "", "  ")
	if err != nil || writeFileAtomic(filepath.Join(jobDir, "corrections.json"), data, 0o644) != nil {
		m.addJobEvent(id, "correction", "correction report write failed", 0, "")
		return nil
	}
	_ = m.store.Update(id, func(j *Job) {
		j.CorrectionCount = total
		appendJobEvent(j, "epub-compare", fmt.Sprintf("EPUB vocabulary corrections changed %d of %d transcript cues", artifact.Comparison.ChangedCues, artifact.Comparison.TotalCues), 0, "")
	})
	return &artifact
}

func correctedSidecarSHAs(jobDir string, count int) (map[string]string, error) {
	hashes := make(map[string]string, count*2)
	for i := range count {
		for _, format := range []string{"srt", "vtt"} {
			name := fmt.Sprintf("%03d.corrected.%s", i+1, format)
			hash, err := artifactSHA(filepath.Join(jobDir, "files", name))
			if err != nil {
				return nil, err
			}
			hashes[name] = hash
		}
	}
	return hashes, nil
}

func artifactSHA(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func (m *Manager) currentCorrection(ctx context.Context, job Job) *correctionArtifact {
	if ctx.Err() != nil || job.Status != StatusComplete {
		return nil
	}
	dir := m.store.JobDir(job.ID)
	data, err := os.ReadFile(filepath.Join(dir, "corrections.json"))
	var artifact correctionArtifact
	if err != nil || json.Unmarshal(data, &artifact) != nil || artifact.TranscriptSHA == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	source := m.correctionSource(ctx, job)
	if source == nil || artifact.EbookItemID != source.itemID || artifact.EbookVersion != source.version {
		return nil
	}
	hash, err := artifactSHA(filepath.Join(dir, "transcript.json"))
	if err != nil || hash != artifact.TranscriptSHA {
		return nil
	}
	hashes, err := correctedSidecarSHAs(dir, len(job.Files))
	if err != nil || !maps.Equal(hashes, artifact.SidecarSHA) {
		return nil
	}
	return &artifact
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
