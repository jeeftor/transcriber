# Milestones and Acceptance Criteria

Status: living roadmap  
Parent: [000-master.md](000-master.md)

## Milestone 0 — repository/naming/spec baseline

Status: implemented

Scope:

- rename the greenfield project/product to Transcribe before initial public history
- establish output-format, Audiobookshelf, automation, testing/benchmarking, and EPUB-alignment specs
- preserve public-repository hygiene

Acceptance criteria:

- module, binary, Docker image, UI, and docs use coherent Transcribe naming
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

Status: partial — `.env` loading, YAML-backed settings editor/API, backend visibility, aggregate health, and initial benchmark runner are implemented; per-backend capabilities, capacity-aware scheduling, hot reload/restart orchestration, and per-part operational metrics remain specified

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

## Milestone 5 — inventory and nightly automation

Status: partial — manual read-only inventory scanning is implemented by `transcribe-inventory`; server-side inventory state, scheduling, and automatic publishing are not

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

Status: partial — heuristic transcript chapter-candidate detection exists as an independent tested package; review/edit UI, exports, and Audiobookshelf upload remain specified

Scope:

- transcript-derived chapter candidates
- evidence/confidence model
- review/edit UI
- legacy/structured exports
- explicit Audiobookshelf chapter upload with backup/audit

## Milestone 7 — EPUB-assisted correction and alignment

Status: partial — dependency-free EPUB parsing and Unicode-aware vocabulary/proper-noun extraction exist as an independent tested package; server integration, transcript correction, chapter evidence integration, and media overlays remain specified

Scope:

- backing EPUB discovery/parsing
- book-specific names/vocabulary extraction
- transcript correction and improved chapter evidence
- optional future EPUB3 Media Overlay generation

## Milestone 8 — scaling and long-book optimization

Status: specified

Possible scope:

- capacity-aware parallel scheduling
- parallel parts with deterministic merge ordering
- careful overlapped chunking after boundary semantics are fully tested
- throughput estimates and ETA
- retention/cleanup policies

Chunking shall not start until the overlap/merge semantics in [020-transcription-pipeline.md](020-transcription-pipeline.md#tp-9-fixed-size-chunking--specified-deferred) are implemented and tested.

## Milestone 9 — public release engineering

Status: partial — release specification, version metadata, scratch image, license bundling, hygiene scanning, CI, and tag-driven GHCR publishing are implemented; the public repository and `v0.1.1` multi-architecture image publication are verified, while public package visibility and pinned private-deployment adoption remain pending

Scope:

- public/private confidential-data boundary enforced in CI
- MIT license, README, changelog, and pinned Compose example
- version/commit/build-date metadata in binary, API, UI, logs, and image labels
- static non-root scratch image with healthcheck and runtime license notices
- GitHub Actions CI and semantic-version-tag release pipeline
- multi-architecture GHCR image with SBOM and provenance

Acceptance criteria:

- no confidential data exists in the working tree or reachable git history
- CI passes without private services or credentials
- release workflow publishes `linux/amd64` and `linux/arm64` images for `vX.Y.Z`
- exact release tags are immutable and floating aliases only move forward
- the private deployment consumes a pinned published image rather than a local ad-hoc build
