# Transcriber — Master Specification

Status: living specification  
Last updated: 2026-12-20

This project uses spec-driven development. Significant behavior changes should be specified here before or alongside implementation. Implementation notes and ad-hoc decisions must not become the only record of intended behavior.

## Product goal

Transcriber turns audiobook audio into durable, timestamped transcript artifacts and, in later milestones, high-quality audiobook chapter data suitable for Audiobookshelf.

The implemented foundation accepts one or more audio files through a browser UI, queues the work persistently, sends audio to a Whisper-compatible backend, merges multi-file timing offsets, and produces TXT, JSON, SRT, and VTT transcripts. The next product direction is to generate per-file AudioBooth-compatible transcript sidecars, integrate with Audiobookshelf, benchmark capacity, and eventually process missing library transcripts conservatively overnight.

## Specification index

| Spec | Area |
|---|---|
| [010-backends.md](010-backends.md) | Multiple transcription backend servers, capabilities, scheduling, failover |
| [020-transcription-pipeline.md](020-transcription-pipeline.md) | Uploads, queueing, transcription, merging, artifacts, cancellation/retry |
| [030-api.md](030-api.md) | HTTP API contract |
| [040-ui.md](040-ui.md) | Browser UI behavior and usability requirements |
| [050-deployment.md](050-deployment.md) | Runtime, Docker, deployment, security exposure |
| [060-chapters.md](060-chapters.md) | Chapter detection, transcript reconciliation, provider lookup, backup/restore, and hygiene dashboard |
| [070-milestones.md](070-milestones.md) | Milestone scope, acceptance criteria, and implementation status |
| [080-output-formats.md](080-output-formats.md) | Authoritative JSON, merged artifacts, per-file sidecars, VTT/SRT semantics |
| [090-audiobookshelf.md](090-audiobookshelf.md) | Audiobookshelf item import, sidecar publishing, scans, and chapter upload safety |
| [100-automation.md](100-automation.md) | Inventory scanning and conservative nightly automation |
| [110-testing-benchmarking.md](110-testing-benchmarking.md) | Fake backends, fixtures, golden tests, metrics, and benchmark tooling |
| [120-epub-alignment.md](120-epub-alignment.md) | EPUB-assisted correction, proper nouns, chapter evidence, and future media overlays |
| [130-configuration.md](130-configuration.md) | YAML-backed configuration precedence, secrets, and settings UI |
| [140-release.md](140-release.md) | Public CI, image release, versioning, and confidential-data boundaries |

## Cross-cutting requirements

### COR-1: Timestamped transcript is the authoritative artifact

The authoritative transcript representation is normalized `verbose_json`-like JSON with segment timings and, when available, word timings. TXT, SRT, and VTT are renderings of that artifact rather than independently requested backend outputs.

Rationale: FLM/NPU transcription currently cannot return SRT/VTT or segment timestamps. Rendering locally keeps output consistent across backends and makes multi-file merging possible.

### COR-2: Backend diversity is a first-class requirement

The system must not assume there is exactly one Lemonade server, exactly one Whisper implementation, or exactly one inference device. Backend capability and capacity differences must be represented explicitly. See [010-backends.md](010-backends.md).

### COR-3: Long-running work must be asynchronous

A browser upload or reverse-proxy connection must not determine whether transcription survives. Jobs are persisted and processed asynchronously. Restart recovery is required.

### COR-4: Do not make transcription quality worse for operational convenience

Chunking, parallelism, failover, and progress reporting must not introduce duplicated text, missing boundary words, or unstable timestamps. Any future fixed-size chunking requires overlap/merge rules and verification fixtures.

### COR-5: Private-network-first but exposure-aware

The service may run on a trusted private network by default. If exposed through a reverse proxy, tunnel, VPN, or any less-trusted path, authentication and upload-size exposure must be explicitly handled. See [050-deployment.md](050-deployment.md).

## Current implementation baseline

The repository implements the core transcription, Audiobookshelf, and deployment workflows:

- Go 1.26 server and embedded dependency-free JavaScript UI with Transcribe, Audiobookshelf, and Library coverage workflows
- Multi-file upload with browser upload progress
- Persistent asynchronous jobs in `DATA_DIR`
- Capacity- and health-aware scheduling across Whisper-compatible endpoints, parallel chunk transcription, and validated chunk and file resume
- `verbose_json` parsing, multi-file timestamp merging, merged and per-file TXT/JSON/SRT/VTT output
- Job cancel and retry
- YAML-backed configuration with embedded first-start example, `.env` compatibility, real-environment precedence, source-aware settings API/UI, secret redaction, and `WHISPER_*` configuration names (legacy `LEMONADE_*` aliases retained)
- Audiobookshelf browse, covers, live EPUB search and confirmation, and asynchronous import with direct reads plus API fallback
- Source size/mtime fingerprint verification before and after direct-library transcription so changed audio cannot silently produce a publishable mismatched transcript
- User-triggered exact-basename `.vtt`/`.srt` sidecar publishing with atomic writes, overwrite control, path validation under configured library roots, and post-publish item scan; live-validated on a small multi-file Audiobookshelf item
- Browser playback verification: range-enabled per-file audio streaming, clickable transcript seeking, and active segment highlighting
- SQLite job history, paged job summaries, coverage scans, batch queueing, optional automation, and artifact retention
- Chapter detection and reviewed backup-first upload, provider chapter lookup, transcript-backed validation/reconciliation, backup/restore, and a chapter-hygiene dashboard, plus EPUB vocabulary correction and auditable corrected artifacts
- A multi-architecture Alpine image with a static non-root server, ffmpeg, liveness, and release checks
- Read-only `transcriber-inventory` CLI for Audiobookshelf sidecar coverage reports
- Initial `transcriber-bench` CLI for backend throughput/quality measurements

Settings changes require restart and a directory-mounted config volume for browser edits. Sidecar publication requires the Audiobookshelf library to be mounted and configured through `ABS_LIBRARY_ROOTS` and `ABS_PATH_MAP`. The backend pool shares its default model and credential across endpoints. See the focused specifications for per-backend capabilities and later alignment work.

## Requirement status notation

- **Implemented** — behavior exists and has at least unit or manual verification.
- **Partial** — some behavior exists but does not yet satisfy the full requirement.
- **Specified** — intended behavior is documented but not implemented.
- **Rejected** — considered and intentionally excluded; rationale required.
