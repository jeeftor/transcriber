# Inventory and Nightly Automation Specification

Status: implemented — server-side inventory scanning, coverage browser, batch transcription, conservative automation scheduling, failure backoff, exclusion, and optional auto-publish are implemented. Fingerprint-based staleness detection exists at scan time but re-scan invalidation of published sidecars is not yet surfaced as a distinct "stale" coverage class.
Parent: [000-master.md](000-master.md)

## Purpose

Gradually generate missing transcript sidecars for an Audiobookshelf library without requiring manual item selection.

## AU-1: Inventory scan

Implemented partial: `cmd/transcriber-inventory` scans configured Audiobookshelf book libraries through the API, expands items concurrently, matches same-basename `.vtt`/`.srt` entries in `libraryFiles`, and emits table or JSON coverage summaries. It is read-only and currently classifies present/missing coverage plus ebook presence; it does not yet track stale fingerprints, active jobs, or automatic backoff state.

The scan scheduler is always-on whenever Audiobookshelf is configured, independent of the automation enabled flag: scanning is read-only against Audiobookshelf, so coverage inventory and chapter-hygiene snapshots refresh on the configured scan interval even for operators who never opt into automatic transcription. Only job creation, backoff aftermath, and auto-publish are gated by `automation.enabled`. The reported scan time falls back to the newest persisted inventory row so scan age stays truthful across server restarts, and the chapter hygiene dashboard warns when scan data is older than the scan interval.

The server scans configured Audiobookshelf libraries and classifies audiobook items/files as:

- transcript missing
- transcript present
- transcript stale or potentially mismatched
- unsupported or excluded
- currently queued/running
- previously failed with backoff state

Detection shall use Audiobookshelf `libraryFiles` plus Transcriber's own publication metadata where available. A file without a same-basename `.vtt` or `.srt` is a candidate, subject to configured output policy.

## AU-2: Conservative scheduling

Initial scheduling configuration shall include:

- enabled/disabled
- daily/nightly start time or simple window
- maximum jobs per run
- maximum audio hours or bytes per run
- include/exclude libraries
- include/exclude items or authors where practical
- required transcript formats
- whether automatic publishing is enabled

Full cron-expression support may be added later but is not required for the first nightly implementation.

## AU-3: Duplicate and retry behavior

The scheduler shall not create duplicate active jobs for the same item and source fingerprint. Failures shall be visible and retryable but shall not hot-loop indefinitely. Backoff or maximum automatic attempts are required.

Completion records the fingerprint captured from the imported Audiobookshelf item. A rescan that finds replacement audio can make the newer fingerprint eligible. A failed detail lookup retains the item's prior coverage and automation settings. Automatic publication status is recorded separately from the completed transcription, with the usual manual publish controls available for recovery.

## AU-4: Resource control

Automatic jobs shall respect backend health, capacity, and conservative worker configuration. Nightly processing should be bounded so it does not monopolize inference hardware or storage.

## AU-5: Automation scope

Initial automation may create transcription jobs and publish transcript sidecars. It shall not automatically overwrite Audiobookshelf chapters. Chapter upload remains review-gated until confidence and policy controls exist.

## AU-6: Visibility

The UI/API shall expose non-secret automation state:

- candidate counts
- last scan time
- queued/running automatic jobs
- skipped reasons
- failures and backoff
- next scheduled run when known
