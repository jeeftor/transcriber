# Chapter Detection, Reconciliation, and Audiobookshelf Hygiene Specification

Status: implemented core — cue-sheet parsing, embedded metadata probing, transcript heading evidence, pause evidence, post-transcription detection, on-demand re-detection, review/edit UI, backup-first Audiobookshelf upload, provider chapter lookup, validation artifacts, correction application, and the chapter-hygiene dashboard are implemented. Informed by legacy Python transcribe
Parent: [000-master.md](000-master.md)

## Purpose

Use timestamped transcripts, Audiobookshelf metadata, and provider chapter lookups to improve chapter quality without pretending transcript detection is always possible. The primary workflow is **Audiobookshelf/provider baseline first, transcript evidence second**:

1. identify books whose chapter metadata is absent or only reflects files;
2. use Audiobookshelf metadata matching and its ASIN-backed chapter lookup when possible;
3. validate a baseline against completed transcript evidence;
4. propose conservative timestamp corrections;
5. apply only explicitly reviewed corrections with backup-first writes.

Many commercial audiobooks never speak chapter headings. Transcript detection therefore must not invent missing chapters. Spoken headings are strong identity evidence when present; pauses are positional evidence only. When evidence is weak, the correct result is “unchanged” or “insufficient evidence.”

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
- spoken-heading detection alone could not handle the common case where narrators never announce chapters

## Chapter evidence model

### CH-1: Transcript heading observations — implemented initial version

`ObserveHeadings` extracts independent heading observations from timestamped transcript segments and words. It recognizes numbered divisions (`chapter`, `part`, `book`, `act`, `scene`, `section`, `volume`) and structural front/back matter (`prologue`, `epilogue`, `interlude`, `preface`, `appendix`, `foreword`, `afterword`, `introduction`, `conclusion`, `acknowledgements`, `dedication`, `epigraph`, `prelude`, `intermission`), with numbers as digits, Roman numerals, or English words including compounds past twenty. Idiomatic uses (`part of`, `act of`) are penalized.

Observations carry:

- normalized text and structural kind/ordinal when known
- start/end timestamps
- confidence and score inputs
- pause-before and pause-after measurements
- deduplication of adjacent repeated recognizer output

The detector uses the short heading phrase rather than an entire long transcript segment as the display/evidence text.

### CH-2: Pause observations — implemented initial version

`ObservePauses` extracts significant narration gaps from word timing. A pause is positional evidence, not chapter identity evidence. Validation may use unusually strong nearby pauses to corroborate or correct a boundary. Ordinary short pauses are not sufficient alone; they become correction evidence only when the same pause-derived offset recurs consistently across several chapters. Pause-only rows are visibly labeled as pause evidence and require a higher threshold than corroborated spoken headings.

### CH-3: Baseline alignment — implemented initial version

Provider/current chapter titles are converted into baseline headings. Spoken observations are aligned monotonically by ordinal, structural kind, normalized title, position, and ordering. Exact numbered headings remain matchable beyond a fixed three-minute window because small edition/runtime differences accumulate into minutes of drift by the end of long books; distant weak evidence still cannot drive corrections. The alignment is conservative: weak or ambiguous matches must not force corrections. Unmatched observations are retained in the validation artifact for operator inspection.

### CH-4: Boundary correction semantics — implemented initial version

A chapter boundary is a playback navigation point, not the exact first phoneme of narration. A spoken heading normally begins slightly after the conceptual boundary. Corrections therefore use a bounded lead-in and prefer pause endings when strong pause evidence exists. A one-to-two second disagreement is considered corroboration rather than a correction.

Validation rows are classified as:

- `unchanged` — evidence corroborates the current boundary
- `correction` — evidence is strong enough to propose a new timestamp
- `weak_match` — possible evidence exists but must not be applied automatically
- `missing` — no usable transcript evidence was found

Validation rebuilds chapter end times from proposed starts. Any correction that would invert ordering or violate duration bounds is weakened rather than applied.

## Candidate detection and review

### CH-5: Candidate detection — partial

The chapter detector uses timestamped segments with transparent confidence/evidence. Remaining expansion targets:

- end-of-chapter + next-chapter phrases in adjacent text
- title text following the chapter announcement
- preservation of full silence intervals from the chunking pipeline's boundary scans

### CH-6: Review/edit workflow — partial

Users can inspect candidates, edit titles/timestamps, delete false positives, and preview each boundary against the original audio (the review UI maps whole-book candidate times to per-file audio offsets and plays a short window around the boundary). When exact evidence (cue sheet or embedded metadata) is primary, rows corroborate against preserved transcript heuristics by showing whether a spoken announcement falls near the boundary. Adding missing chapters manually remains future work.

### CH-7: Export formats — specified

At minimum support the legacy `.chapters` line format and Audiobookshelf chapter JSON semantics. Additional formats may be added later.

## Audiobookshelf chapter hygiene

### CH-8: Chapter classification — implemented

Inventory scans classify each Audiobookshelf book into durable chapter kinds:

