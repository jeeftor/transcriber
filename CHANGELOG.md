# Changelog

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
