# Changelog

## Unreleased

- Correct stale specification status lines: backend-pool capacity/health scheduling is implemented (not planned), chapter timestamp/title editing in the review UI is implemented (not remaining), and the release script is the documented release path.
- Disable the chapter-hygiene scan button when Audiobookshelf is not configured instead of offering an action that can only fail.

## 0.22.1

- Add `make release VERSION=x.y.z`: the release ordering (verify tree, rename changelog section, pin compose, commit, tag, push) is now mechanized in `scripts/release.sh` instead of being manual steps that are easy to get wrong — the script refuses to run on a dirty tree, a non-master branch, or an out-of-sync master.

## 0.22.0

- Surface validations whose baseline drifted: validation outcomes are keyed to the chapter list they checked, so when chapters change afterward — an edit inside Audiobookshelf, a provider apply, a restore — current-baseline validations now show a "stale — rerun" badge and the needs-validation filter surfaces the book again (the filter previously referenced a stale state nothing could ever write). Applied states are historical facts and lookup-baseline validations never claimed to describe current chapters, so neither flips back on its own.
- Second-pass cleanup: the chapter-mutation endpoints share one reload-and-respond tail instead of four copies, and scan-time display parsing in the dashboard no longer falls back to the Unix epoch on invalid timestamps.

## 0.21.0

- Bound chapter backup growth: the retention janitor now keeps the newest 25 backups per book by default (`retention.chapter_backup_keep`, zero keeps everything) and drops backups for books that no longer exist in the library — previously every backup lived forever, including unreachable ones for removed books. Orphan pruning never runs on an empty inventory, so a failed or never-completed scan cannot masquerade as mass removal.

## 0.20.0

- Explain when chapter validation cannot help: the hygiene detail now probes the newest transcript before you click validate — no completed transcription, missing artifact, or timing-free transcripts (backends without timestamp support) each produce a specific explanation next to a disabled validate action. Validation attempts on untimed transcripts record a persistent "unavailable" state with the reason instead of failing identically every time, batch validation reports unavailable books separately from failures, and segment-only transcripts validate with a visible note that pause evidence is unavailable.

## 0.19.0

- Keep library scans fresh without opting into automation: the scan scheduler is always-on whenever Audiobookshelf is configured, since scanning is read-only — coverage inventory and chapter-hygiene snapshots now refresh on the configured scan interval even when automatic transcription is disabled, and a first scan runs at startup when data is missing or stale.
- Warn on stale scan data: the chapter hygiene dashboard flags when the newest scan is older than the scan interval, and the reported scan time now survives server restarts by falling back to persisted inventory rows instead of resetting to "not scanned yet".

## 0.18.0

- Detect stale published sidecars by content instead of timestamps: the server records a hash of the published artifact bytes and flags the publish row out-of-date whenever the current artifacts no longer match — covering rebuilt corrections, retranscription, and any other artifact change — without false positives when re-running corrections reproduces identical bytes.

## 0.17.0

- Batch-apply provider chapter lookups from the Chapter hygiene dashboard: selected books with absent, single, or file-generated chapters and a successful cached lookup can be enriched in one capped batch. Every per-book write still validates runtime/edition and structure, writes a backup first, and refreshes its row; books with real metadata chapters are never batch-overwritten, and already-matching books report as unchanged.


- Flag published library sidecars that predate rebuilt EPUB corrections: the publish pipeline row turns out-of-date with a republish action and pre-checked overwrite, and clears once the corrected sidecars are written. Fixes the detail view not refreshing after a republish because publish timestamps were missing from the refresh fingerprint.


- Add a Chapter hygiene dashboard for Audiobookshelf: chapter-kind inventory, direct ABS links, metadata quick-match and rescan actions, ASIN-backed provider chapter lookup, batch lookup/validation, sortable/filterable rows, and persistent per-book snapshots.
- Validate chapter timestamps against completed transcripts using spoken-heading evidence, word-level pause evidence, and consistent-offset analysis. Review conservative corrections before applying them; weak evidence stays unchanged.
- Apply provider chapters or selected validation corrections through backup-first server APIs. Chapter backups are reviewable and restorable, and restores create their own safety backup first.
- Improve transcript heading detection with word-level timing, pause context, short heading phrases instead of long segment text, compound ordinals, and duplicate recognition-segment collapse.

