# Transcription Pipeline Specification

Status: merged/per-file artifact contract, coarse operator activity timeline, and silence-aware long-file chunking implemented  
Parent: [000-master.md](000-master.md)

## Pipeline overview

1. User uploads one or more audio files, or an Audiobookshelf item import creates a job referencing library audio.
2. Server streams uploaded files to durable per-job storage without loading them fully into memory. ABS-backed files are read in place from validated mounts when available or streamed through the ABS file API into job storage.
3. A persistent job enters `queued` state.
4. A worker selects the job, prepares/downloads each input as needed, and sends files sequentially to the selected backend/model.
5. Backend `verbose_json` responses are normalized and stored per file.
6. Merged segment and word timestamps are offset by cumulative prior-file durations without mutating file-relative part transcripts.
7. Merged transcript artifacts are written:
   - `transcript.json`
   - `transcript.txt`
   - `transcript.srt`
   - `transcript.vtt`
8. Per-input-file JSON/TXT/SRT/VTT artifacts are written with timestamps relative to each individual audio file.
9. `artifacts.json` records merged and per-file artifact paths and original audio basenames.
10. Job enters `complete` or `failed`/`canceled`.
11. Completed job audio may be streamed through the validated range-enabled playback endpoint for transcript synchronization verification.

## Requirements

### TP-1: Accepted inputs — implemented

Accepted extensions initially: `.mp3`, `.m4a`, `.m4b`, `.wav`, `.flac`, `.ogg`, `.opus`, `.aac`, `.wma`, `.mp4`.

The server currently relies on the backend to decode compressed audio. Lemonade/whispercpp accepted MP3 and WAV in manual verification. If backend compatibility problems appear, local ffmpeg normalization to 16 kHz mono WAV should be added as a preprocessing stage rather than special-casing clients.

### TP-2: Multi-file ordering — implemented

Files shall be ordered using natural filename ordering so `part2` precedes `part10`. Future UI affordances may allow explicit reordering.

### TP-3: Timestamp merging — implemented

For each part after the first, all segment and word start/end timestamps shall be shifted by the cumulative duration of preceding parts. Duration shall come from backend verbose JSON, falling back to the maximum segment end when needed.

### TP-4: Artifact consistency — implemented

TXT, SRT, and VTT shall be rendered from authoritative JSON transcripts. SRT and VTT shall not be independently requested from backends. Merged artifacts use cumulative book timestamps. Per-file artifacts retain timestamps starting at zero within each audio file. See [080-output-formats.md](080-output-formats.md).

### TP-5: Persistence and restart recovery — implemented

Job metadata and the operator activity timeline shall be stored in an embedded SQLite database at `DATA_DIR/transcriber.db` (pure-Go driver, single-process WAL mode). The events table is append-only and keyed by sequence position; job rows store the event-free job document. Indexed columns support status/creation/ABS-item queries needed by automation.

Original audio, raw per-part/per-chunk backend responses, chunk manifests, and output artifacts shall remain plain files under the job's directory in `DATA_DIR` — the database references but never contains them. Jobs that were queued or running during server shutdown shall be requeued on startup and processed from the beginning, reusing durable chunk artifacts when plan fingerprints match. Legacy per-job `job.json` files are imported once into the database at startup and left in place.

### TP-6: Cancellation and retry — implemented

Queued or running jobs may be canceled. Finished, failed, or canceled jobs may be retried using the originally uploaded audio. Retry recomputes transcript artifacts.

### TP-7: Upload streaming — implemented

The server shall stream multipart uploads and backend multipart requests without buffering complete multi-GB audio files in memory.

If the backend returns transcript text without segment timings, the job reports that the selected model cannot produce timestamped transcripts. Uploaded originals are retained. The opt-in input retention window applies only to re-downloadable Audiobookshelf inputs.

### TP-8: Progress and operator activity — implemented coarse-grained version

The UI shall show upload progress, per-file completion state, elapsed running time, and a durable coarse-grained job activity timeline. The server records operator-oriented events for queueing, worker/backend selection, input preparation, direct-file use or ABS download, submission to the transcription backend, backend response summary, artifact writing, completion, cancellation, interruption, and failure. Events include timestamps, stage labels, optional one-based file index/name, and redacted messages; the persisted timeline is capped to a bounded recent history rather than treating events as an unbounded log.

Backend batch transcription does not expose intra-file byte/segment progress, so the timeline intentionally records pipeline phase transitions and backend wait/response durations instead of inventing a percentage. A single long file can therefore remain in the `transcribe` stage for an extended time; future progress estimation may use measured backend throughput.

### TP-9: Silence-aware chunking — implemented

