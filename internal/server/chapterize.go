package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jeeftor/transcriber/internal/chapters"
	"github.com/jeeftor/transcriber/internal/transcribe"
)

// ChapterArtifact is the durable chapters.json written after transcription.
// Exactly one primary source is chosen; the other evidence is preserved for
// the review UI so users can compare before uploading to Audiobookshelf.
type ChapterArtifact struct {
	Source             string               `json:"source"` // cue, embedded, transcript, none
	Candidates         []chapters.Candidate `json:"candidates"`
	Heuristic          []chapters.Candidate `json:"heuristic_candidates,omitempty"`
	CueFile            string               `json:"cue_file,omitempty"`
	EmbeddedFiles      int                  `json:"embedded_files,omitempty"`
	TranscriptDuration float64              `json:"duration"`
}

// detectJobChapters collects chapter evidence after a successful merge and
// writes chapters.json. Detection failure never fails the job: chapters are
// a convenience artifact layered on top of the authoritative transcript.
func (m *Manager) detectJobChapters(ctx context.Context, id string, merged transcribe.Transcript, parts []transcribe.Transcript, job *Job) {
	artifact := ChapterArtifact{
		Source:             "none",
		TranscriptDuration: merged.Duration,
	}

	heuristic := chapters.Detect(merged)

	// Embedded chapters: probe each source file and rebase by cumulative
	// part offsets, matching transcribe.Merge exactly.
	var embedded []chapters.Candidate
	embeddedFiles := 0
	if m.chunking.Tools != nil {
		var offset float64
		for index, file := range job.Files {
			if file.Path == "" || index >= len(parts) {
				continue
			}
			probeCtx, cancel := context.WithTimeout(ctx, probeChapterTimeout)
			found, err := m.chunking.Tools.ProbeChapters(probeCtx, file.Path)
			cancel()
			if err == nil && len(found) > 0 {
				embeddedFiles++
				for _, entry := range found {
					title := entry.Title
					if title == "" {
						title = fmt.Sprintf("Chapter %d", len(embedded)+1)
					}
					embedded = append(embedded, chapters.Candidate{
						Title:      title,
						Start:      entry.Start + offset,
						End:        entry.End + offset,
						Marker:     "embedded",
						Confidence: 0.9,
						Evidence:   []string{"embedded metadata in " + filepath.Base(file.Path)},
					})
				}
			}
			if parts[index].Duration > 0 {
				offset += parts[index].Duration
			}
		}
		for i := range embedded {
			embedded[i].Index = i + 1
		}
	}

	// Cue sheets: look beside direct-read source audio for .cue/.cue.txt.
	cueCandidates, cueFile := m.findCueChapters(job, merged.Duration)

	switch {
	case len(cueCandidates) > 0:
		artifact.Source = "cue"
		artifact.Candidates = cueCandidates
		artifact.CueFile = cueFile
	case len(embedded) > 0:
		artifact.Source = "embedded"
		artifact.Candidates = embedded
		artifact.EmbeddedFiles = embeddedFiles
	case len(heuristic) > 0:
		artifact.Source = "transcript"
		artifact.Candidates = heuristic
	}
	// Heuristic evidence is preserved whenever it is not already the primary
	// source, so the review UI can corroborate exact boundaries against what
	// the narrator actually said.
	if artifact.Source != "transcript" && len(heuristic) > 0 {
		artifact.Heuristic = heuristic
	}

	if len(artifact.Candidates) == 0 {
		return
	}
	data, err := json.MarshalIndent(artifact, "", "  ")
	if err != nil {
		return
	}
	if err := writeFileAtomic(filepath.Join(m.store.JobDir(id), "chapters.json"), data, 0o644); err != nil {
		return
	}
	m.addJobEvent(id, "chapters", fmt.Sprintf("detected %d chapter candidates from %s evidence", len(artifact.Candidates), artifact.Source), 0, "")
	_ = m.store.Update(id, func(j *Job) {
		j.ChapterCount = len(artifact.Candidates)
		j.ChapterSource = artifact.Source
	})
}

const probeChapterTimeout = 30e9 // 30s in nanoseconds; ffprobe chapter reads are header-only

// findCueChapters scans the directories of directly readable source files
// for cue sheets. Only cues whose timeline plausibly fits the merged
// duration are used: a cue for a different rip is worse than no cue.
func (m *Manager) findCueChapters(job *Job, duration float64) ([]chapters.Candidate, string) {
	seen := make(map[string]bool)
	for _, file := range job.Files {
		if file.Path == "" {
			continue
		}
		dir := filepath.Dir(file.Path)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			lower := strings.ToLower(name)
			if !strings.HasSuffix(lower, ".cue") && !strings.HasSuffix(lower, ".cue.txt") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				continue
			}
			parsed, err := chapters.ParseCue(data)
			if err != nil || len(parsed) == 0 {
				continue
			}
			// Plausibility: the final cue start must lie inside the program.
			// Anything beyond the merged duration belongs to a different rip.
			if duration > 0 && parsed[len(parsed)-1].Start >= duration {
				continue
			}
			return chapters.FromCue(parsed, duration), name
		}
	}
	return nil, ""
}

// readChapterArtifact loads chapters.json for API responses.
func readChapterArtifact(jobDir string) (*ChapterArtifact, error) {
	data, err := os.ReadFile(filepath.Join(jobDir, "chapters.json"))
	if err != nil {
		return nil, err
	}
	var artifact ChapterArtifact
	if err := json.Unmarshal(data, &artifact); err != nil {
		return nil, err
	}
	sort.SliceStable(artifact.Candidates, func(i, j int) bool { return artifact.Candidates[i].Start < artifact.Candidates[j].Start })
	return &artifact, nil
}