## 0.15.1

- Fix Audiobookshelf search finding nothing for author or series names: Audiobookshelf returns those matches in separate buckets, which are now merged into results (books by matched authors are looked up and included, deduplicated with title matches).
- Rework the pipeline card's visual hierarchy: sequence markers with a connector line, state pills inline with step titles, and exactly one bright primary button — the next forward action. The chapters row gains the upload action so every step's forward action lives in the card. Fix chapter review rows rendering with stretched time inputs and squeezed titles (a CSS specificity bug), compact timestamps, thousands separators in stats, and a mobile layout that keeps step markers and titles together. Rename the "Transcript playback test" panel to Transcript playback.

## 0.15.0

- Reorganize the job detail around a book pipeline card: transcription, EPUB pairing, corrections, chapters, and sidecar publishing each show their state, last-completed time, and actions in one place. EPUB pairing is now reachable from the job detail, corrections warn when the pairing changed since they ran, and detail sections follow lifecycle order.
- Preview chapter boundaries by ear: each review row can play the audio around its candidate start, and exact-evidence chapters show whether the transcript's spoken announcements corroborate nearby.
- Detect more spoken structure: acts, scenes, sections, volumes, foreword/afterword/introduction/conclusion, acknowledgements, dedication, epigraph, prelude, intermission, and compound chapter numbers past twenty.
- Estimate running jobs with measured per-file backend throughput, including intra-file progress for non-chunked files. Chapter uploads record durable done-state on the job.
- Fold long correction and chapter lists behind expandable summaries.

## 0.14.6

- Show where EPUB vocabulary corrections changed transcript cues in the job's Activity log, with a timeline and before-and-after examples.

## 0.14.5

- Show the actual audio position and file number during silence detection. The progress bar switches to completed transcription progress after chunk planning.

## 0.14.4

- Check mounted audio before uploading chapters, including when Audiobookshelf has yet to rescan the source file.
- Add a disposable Audiobookshelf and CPU Whisper rehearsal that verifies chunk resume and published sidecar indexing.

## 0.14.3

- Confirm or change EPUB pairings in the Audiobookshelf book card. Correction can download a confirmed or attached EPUB when its library is outside the local mounts.
- Page the Jobs list and load full activity only for the open job. Fetch coverage pairings in one query.
- Add a browser integration test and deployment guidance for authenticated access, backups, and recovery. Plain `make` now prints help.

## 0.14.2

- Enforce backend capacity and prevent retries from queueing a second active job for the same Audiobookshelf item.
- Preserve coverage and automation exclusions during partial scans, and record the actual imported audio version when automation finishes.
- Protect uploaded originals during retention and show when cached Audiobookshelf audio expires.
- Reject text-only backend responses for timed transcript jobs, and keep WebVTT word timestamps within their cue.
- Use the same EPUB confidence threshold in live lookup and inventory pairing.

## 0.14.1

- Fix chapter and EPUB correction reruns for chunked, multi-file books.
- Publish corrected sidecars only when the complete correction set matches the current transcript and ebook.
- Reject changed source audio before publishing and keep unique backups for chapter uploads.

## 0.14.0

- Selecting a book in Audiobookshelf shows its cover when available.
- Selecting an audiobook searches the other visible book libraries for a matching EPUB and shows the result without waiting for a coverage scan.

## 0.13.3

- Mobile-first responsive pass: inventory rows reflow into compact card grids on phones (checkbox + clamped title + coverage/duration badges + pair action, no horizontal scrolling), batch action buttons no longer blow out the layout width (a `width:100%` primary button inside a flex row was silently forcing a 526px minimum page width — the root cause of horizontal overflow everywhere on small screens), grid tracks can shrink below content width, fingertip-sized inputs/buttons with 16px fields to prevent iOS focus zoom, modals and toasts go near-fullwidth, stats grid collapses to two columns.
- Cleaned up a copy-pasted duplicate of the workflow-nav styles inside the tablet media query.
- Infinite-scroll sentinel now observes viewport intersection, correct for both the desktop internal-scroll table wrap and mobile page scrolling.