Long audio files shall be split into independently transcribed chunks when their probed duration exceeds the configured threshold. This exists because real deployments enforce per-request timeouts (Lemonade's `global_timeout` killed a 26.5-hour book after 30 minutes), because chunk completion gives genuine progress granularity for multi-hour files, and because durable per-chunk artifacts bound the cost of retrying a failure near the end of a very long book.

Required behavior:

- **Boundary strategy: silence midpoint, zero overlap.** Chunk boundaries shall be placed at the midpoint of detected silence intervals near evenly-spaced target times, using ffmpeg's `silencedetect` filter. Because speech is never split at a silence midpoint, chunks abut with no overlap and no duplicate-text detection is required. This deliberately avoids the overlap/dedup problem class entirely.
- **Silence search.** For each ideal boundary time, scan a window (initially ±90 seconds, widening progressively when nothing is found) with `silencedetect` at noise floor -45 dB and minimum silence duration 0.5 seconds. Choose the silence interval whose midpoint is closest to the ideal boundary. If no silence is found even in the widest window, fall back to a hard cut at the ideal time; this worst case may garble one word and is documented operator-visible behavior in the chunk manifest.
- **Chapter/cue integration.** Future work may prefer embedded chapter or cue-sheet boundaries when they land near ideal times. Audiobookshelf chapter data is not reliable enough to be required (real libraries expose zero chapters for cue-indexed books), so silence detection remains the authoritative mechanism.
- **Extraction.** Chunks shall be extracted with ffmpeg into 16 kHz mono WAV — the canonical whisper input — in per-job temporary storage. Re-encoding is deliberate: stream-copied compressed fragments carry the original container's seek tables and frame-alignment artifacts that can mislead decoders, while WAV is unambiguous and sample-accurate. MP3 decode runs at thousands of times realtime, so re-encoding costs seconds per chunk. Extraction artifacts are intermediates, not durable outputs; they may be deleted after their chunk transcribes successfully.
- **Timestamp rebasing, no cumulative drift.** Each chunk's segment and word timestamps shall be rebased by that chunk's nominal start time in the source file — never by cumulative backend-reported chunk durations, which can drift. The merged per-file transcript duration shall be the probed source duration.
- **Durable per-chunk artifacts and resume.** Each chunk's raw backend response shall be written atomically to `parts/NNN-cMM.json` before the next chunk starts, and a chunk manifest `parts/NNN-chunks.json` shall record the plan (boundary times, parameters, fingerprint) and completion state. Retried or restarted jobs shall reuse completed chunk artifacts when the manifest fingerprint matches the current plan instead of re-transcribing them.
- **Durable per-part artifacts and file-level resume.** Each completed file's merged raw transcript shall be written atomically to `parts/NNN.json` with a `parts/NNN.fingerprint` sidecar recording the source audio's size+mtime identity. Retried or restarted multi-file jobs shall skip files whose part artifact and fingerprint validate, reusing the stored transcript with zero new backend requests; files without valid part artifacts fall through to chunk-level resume or full re-transcription. A crash at any point in a multi-file book therefore loses at most one in-flight chunk of work.
- **Configuration.** `transcription.chunking_enabled` (default true), `transcription.chunk_target_duration` (default 20m), and `transcription.chunk_min_file_duration` (default 45m — shorter files transcribe whole). The ffmpeg binary path is configurable through `FFMPEG_PATH`/`transcription.ffmpeg_path` with PATH lookup as default. When ffmpeg is unavailable, chunking degrades gracefully to whole-file transcription with an operator-visible event.
- **Progress.** Per-chunk completion shall update file/job progress state and the activity timeline so a 26-hour file shows steady forward motion instead of one hours-long backend wait.
- **Ordering.** Chunks of one file are transcribed sequentially in time order. Parallel chunk transcription across backends is future scaling work.
- **Timeout.** The configured transcription timeout continues to apply per file, not per chunk.

### TP-10: Timeouts — implemented

A configurable timeout shall apply per audio file. Default: 8 hours. Timeout behavior marks the job failed and retryable.

## Data layout

```text
DATA_DIR/
  transcriber.db          # job metadata + append-only event log (SQLite, WAL)
  <job-id>/
    job.json              # legacy pre-SQLite layout, imported once and left in place
    input/
      0001-<original-name>
      0002-<original-name>
    parts/
      001.json              # merged per-file response for input file 1
      001-chunks.json       # chunk plan/manifest when file 1 was chunked
      001-c01.json          # raw backend response for chunk 1 of file 1
      001-c02.json
      002.json
    files/
      001.json              # normalized file-relative transcript artifacts
      001.txt
      001.srt
      001.vtt
      002.json
      002.txt
      002.srt
      002.vtt
    transcript.json         # merged cumulative-offset artifacts
    transcript.txt
    transcript.srt
    transcript.vtt
    artifacts.json          # artifact manifest with original basenames
```

Local filesystem paths are internal implementation details and shall not be exposed through API job responses.


## TP-12 artifact retention — implemented

Overnight automation produces gigabytes of transient audio per long book
(extracted chunk WAVs, materialized input copies). Retention cleanup is an
opt-in janitor controlled by `retention.input_keep_days` and
`retention.chunk_keep_days` (zero disables each). It runs hourly and removes
only the `input/` and `chunks/` directories of terminal-state jobs
(complete/failed/canceled) whose completion time is older than the configured
age. Transcript artifacts, job metadata, events, corrections, and chapters are
never touched — re-publishing and re-correction keep working, while re-running
chunked transcription after cleanup correctly falls back to re-transcription
because the manifest no longer resolves. Manual `input/` deletion for jobs
whose sources were direct library reads is lossless: the audio still lives in
the Audiobookshelf library.
