# Configuration and Settings Interface Specification

Status: partially implemented — YAML loading/creation, precedence, redacted settings API, atomic patching, and browser editor are implemented; direct single-file bind-mount write preservation and richer operator migration tooling remain future work
Parent: [000-master.md](000-master.md)

## Purpose

Provide a predictable operator configuration model and browser settings interface without sacrificing environment-based deployment or public-repository hygiene.

The design is informed by nzb-scout's configuration model but adapted to Transcriber's smaller scope and existing `WHISPER_*`/`ABS_*` environment variables.

## CFG-1: Precedence

Configuration precedence, lowest to highest, shall be:

1. built-in defaults
2. YAML configuration file values
3. legacy/local `.env` values loaded for development convenience
4. real process environment variables, including supported legacy aliases
5. explicit command-line flags, if such flags are added later

This means real environment variables always win. `.env` is treated as env-like local configuration and therefore also wins over YAML. That ordering preserves existing environment-first deployments during migration: a generated YAML file full of default values must not silently override a working `.env`. Operators who want YAML to control a value should remove the corresponding `.env`/environment override; the Settings UI makes that lock visible.

A missing YAML file may be created from an embedded environment-neutral example on first start. Creation shall use owner-only permissions where practical and shall never copy secret environment values into the file automatically.

## CFG-2: File location

The YAML path shall be configurable through `TRANSCRIBER_CONFIG` or an explicit future `--config` flag.

Recommended defaults:

- source/local execution: `./config.yaml`
- Docker: `/config/config.yaml` through an explicit container environment default

Configuration and job data should remain separately mountable because they have different backup and sensitivity properties.

## CFG-3: Secrets

Secret values such as Whisper backend tokens and Audiobookshelf API tokens shall:

- never be committed to this repository
- never be returned in browser/API responses
- report only whether they are set and their source
- support deployment-managed secret files through `_FILE` variants where practical, with `_FILE` taking precedence over the direct variable when both are present

Secret fields are write-only in the settings UI. Entering a value replaces the saved secret; entering nothing leaves it unchanged unless the user deliberately edits and saves an empty value. Secret values are never returned by the API. YAML files containing secrets must remain owner-only.

## CFG-4: Effective configuration visibility

The settings API shall expose each non-secret field with:

- active effective value
- source: `default`, `dotenv`, `file`, `env`, `env-file`, or `flag`
- whether it is editable
- lock reason and exact overriding environment variable when locked
- saved/pending value when a file edit requires restart

Secrets expose only source, set/unset state, lock status, and pending set/unset state.

## CFG-5: Editing behavior

Settings edits shall:

- validate the complete merged candidate before writing
- reject unknown fields and type mismatches
- reject fields locked by dotenv, env, env-file, or flag overrides
- preserve unrelated YAML content where practical
- write atomically using a temporary file plus rename; direct single-file bind mounts currently make the file read-only to the editor because rename cannot replace the mount point. Directory mounts are the supported editable deployment shape for now
- leave the existing file untouched after validation or write failure
- distinguish active values from saved values awaiting restart

Hot reload is not implemented. All saved changes require restart; the UI shows active values separately from pending saved values and makes the restart requirement explicit.

## CFG-6: Browser settings UI

The implemented UI groups settings into these sections:

- **Server** — listen address, data directory, worker count, upload limit, transcription timeout
- **Transcription backends** — endpoints, default model, word-level VTT behavior, future per-backend capabilities
- **Audiobookshelf** — server connection, library roots, path mappings

An **Advanced** section for environment-file behavior, diagnostics, and possible restart orchestration remains future work.

Fields overridden by deployment environment shall be visibly locked rather than silently editable. The UI shall show the exact environment variable names needed for deployment-managed configuration.

## CFG-7: Security boundary

Settings mutation is privileged because it can redirect credentials, change filesystem roots, and affect inference cost. The service still has no native authentication. Until native authentication exists, settings mutation must only be exposed on trusted networks or behind the external authentication layer required by [050-deployment.md](050-deployment.md).

Credential destinations and filesystem roots deserve particularly conservative editing rules. Environment/flag overrides always win over saved YAML.

## CFG-8: Compatibility

Existing environment variables remain supported:

- `WHISPER_ENDPOINT`, `WHISPER_ENDPOINTS`, `WHISPER_MODEL`, `WHISPER_API_KEY`
- legacy `LEMONADE_*` aliases
- `ABS_SERVER`, `ABS_API_KEY`, `ABS_LIBRARY_ROOTS`, `ABS_PATH_MAP`
- legacy `AUDIOBOOKSHELF_*` aliases
- server operational variables documented in [050-deployment.md](050-deployment.md)
- chunking variables: `CHUNKING_ENABLED`, `CHUNK_TARGET_DURATION`, `CHUNK_MIN_FILE_DURATION`, `FFMPEG_PATH`

The first YAML schema shall map these concepts without requiring operators to abandon environment-only deployment.
