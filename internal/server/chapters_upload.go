package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/jeeftor/transcriber/internal/abs"
)

// chapterUploadRequest carries the user-reviewed chapter list. Titles and
// timestamps arrive from the review UI exactly as edited — the server
// revalidates everything because the browser is untrusted input.
type chapterUploadRequest struct {
	Chapters []chapterUploadEntry `json:"chapters"`
}

type chapterUploadEntry struct {
	Title string  `json:"title"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// validateUploadChapters enforces the invariants Audiobookshelf and humans
// both need: non-empty titles, monotonic positive times, sane bounds. The
// first chapter need not start at zero — opening credits before chapter one
// are normal — but times must be strictly increasing.
func validateUploadChapters(entries []chapterUploadEntry, duration float64) error {
	if len(entries) == 0 {
		return errors.New("no chapters supplied")
	}
	if len(entries) > 2000 {
		return errors.New("chapter count exceeds 2000; refusing implausible upload")
	}
	previous := -1.0
	for index, entry := range entries {
		if entry.Start < 0 || entry.End < 0 {
			return fmt.Errorf("chapter %d has negative time", index+1)
		}
		if entry.Start <= previous {
			return fmt.Errorf("chapter %d start %.2f is not strictly increasing", index+1, entry.Start)
		}
		if entry.End <= entry.Start {
			return fmt.Errorf("chapter %d end %.2f must exceed start %.2f", index+1, entry.End, entry.Start)
		}
		if duration > 0 && entry.Start >= duration+1 {
			return fmt.Errorf("chapter %d starts beyond the end of the audio", index+1)
		}
		if len([]rune(entry.Title)) > 500 {
			return fmt.Errorf("chapter %d title exceeds 500 characters", index+1)
		}
		previous = entry.Start
	}
	return nil
}

func (s *Server) handleUploadChapters(w http.ResponseWriter, r *http.Request) {
	if !s.requireABS(w) {
		return
	}
	job, err := s.manager.Store().Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if job.Status != StatusComplete {
		writeError(w, http.StatusConflict, errors.New("only complete jobs can upload chapters"))
		return
	}
	if job.ABS == nil || job.ABS.ItemID == "" {
		writeError(w, http.StatusConflict, errors.New("job is not linked to an Audiobookshelf item"))
		return
	}
	var request chapterUploadRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("decode request: %w", err))
		return
	}
	sort.SliceStable(request.Chapters, func(i, j int) bool { return request.Chapters[i].Start < request.Chapters[j].Start })
	if err := validateUploadChapters(request.Chapters, job.Duration); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	// Backup first, always: fetch the item's current chapter list and persist
	// it as a job artifact before any mutation. Even a failed upload leaves
	// recovery evidence.
	item, err := s.config.ABSClient.Item(r.Context(), job.ABS.ItemID)
	if err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	backupPayload, err := json.MarshalIndent(map[string]any{
		"item_id":      job.ABS.ItemID,
		"backed_up":    time.Now().UTC(),
		"job_id":       job.ID,
		"num_chapters": item.Media.NumChapters,
		"chapters":     item.Media.Chapters,
	}, "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("encode chapter backup: %w", err))
		return
	}
	backupName := fmt.Sprintf("chapters-backup-%d.json", time.Now().Unix())
	if writeErr := os.WriteFile(filepath.Join(s.manager.Store().JobDir(job.ID), backupName), backupPayload, 0o644); writeErr != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("write chapter backup: %w", writeErr))
		return
	}

	chapters := make([]abs.Chapter, 0, len(request.Chapters))
	for index, entry := range request.Chapters {
		title := entry.Title
		if title == "" {
			title = fmt.Sprintf("Chapter %d", index+1)
		}
		chapters = append(chapters, abs.Chapter{
			ID:    index,
			Start: entry.Start,
			End:   entry.End,
			Title: title,
		})
	}
	if err := s.config.ABSClient.UpdateChapters(r.Context(), job.ABS.ItemID, chapters); err != nil {
		writeError(w, http.StatusBadGateway, s.redactConfiguredError(err))
		return
	}
	s.manager.addJobEvent(job.ID, "chapters", fmt.Sprintf("uploaded %d reviewed chapters to Audiobookshelf", len(chapters)), 0, "")
	writeJSON(w, http.StatusOK, map[string]any{"status": "uploaded", "chapters": len(chapters)})
}
