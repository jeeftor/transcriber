# Milestones and Acceptance Criteria

Status: living roadmap  
Parent: [000-master.md](000-master.md)

## Milestone 0 — repository/naming/spec baseline

Status: implemented

Scope:

- rename the greenfield project/product to Transcriber before public launch
- establish output-format, Audiobookshelf, automation, testing/benchmarking, and EPUB-alignment specs
- preserve public-repository hygiene

Acceptance criteria:

- module, binary, Docker image, UI, and docs use coherent Transcriber naming
- no private network details or credentials exist in the repository
- initial commit is created only after explicit maintainer confirmation

## Milestone 1 — transcript server foundation

Status: implemented and verified in a private deployment

Scope:

- Go server with embedded browser UI
- multi-file audio upload
- persistent asynchronous job queue
- one or more configured Lemonade backend URLs with basic round-robin job assignment
- timestamp-capable `Whisper-Large-v3-Turbo` default
- verbose JSON transcript normalization
- merged TXT/JSON/SRT/VTT artifacts
- job cancellation and retry
- bounded durable operator activity timeline for queue/input/download/backend/artifact/terminal phases
- Docker build

## Milestone 2 — transcript artifact contract and test harness

Status: implemented and locally verified

Scope:

- preserve merged whole-book artifacts
- add per-input-file JSON/TXT/SRT/VTT artifacts with file-relative timestamps
- optional word-level inline WebVTT tags
- per-file download endpoints/UI
- deterministic fake transcription backends
- golden renderer and upload/queue integration tests

Acceptance criteria:

- per-file timestamps are not cumulative; merged timestamps are cumulative
- fake-backend integration tests pass without Lemonade
- golden tests cover SRT, VTT, word-level VTT, ordering, and offsets
- normal verification commands pass

## Milestone 3 — configuration, backend visibility, metrics, and benchmarking

Status: substantially implemented — `.env` loading, YAML-backed settings editor/API, capacity/health-aware backend scheduling (least-loaded slot assignment, per-backend concurrency caps, health probing, degradation rather than starvation), and per-backend operational metrics (chunks, audio hours, failures) are implemented; hot reload/restart orchestration remains specified future work

Scope:

- structured environment-neutral configuration while preserving existing env vars, including the YAML-backed settings UI in [130-configuration.md](130-configuration.md)
- per-backend model/capability/concurrency settings
- backend health/capacity-aware scheduling improvements
- per-part operational metrics
- benchmark runner and private benchmark results flow

## Milestone 4 — Audiobookshelf item import and AudioBooth sidecar publishing

Status: implemented and live-validated for a small multi-file item; AudioBooth client playback validation pending

Implemented scope:

- Audiobookshelf API client (status/libraries/items/search/detail/file download/scan)
- Audiobookshelf-focused workflow tab with library browse, search, and item inspect UI
- asynchronous item transcription import (`POST /api/abs/items/{id}/transcribe`) with duplicate-active-job protection
- direct mounted-library reads under configured `ABS_LIBRARY_ROOTS` with `ABS_PATH_MAP` server-to-local path translation
- portable API file-download fallback when files are not directly readable
- source size/mtime fingerprint verification before and after direct-library transcription, failing the job when audio changes underneath it
- user-triggered exact-basename per-file `.vtt`/`.srt` publishing (`POST /api/jobs/{id}/publish`) with atomic writes, overwrite flag, and item scan
- constrained write validation and no media-file mutation
- per-file publish state persisted on jobs

Remaining specified follow-on work:

- verify playback inside an AudioBooth client build that supports transcript sidecars
- optional real-ABS Docker harness

Acceptance criteria:

- fake ABS tests pass — done
- sidecars appear in Audiobookshelf `libraryFiles` after scan in live validation — done
- AudioBooth naming expectations are satisfied — exact-basename file-relative sidecars verified in live ABS `libraryFiles`; client playback pending
- absolute local paths are not exposed through public API responses — done

## Milestone 4.5 — silence-aware long-file chunking

Status: implemented

Scope:

- ffmpeg/ffprobe-based duration probing, silence detection, and stream-copy chunk extraction
- silence-midpoint zero-overlap chunk planning with hard-cut fallback
- durable per-chunk raw artifacts plus chunk manifest with fingerprinted resume
- drift-free chunk timestamp rebasing by nominal source offsets
- chunking configuration (`chunking_enabled`, `chunk_target_duration`, `chunk_min_file_duration`, `ffmpeg_path`)
- per-chunk progress in job state and activity timeline
- container image ffmpeg runtime dependency

Acceptance criteria:

- planner unit tests prove boundary selection, widening search, and hard-cut fallback
- multi-hour files produce steady per-chunk progress events instead of a single hours-long backend wait
- retried/resumed jobs reuse completed chunk artifacts when the plan fingerprint matches
- retried/resumed multi-file jobs skip files with valid fingerprinted part artifacts (file-level resume, zero new backend requests)
- merged chunk timestamps rebase by nominal offsets with no cumulative drift
- behavior without ffmpeg degrades gracefully to whole-file transcription
- the published container image contains ffmpeg/ffprobe