## 0.13.2

- Coverage browser rendering overhaul: batched infinite-scroll rows (120 at a time via IntersectionObserver) with string-built markup and delegated event handling replace eager per-node DOM construction. A full-library refresh drops from ~220ms of blocking layout to under 5ms, and the initial DOM shrinks from ~16,000 to ~1,700 nodes. Search input is debounced.
- Pairing and automation-exclude now update their single row in place instead of rebuilding the table (and snapping scroll to the top).
- Fixed the library view blanking itself: renderDetail forcibly hid the inventory panel on every poll cycle, so the coverage browser could vanish while browsing. Panel visibility now belongs to the workflow switcher alone.

## 0.13.1

- Settings moves into a centered modal overlay instead of a cramped inline sidebar card; Escape/backdrop/close-button dismissal, no longer self-opens on page load.
- Live UI overhaul: adaptive polling (2s while jobs are active, 15s idle, 30s when the tab is hidden) replaces the fixed 3s refresh.
- Fixed a live UX bug where the 3s poll rebuilt the job detail panel unconditionally — in-progress chapter title/timestamp edits were wiped every cycle. Detail now rebuilds only when the job fingerprint actually changes; time-sensitive widgets update in place.
- Progress bars everywhere: running jobs show a percent and progress bar in the job list and detail view. Probed audio durations are now persisted before transcription starts, so progress/ETA weighting works during the run rather than only after completion — previously single-file jobs showed no progress at all.
- Library coverage browser: sortable columns (book, coverage, files, duration — click headers), sticky table header while scrolling, ebook pairing filter (paired/manual/attached/none), `/` keyboard shortcut focuses search.
- Toast notifications for transient actions: pairing, automation exclude/include, batch queue, settings save, chapter upload.

## 0.13.0

- Manual EPUB pairing UI: coverage rows gain pair/clear actions with a searchable ebook picker (all 600+ cataloged ebooks), wired to the existing pairing API. Books that missed automatic pairing can now be paired from the browser instead of curl.
- Multi-file resume: retried or restarted jobs now skip files whose completed part artifact validates against the source audio fingerprint (size+mtime), reusing the stored transcript with zero new backend requests. Combined with chunk-level resume, a crash at any point in a multi-file book loses at most one in-flight chunk of work; previously a crash in part 19 of 20 re-transcribed parts 1–18.

## 0.12.1

- Formatting fix for the v0.12.0 release pipeline (no behavior change).

## 0.11.1

- Backend pool status surfaced in the UI header: health tooltip shows per-backend health, slot occupancy, audio hours processed, and failure counts; the header warns when any probed backend is unhealthy.

## 0.11.0

- Capacity/health-aware backend scheduling replaces round robin: least-loaded slot assignment with per-backend concurrency caps (`transcription.backend_max_concurrent`, default 1), blocking acquisition while all slots are busy, and graceful degradation to unhealthy backends rather than queue starvation. Directly addresses the zombie-backend failure mode where a wedged whisper process silently absorbed requests for hours.
- Backend health probing every 30s against `/v1/health`; missing endpoints (plain whisper.cpp) are indeterminate, not dead. Health changes take effect on assignment immediately.
- `GET /api/backends` operator surface: health, in-flight count, capacity, completed chunks, audio hours processed, failure count, last error per backend.

## 0.10.2

- Container image moves to `ghcr.io/jeeftor/transcriber-server`. The legacy `transcriber` GHCR package predates the repository rewrite and is not writable by this repository's Actions token (early images were published before the current repository history), which blocked every release since v0.4.0. A fresh package name is automatically linked to this repository on first workflow push. Update deployments: `image: ghcr.io/jeeftor/transcriber-server:0.10.2`.

## 0.10.1

- Fixed gofmt formatting regressions that blocked the v0.8.0–v0.10.0 release pipelines; `make test` now enforces formatting locally so CI cannot catch what local verification misses.

## 0.10.0

