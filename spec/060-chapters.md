# Chapter Detection and Audiobookshelf Specification

Status: implemented core — cue-sheet parsing, embedded metadata probing, transcript heuristics, post-transcription detection, on-demand re-detection, review/edit UI, and backup-first Audiobookshelf upload are implemented. Informed by legacy Python transcribe  
Parent: [000-master.md](000-master.md)

## Purpose

Use timestamped transcripts to detect chapter boundaries and eventually upload corrected chapter metadata to Audiobookshelf.

## Legacy behavior worth preserving

The original Python CLI:

- transcribed audiobook files sequentially
- wrote a combined `.srt` using cumulative file offsets
- identified likely chapter starts from transcript text such as `chapter`, `part`, `prologue`, `epilogue`, numeric headings, and Roman numerals
- wrote a rough `.chapters` file
- could upload chapter objects to Audiobookshelf

## Legacy limitations

- simple prefix/pattern matching caused false positives and missed split announcements
- no review UI for candidate boundaries
- no confidence scoring
- no distinction between transcript text and actual chapter title continuation
- multi-file track boundaries and spoken chapters were not modeled as separate evidence types

## Future requirements

### CH-1: Candidate detection — partial

The chapter detector uses timestamped segments with transparent confidence/evidence. The implemented heuristic recognizes numbered divisions (`chapter`, `part`, `book`, `act`, `scene`, `section`, `volume`) and structural front/back matter (`prologue`, `epilogue`, `interlude`, `preface`, `appendix`, `foreword`, `afterword`, `introduction`, `conclusion`, `acknowledgements`, `dedication`, `epigraph`, `prelude`, `intermission`), with numbers as digits, Roman numerals, or English words including compounds past twenty (`twenty-one`, `thirty four`). Idiomatic uses (`part of`, `act of`) are penalized below the candidate threshold. Remaining expansion targets:

- end-of-chapter + next-chapter phrases in adjacent text
- title text following the chapter announcement
- silence-gap corroboration from the chunking pipeline's boundary scans

### CH-2: Evidence and confidence — partial

Candidates should carry evidence rather than being plain timestamp/title pairs. Useful evidence includes transcript text, word confidence, file/track boundary, silence gaps, sequence number consistency, and duration since previous chapter.

### CH-3: Review/edit workflow — partial

Users can inspect candidates, edit titles/timestamps, delete false positives, and preview each boundary against the original audio (the review UI maps whole-book candidate times to per-file audio offsets and plays a short window around the boundary). When exact evidence (cue sheet or embedded metadata) is primary, rows corroborate against preserved transcript heuristics by showing whether a spoken announcement falls near the boundary. Adding missing chapters manually remains future work.

### CH-4: Export formats — specified

At minimum support the legacy `.chapters` line format and Audiobookshelf chapter JSON semantics. Additional formats may be added later.

### CH-5: Audiobookshelf integration — specified

Future integration may search for library items and update chapter arrays using the Audiobookshelf API. Credentials must be server-side secrets and never committed or exposed in browser responses.

## Relationship to transcription

Chapter detection depends on the authoritative merged transcript artifacts defined in [020-transcription-pipeline.md](020-transcription-pipeline.md). It shall not require a second transcription pass unless the user explicitly requests a different model/backend.
