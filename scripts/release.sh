#!/bin/sh
# Release mechanization: the ordering here is the whole point. The changelog
# section is renamed and compose.yaml pinned BEFORE tagging, because the
# release workflow extracts notes and verifies the pin from the tagged tree —
# a tag created in the wrong order fails minutes later in CI, after the tag
# already exists.
#
# Usage: scripts/release.sh X.Y.Z
set -eu

version="${1:-}"
case "$version" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "usage: $0 X.Y.Z  (plain semver, no leading v)" >&2; exit 2 ;;
esac
# Stricter semver shape: digits only in each position.
if ! printf '%s' "$version" | grep -qE '^[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "error: '$version' is not a semantic X.Y.Z version" >&2
  exit 2
fi

branch=$(git rev-parse --abbrev-ref HEAD)
if [ "$branch" != "master" ]; then
  echo "error: releases are cut from master (currently on '$branch')" >&2
  exit 1
fi
if [ -n "$(git status --porcelain)" ]; then
  echo "error: working tree is not clean" >&2
  exit 1
fi
git fetch -q origin master
if [ "$(git rev-parse HEAD)" != "$(git rev-parse origin/master)" ]; then
  echo "error: master is not in sync with origin/master — pull or push first" >&2
  exit 1
fi
if git rev-parse "v$version" >/dev/null 2>&1; then
  echo "error: tag v$version already exists" >&2
  exit 1
fi
if ! grep -q '^## Unreleased$' CHANGELOG.md; then
  echo "error: CHANGELOG.md has no ## Unreleased section to rename" >&2
  exit 1
fi

# Verify before mutating anything: a failing tree should never reach a tag.
echo "release $version: verifying tree"
if gofmt -l cmd internal | grep -q .; then
  echo "error: gofmt is not clean" >&2
  exit 1
fi
go vet ./...
go test ./... >/dev/null
make hygiene >/dev/null

echo "release $version: renaming changelog section and pinning compose"
python3 - "$version" <<'PY'
import re
import sys
from pathlib import Path

version = sys.argv[1]
changelog = Path("CHANGELOG.md")
text = changelog.read_text()
assert "## Unreleased" in text
changelog.write_text(text.replace("## Unreleased", f"## {version}", 1))

compose = Path("compose.yaml")
text = compose.read_text()
pinned = re.sub(r"ghcr\.io/jeeftor/transcriber-server:[0-9.]+", f"ghcr.io/jeeftor/transcriber-server:{version}", text)
if pinned == text:
    print("error: compose.yaml has no transcriber-server image pin to update", file=sys.stderr)
    sys.exit(1)
compose.write_text(pinned)
PY

echo "release $version: committing, tagging, pushing"
git add CHANGELOG.md compose.yaml
git commit -q -m "Release $version"
git tag "v$version"
git push -q origin master
git push -q origin "v$version"
echo "release $version: tagged and pushed — the Publish container workflow builds next"