- Opt-in artifact retention (`retention.input_keep_days`, `retention.chunk_keep_days`): hourly janitor removes transient input copies and extracted chunk WAVs for terminal-state jobs older than the configured windows. Transcripts, corrections, chapters, events, and job metadata are never eligible for deletion; zero values disable cleanup entirely. Essential for unattended automation, which otherwise accumulates gigabytes of chunk audio per long book.

## 0.9.1

- Chapter timestamps are now editable in the review UI (`h:mm:ss` or raw seconds), completing the Milestone 6 review/edit acceptance scope alongside the existing title editing, candidate removal, and backup-before-upload flow.

## 0.9.0

- Corrections review UI: job detail now shows the EPUB correction report — total replacements, per-distinct-change frequency table, vocabulary size — with a run-correction action for any completed ABS job.
- ETA estimation for running jobs: duration-weighted progress (chunk-aware) drives a percent-complete and remaining-time estimate in the activity header.
- `automation.max_jobs_per_hour`: rolling-window rate limit on automation-created jobs, enforced through the indexed jobs table with JSON extraction; completes the Milestone 5 acceptance criteria.
- Milestone spec statuses updated to reflect the implemented state.

## 0.8.0

- EPUB vocabulary correction for paired jobs: after transcription (or on demand via `POST /api/jobs/{id}/correct`), the backing ebook is parsed, its proper-noun vocabulary extracted, and the transcript conservatively corrected. Validated live on the 26.5-hour Doomsday Book: 3,239 replacements in 15 seconds — ASR mishearings like `Kevrin`/`Kivran`/`Kivrim`→`Kivrin` and `Donworthy`→`Dunworthy`, canonical medieval spellings (`Rosamund`→`Rosemund`), and title casing (`the Black Death`→`The Black Death`).
- Correction safety model, each rule battle-tested against real output: capitalization-ratio proper-noun test using the book as its own ground-truth corpus (kills sentence-start false positives like `the`→`The`); spelling corrections only for tokens absent from the book entirely; minimum 5-character anchor length; possessives never touched; already-capitalized tokens never re-cased; conjunction-led phrase anchors dropped; longest-match-first with frequency ordering.
- Corrected artifacts are written alongside pristine ones (`transcript.corrected.*`, per-file `NNN.corrected.vtt/srt`); originals stay byte-identical. Publishing prefers corrected sidecars when present. Every replacement is recorded in `corrections.json` with before/after/count for audit.
- Ebook acquisition uses direct library paths through the same validated root/mapping rules as audio; correction degrades silently when the ebook is unreadable.

## 0.7.0

- EPUB cross-library pairing: the inventory scan now catalogs ebook-only items (the separate Books library) and automatically pairs them to audiobooks by normalized title/author matching — bracket/case/series noise tolerant, author-name-order insensitive, with ambiguity and author-mismatch guards. Manual overrides are never overwritten by rescans.
- Pairing storage in SQLite with confidence scores; API endpoints for listing ebooks and reading/setting/clearing manual pairs.
- Inventory browser shows pairing badges (confidence or manual) in the ebook column.
- Validated live: 101 of 1,158 audiobooks paired automatically against a 636-ebook catalog.

## 0.6.0

- Chapter detection after transcription: cue sheets beside direct-read audio (continuous-timeline `mm:ss:ff` parsing, tolerant of hand-ripped irregularities), embedded container chapters via ffprobe rebased across multi-file merges, and transcript heuristics as fallback. Evidence priority: cue > embedded > transcript.
- `chapters.json` durable artifact per job plus `GET /api/jobs/{id}/chapters` and on-demand `POST .../chapters/detect` for already-completed jobs.
- Chapter review UI in job detail: edit titles inline, delete false positives, confidence/evidence display, heuristic corroboration preserved alongside exact evidence.
- Audiobookshelf chapter upload (`POST .../chapters/upload`) with mandatory pre-upload backup of the existing chapter list as a job artifact, strict server-side validation (monotonic, bounded, plausible counts), and audit events. Confirmed in the browser before mutating.
- Validated live: the 26.5-hour Doomsday Book produces 42 chapter candidates from its cue sheet.

## 0.5.0

