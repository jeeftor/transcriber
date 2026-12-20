package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
	"github.com/jeeftor/transcriber/internal/chapters"
	"github.com/jeeftor/transcriber/internal/transcribe"
)

// ChapterValidationEntry explains one baseline chapter reconciliation row.
// EvidenceStart is where the narrator begins the heading; SuggestedStart is
// intentionally earlier by a bounded lead-in because a chapter boundary is a
// playback navigation point, not the first phoneme of narration.
type ChapterValidationEntry struct {
	Index          int     `json:"index"`
	Title          string  `json:"title"`
	CurrentStart   float64 `json:"current_start"`
	CurrentEnd     float64 `json:"current_end"`
	EvidenceStart  float64 `json:"evidence_start,omitempty"`
	EvidenceEnd    float64 `json:"evidence_end,omitempty"`
	SuggestedStart float64 `json:"suggested_start,omitempty"`
	Delta          float64 `json:"delta,omitempty"`
	Confidence     float64 `json:"confidence,omitempty"`
	MatchScore     float64 `json:"match_score,omitempty"`
	Status         string  `json:"status"` // unchanged, correction, weak_match, missing
	EvidenceText   string  `json:"evidence_text,omitempty"`
	EvidenceKind   string  `json:"evidence_kind,omitempty"`
	PauseDuration  float64 `json:"pause_duration,omitempty"`
	PauseBefore    float64 `json:"pause_before,omitempty"`
	PauseAfter     float64 `json:"pause_after,omitempty"`
	Reason         string  `json:"reason,omitempty"`
}

// ChapterValidationArtifact is durable reconciliation evidence. It is stored
// in SQLite, keyed to the exact baseline fingerprint it evaluated, so changing
// chapters in Audiobookshelf makes old validation visibly stale instead of
// silently reusing it.
type ChapterValidationArtifact struct {
	Version               int                           `json:"version"`
	GeneratedAt           time.Time                     `json:"generated_at"`
	ItemID                string                        `json:"item_id"`
	JobID                 string                        `json:"job_id"`
	BaselineSource        string                        `json:"baseline_source"`
	BaselineFingerprint   string                        `json:"baseline_fingerprint"`
	BaselineCount         int                           `json:"baseline_count"`
	ObservationCount      int                           `json:"observation_count"`
	MatchedCount          int                           `json:"matched_count"`
	PauseEvidenceCount    int                           `json:"pause_evidence_count"`
	CorrectionCount       int                           `json:"correction_count"`
	UnchangedCount        int                           `json:"unchanged_count"`
	MissingCount          int                           `json:"missing_count"`
	WeakMatchCount        int                           `json:"weak_match_count"`
	MedianDelta           float64                       `json:"median_delta"`
	MeanAbsDelta          float64                       `json:"mean_abs_delta"`
	ConsistentOffset      bool                          `json:"consistent_offset"`
	Status                string                        `json:"status"`
	Summary               string                        `json:"summary"`
	Entries               []ChapterValidationEntry      `json:"entries"`
	ProposedChapters      []abs.Chapter                 `json:"proposed_chapters"`
	UnmatchedObservations []chapters.HeadingObservation `json:"unmatched_observations,omitempty"`
}

func validationFingerprint(entries []abs.Chapter) string {
	return chapters.FingerprintChapterBoundaries(absChapterBoundaries(entries))
}

func chooseValidationBaseline(detail *ChapterHygieneDetail, source string) ([]abs.Chapter, string, error) {
	source = stringsToLowerDefault(source, "auto")
	switch source {
	case "current":
		if len(detail.Chapters) == 0 {
			return nil, source, errors.New("Audiobookshelf currently has no chapters")
		}
		return absNativeChapters(detail.Chapters), source, nil
	case "lookup":
		if len(detail.LookupChapters) == 0 {
			return nil, source, errors.New("no cached provider lookup; run chapter lookup first")
		}
		return absNativeChapters(detail.LookupChapters), source, nil
	case "auto":
		weak := detail.Item.ChapterKind == chapters.ChapterKindNone || detail.Item.ChapterKind == chapters.ChapterKindSingle || detail.Item.ChapterKind == chapters.ChapterKindFile
		if weak && len(detail.LookupChapters) > 0 {
			return absNativeChapters(detail.LookupChapters), "lookup", nil
		}
		if len(detail.Chapters) > 0 {
			return absNativeChapters(detail.Chapters), "current", nil
		}
		if len(detail.LookupChapters) > 0 {
			return absNativeChapters(detail.LookupChapters), "lookup", nil
		}
		return nil, source, errors.New("no current or provider chapter baseline is available")
	default:
		return nil, source, fmt.Errorf("unknown validation baseline source %q", source)
	}
}

func stringsToLowerDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return strings.ToLower(value)
}

func loadValidationTranscript(jobDir string) (transcribe.Transcript, error) {
	data, err := os.ReadFile(filepath.Join(jobDir, "transcript.json"))
	if err != nil {
		return transcribe.Transcript{}, errors.New("merged transcript artifact is missing")
	}
	var transcript transcribe.Transcript
	if err := json.Unmarshal(data, &transcript); err != nil {
		return transcribe.Transcript{}, fmt.Errorf("decode merged transcript: %w", err)
	}
	return transcript, nil
}

// validationTranscriptUsability classifies what chapter validation can learn
// from a transcript. Timed segments are the minimum: heading observation
// synthesizes approximate word positions inside them. Real word timings
// additionally unlock pause evidence, so a segment-only transcript is usable
// but degraded. A transcript without timed segments at all — for example one
// produced by a backend that returns no timestamps — offers no evidence at
// any position, and validating it would only manufacture confusion.
func validationTranscriptUsability(transcript transcribe.Transcript) (usable bool, degraded bool, reason string) {
	timed := false
	realWords := false
	for _, segment := range transcript.Segments {
		if segment.End > segment.Start {
			timed = true
		}
		if len(segment.Words) > 0 {
			realWords = true
		}
	}
	if !timed {
		return false, false, "the newest transcript has no timing data — the transcription backend did not return segment timestamps, so retranscribe with a timestamp-capable backend to validate chapters"
	}
	if !realWords {
		// Heading observation falls back to evenly distributing tokens inside
		// segments, but pause evidence requires authoritative word timings.
		return true, true, ""
	}
	return true, false, ""
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	ordered := append([]float64(nil), values...)
	sort.Float64s(ordered)
	middle := len(ordered) / 2
	if len(ordered)%2 == 1 {
		return ordered[middle]
	}
	return (ordered[middle-1] + ordered[middle]) / 2
}

func suggestedBoundary(observation chapters.HeadingObservation) float64 {
	return chapters.ObservationBoundary(observation)
}

func bestValidationPause(pauses []chapters.PauseObservation, target, window float64) (chapters.PauseObservation, bool) {
	bestScore := 0.0
	var best chapters.PauseObservation
	found := false
	for _, pause := range pauses {
		if pause.Duration < 1.5 {
			continue
		}
		// The proposed navigation point is the end of silence. Score distance
		// against that same point rather than the pause center; otherwise long
		// structural pauses are penalized merely for being long.
		distance := math.Abs(pause.End - target)
		if distance > window {
			continue
		}
		score := pause.Duration - (distance/window)*math.Min(pause.Duration, 4)
		if score > bestScore {
			bestScore = score
			best = pause
			found = true
		}
	}
	return best, found
}

