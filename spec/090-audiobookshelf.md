# Audiobookshelf Integration Specification

Status: browse/import/publish, chapter upload, provider lookup, metadata actions, backups, and hygiene dashboard implemented
Parent: [000-master.md](000-master.md)

## Purpose

Integrate with Audiobookshelf so users can select existing audiobook library items, transcribe their audio files, publish compatible transcript sidecars, upload reviewed chapter metadata, and operate a conservative chapter-hygiene workflow.

## Important platform constraints

Audiobookshelf currently has no native transcript or subtitle object. It does support:

- library/item search and metadata APIs
- generic library-file download by file inode
- item scanning
- book chapter replacement through `POST /api/items/{id}/chapters`

AudioBooth can consume `.vtt` and `.srt` sidecars when they are stored next to same-named audio files and visible in Audiobookshelf `libraryFiles` after scan.

## ABS-1: API client — implemented

The server implements an Audiobookshelf client supporting:

- token validation / current user
- library listing
- library item pagination
- library search
- expanded item lookup
- streaming file download through `/api/items/{itemID}/file/{ino}`
- item scan through `POST /api/items/{itemID}/scan`
- chapter update through `POST /api/items/{itemID}/chapters`
- ASIN-backed provider chapter lookup through `GET /api/search/chapters`
- quick metadata matching through `POST /api/items/{itemID}/match`

Credentials are server-side secrets and never exposed through browser API responses.

When you select an Audiobookshelf book, Transcriber shows its cover when available. For audiobooks it also searches the other visible book libraries for an ebook-only EPUB with matching title and author metadata. The lookup runs live without a coverage scan. A unique highest-scoring match shows the title and library. Equally ranked matches and lookup failures are shown separately from a search that found no match. The lookup is read-only.

Pairing is also reachable from the job detail pipeline for Audiobookshelf-linked jobs, where the pairing step mirrors the correction source precedence (manual pair, attached EPUB, automatic pair) and feeds corrections staleness detection.

## ABS-2: Audio acquisition — implemented

Two modes are supported:

1. **Direct filesystem mode** — preferred when the same library storage is mounted into Transcriber. The server validates paths against configured library roots and reads audio in place, avoiding duplicate multi-GB copies.
2. **API download mode** — portable fallback that streams audio through the Audiobookshelf file endpoint into the job input store.

Mode selection is automatic per file: direct reads are used when the file resolves under a configured root (after path mapping), otherwise the worker lazily downloads through the API. Jobs record source inode, server path, relative path, size, and modification time as linkage metadata.

For direct filesystem sources, the worker fingerprints size and modification time before and after transcription. If the source changes during transcription, the job fails rather than allowing a mismatched transcript to be published.

## ABS-3: Path mapping and validation — implemented

Audiobookshelf item metadata contains server-local absolute paths. Deployments may mount the same paths or configure explicit mappings through `ABS_PATH_MAP` (comma-separated `server-prefix=local-prefix` entries; longest boundary-matched prefix wins). Direct reads and publishing are only permitted under configured `ABS_LIBRARY_ROOTS`.

All filesystem publishing paths:

- resolve within configured audiobook library roots (symlink-resolved)
- are derived from Audiobookshelf item/audio metadata, not arbitrary user paths
- reject traversal and symlinks escaping the root
- re-resolve canonical direct-read paths immediately before transcription and reject paths whose resolution changed after import
- never modify or delete source audio files

## ABS-4: Sidecar publishing — implemented

Publishing is explicit and user-triggered through `POST /api/jobs/{id}/publish` (see [030-api.md](030-api.md)) or the job UI. The publish step:

1. selects per-file (file-relative) transcript artifacts
2. writes exact-basename `.vtt` and/or `.srt` next to the source audio file
3. validates all destinations and reads all artifacts for an audio file before writing any of that file's sidecars, preventing avoidable same-file partial publishes
4. writes atomically using a temporary file and rename
5. honors an explicit overwrite flag; without it existing sidecars (including dangling symlinks) are skipped
6. triggers an Audiobookshelf item scan when at least one file was written (can be disabled per request)
7. records publish state, errors, and scan result per file/job; independently processed files may produce an operation-level partial result if one file succeeds and another fails

Default publishing includes both `.vtt` and `.srt` because they are small and serve different compatibility needs. VTT is the primary modern/browser-oriented format.

Publishing verifies the current file against recorded source metadata and any direct-read transcription fingerprint. Corrected sidecars are selected only when their complete recorded set matches the current transcript and ebook pairing. Older correction artifacts remain on disk and can be regenerated.

Publishing requires the source audio to be reachable under configured library roots; there is no API-upload publishing path. Publishing never writes merged whole-book transcripts as sidecars for multi-file books because AudioBooth expects file-relative transcripts.

## ABS-5: API-upload fallback

Audiobookshelf has a generic upload endpoint, but it is addressed by library/folder/title metadata rather than item ID and can create incorrect directories when metadata and disk layout differ. It shall not be the initial publishing mechanism. It may be added later only after harness tests prove it is safe for existing items.

## ABS-6: Job metadata — implemented

Jobs imported from Audiobookshelf retain non-secret linkage metadata:

- item ID and library ID
- title/author/series display metadata
- audio file inode/index/duration/start offset/relative path
- source fingerprint fields
- publish state per file

Absolute local filesystem paths shall not be exposed through public job API responses.

## ABS-7: Chapter mutation safety

Chapter update is a destructive metadata replacement operation. It requires explicit user review/confirmation. Before upload, existing Audiobookshelf chapters shall be fetched and preserved as a backup artifact.

The original job-upload path compares the current playable files with the job's recorded source metadata, checks mounted audio even before an Audiobookshelf rescan, and validates chapter intervals against the current media duration when available. Each attempt writes a unique atomic backup.

The chapter-hygiene dashboard uses a separate SQLite backup table keyed by item so backups remain reviewable after job input artifacts expire. Provider lookup application, validation correction application, and backup restore all validate intervals and media duration before writing. Restore is backup-first as well: the list being replaced is preserved as a pre-restore safety backup. Chapter mutations are never performed by nightly automation.

Detailed reconciliation semantics are in [060-chapters.md](060-chapters.md). API routes are in [030-api.md](030-api.md).