- Parallel chunk transcription: chunks within a long file now transcribe concurrently across the backend pool instead of strictly serially. Concurrency defaults to the number of configured backends and is tunable with `transcription.chunk_concurrency` / `CHUNK_CONCURRENCY`. On multi-backend deployments a long book's wall time drops roughly proportionally; single-backend behavior is unchanged.
- Chunk artifacts persist as they finish regardless of completion order; merge ordering is unaffected because rebasing uses nominal plan offsets. First failure cancels remaining chunks and completed artifacts still feed resume.

## 0.4.0

- Add server-side library inventory: scans Audiobookshelf book libraries into SQLite with coverage classification (complete/partial/missing/unsupported), audio fingerprints, backoff state, and per-item exclusion.
- Add a Library coverage workflow tab: summary chips, coverage/search filtering, select-all-missing, batch transcription with duplicate protection, and per-item automation exclusion toggles.
- Add conservative nightly automation (`automation.*` config, all opt-in): periodic rescans, shortest-first transcription of missing books capped by `max_concurrent_jobs`, per-book attempt limits with failure cooldown, and optional non-overwriting auto-publish that reuses the exact human publish path.
- Batch transcribe endpoint (`POST /api/inventory/batch-transcribe`) with per-item queued/skipped/failed results.

## 0.3.1

- Replace per-job whole-document JSON rewrites with an embedded SQLite store (`DATA_DIR/transcriber.db`, pure-Go driver, WAL mode). Job metadata and an append-only event log are now database rows; audio/chunk/transcript artifacts remain plain files.
- One-time automatic migration imports existing `job.json` jobs with events intact at startup; legacy files are left in place.
- The activity timeline is no longer capped at 200 events — long chunked books keep their full chunk history.
- Indexed status/creation/ABS-item columns prepare for inventory and nightly-automation queries.

## 0.3.0

- Add silence-aware long-file chunking: files longer than `chunk_min_file_duration` (default 45m) are split at detected silence midpoints into ~20-minute chunks and transcribed piecewise, so multi-day books survive backend per-request timeouts, show steady per-chunk progress, and resume completed chunks after retry or restart.
- Add chunking configuration: `transcription.chunking_enabled`, `chunk_target_duration`, `chunk_min_file_duration`, `ffmpeg_path` with `CHUNKING_ENABLED`/`CHUNK_TARGET_DURATION`/`CHUNK_MIN_FILE_DURATION`/`FFMPEG_PATH` environment variables.
- Chunk timestamps rebase by nominal source-file offsets with no cumulative drift; merged file duration comes from ffprobe.
- The container image now ships ffmpeg/ffprobe on an Alpine runtime instead of scratch. Image size grows accordingly; chunking is required functionality.
- File rows in the job detail UI show per-file chunk completion counts.

## 0.1.2

- Correct the pinned Compose example for the feature release line. Contains the same job activity timeline and branding functionality intended for 0.1.0. Uses 0.1.2 because 0.1.1 already existed in pre-rename release history.

## 0.1.0

- Add a bounded durable job activity timeline showing queueing, input preparation/download, backend submission/response, artifact writing, and terminal outcomes.
- Improve job detail progress messaging with backend/file context, elapsed runtime, and completion summaries.
- Add initial Transcriber product branding, including an SVG favicon/application icon, header mark, theme metadata, and web manifest.

## 0.2.0

- Initial public release as Transcriber.
- Multi-file audiobook transcription through OpenAI-compatible Whisper endpoints with persistent asynchronous jobs.
- Merged whole-book TXT, JSON, SRT, and WebVTT artifacts plus file-relative per-file sidecars.
- Browser transcript playback verification with seeking and active segment highlighting.
- Audiobookshelf library browsing, item import, direct mounted-library access, API-download fallback, and explicit exact-basename VTT/SRT sidecar publishing.
- YAML-backed configuration with environment precedence, source-aware settings UI, secret redaction, and restart-pending visibility.
- Read-only Audiobookshelf transcript inventory CLI and explicit backend benchmark CLI.
- Multi-architecture container release pipeline with version metadata, SBOM, provenance, container smoke tests, and repository hygiene scanning.
