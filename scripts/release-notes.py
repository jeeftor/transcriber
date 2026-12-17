#!/usr/bin/env python3
"""Extract and validate one versioned changelog section."""

from __future__ import annotations

import re
import sys
from pathlib import Path

if len(sys.argv) != 3:
    raise SystemExit("usage: release-notes.py CHANGELOG.md X.Y.Z")

path = Path(sys.argv[1])
version = sys.argv[2]
if not re.fullmatch(r"(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)", version):
    raise SystemExit(f"invalid semantic version: {version}")

lines = path.read_text(encoding="utf-8").splitlines()
heading = f"## {version}"
try:
    start = lines.index(heading)
except ValueError:
    raise SystemExit(f"missing changelog heading: {heading}")

end = len(lines)
for index in range(start + 1, len(lines)):
    if lines[index].startswith("## "):
        end = index
        break

notes = "\n".join(lines[start + 1 : end]).strip()
if not notes:
    raise SystemExit(f"changelog section is empty: {heading}")
print(notes)