// validateChapterBaseline reconciles a baseline against transcript evidence.
// It deliberately leaves unmatched chapters unchanged: absence of a spoken
// heading is evidence of uncertainty, not evidence that metadata is wrong.
func validateChapterBaseline(itemID, jobID string, transcript transcribe.Transcript, baseline []abs.Chapter, source string, duration float64) *ChapterValidationArtifact {
	baselineHeadings := make([]chapters.BaselineHeading, 0, len(baseline))
	for index, entry := range baseline {
		baselineHeadings = append(baselineHeadings, chapters.BaselineHeading{Index: index, Title: entry.Title, Start: entry.Start, End: entry.End})
	}
	observations := chapters.ObserveHeadings(transcript)
	pauses := chapters.ObservePauses(transcript)
	matches := chapters.AlignHeadings(baselineHeadings, observations)
	matchesByBaseline := make(map[int]chapters.HeadingMatch, len(matches))
	usedObservations := make(map[float64]bool)
	for _, match := range matches {
		matchesByBaseline[match.BaselineIndex] = match
		usedObservations[match.Observation.Start] = true
	}

	type pauseEvidence struct {
		pause      chapters.PauseObservation
		suggested  float64
		delta      float64
		distance   float64
		consistent bool
	}
	pauseByBaseline := make(map[int]pauseEvidence)
	strongPauseDeltas := make([]float64, 0)
	for index, entry := range baseline {
		if _, spoken := matchesByBaseline[index]; spoken {
			continue
		}
		pause, ok := bestValidationPause(pauses, entry.Start, 12)
		if !ok {
			continue
		}
		evidence := pauseEvidence{pause: pause, suggested: pause.End, delta: pause.End - entry.Start, distance: math.Abs(pause.End - entry.Start)}
		pauseByBaseline[index] = evidence
		if pause.Duration >= 2 && math.Abs(evidence.delta) <= 8 {
			strongPauseDeltas = append(strongPauseDeltas, evidence.delta)
		}
	}
	pauseMedian := 0.0
	consistentPauseOffsets := 0
	if len(strongPauseDeltas) >= 4 {
		pauseMedian = median(strongPauseDeltas)
		for _, delta := range strongPauseDeltas {
			if math.Abs(delta-pauseMedian) <= 0.75 {
				consistentPauseOffsets++
			}
		}
	}
	// A single two-second pause is just a sentence break. Several independent
	// chapter positions with the same pause-derived offset are much stronger
	// evidence that the metadata carries a systematic small offset.
	useConsistentPauseBoost := consistentPauseOffsets >= 4 && consistentPauseOffsets*2 >= len(strongPauseDeltas)

	artifact := &ChapterValidationArtifact{
		Version: 1, GeneratedAt: time.Now().UTC(), ItemID: itemID, JobID: jobID,
		BaselineSource: source, BaselineFingerprint: validationFingerprint(baseline),
		BaselineCount: len(baseline), ObservationCount: len(observations),
		Entries:          make([]ChapterValidationEntry, 0, len(baseline)),
		ProposedChapters: make([]abs.Chapter, 0, len(baseline)),
	}
	deltas := make([]float64, 0, len(matches))
	proposedStarts := make([]float64, len(baseline))
	for index, entry := range baseline {
		row := ChapterValidationEntry{Index: index, Title: entry.Title, CurrentStart: entry.Start, CurrentEnd: entry.End, Status: "missing", Reason: "no matching spoken heading was found"}
		proposed := entry.Start
		if match, ok := matchesByBaseline[index]; ok {
			artifact.MatchedCount++
			observation := match.Observation
			suggested := suggestedBoundary(observation)
			delta := suggested - entry.Start
			confidence := math.Min(0.99, observation.Confidence*0.75+math.Min(match.Score, 1)*0.25)
			row.EvidenceStart = observation.Start
			row.EvidenceEnd = observation.End
			row.SuggestedStart = suggested
			row.Delta = delta
			row.Confidence = confidence
			row.MatchScore = match.Score
			row.EvidenceText = observation.Text
			row.EvidenceKind = "spoken_heading"
			row.PauseBefore = observation.PauseBefore
			row.PauseAfter = observation.PauseAfter
			deltas = append(deltas, delta)
			switch {
			case math.Abs(delta) <= 1:
				row.Status = "unchanged"
				row.Reason = "spoken heading corroborates the current boundary"
				artifact.UnchangedCount++
			case confidence >= 0.65 && match.Score >= 0.68:
				row.Status = "correction"
				row.Reason = "high-confidence spoken heading differs from the current boundary"
				proposed = suggested
				artifact.CorrectionCount++
			default:
				row.Status = "weak_match"
				row.Reason = "possible spoken heading was too weak to trust automatically"
				artifact.WeakMatchCount++
			}
		} else if evidence, ok := pauseByBaseline[index]; ok {
			// Without a spoken heading, a long local pause is positional rather
			// than identity evidence. Very long pauses can stand alone; shorter
			// pauses require the same offset to recur across several chapters.
			pause := evidence.pause
			suggested := evidence.suggested
			delta := evidence.delta
			confidence := 0.46 + math.Min(pause.Duration/4, 1)*0.22 - math.Min(evidence.distance/12, 1)*0.16
			consistent := useConsistentPauseBoost && pause.Duration >= 2 && math.Abs(delta-pauseMedian) <= 0.75
			if consistent {
				confidence += 0.16
			}
			row.EvidenceStart = pause.Start
			row.EvidenceEnd = pause.End
			row.SuggestedStart = suggested
			row.Delta = delta
			row.Confidence = confidence
			row.EvidenceKind = "pause"
			row.PauseDuration = pause.Duration
			row.EvidenceText = fmt.Sprintf("%.1fs pause in narration", pause.Duration)
			artifact.PauseEvidenceCount++
			deltas = append(deltas, delta)
			switch {
			case math.Abs(delta) <= 1:
				row.Status = "unchanged"
				row.Reason = "nearby narration pause corroborates the current boundary"
				artifact.UnchangedCount++
			case confidence >= 0.65:
				row.Status = "correction"
				if consistent {
					row.Reason = "pause-derived offset is consistent across multiple chapters"
				} else {
					row.Reason = "very strong nearby narration pause differs from the current boundary"
				}
				proposed = suggested
				artifact.CorrectionCount++
			default:
				row.Status = "weak_match"
				row.Reason = "nearby narration pause is not strong enough to trust automatically"
				artifact.WeakMatchCount++
			}
		} else {
			artifact.MissingCount++
		}
		proposedStarts[index] = proposed
		artifact.Entries = append(artifact.Entries, row)
	}

	// Rebuild ends from proposed starts. Invalid ordering disables only the
	// affected correction by keeping that chapter unchanged; it does not
	// discard evidence rows.
	for index, entry := range baseline {
		start := proposedStarts[index]
		if index > 0 && start <= proposedStarts[index-1]+0.2 {
			start = baseline[index].Start
			proposedStarts[index] = start
			if artifact.Entries[index].Status == "correction" {
				artifact.Entries[index].Status = "weak_match"
				artifact.Entries[index].Reason = "correction would invert chapter ordering"
				artifact.CorrectionCount--
				artifact.WeakMatchCount++
			}
		}
		end := duration
		if index+1 < len(baseline) {
			end = proposedStarts[index+1]
		}
		if end <= start {
			end = baseline[index].End
		}
		artifact.ProposedChapters = append(artifact.ProposedChapters, abs.Chapter{ID: index, Title: entry.Title, Start: start, End: end})
	}

	artifact.MedianDelta = median(deltas)
	if len(deltas) > 0 {
		var total float64
		for _, delta := range deltas {
			total += math.Abs(delta)
		}
		artifact.MeanAbsDelta = total / float64(len(deltas))
	}
	if len(deltas) >= 3 {
		consistent := 0
		for _, delta := range deltas {
			if math.Abs(delta-artifact.MedianDelta) <= 2 {
				consistent++
			}
		}
		artifact.ConsistentOffset = float64(consistent)/float64(len(deltas)) >= 0.7
	}

	matchedRatio := 0.0
	if len(baseline) > 0 {
		matchedRatio = float64(artifact.MatchedCount) / float64(len(baseline))
	}
	switch {
	case artifact.CorrectionCount > 0 && (artifact.MatchedCount >= 2 || matchedRatio >= 0.3):
		artifact.Status = "corrections_suggested"
	case artifact.CorrectionCount == 0 && matchedRatio >= 0.6:
		artifact.Status = "clean"
	default:
		artifact.Status = "insufficient_evidence"
	}
	evidenceCount := artifact.MatchedCount + artifact.PauseEvidenceCount
	artifact.Summary = fmt.Sprintf("%d/%d chapters with evidence (%d spoken, %d pause); median delta %+.1fs; %d corrections", evidenceCount, len(baseline), artifact.MatchedCount, artifact.PauseEvidenceCount, artifact.MedianDelta, artifact.CorrectionCount)

	// Include a small sample of unused observations. These are often real
	// headings missing from the baseline, but they can also be narrative
	// references, so they are display-only evidence.
	for _, observation := range observations {
		if usedObservations[observation.Start] || len(artifact.UnmatchedObservations) >= 25 {
			continue
		}
		artifact.UnmatchedObservations = append(artifact.UnmatchedObservations, observation)
	}
	return artifact
}

// recordChapterValidationUnavailable persists a definitive negative answer so
// the dashboard explains why validation cannot help this book instead of
// failing silently or repeating the same error on every attempt.
func recordChapterValidationUnavailable(ctx context.Context, db *sql.DB, itemID, jobID, reason string) error {
	_, err := db.ExecContext(ctx, `UPDATE chapter_hygiene_items SET validation_status='unavailable', validation_checked_at=?, validation_job_id=?, validation_json='', validation_summary=?, validation_baseline_source='', validation_baseline_fingerprint='' WHERE item_id=?`,
		time.Now().Unix(), jobID, reason, itemID)
	return err
}

func recordChapterValidation(ctx context.Context, db *sql.DB, itemID, jobID string, artifact *ChapterValidationArtifact) error {
	data, err := json.Marshal(artifact)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE chapter_hygiene_items SET validation_status=?, validation_checked_at=?, validation_job_id=?, validation_json=?, validation_summary=?, validation_baseline_source=?, validation_baseline_fingerprint=? WHERE item_id=?`,
		artifact.Status, artifact.GeneratedAt.Unix(), jobID, string(data), artifact.Summary, artifact.BaselineSource, artifact.BaselineFingerprint, itemID)
	return err
}
