#!/usr/bin/env python3
"""Fail if private deployment details or likely secrets enter public history."""

from __future__ import annotations

import os
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SELF = "scripts/hygiene-scan.py"
MAX_FILE_BYTES = 2_000_000

PRIVATE_PATTERNS = [
    re.compile(r"vookie", re.IGNORECASE),
    re.compile(r"donkey-beaver", re.IGNORECASE),
    re.compile(r"\btruenas\b", re.IGNORECASE),
    re.compile(r"\bdockarr\b", re.IGNORECASE),
    re.compile(r"\bpve[234]\b", re.IGNORECASE),
    re.compile(r"/home/jstein\b"),
    re.compile(r"\b192\.168\.\d{1,3}\.\d{1,3}\b"),
    re.compile(r"\b10\.\d{1,3}\.\d{1,3}\.\d{1,3}\b"),
    re.compile(r"\b172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3}\b"),
    re.compile(r"\b100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.\d{1,3}\.\d{1,3}\b"),
]

ENV_SECRET_KEY = re.compile(
    r"^\s*(?:#\s*)?(?:-\s*)?(?:export\s+)?([A-Z][A-Z0-9_]*(?:API_KEY|TOKEN|PASSWORD|SECRET)[A-Z0-9_]*)[ \t]*=[ \t]*([^\s#,]+)"
)
QUOTED_ENV_SECRET_KEY = re.compile(
    r"[\"']([A-Z][A-Z0-9_]*(?:API_KEY|TOKEN|PASSWORD|SECRET)[A-Z0-9_]*)[\"'][ \t]*:[ \t]*[\"']([^\"']+)[\"']"
)
YAML_SECRET_KEY = re.compile(
    r"^\s*(?:#\s*)?[\"']?([a-z0-9_.-]*(?:api[_-]?key|token|password|secret)[a-z0-9_.-]*)[\"']?[ \t]*:[ \t]*([^\s#,]+)"
)
TRIGGER_KEY = re.compile(r"(?i)(api[_-]?key|token|password|secret|vookie|donkey-beaver|truenas|dockarr|192\.168\.)")

ALLOWED_VALUE_PARTS = (
    "example",
    "placeholder",
    "redacted",
    "use-a-",
    "change-me",
    "token-here",
    "dummy",
)


def git(*args: str, check: bool = True) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        ["git", *args],
        cwd=ROOT,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        check=check,
    )


def text_file(path: Path) -> str | None:
    try:
        if path.stat().st_size > MAX_FILE_BYTES:
            return None
        data = path.read_bytes()
    except OSError:
        return None
    if b"\0" in data:
        return None
    try:
        return data.decode("utf-8", errors="replace")
    except UnicodeDecodeError:
        return None


def secret_value_allowed(raw: str) -> bool:
    value = raw.strip().strip('"\'').rstrip(",;")
    if not value:
        return True
    lowered = value.lower()
    if value.startswith(("$", "<", "{")):
        return True
    if any(part in lowered for part in ALLOWED_VALUE_PARTS):
        return True
    # Short values and ordinary camelCase/snake_case identifiers are usually
    # variable references or test fixtures, not deployed credentials.
    if len(value) < 12:
        return True
    if re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", value) and ("_" in value or any(char.isupper() for char in value)) and not value.isupper():
        return True
    return False


def scan_line(origin: str, line_number: int, line: str) -> list[str]:
    findings: list[str] = []
    for pattern in PRIVATE_PATTERNS:
        if pattern.search(line):
            findings.append(f"{origin}:{line_number}: private infrastructure pattern: {line.strip()}")
            break
    for pattern in (ENV_SECRET_KEY, QUOTED_ENV_SECRET_KEY, YAML_SECRET_KEY):
        match = pattern.search(line)
        if match and not secret_value_allowed(match.group(2)):
            findings.append(f"{origin}:{line_number}: likely secret assignment for {match.group(1)}")
            break
    return findings


def scan_text(origin: str, text: str) -> list[str]:
    findings: list[str] = []
    for line_number, line in enumerate(text.splitlines(), 1):
        findings.extend(scan_line(origin, line_number, line))
    return findings

def worktree_files() -> list[str]:
    result = git("ls-files", "--cached", "--others", "--exclude-standard")
    return [line for line in result.stdout.splitlines() if line and line != SELF]


def scan_worktree() -> list[str]:
    findings: list[str] = []
    for name in worktree_files():
        path = ROOT / name
        if not path.is_file():
            continue
        text = text_file(path)
        if text is not None:
            findings.extend(scan_text(f"worktree:{name}", text))
    return findings


def revisions() -> list[str]:
    result = git("rev-list", "--all")
    return [line.strip() for line in result.stdout.splitlines() if line.strip()]


def scan_history() -> list[str]:
    findings: list[str] = []
    for revision in revisions():
        # Narrow git-grep first, then apply the exact Python validators to each hit.
        result = git(
            "grep",
            "-I",
            "-n",
            "-i",
            "-e",
            "vookie",
            "-e",
            "donkey-beaver",
            "-e",
            "truenas",
            "-e",
            "dockarr",
            "-e",
            "192.168.",
            "-e",
            "api_key",
            "-e",
            "api-key",
            "-e",
            "token",
            "-e",
            "password",
            "-e",
            "secret",
            revision,
            "--",
            check=False,
        )
        if result.returncode not in (0, 1):
            continue
        for hit in result.stdout.splitlines():
            parts = hit.split(":", 3)
            if len(parts) != 4:
                continue
            _, path, line_number_text, line = parts
            if path == SELF or not line_number_text.isdigit() or not TRIGGER_KEY.search(line):
                continue
            findings.extend(scan_line(f"history:{revision[:12]}:{path}", int(line_number_text), line))
    return findings


def main() -> int:
    if not (ROOT / ".git").exists():
        findings = scan_worktree()
    else:
        findings = scan_worktree() + scan_history()
    if findings:
        print("public-repository hygiene scan failed:", file=sys.stderr)
        for finding in findings[:200]:
            print(f"  {finding}", file=sys.stderr)
        if len(findings) > 200:
            print(f"  … {len(findings) - 200} additional findings", file=sys.stderr)
        return 1
    print("public-repository hygiene scan clean")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
