package server

import (
	"log"
	"os"
	"path/filepath"
	"time"
)

// runRetentionSweep removes transient audio artifacts for terminal-state jobs
// older than the configured keep windows. It never touches transcripts,
// corrections, chapters, events, or job metadata — only the input/ and
// chunks/ directories. Uploaded originals are retained because they cannot
// be downloaded again.
func runRetentionSweep(store *Store, inputKeepDays, chunkKeepDays int) {
	if inputKeepDays <= 0 && chunkKeepDays <= 0 {
		return
	}
	store.retentionMu.Lock()
	defer store.retentionMu.Unlock()
	now := time.Now()
	for _, job := range store.List() {
		if job.Status != StatusComplete && job.Status != StatusFailed && job.Status != StatusCanceled {
			continue
		}
		reference := job.CompletedAt
		if reference == nil {
			created := job.CreatedAt
			reference = &created
		}
		age := now.Sub(*reference)
		jobDir := store.JobDir(job.ID)
		if inputKeepDays > 0 && age > time.Duration(inputKeepDays)*24*time.Hour && canRedownloadInputs(job) {
			if removeArtifactDir(job.ID, jobDir, "input") {
				err := store.Update(job.ID, func(current *Job) {
					for i := range current.Files {
						if pathInside(filepath.Join(jobDir, "input"), current.Files[i].Path) {
							current.Files[i].InputExpired = true
						}
					}
				})
				if err != nil {
					log.Printf("retention: record expired audio for %s: %v", job.ID, err)
				}
			}
		}
		if chunkKeepDays > 0 && age > time.Duration(chunkKeepDays)*24*time.Hour {
			removeArtifactDir(job.ID, jobDir, "chunks")
		}
	}
}

func canRedownloadInputs(job Job) bool {
	if len(job.Files) == 0 {
		return false
	}
	for _, file := range job.Files {
		if file.Source == nil || file.Source.Type != "abs-file" || file.Source.ItemID == "" || file.Source.Ino == "" {
			return false
		}
	}
	return true
}

func removeArtifactDir(jobID, jobDir, name string) bool {
	target := filepath.Join(jobDir, name)
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		return os.IsNotExist(err)
	}
	if err := os.RemoveAll(target); err != nil {
		log.Printf("retention: remove %s for job %s failed: %v", name, jobID, err)
		return false
	}
	log.Printf("retention: removed %s/ for job %s", name, jobID)
	return true
}

// StartRetention launches the hourly janitor when any retention window is
// configured. It shares the scheduler's process lifetime; there is no
// independent shutdown because removal is atomic per-directory and a killed
// sweep simply resumes next hour.
func (s *Server) StartRetention(inputKeepDays, chunkKeepDays int) {
	if inputKeepDays <= 0 && chunkKeepDays <= 0 {
		return
	}
	log.Printf("retention: input_keep_days=%d chunk_keep_days=%d", inputKeepDays, chunkKeepDays)
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			runRetentionSweep(s.manager.Store(), inputKeepDays, chunkKeepDays)
		}
	}()
}
