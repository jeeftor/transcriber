# Deployment Specification

Status: local/Docker implemented; deployment security specified  
Parent: [000-master.md](000-master.md)

## Runtime requirements

- Go 1.26+ for source builds. CI and release images use a supported security-patched Go toolchain.
- Linux/amd64 and Linux/arm64 container releases
- persistent writable `DATA_DIR`
- network access to configured transcription backend(s)

## Configuration

At startup the server loads YAML configuration, `.env`, and real environment variables (implemented). Precedence is built-in defaults < YAML < `.env` < real process environment. `.env` is intentionally stronger than YAML so existing environment-first deployments are not silently overridden by a generated YAML file. `TRANSCRIBER_CONFIG` selects the YAML path (default `./config.yaml`; Docker sets `/config/config.yaml`); missing files are created owner-only from an embedded environment-neutral example. `TRANSCRIBER_ENV_FILE` overrides the dotenv path; setting it to `none` disables dotenv loading. Real process environment variables always take precedence over both files.

Current environment variables:

| Variable | Default | Purpose |
|---|---|---|
| `TRANSCRIBER_CONFIG` | `./config.yaml` | YAML configuration file path; Docker uses `/config/config.yaml` |
| `TRANSCRIBER_ENV_FILE` | `.env` | dotenv file path; `none` disables loading |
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
| `TRANSCRIBER_WORKERS` | `1` | local job worker count |
| `TRANSCRIPTION_TIMEOUT` | `8h` | per-file transcription timeout |
| `UPLOAD_MAX_BYTES` | `8589934592` | total multipart request cap |
| `VTT_WORD_TIMESTAMPS` | `true` | emit inline word timestamp tags in WebVTT when backend word timings exist |

Future richer multi-backend configuration must preserve these as compatibility defaults where practical. Current multi-backend configuration shares the same default model and API key across every URL. The YAML-backed editable configuration model, precedence rules, source visibility, secret handling, and settings UI are implemented as described in [130-configuration.md](130-configuration.md). Directory-mounted config volumes are currently required for in-place UI editing; direct single-file bind mounts are read-only to the atomic rename writer.

Defaults must remain environment-neutral. Real backend URLs, hostnames, reverse-proxy configuration, credentials, and deployment-specific network details belong in private deployment configuration, not in this repository.

## Docker — implemented

The Dockerfile produces a non-root image based on a minimal Alpine runtime with ffmpeg/ffprobe installed (required for silence-aware long-file chunking), `/data` plus `/config` volumes. Release builds cross-compile for `linux/amd64` and `linux/arm64`, inject version/commit/build-date metadata, include CA certificates and license notices, and expose an exec-form healthcheck using the same binary. See [140-release.md](140-release.md) for publication requirements. Production deployments should set `WHISPER_ENDPOINT` or `WHISPER_ENDPOINTS` explicitly; the default `localhost` backend is only a safe local-development fallback. Deployments that publish sidecars must also mount the Audiobookshelf library storage into the container and configure `ABS_LIBRARY_ROOTS`/`ABS_PATH_MAP` consistently.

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

### Authenticated reverse proxy example

Run Caddy on the same host as the loopback-bound Compose service. Set `TRANSCRIBER_HOSTNAME` to the hostname you control and set `TRANSCRIBER_PASSWORD_HASH` in Caddy's private environment using the result of `caddy hash-password`. Use HTTPS. The account has access to all job audio, upload, settings, and publishing operations. Change the body limit to match your upload policy. [Caddy authentication](https://caddyserver.com/docs/caddyfile/directives/basic_auth) · [Caddy request limit](https://caddyserver.com/docs/caddyfile/directives/request_body)

```caddyfile
{$TRANSCRIBER_HOSTNAME} {
    basic_auth {
        operator {$TRANSCRIBER_PASSWORD_HASH}
    }
    request_body {
        max_size 8GB
    }
    reverse_proxy 127.0.0.1:8087
}
```

Verify from another machine that the proxy rejects unauthenticated requests to `/api/jobs`, accepts your authenticated request, and that the backend's port 8087 is unreachable directly. For deployments with multiple trust levels, use an authentication layer with access policies appropriate to those users.

### Backup and restore rehearsal

1. Record the deployed image tag or digest, stop Transcriber, and back up the complete `/config` and `/data` volumes together. Include all SQLite companion files and the job artifact directories. Store backups with the same restricted access as the original configuration and audio.
2. Restore into separate disposable writable volumes. Start the recorded image with a loopback-only port and isolated Audiobookshelf and Whisper endpoints. Verify `/healthz`, a representative transcript download, and playback of a retained input.
3. Upgrade that disposable deployment to the candidate image. Verify configuration, job and transcript history, retry after interruption, and sidecar publishing against fixture audio. Rehearse rollback with the pre-upgrade image and its matching volume snapshot.

Reverse proxies and edge networks may impose request-body limits lower than `UPLOAD_MAX_BYTES`. Large audiobook uploads may therefore require a trusted-network path or a future chunked/resumable upload design even when the server itself accepts larger requests.

## Version and health endpoints — implemented

`GET /healthz` is dependency-free process liveness suitable for container healthchecks. `GET /api/health` checks configured transcription backends and may fail when upstream inference is unavailable. `GET /api/version` returns public version, commit, and build-date metadata. The binary also supports `transcriber-server version` and `transcriber-server healthcheck`.

## Operational considerations — specified

The job store can become large because original audio and transcripts are retained. Future milestones should define retention, cleanup, and optional deletion policies. Deletion of user-uploaded jobs is destructive and should be explicit in UI/API design.
