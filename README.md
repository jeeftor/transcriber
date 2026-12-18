# Transcriber

Transcriber is a self-hosted audiobook transcription server. It accepts audiobook audio files, sends them to an OpenAI-compatible Whisper transcription backend, and produces durable timestamped transcript artifacts:

- merged whole-book TXT, JSON, SRT, and WebVTT
- file-relative per-file JSON, TXT, SRT, and WebVTT sidecars
- optional inline word-level WebVTT timestamps
- Audiobookshelf library import and exact-basename sidecar publishing

The browser UI has two workflows:

- **Transcribe** for manual uploads, job review, playback verification, and downloads
- **Audiobookshelf** for browsing a connected Audiobookshelf library and queueing books for transcription

## Security warning

Transcriber currently has **no built-in authentication**. Run it on loopback, a trusted LAN/VPN, or behind an authenticated reverse proxy. Anyone who can reach the service can upload audio, consume transcription capacity, change writable settings, and access completed job audio/transcripts.

Cloud or reverse-proxy upload limits may be lower than the server's upload limit. Large audiobooks are best uploaded over a trusted network until resumable/chunked uploads exist.

## Quick start with Docker

The example pins a versioned image. See [releases](https://github.com/jeeftor/transcriber/releases) for published tags and upgrade notes.

```sh
docker run -d --name transcriber --read-only --restart unless-stopped \
  -p 127.0.0.1:8087:8087 \
  -v transcriber-config:/config \
  -v transcriber-data:/data \
  -e WHISPER_ENDPOINT=http://whisper-backend.example.lan:13305 \
  ghcr.io/jeeftor/transcriber-server:0.14.4
```

Then open <http://127.0.0.1:8087/>.

The non-root Alpine container includes ffmpeg and ffprobe for long-file chunking. `/config` stores editable YAML configuration and `/data` stores jobs, uploaded audio, and transcript artifacts. Both directories should be persistent. The image runs as UID/GID `10001`. [Deployment and recovery guide](spec/050-deployment.md)

A [Compose example](compose.yaml) is included. Real deployments should keep secrets in the deployment environment or `_FILE` secret files, not in this repository.

## Transcription backend

Transcriber expects an OpenAI-compatible `/v1/audio/transcriptions` endpoint. It was developed against Lemonade running `Whisper-Large-v3-Turbo`, which returns the timestamped `verbose_json` data needed for SRT/VTT output.

Important variables:

```sh
WHISPER_ENDPOINT=http://whisper-backend.example.lan:13305
# or multiple backends with health and capacity-aware assignment:
WHISPER_ENDPOINTS=http://backend-one.example.lan:13305,http://backend-two.example.lan:13305
WHISPER_MODEL=Whisper-Large-v3-Turbo
WHISPER_API_KEY=<optional-token>
```

Legacy `LEMONADE_URL`, `LEMONADE_URLS`, `LEMONADE_TRANSCRIBE_MODEL`, and `LEMONADE_API_KEY` aliases remain supported.

## Configuration

Configuration precedence is:

```text
built-in defaults < config.yaml < .env < real environment variables
```

Real environment variables always win. `.env` is stronger than YAML for compatibility with early environment-first deployments. In Docker, `TRANSCRIBER_CONFIG` defaults to `/config/config.yaml`; the file is created owner-only on first start when missing.

Open **Settings** in the UI to inspect effective values, sources, lock reasons, and saved changes awaiting restart. Secret values are write-only and never returned by the API. Environment-managed settings are intentionally locked in the UI.

Useful variables include:

| Variable | Default | Purpose |
|---|---|---|
| `LISTEN_ADDR` | `:8087` | HTTP bind address |
| `DATA_DIR` | `./data` | persistent job/artifact store |
| `TRANSCRIBER_WORKERS` | `1` | concurrent local job workers |
| `TRANSCRIPTION_TIMEOUT` | `8h` | per-file transcription timeout |
| `UPLOAD_MAX_BYTES` | `8589934592` | multipart upload cap |
| `VTT_WORD_TIMESTAMPS` | `true` | word-level inline VTT timestamps |
| `TRANSCRIBER_ENV_FILE` | `.env` | dotenv path; `none` disables loading |

For every supported secret variable, a `_FILE` variant can point to a file containing the secret. The `_FILE` form wins over the direct variable when both are present.

## Audiobookshelf integration

Set:

```sh
ABS_SERVER=http://audiobookshelf.example.lan:13378
ABS_API_KEY=<audiobookshelf-api-token>
```

Direct library access is optional for transcription because Transcriber can download audio through the Audiobookshelf API. Publishing sidecars back to the library requires the storage to be mounted into the Transcriber container and explicitly allowlisted:

```sh
ABS_LIBRARY_ROOTS=/media/audiobooks
ABS_PATH_MAP=/data/audiobooks=/media/audiobooks
```

`ABS_PATH_MAP` translates paths as reported by Audiobookshelf into paths visible inside the Transcriber container. Mount only the audiobook trees Transcriber is allowed to read and write. Sidecar writes are atomic, exact-basename `.vtt`/`.srt` files, and require an explicit publish action.

## Build metadata and health

Release binaries contain injected version, commit, and build-date metadata:

```sh
/transcriber-server version
GET /api/version
```

`GET /healthz` is process liveness. `GET /api/health` checks configured transcription backends and may return an upstream error when no backend is reachable.

## Build from source

Requires Go 1.26 or newer.

```sh
make build
./transcriber-server
```

Other useful targets:

```sh
make test
make bench-build
make inventory-build
make docker-build
make hygiene
make container-smoke
```

The browser UI is embedded in the Go binary. Rebuild and restart the server after changing files under `internal/web/static`.

## Repository layout

- `cmd/transcriber-server` — main server
- `cmd/transcriber-inventory` — read-only Audiobookshelf transcript coverage report
- `cmd/transcriber-bench` — explicit backend benchmark runner
- `internal/server` — HTTP API, persistent jobs, ABS import/publish pipeline
- `internal/config` — YAML/dotenv/environment configuration and settings editor
- `internal/transcribe` — transcript normalization, merging, and renderers
- `internal/web/static` — dependency-free embedded browser UI
- `spec` — specification-driven design and milestone roadmap

## License

Released under the [MIT License](LICENSE). Runtime dependency license texts are included in release images under `/licenses`.
