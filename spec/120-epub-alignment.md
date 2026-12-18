# EPUB-Assisted Alignment Specification

Status: substantially implemented — parsing, vocabulary extraction, cross-library pairing, acquisition during jobs, and conservative correction with corrected artifacts are implemented and live-validated. Segment-level alignment and media overlays remain specified future work  
Parent: [000-master.md](000-master.md)

## Purpose

Use backing EPUB text, when available, to improve transcript correction, proper nouns, chapter titles, and chapter-boundary confidence.

This is especially valuable for fantasy and science-fiction audiobooks containing invented names that generic speech recognition may mishear.

## EP-1: EPUB acquisition

Correction uses an explicit manual EPUB pairing first, then an attached EPUB, then an automatic pairing. The Audiobookshelf selection screen can confirm a live match or choose an override from the scanned catalog. Transcriber prefers a validated local read and otherwise downloads the EPUB into a temporary job file with a 300 MiB limit.

EPUB parsing failure shall never block ordinary transcription.

The correction artifact includes an Activity comparison with the number of changed and total transcript cues, plus counts of changed cues in twelve equal time windows. The detailed replacement report remains available in EPUB corrections. Earlier reports can be updated using the job's correction action.

## EP-2: Parsing scope

Implemented initial parsing uses Go standard library primitives where practical:

- EPUB zip container
- OPF metadata, manifest, and spine
- EPUB 3 navigation documents and EPUB 2 NCX where practical
- XHTML text extraction

The parser does not need full rendering or CSS support. The current prototype reads container/OPF/spine content, extracts visible-ish XHTML text, handles EPUB 3 NAV and EPUB 2 NCX chapter entries, enforces decompression/text limits, and does not write archive contents to disk.

## EP-3: Uses of ebook text

An initial deterministic vocabulary prototype extracts capitalized, multiword, hyphenated, apostrophe-containing, connector-phrase, and non-ASCII candidates while preserving Unicode spelling. EPUB text may eventually be used to:

- build a book-specific vocabulary of names, places, invented terms, and capitalization
- correct or normalize likely ASR mistakes
- provide canonical chapter/section titles
- confirm or reject transcript-derived chapter candidates
- align transcript segments/words to reference text for improved confidence

The design shall not depend on unverified backend support for initial prompts. Post-processing and alignment shall work even when the backend only returns plain verbose JSON.

## EP-4: Media overlays

EPUB3 Media Overlays/SMIL are a possible advanced export because they are the standards-based way to synchronize ebook text with narrated audio. They are separate from `.vtt`/`.srt` transcript sidecars and shall not block the core transcript pipeline.

Generating or modifying EPUBs is a later explicit milestone because it introduces additional file-format complexity and mutation risk.
