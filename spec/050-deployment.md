# Deployment Specification

Status: local/Docker implemented; deployment security specified  
Parent: [000-master.md](000-master.md)

## Runtime requirements

- Go 1.25+ for source builds
- Linux/amd64 initial target
- persistent writable `DATA_DIR`
- network access to configured transcription backend(s)

## Configuration

At startup the server loads environment variables from `.env` in the working directory (implemented). `TRANSCRIBE_ENV_FILE` overrides the file path; setting it to `none` disables file loading. Real process environment variables always take precedence over values from the file.

Current environment variables:

| Variable | Default | Purpose |
|---|---|---|
| `TRANSCRIBE_ENV_FILE` | `.env` | environment file path; `none` disables loading |
| `LISTEN_ADDR` | `:8087` | HTTP bind address |
| `DATA_DIR` | `./data` | job/upload/artifact store |
| `WHISPER_ENDPOINT` | `http://localhost:13305` | single OpenAI-compatible backend URL |
| `WHISPER_ENDPOINTS` | empty | comma-separated backend pool URLs; overrides `WHISPER_ENDPOINT` when set |
| `WHISPER_MODEL` | `Whisper-Large-v3-Turbo` | timestamp-capable default model |
| `WHISPER_API_KEY` | empty | optional backend bearer token |
| `LEMONADE_URL` / `LEMONADE_URLS` / `LEMONADE_TRANSCRIBE_MODEL` / `LEMONADE_API_KEY` | — | legacy aliases for the `WHISPER_*` variables, used when the `WHISPER_*` form is unset |
| `ABS_SERVER` | empty | Audiobookshelf base URL; empty disables integration (alias `AUDIOBOOKSHELF_URL`) |
| `ABS_API_KEY` | empty | Audiobookshelf API token (alias `AUDIOBOOKSHELF_API_KEY`) |
| `ABS_LIBRARY_ROOTS` | empty | comma-separated local library roots permitted for direct reads and sidecar publishing |
| `ABS_PATH_MAP` | empty | comma-separated `server-prefix=local-prefix` mappings translating ABS server-local paths to locally mounted paths; both sides must be absolute |
| `TRANSCRIBE_WORKERS` | `1` | local job worker count |
| `TRANSCRIPTION_TIMEOUT` | `8h` | per-file transcription timeout |
| `UPLOAD_MAX_BYTES` | `8589934592` | total multipart request cap |
| `VTT_WORD_TIMESTAMPS` | `true` | emit inline word timestamp tags in WebVTT when backend word timings exist |

Future richer multi-backend configuration must preserve these as compatibility defaults where practical. Current multi-backend configuration shares the same default model and API key across every URL. The planned YAML-backed editable configuration model, precedence rules, source visibility, secret handling, and settings UI are specified in [130-configuration.md](130-configuration.md).

Defaults must remain environment-neutral. Real backend URLs, hostnames, reverse-proxy configuration, credentials, and deployment-specific network details belong in private deployment configuration, not in this repository.

## Docker — implemented

The Dockerfile shall produce a small static-image deployment with a non-root user and `/data` volume. Production deployments should set `WHISPER_ENDPOINT` or `WHISPER_ENDPOINTS` explicitly; the default `localhost` backend is only a safe local-development fallback. Deployments that publish sidecars must also mount the Audiobookshelf library storage into the container and configure `ABS_LIBRARY_ROOTS`/`ABS_PATH_MAP` consistently.

## Deployment topology — specified

The service may be deployed behind a reverse proxy or as an internal container-service dependency. Deployment automation should use the target environment's normal container/orchestration workflow rather than ad-hoc containers.

Persistent data location must be explicit, sized for retained original audio, and included in whatever backup or retention policy the operator chooses.

## Exposure and authentication — specified

The service currently has no native authentication. Private-network binding or trusted-network deployment is assumed for Milestone 1.

Before exposing through a public reverse proxy, Internet tunnel, broadly available VPN, or any untrusted network path:

1. Put the service behind an appropriate authentication layer.
2. Verify the external authentication path cannot be bypassed by direct backend access.
3. Consider upload-size limits, inference-cost abuse, and whether large uploads are allowed. Remember that completed-job audio playback/download endpoints expose the underlying audiobook content to anyone who can reach the service.
4. Verify both unauthenticated and authenticated external behavior.
5. Document the exposure pattern in the private deployment environment, not in this public repository.

Reverse proxies and edge networks may impose request-body limits lower than `UPLOAD_MAX_BYTES`. Large audiobook uploads may therefore require a trusted-network path or a future chunked/resumable upload design even when the server itself accepts larger requests.

## Operational considerations — specified

The job store can become large because original audio and transcripts are retained. Future milestones should define retention, cleanup, and optional deletion policies. Deletion of user-uploaded jobs is destructive and should be explicit in UI/API design.
