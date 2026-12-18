# Output Formats Specification

Status: implemented for local job artifacts; Audiobookshelf publishing behavior is implemented and detailed in [090-audiobookshelf.md](090-audiobookshelf.md)  
Parent: [000-master.md](000-master.md)

## Purpose

Transcripts serve two distinct consumers:

1. **Book-level transcript artifacts** for inspection, search, chapter detection, and archival.
2. **Per-audio-file transcript sidecars** compatible with Audiobookshelf/AudioBooth playback.

These outputs are related but not interchangeable.

## Authoritative representation

### OF-1: JSON is authoritative

Normalized verbose-json-like `transcript.json` is the authoritative artifact. It may contain:

- segment start/end timestamps
- word start/end timestamps
- confidence/probability metadata
- language metadata
- source model/backend metadata
- total duration

TXT, SRT, VTT, chapter candidates, and future exports shall be renderings or derivatives of this structured representation. Rendered subtitle files shall not become the only source of truth.

## Book-level merged artifacts

Each completed job shall write:

- `transcript.json` — merged authoritative JSON
- `transcript.txt` — readable untimed text
- `transcript.srt` — merged cue-level SubRip
- `transcript.vtt` — merged WebVTT

For multi-file jobs, merged timestamps are cumulative across the natural file ordering. Backend timing metadata is untrusted: negative, NaN, or infinite values are clamped before cumulative merging, inverted segment/word end times are raised to their start time, and subtitle text is normalized so embedded newlines/control characters cannot inject additional cues.

## Per-file artifacts

Each input audio file shall also have file-relative artifacts. These are required because AudioBooth matches transcript sidecars to individual audio tracks.

For input file `01 - Chapter.mp3`, compatible sidecars are:

- `01 - Chapter.vtt`
- `01 - Chapter.srt`

Per-file timestamps shall start at zero within that audio file. They shall not include cumulative book offsets.

Per-file JSON and TXT may be retained in the job store even when they are not published into an Audiobookshelf library.

## Format semantics

| Format | Timestamped | Structured metadata | Primary use |
|---|---:|---:|---|
| JSON | yes | yes | authoritative machine-readable transcript |
| TXT | no | no | readable text, copy/search/export |
| SRT | yes | no | broad subtitle compatibility |
| VTT | yes | limited by spec | browser-native subtitle playback and AudioBooth |
| ABS chapter JSON | yes | chapter-only | Audiobookshelf chapter API payload, not a file format |

## Word-level WebVTT

When backend word timings are available, VTT rendering may include WebVTT inline timestamp tags, for example:

```text
00:00:01.000 --> 00:00:03.000
<00:00:01.000>Hello <00:00:01.500>there <00:00:02.100>everyone
```

Word-level VTT output shall be configurable. Inline timestamp tags are valid WebVTT and useful for clients that support them, but some noncompliant players may mishandle them.

Rendered word timestamps must strictly increase and fall inside the enclosing cue after rounding to milliseconds. Words with unusable timestamps remain in the cue text.

SRT has no equivalent portable word-timing representation and shall remain cue-level.

## AudioBooth compatibility

AudioBooth's transcript sidecar behavior is filename-based:

- `.vtt` and `.srt` are supported in current beta builds
- the sidecar must sit beside the audio file
- the sidecar basename must match the audio basename
- multi-file books require one transcript sidecar per audio file
- Audiobookshelf must scan the item before the files appear in `libraryFiles`

The publishing path shall therefore generate exact-basename, file-relative VTT/SRT artifacts rather than only one merged whole-book subtitle file.

## Stability and regeneration

Artifacts shall be deterministic for the same normalized transcript JSON and renderer configuration. Raw backend responses and normalized JSON shall be retained so future renderer improvements can regenerate SRT/VTT without retranscribing audio.
