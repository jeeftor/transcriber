# Public CI and Release Specification

Status: implemented release engineering
Parent: [000-master.md](000-master.md)

## Purpose

Define how Transcriber becomes a public GitHub project and published container image without leaking private deployment details. The model adapts the proven nzb-scout release principles but intentionally starts simpler: tests are rerun on the exact tagged tree instead of implementing the mature staged-image/tested-tree promotion optimization.

## REL-1: Public/private boundary

The public repository shall contain only environment-neutral source, documentation, examples, tests, and release machinery. It shall not contain:

- private hostnames or domain names
- LAN addresses or private infrastructure topology
- operator home-directory or deployment paths
- credentials, tokens, passwords, API keys, or secret-bearing `.env`/YAML files
- reverse-proxy configuration tied to a real private deployment

Real endpoints, credentials, mounts, ports, and exposure decisions belong in the operator's private deployment configuration. Neutral examples may use `example.lan`, placeholders, or environment-variable references.

The hygiene gate in `scripts/hygiene-scan.py` shall scan both the working tree and all reachable git history before publication and in CI. A match fails the release.

## REL-2: Versioned artifacts

The canonical image name shall be:

```text
ghcr.io/jeeftor/transcriber-server
```

Release tags shall be stable semantic-version tags of the form `vX.Y.Z`. The first public Transcriber release is `v0.2.0`. The pre-rename `v0.1.1` image was published only briefly under the former private package name and was never publicly pullable.

Release images shall:

- build for `linux/amd64` and `linux/arm64`
- use a static Go binary in a non-root Alpine image with ffmpeg and ffprobe
- inject version, commit, and UTC build date with ldflags
- expose the same metadata through `transcriber-server version` and `GET /api/version`
- carry OCI source/version/revision/license labels
- include project and dependency license notices under `/licenses`
- include SBOM and provenance attestations
- publish exact `X.Y.Z` aliases plus floating `X.Y` and `latest` aliases only when the incoming release is newer than the alias target

## REL-3: CI requirements

CI shall run on pull requests, pushes to `master`, and as a reusable check for releases. Required checks:

- `gofmt` verification
- `go vet ./...`
- `go test -race ./...`
- browser JavaScript syntax check
- local binary builds for server, inventory, and benchmark tools
- public/private hygiene scan
- Docker image build
- read-only non-root container smoke test using disposable config/data volumes
- binary vulnerability scan with `govulncheck`; CI and release images must use a supported security-patched Go toolchain even when the module language version remains lower
- verification that runtime license notices are present

CI must not require real Audiobookshelf, Lemonade, private network, or production credentials. Fake backends and fixtures cover integration behavior.

## REL-4: Release workflow

A release tag shall:

1. point to a commit reachable from `master`
2. rerun required CI on the exact tagged tree
3. reject malformed or non-semver tags
4. refuse to overwrite an existing exact image tag
5. build and push the multi-architecture image to GHCR with SBOM/provenance
6. verify the resulting image index metadata and architectures
7. update floating aliases only when the new version is newer
8. create a GitHub release with user-facing notes

The tagged tree shall also pin `compose.yaml` to the release's exact image tag: the workflow greps the tagged tree for `ghcr.io/<owner>/transcriber-server:<version>` and fails before building when the pin is missing. Every release therefore needs the compose bump and the changelog section renamed from `Unreleased` to the release version on `master` before tagging — either in the release PR itself or as a small direct-to-master commit under REL-6.

`make release VERSION=x.y.z` (`scripts/release.sh`) mechanizes that ordering: it refuses to run anywhere but a clean, origin-synced master, verifies formatting/vet/tests/hygiene, renames the changelog section, pins compose, commits, tags, and pushes — in that order, because the release workflow extracts notes and verifies the pin from the tagged tree. Manual release steps are still possible but the script is the supported path.

No real provider or private deployment credentials shall be required. Live deployment validation is separate from public artifact publication and must be recorded privately or in release notes using sanitized language.

GitHub Container Registry packages may start private. Making the package public is an explicit operator decision after the first publication. Private deployment hosts otherwise need a package-read credential.

## REL-5: Versioning and compatibility

Before 1.0, minor versions may make documented breaking changes when release notes explain them. Patch versions are for fixes and small compatible improvements.

Starting at 1.0, the project should preserve documented configuration keys, environment variables, secret-file conventions, HTTP API contracts, and persisted-job readability across 1.x releases. New optional settings and response fields may be added. Any required migration must be documented in release notes.

## REL-6: Branch and changelog practice

After the repository becomes public, non-trivial work should be performed on focused branches and merged through pull requests with CI green. Small explicitly requested fixes may be committed directly while the project remains primarily single-maintainer.

Do not tag every milestone. Publish when a coherent verified batch lands or when the maintainer requests a release. Every versioned release requires a user-facing `CHANGELOG.md` entry in the tagged tree. Installation examples should be pinned to the release being published.

## REL-7: Future optimizations

The following nzb-scout-inspired optimizations are intentionally deferred:

- PR-time per-architecture staging image promotion
- tested-tree artifact matching to avoid rebuilding release images
- expensive external integration workflows in the release gate
- browser screenshot matrix artifacts
- automated license bundling for a larger dependency tree beyond the current generic Go dependency walker

They may be added when CI duration or project complexity justifies them.
