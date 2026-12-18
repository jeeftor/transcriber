# Transcription Pipeline Specification

Status: merged/per-file artifact contract and coarse operator activity timeline implemented; long-book chunking specified as future work  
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

Job metadata, original audio, raw per-part backend responses, and output artifacts shall be stored under the job's directory in `DATA_DIR`. Jobs that were queued or running during server shutdown shall be requeued on startup and processed from the beginning.

### TP-6: Cancellation and retry — implemented

Queued or running jobs may be canceled. Finished, failed, or canceled jobs may be retried using the originally uploaded audio. Retry recomputes transcript artifacts.

### TP-7: Upload streaming — implemented

The server shall stream multipart uploads and backend multipart requests without buffering complete multi-GB audio files in memory.

### TP-8: Progress and operator activity — implemented coarse-grained version

The UI shall show upload progress, per-file completion state, elapsed running time, and a durable coarse-grained job activity timeline. The server records operator-oriented events for queueing, worker/backend selection, input preparation, direct-file use or ABS download, submission to the transcription backend, backend response summary, artifact writing, completion, cancellation, interruption, and failure. Events include timestamps, stage labels, optional one-based file index/name, and redacted messages; the persisted timeline is capped to a bounded recent history rather than treating events as an unbounded log.

Backend batch transcription does not expose intra-file byte/segment progress, so the timeline intentionally records pipeline phase transitions and backend wait/response durations instead of inventing a percentage. A single long file can therefore remain in the `transcribe` stage for an extended time; future progress estimation may use measured backend throughput.

### TP-9: Fixed-size chunking — specified, deferred

Long-book chunking is not part of Milestone 1. whisper.cpp already performs long-form transcription internally, and naive chunking can harm quality.

Any future chunking implementation shall specify:

- decode/normalization format
- chunk duration and overlap duration
- chapter-announcement boundary behavior
- overlap duplicate detection and resolution
- word/segment rebasing rules
- backend parallelism limits
- golden-file tests proving no duplicate or missing text at boundaries

Chunking may be introduced for progress granularity, memory control, or backend parallelism only after those behaviors are defined.

### TP-10: Timeouts — implemented

A configurable timeout shall apply per audio file. Default: 8 hours. Timeout behavior marks the job failed and retryable.

## Data layout

```text
DATA_DIR/
  <job-id>/
    job.json
    input/
      0001-<original-name>
      0002-<original-name>
    parts/
      001.json              # raw backend response for input file 1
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
