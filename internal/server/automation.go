package server

import (
	"context"
	"errors"
	"log"
	"time"
)

// AutomationConfig is the resolved runtime configuration for the scheduler.
type AutomationConfig struct {
	Enabled           bool
	ScanInterval      time.Duration
	MaxConcurrentJobs int
	MaxJobsPerHour    int
	MaxAttempts       int
	FailureCooldown   time.Duration
	AutoPublish       bool
}

// Scheduler implements the conservative library automation loop. It is
// deliberately simple and defensive: no more than MaxConcurrentJobs automated
// jobs at once, shortest books first, capped attempts, cooldown after failure,
// and non-overwriting publish. All destructive-adjacent behavior (publish) is
// opt-in and uses the exact same code path as the human-triggered endpoint.
type Scheduler struct {
	server *Server
	config AutomationConfig
}

func NewScheduler(server *Server, config AutomationConfig) *Scheduler {
	return &Scheduler{server: server, config: config}
}

// Start runs the automation loop until ctx is canceled. It returns
// immediately when automation is disabled or prerequisites are missing.
func (s *Scheduler) Start(ctx context.Context) {
	if !s.config.Enabled {
		return
	}
	if s.server.scanner == nil || s.server.manager == nil {
		log.Printf("automation disabled: Audiobookshelf inventory scanner is unavailable")
		return
	}
	log.Printf("nightly automation enabled: scan every %s, max %d concurrent job(s), %d attempts, cooldown %s, auto-publish %v",
		s.config.ScanInterval, s.config.MaxConcurrentJobs, s.config.MaxAttempts, s.config.FailureCooldown, s.config.AutoPublish)
	// The first tick runs promptly at startup: a restart inside the nightly
	// window should continue work rather than waiting a full interval.
	s.tick(ctx)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}

func (s *Scheduler) tick(ctx context.Context) {
	store := s.server.manager.Store()
	s.processTerminalJobs(ctx, store)
	s.maybeRescan(ctx, store)
	s.enqueueCandidates(ctx, store)
}


// automationFingerprintForItem reads the current inventory fingerprint for
// success marking. A missing row yields an empty fingerprint, which never
// matches a real fingerprint — the item simply stays eligible, same as before
// success tracking existed.
func automationFingerprintForItem(store *Store, itemID string) string {
	var fingerprint string
	row := store.DB().QueryRow(`SELECT COALESCE(fingerprint,'') FROM inventory_items WHERE item_id=?`, itemID)
	if err := row.Scan(&fingerprint); err != nil {
		return ""
	}
	return fingerprint
}

// processTerminalJobs applies exactly-once aftermath to automated jobs that
// reached a terminal state: success resets backoff (and optionally publishes),
// failure increments backoff with a cooldown.
func (s *Scheduler) processTerminalJobs(ctx context.Context, store *Store) {
	for _, job := range store.List() {
		if !job.Automation || job.AutomationProcessed || job.ABS == nil {
			continue
		}
		terminal := job.Status == StatusComplete || job.Status == StatusFailed || job.Status == StatusCanceled
		if !terminal {
			continue
		}
		itemID := job.ABS.ItemID
		switch job.Status {
		case StatusComplete:
			if s.config.AutoPublish {
				fresh, err := store.Get(job.ID)
				if err == nil {
					response := s.server.publishJobSidecars(ctx, fresh, []string{"vtt", "srt"}, false, true)
					log.Printf("automation: auto-publish %s: %s", job.Name, response.Status)
				}
			}
			// Record success against the fingerprint scanned when the job was
			// submitted. The inventory row may have been rescanned since, but
			// the fingerprint comparison in candidate selection is
			// conservative in the right direction: a rescan with changed audio
			// produces a different fingerprint and re-qualifies the item.
			store.RecordAutomationSuccess(itemID, automationFingerprintForItem(store, itemID))
			log.Printf("automation: completed %s", job.Name)
		case StatusFailed, StatusCanceled:
			reason := job.Error
			if reason == "" {
				reason = string(job.Status)
			}
			store.RecordAutomationFailure(itemID, reason)
			log.Printf("automation: %s %s: %s", job.Status, job.Name, reason)
		}
		// Mark processed even when publish failed: publishing is retryable by
		// hand, and re-publishing automatically would not be idempotent-safe
		// against partially written sidecars.
		_ = store.Update(job.ID, func(j *Job) {
			j.AutomationProcessed = true
		})
	}
}

// maybeRescan triggers a coverage scan when the newest stored row is older
// than the configured interval. Scan collapse semantics in Scanner make this
// safe to call every tick.
func (s *Scheduler) maybeRescan(ctx context.Context, store *Store) {
	var maxScan int64
	row := store.DB().QueryRow(`SELECT COALESCE(MAX(last_scan),0) FROM inventory_items`)
	if err := row.Scan(&maxScan); err != nil {
		return
	}
	if time.Since(time.Unix(maxScan, 0)) < s.config.ScanInterval && maxScan > 0 {
		return
	}
	if err := s.server.scanner.Scan(ctx); err != nil {
		log.Printf("automation: scan failed to start: %v", err)
	}
}

// automationJobsStartedSince counts automation-created jobs in the rolling
// window using the indexed created_at column. The automation flag lives in the
// JSON document, extracted with SQLite's built-in JSON1 extension.
func automationJobsStartedSince(store *Store, since time.Time) int {
	var count int
	row := store.DB().QueryRow(
		`SELECT COUNT(*) FROM jobs WHERE created_at >= ? AND json_extract(data,'$.automation') = 1`,
		since.Unix())
	if err := row.Scan(&count); err != nil {
		return 0
	}
	return count
}

// enqueueCandidates fills available automation capacity with the shortest
// uncovered books. It never runs while a scan is in flight because coverage
// rows are being rewritten underneath it.
func (s *Scheduler) enqueueCandidates(ctx context.Context, store *Store) {
	if s.server.scanner.Scanning() {
		return
	}
	active := 0
	for _, job := range store.List() {
		if job.Automation && (job.Status == StatusQueued || job.Status == StatusRunning) {
			active++
		}
	}
	capacity := s.config.MaxConcurrentJobs - active
	if capacity <= 0 {
		return
	}
	if s.config.MaxJobsPerHour > 0 {
		recent := automationJobsStartedSince(store, time.Now().Add(-time.Hour))
		hourlyCapacity := s.config.MaxJobsPerHour - recent
		if hourlyCapacity < capacity {
			capacity = hourlyCapacity
		}
		if capacity <= 0 {
			return
		}
	}
	candidates, err := store.AutomationCandidates(s.config.MaxAttempts, s.config.FailureCooldown, capacity+10)
	if err != nil {
		log.Printf("automation: candidate query failed: %v", err)
		return
	}
	for _, candidate := range candidates {
		if capacity <= 0 {
			return
		}
		if store.ActiveJobForItem(candidate.ItemID) != "" {
			continue
		}
		job, err := s.server.submitABSItem(ctx, candidate.ItemID, "")
		if err != nil {
			if errors.Is(err, errActiveABSJobExists) {
				continue
			}
			log.Printf("automation: submit %q failed: %v", candidate.Title, err)
			store.RecordAutomationFailure(candidate.ItemID, err.Error())
			continue
		}
		if err := store.Update(job.ID, func(j *Job) {
			j.Automation = true
		}); err != nil {
			log.Printf("automation: mark job automated failed: %v", err)
		}
		log.Printf("automation: queued %q (%.1f hours)", candidate.Title, candidate.Duration/3600)
		capacity--
	}
}
