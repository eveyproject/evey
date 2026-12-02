#!/usr/bin/env python3
"""Changelog guard: a release tag ships only with its CHANGELOG.md section.

    changelog-guard.py v0.1.19 [--ref REV]   check CHANGELOG.md as REV holds it
                                             (default: the working tree)
    changelog-guard.py --selftest            prove every rule still fires

For tag vX.Y.Z the changelog must have:
  - a `## [X.Y.Z] - YYYY-MM-DD` section, exactly once, with at least one entry;
  - that section as the first one under `## [Unreleased]`;
  - nothing left under `## [Unreleased]`;
  - a section for every lower vX.Y.Z tag this clone knows (pre-releases may
    be folded into their final release).

Called by the pre-push hook for each pushed tag and by the CI tag build, so
neither a forgotten section nor a skipped release reaches a published image.
Stdlib only.
"""

from __future__ import annotations

import argparse
import datetime
import re
import subprocess
import sys

TAG_RE = re.compile(r"^v(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.-]+)?$")
HEADING_RE = re.compile(r"^## \[([^\]]+)\](.*)$")
DATE_RE = re.compile(r"^ - \d{4}-\d{2}-\d{2}$")
ENTRY_RE = re.compile(r"^\s*- \S")


def sections(text: str) -> list[tuple[str, str, list[str]]]:
    """(name, rest of the heading line, body lines) in file order."""
    out: list[tuple[str, str, list[str]]] = []
    for line in text.splitlines():
        m = HEADING_RE.match(line)
        if m:
            out.append((m.group(1), m.group(2), []))
        elif out:
            out[-1][2].append(line)
    return out


def version_key(tag: str) -> tuple[int, int, int] | None:
    m = TAG_RE.match(tag)
    return (int(m.group(1)), int(m.group(2)), int(m.group(3))) if m else None


def check(text: str, tag: str, known_tags: list[str]) -> list[str]:
    key = version_key(tag)
    if key is None:
        return [f"{tag}: not a vX.Y.Z tag"]
    version = tag[1:]
    secs = sections(text)
    names = [s[0] for s in secs]
    errors: list[str] = []

    if "Unreleased" not in names:
        errors.append("no `## [Unreleased]` section")
    else:
        body = secs[names.index("Unreleased")][2]
        if any(ENTRY_RE.match(line) for line in body):
            errors.append("`## [Unreleased]` still holds entries: move them under the release")

    count = names.count(version)
    if count == 0:
        errors.append(f"no `## [{version}] - YYYY-MM-DD` section")
    elif count > 1:
        errors.append(f"`## [{version}]` appears {count} times")
    else:
        i = names.index(version)
        _, rest, body = secs[i]
        if not DATE_RE.match(rest):
            errors.append(f"`## [{version}]` heading needs ` - YYYY-MM-DD` after it")
        if not any(ENTRY_RE.match(line) for line in body):
            errors.append(f"`## [{version}]` has no entry")
        above = [n for n in names[:i] if n != "Unreleased"]
        if above:
            errors.append(f"`## [{version}]` must be the first release under Unreleased, found {above[0]} above it")

    for other in known_tags:
        k = version_key(other)
        final = k is not None and TAG_RE.match(other).group(4) is None
        if final and k < key and other[1:] not in names:
            errors.append(f"tag {other} has no `## [{other[1:]}]` section")
    return errors


def git(*args: str) -> str:
    return subprocess.run(["git", *args], check=True, capture_output=True, text=True).stdout


DAY = datetime.date(2000, 1, 2).isoformat()

GOOD = f"""# Changelog

## [Unreleased]

## [0.2.0] - {DAY}

### Added
- Something.

## [0.1.0] - {DAY}

### Fixed
- Something else.
"""

SELFTEST = [
    ("a complete changelog passes", GOOD, "v0.2.0", ["v0.1.0"], 0),
    ("a missing section fires", GOOD, "v0.3.0", [], 1),
    ("a non-semver tag fires", GOOD, "release-1", [], 1),
    ("leftover Unreleased entries fire", GOOD.replace("## [Unreleased]\n", "## [Unreleased]\n- Pending.\n"), "v0.2.0", [], 1),
    ("an empty section fires", GOOD.replace("- Something.\n", ""), "v0.2.0", [], 1),
    ("a heading without date fires", GOOD.replace(f"[0.2.0] - {DAY}", "[0.2.0]"), "v0.2.0", [], 1),
    ("a section not on top fires", GOOD, "v0.1.0", [], 1),
    ("a skipped earlier tag fires", GOOD, "v0.2.0", ["v0.1.0", "v0.1.5"], 1),
    ("a folded pre-release passes", GOOD, "v0.2.0", ["v0.1.0", "v0.1.5-rc.1"], 0),
    ("a pre-release tag needs its own section", GOOD, "v0.2.1-rc.1", [], 1),
]


def selftest() -> int:
    bad = []
    for label, text, tag, tags, want in SELFTEST:
        got = len(check(text, tag, tags))
        if (got == 0) != (want == 0):
            bad.append(f"{label}: {got} error(s)")
    if bad:
        print("❌ changelog guard selftest:", *bad, sep="\n  ")
        return 1
    print(f"✅ changelog guard selftest ({len(SELFTEST)} cases)")
    return 0


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("tag", nargs="?")
    ap.add_argument("--ref", help="read CHANGELOG.md from this revision instead of the working tree")
    ap.add_argument("--selftest", action="store_true")
    a = ap.parse_args()
    if a.selftest:
        return selftest()
    if not a.tag:
        ap.error("a tag is required")
    tag = a.tag.removeprefix("refs/tags/")
    if a.ref:
        text = git("show", f"{a.ref}^{{commit}}:CHANGELOG.md")
    else:
        with open("CHANGELOG.md", encoding="utf-8") as f:
            text = f.read()
    known = git("tag", "-l", "v*").split()
    errors = check(text, tag, known)
    if errors:
        print(f"❌ CHANGELOG.md is not ready for {tag}:", *errors, sep="\n  ", file=sys.stderr)
        return 1
    print(f"✅ CHANGELOG.md has its {tag} section")
    return 0


if __name__ == "__main__":
    sys.exit(main())
