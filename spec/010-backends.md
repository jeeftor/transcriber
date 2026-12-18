# Backend Servers Specification

Status: partially implemented; capability/capacity-aware scheduling remains specified  
Parent: [000-master.md](000-master.md)

## Purpose

Transcriber must support multiple transcription backend servers. A backend may differ in host, API implementation, model, device, performance, timestamp support, concurrency capacity, or cost. The scheduler must understand these differences instead of treating every OpenAI-compatible endpoint as equivalent.

## Definitions

- **Backend server**: a configured transcription service endpoint, normally a Lemonade server but not required to be.
- **Backend model**: a model served by that backend, such as `Whisper-Large-v3-Turbo`.
- **Capability**: a machine-relevant feature such as batch transcription, realtime transcription, segment timestamps, word timestamps, SRT output, VTT output, or language identification.
- **Job**: a user-visible transcription request containing one or more audio files.
- **Job part**: one audio file within a job. Future chunked files may create smaller parts.

## Requirements

### BE-1: Multiple configured backends — partial

The system shall support zero or more configured backend servers and at least one enabled backend before accepting transcription work.

Configuration for each backend shall include:

- stable backend ID
- display name
- base URL
- enabled/disabled state
- API key or secret reference
- default model
- backend kind (`lemonade`, `openai-compatible`, or future kinds)
- maximum concurrent transcription operations
- priority or scheduling weight
- static capability overrides

Environment-only configuration is acceptable for simple deployments, but the design shall not prevent a future `backends.json` or database-backed configuration. Current implementation supports `LEMONADE_URLS` as a comma-separated list with shared default model/API key, round-robin job assignment, and per-job backend recording.

### BE-2: Explicit capabilities — specified

Each backend/model pairing shall have explicit capabilities. At minimum:

- `batch_transcription`
- `realtime_transcription`
- `segment_timestamps`
- `word_timestamps`
- `srt`
- `vtt`
- `verbose_json`

Capabilities may be discovered where APIs support discovery, but static overrides are required because current Lemonade model metadata does not fully describe timestamp behavior.

### BE-3: Timestamp-capable backends required for chapter artifacts — implemented for current default, generalized behavior specified

Jobs intended to produce SRT/VTT/chapter timing shall only be scheduled to backends advertising segment timestamp capability. Text-only backends may be used only for text-only jobs or previews.

Current known behavior:

| Backend/model | Device | Timestamps | Notes |
|---|---|---:|---|
| Lemonade `Whisper-Large-v3-Turbo` / whispercpp | GPU | yes | Current authoritative path; returns verbose_json segments and words |
| Lemonade `whisper-v3-turbo-FLM` / FastFlowLM | NPU | no | Fast text-only path; Lemonade rejects SRT/VTT because segment timestamps are unavailable |

### BE-4: Health and availability — partial

The system shall expose backend health and avoid scheduling new work to unavailable backends when an alternative capable backend exists.

Current implementation exposes aggregate health for all configured backends. Scheduling does not yet use health/capacity signals; that remains follow-on scheduling work.

### BE-5: Scheduling — partial

The scheduler shall select an enabled, healthy backend that satisfies the job capability requirements.

Current implementation is simple round-robin across configured backends; jobs with multiple files remain pinned to the selected backend for that processing attempt. The target policy should account for:

- current in-flight operations per backend
- configured concurrency capacity
- backend speed/class
- model already loaded or warm, when known
- memory/device contention, when known

A job is pinned to a backend once a job part starts unless retry/failover rules explicitly move it.

### BE-6: Failure handling and failover — specified

Transcription operations are stateless inputs/outputs, so retrying a part on another backend is safe if the first operation did not complete. The system shall not run the same part concurrently on multiple backends unless a future explicit race/hedging policy is added.

Failover granularity:

1. Before a job starts: any capable backend may be selected.
2. Between files/parts: a later part may use another capable backend if timestamps remain compatible.
3. During an active part: cancellation/failure may make the part retryable, but partial remote output is discarded.
4. Backend-specific output differences must be normalized before merging.

### BE-7: Parallelism — specified

Multiple backend servers may process independent jobs concurrently. Future versions may parallelize files within one multi-file job if final merge ordering remains deterministic.

The default worker count shall remain conservative because inference backends can be resource-constrained.

### BE-8: Realtime websocket backends — specified, not primary

Realtime websocket endpoints may be supported for live transcription or previews. They are not the primary batch audiobook path because current realtime responses do not provide the authoritative segment/word timing model required for chapter artifacts.

### BE-9: Backend performance measurement — partial

The system should record backend, model, audio duration, wall time, and failure/success metadata per job part. This data should drive future scheduling and user-visible estimates. The standalone `transcriber-bench` CLI now measures explicit fixtures and emits JSON/Markdown; per-job operational metrics are not yet persisted.

Initial synthetic measurements on 2026-12-17, using 120 seconds of tone audio:

| Backend | Wall time | Approximate speed |
|---|---:|---:|
| `whisper-v3-turbo-FLM` on NPU | 11.1s | ~10.8× realtime |
| `Whisper-Large-v3-Turbo` whispercpp on GPU | 2.1s | ~56.6× realtime |

These are not quality benchmarks and must not be treated as speech-accuracy measurements.

### BE-10: Secrets — specified

Backend API keys shall not be committed or exposed through the browser API. Browser-visible backend status may include backend names/URLs only when deployment policy considers those non-sensitive.

## Non-goals for Milestone 2

- automatic model installation/pulling
- cross-backend quality scoring
- speculative/hedged duplicate transcription
- using realtime streaming as the authoritative long-book transcript path


## Capacity/health-aware scheduling — implemented

Transcription backends are managed through a slot pool rather than round
robin. Each backend has a configurable concurrency cap
(`transcription.backend_max_concurrent`, default 1 — whisper-class servers are
effectively single-threaded, and extra requests only queue inside the backend).
Workers acquire slots with least-loaded healthy-first selection, block while
every slot is busy, and degrade to unhealthy backends rather than starving the
queue when all probes fail (a missing health endpoint, e.g. plain whisper.cpp,
is treated as indeterminate rather than dead). A background prober checks
`/v1/health` every 30 seconds and flips assignment immediately on health
changes. Per-backend metrics — completed chunks, audio hours processed,
failures, last error — are exposed at `GET /api/backends`; slot acquisition
wraps both whole-file transcription and every individual chunk request, so
chunk parallelism never exceeds real backend capacity.