## Milestone 4.7 — SQLite job/event persistence

Status: implemented

Scope:

- replace per-job whole-document JSON rewrites with an embedded SQLite database (`DATA_DIR/transcriber.db`, pure-Go driver, no cgo) for job metadata and an append-only event log
- one-time startup migration importing existing `job.json` directories without touching audio/chunk/transcript artifact files
- indexed columns for the queries automation needs: status, creation time, ABS item id
- preserve the existing Store API surface and job JSON wire format so the API/UI are unchanged

Non-goals: audio files, extracted chunks, and transcript artifacts remain plain files on disk — the database references them but never contains them. Automation/nightly-scheduler state tables land with Milestone 5 proper.

Acceptance criteria:

- existing job store tests pass unchanged against the SQLite backend
- migration test proves pre-existing JSON jobs import with events intact
- event writes are append-only rows rather than full-document rewrites
- restart recovery (requeue queued/running jobs) works identically
- `make test`, `go vet`, hygiene scan pass

## Milestone 5 — inventory and nightly automation

Status: implemented — server-side SQLite-backed coverage inventory with scan/status API, coverage browser UI with batch transcribe, per-item exclusion, nightly scheduler with conservative backoff, concurrency and jobs-per-hour rate limits, failure cooldown, and optional bounded auto-publishing

Scope:

- transcript coverage inventory
- missing/stale sidecar detection
- conservative nightly scheduler
- duplicate prevention and failure backoff
- bounded automatic publishing

Acceptance criteria:

- no duplicate active jobs for the same item/fingerprint
- configured job/hour limits are enforced
- failures do not hot-loop
- chapters are not overwritten automatically

## Milestone 6 — chapter detection, review, and Audiobookshelf upload

Status: substantially implemented — cue-sheet evidence parsing (continuous-timeline timestamps), heuristic transcript candidates with corroboration confidence, automatic detection after transcription plus on-demand re-detection, chapters review panel in job detail UI, explicit Audiobookshelf chapter upload with backup of existing chapters, chapter-hygiene inventory/dashboard, ASIN-backed provider lookup/application, ABS rescan/quick-match actions, transcript-backed validation artifacts, reviewed correction application, and SQLite backup/restore. Live-validated: 42 cue-derived chapters on a 26.5-hour book. Remaining specified follow-on: editing chapter timestamps/titles in the job review UI before upload, and legacy `.chapters` file export

Scope:

- transcript-derived chapter candidates
- evidence/confidence model
- review/edit UI
- legacy/structured exports
- explicit Audiobookshelf chapter upload with backup/audit
- library-wide chapter classification and hygiene dashboard
- provider chapter lookup, validation, backup/restore, and conservative correction application

## Milestone 7 — EPUB-assisted correction and alignment

Status: substantially implemented — EPUB parsing/vocabulary extraction, cross-library pairing with confidence scoring and manual-override protection, manual pairing picker UI in the coverage browser, vocabulary-driven transcript correction with conservative safety model (live-validated: 3,239 high-quality replacements on a 26.5-hour book), corrected sidecar artifacts preferred at publish, corrections audit JSON, and corrections review UI. Remaining specified future work: segment-level alignment and EPUB3 Media Overlay generation

Scope:

- backing EPUB discovery/parsing
- book-specific names/vocabulary extraction
- transcript correction and improved chapter evidence
- optional future EPUB3 Media Overlay generation

## Milestone 8 — scaling and long-book optimization

Status: substantially implemented — parallel chunk transcription across backends, duration-weighted ETA estimation, and opt-in artifact retention cleanup (`retention.*`) are implemented; capacity/health-aware cross-backend scheduling remains specified architectural work

Possible scope:

- capacity-aware parallel scheduling
- parallel parts with deterministic merge ordering
- parallel chunk transcription across backends (silence-aware sequential chunking landed in Milestone 4.5)
- throughput estimates and ETA
- retention/cleanup policies

Parallel chunk scheduling builds on the sequential silence-aware chunking pipeline in [020-transcription-pipeline.md](020-transcription-pipeline.md#tp-9-silence-aware-chunking--implemented).

## Milestone 9 — public release engineering

Status: implemented — release engineering, public repository publication, `v0.2.0` multi-architecture GHCR publication, anonymous image pull verification, and pinned private-deployment adoption are complete

Scope:

- public/private confidential-data boundary enforced in CI
- MIT license, README, changelog, and pinned Compose example
- version/commit/build-date metadata in binary, API, UI, logs, and image labels
- non-root Alpine image with a static server, ffmpeg, healthcheck, and runtime license notices
- GitHub Actions CI and semantic-version-tag release pipeline
- multi-architecture GHCR image with SBOM and provenance

Acceptance criteria:

- no confidential data exists in the working tree or reachable git history
- CI passes without private services or credentials
- release workflow publishes `linux/amd64` and `linux/arm64` images for `vX.Y.Z`
- exact release tags are immutable and floating aliases only move forward
- the private deployment consumes a pinned published image rather than a local ad-hoc build