- `none` — no chapters
- `single` — one chapter spanning the book
- `file` — chapter boundaries exactly mirror one-per-audio-file playback structure rather than book structure
- `metadata` — any non-file-looking multiple-chapter list; Audiobookshelf does not record whether it came from embedded metadata, manual entry, or provider data
- `invalid` — negative, inverted, or otherwise structurally impossible intervals requiring attention

The classification is deliberately heuristic and is used for operator attention, not as proof of incorrect metadata. `metadata` is intentionally broad because Audiobookshelf exposes no provenance field.

### CH-9: Provider lookup — implemented

For items with an ASIN, the server asks Audiobookshelf's `/api/search/chapters` endpoint for provider chapter data. Both found and not-found outcomes are cached in SQLite. Cached provider chapters are converted into contiguous Audiobookshelf-native intervals. Applying them is explicit, validates edition/runtime plausibility and interval ordering, backs up the current list first, and refreshes the local hygiene snapshot afterward.

Items without an ASIN can first use Audiobookshelf quick metadata match. The UI exposes match without cover/detail overwriting by default. Audiobookshelf item rescan is also exposed because rescanning can rebuild ABS chapters from embedded metadata or file structure.

### CH-10: Transcript-backed validation — implemented

Validation uses the newest completed transcript job linked to the Audiobookshelf item. It does not require source audio. Validation requires timed transcript segments: backends that return no timestamps produce transcripts with no positional evidence, and validating them is impossible. The detail probe reports validation availability before the operator clicks — no completed transcription, missing artifact, untimed transcript, or degraded segment-only timing (spoken headings only, no pause evidence) — and attempting validation on an untimed transcript records a persistent `unavailable` validation state with the explanation instead of failing identically on every attempt. The baseline may be:

- `auto` — prefer provider lookup chapters when the current ABS chapter list is weak (`none`, `single`, or `file`); otherwise use current chapters
- `current` — current Audiobookshelf chapters
- `lookup` — cached provider lookup chapters

Before validation, the item is refreshed from Audiobookshelf so `current` means live state. The complete artifact is persisted in SQLite and keyed to the exact baseline fingerprint. If the Audiobookshelf chapter list changes afterward, current-baseline validation is visibly stale and cannot be applied until rerun.

The artifact contains aggregate counts, median/mean deltas, consistent-offset indication, unmatched heading observations, per-row evidence, proposed chapters, and a human summary. Validation is read-only.

Validation outcomes (`clean`, `corrections_suggested`, `insufficient_evidence`) are claims about the baseline they were keyed to. The baseline source and fingerprint persist beside the outcome, so when the live chapter list changes afterward — an edit inside Audiobookshelf, a provider apply, a restore — current-baseline validations are derived as needing a rerun: the row badge shows staleness and the needs-validation filter surfaces the book. Lookup-baseline artifacts never claimed to describe current chapters, and applied states are historical facts rather than baseline claims; neither flips back on its own.

### CH-11: Correction application — implemented

The browser presents correction rows with checkboxes. Applying corrections submits selected artifact row indexes rather than raw client timestamps. The server verifies that rows are high-confidence corrections, verifies current-baseline fingerprint freshness, rebuilds intervals, validates duration/order, writes a SQLite chapter backup, performs the ABS replacement, records the mutation, and refreshes the inventory snapshot. No automatic nightly chapter mutation is permitted.

### CH-12: Backup and restore — implemented

Every hygiene-driven replacement writes a browser-reviewable chapter backup before mutation. Backups include creation time, reason, item ID, and the complete chapter list. Restore is explicit and itself backup-first: the list being replaced is stored as a new pre-restore safety backup before the older list is submitted. Restores validate that the backup still fits the current media duration. Empty backups are meaningful pre-enrichment state and may restore an empty chapter list.

Backup retention is bounded: the hourly janitor keeps the newest `retention.chapter_backup_keep` backups per book (default 25; zero keeps everything), because restore value concentrates in recent mutations. Backups for books removed from the library are unreachable through every UI and API path, so they are dropped with the inventory row at scan time and by the janitor once a non-empty scan confirms the removal; an empty inventory never triggers orphan pruning, so a failed or never-run scan cannot masquerade as mass removal.

### CH-13: Dashboard — implemented initial version

The Chapter hygiene workflow shows aggregate counts, scan state, chapter-kind distribution, lookup coverage, validation outcomes, and recent mutations. Its table supports filtering, library selection, text search, sorting, batched rendering, row multi-select, and direct Audiobookshelf item links. Items without playable audio are excluded because they are not audiobook chapter-hygiene targets. Detail inspection shows current chapters, provider lookup state, validation evidence, side-by-side current/provider comparison, backups, and conservative actions.

Batch lookup and batch validation are intentionally capped in the browser and execute as explicit operator-initiated actions. They reuse the same per-item backing APIs; no hidden automatic mutation is implied.

## Relationship to transcription

Chapter validation depends on the authoritative merged transcript artifacts defined in [020-transcription-pipeline.md](020-transcription-pipeline.md). It shall not require a second transcription pass unless the user explicitly requests a different model/backend. Books without completed transcripts can still be inventoried, matched, scanned, and provider-lookup enriched, but transcript validation must report that no transcript evidence is available.
