# AGENTS.md

Greenfield Go + dependency-free JavaScript transcript server. It accepts one or more audiobook audio files, queues them persistently, sends each file to Lemonade's OpenAI-compatible `/v1/audio/transcriptions`, merges multi-file timestamps, and writes merged plus per-file JSON/TXT/SRT/VTT transcript artifacts.

## Commands

- `make run` — run locally on `:8087` with `./data` as the job store.
- `make test` — unit tests.
- `make build` — static local binary at `./transcriber-server`.
- `make bench-build` — build `./transcriber-bench` for explicit backend benchmark runs.
- `make inventory-build` — build `./transcriber-inventory` for read-only Audiobookshelf transcript coverage scans.
- `make docker-build` — build image `transcriber-server:local`.
- `make hygiene` — scan tracked/untracked non-ignored files and all reachable git history for private deployment details.
- `make container-smoke` — build and smoke-test the read-only scratch container with disposable volumes.
- `go vet ./...` — expected clean.

## Spec-driven development

This repository uses spec-driven development. `spec/000-master.md` is the master specification and links to focused specs for backends, pipeline, API, UI, deployment, chapters, and milestones. Update the relevant spec before or alongside significant behavior changes. Multi-backend server support is a required architectural direction captured in `spec/010-backends.md`. The current implementation supports multiple comma-separated Lemonade URLs with round-robin job assignment, but full capability/health/capacity-aware scheduling remains future work.

## Runtime configuration

Configuration precedence is built-in defaults < `config.yaml` < `.env` < real process environment variables. The server creates an owner-only `config.yaml` from an embedded neutral example when missing. `TRANSCRIBER_CONFIG` selects the YAML path; Docker uses `/config/config.yaml`. `TRANSCRIBER_ENV_FILE` selects the dotenv path (`none` disables it). Do not commit local `config.yaml` or `.env` files.

The browser Settings panel and `/api/settings` expose effective values, sources, lock reasons, and pending restart state. Secrets are never returned. Environment/dotenv overrides lock corresponding YAML edits. Saved YAML changes require server restart; there is no hot reload yet.

Primary variables:

- `WHISPER_ENDPOINT` default `http://localhost:13305`; OpenAI-compatible transcription backend URL
- `WHISPER_ENDPOINTS` optional comma-separated backend pool; overrides `WHISPER_ENDPOINT` when set
- `WHISPER_MODEL` default `Whisper-Large-v3-Turbo`
- `WHISPER_API_KEY` optional bearer token
- Legacy aliases retained: `LEMONADE_URL`, `LEMONADE_URLS`, `LEMONADE_TRANSCRIBE_MODEL`, `LEMONADE_API_KEY` (used when the corresponding `WHISPER_*` variable is unset)
- `ABS_SERVER` optional Audiobookshelf base URL (alias `AUDIOBOOKSHELF_URL`); empty disables ABS integration
- `ABS_API_KEY` Audiobookshelf API token (alias `AUDIOBOOKSHELF_API_KEY`)
- `ABS_LIBRARY_ROOTS` comma-separated local/container library roots permitted for direct reads and sidecar publishing
- `ABS_PATH_MAP` optional comma-separated `server-prefix=local-prefix` mappings translating Audiobookshelf server-local paths to locally mounted paths
- `LISTEN_ADDR` default `:8087`
- `DATA_DIR` default `./data`
- `TRANSCRIBER_WORKERS` default `1`; keep low to avoid overloading Whisper
- `TRANSCRIPTION_TIMEOUT` default `8h`, applied per audio file
- `UPLOAD_MAX_BYTES` default `8589934592` (8 GiB total request)
- `VTT_WORD_TIMESTAMPS` default `true`; emits inline word timestamp tags in WebVTT when backend word timings are available

## CLI secret handling

Do not pass secret environment variables directly as Go `flag` default values: the standard flag package prints non-empty defaults in `-h` output. Use an empty flag default, document the environment fallback in help text, and resolve the secret after parsing.

## Important Lemonade behavior

Use `Whisper-Large-v3-Turbo` for transcript timestamps. `whisper-v3-turbo-FLM` is NPU-backed and fast, but Lemonade reports that SRT/VTT are unsupported for FLM transcription because it does not expose segment timestamps. The server requests `verbose_json` and renders TXT/SRT/VTT locally so all output formats share consistent timing data. Merged artifacts use cumulative book timestamps; per-file artifacts remain file-relative for same-basename sidecar use.

## Public-repository hygiene

This repository may become public. Do not commit LAN IP addresses, private hostnames, credentials, deployment paths, or environment-specific reverse-proxy configuration. Runtime defaults must stay environment-neutral; private deployment details belong in the operator's private infrastructure repository or configuration system.

## Verification

Run `make test`, `go vet ./...`, `make build`, and `make hygiene`. Before public release work, also run `make container-smoke`. Browser UI is embedded with `go:embed`, so rebuild/restart the binary after changing files under `internal/web/static`.
