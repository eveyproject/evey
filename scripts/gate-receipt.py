#!/usr/bin/env python3
"""Gate receipts: "the gate is green" becomes a claim anyone can re-check.

    scripts/gate-receipt.py run -- make pre-push    run it, record what happened
    scripts/gate-receipt.py steps a b -- make       run the targets one by one,
                                                    skipping those already green
    scripts/gate-receipt.py status                  green for THIS tree? exit 0/1
    scripts/gate-receipt.py show                    the raw receipt

A receipt pins the exact command, its exit code, the HEAD it ran on and a
fingerprint of the working tree. `status` re-derives the last two from the repo
right now and refuses to say green when either moved: a gate that passed on a
different tree is a memory, not evidence.

`steps` is the same gate, resumable. Each target that passes leaves a step
record keyed on the state of the files that target reads; the next `steps` run
skips a target whose record still matches, so one flaky test or a fix on the
other side of the repository does not cost the whole gate again. The receipt
written at the end is the same as `run` writes, and only when every target is
green for the tree as it stands: `status` and the pre-push hook read nothing
else.

Receipts live OUTSIDE the repo (~/.claude/projects/<slug>/gate/) - they are
working context, not a product artifact, and they have no business in a
`git status`, a PR or a docker build.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import socket
import subprocess
import sys
import time
from datetime import datetime, timezone
from pathlib import Path

SCHEMA = 1

# What a gate target reads, as groups of git pathspecs. A target that is not
# listed reads the whole tree: when in doubt, leave it out. The Go test targets
# are deliberately absent - the contract guards open frontend and docs files.
_GO_BUILD = [[".", ":(exclude)frontend", ":(exclude)docs", ":(exclude)wiki"], [":(glob)frontend/**/*.go"]]
_FRONTEND = [["frontend", "i18n", "proto", "examples", "Makefile", "scripts"]]
STEP_SCOPES: dict[str, list[list[str]]] = {
    "ci-fast-vet": _GO_BUILD,
    "ci-fast-build": _GO_BUILD,
    "ci-fast-sec": _GO_BUILD,
    "ci-local-lint": _GO_BUILD,
    "ci-fast-frontend-static": _FRONTEND,
    "ci-fast-frontend-test-gate": _FRONTEND,
}

# A step record older than this is run again: the images and the toolchains a
# target runs in are not part of its key.
STEP_MAX_AGE_S = 12 * 3600


def git(*args: str) -> str:
    return subprocess.run(["git", *args], check=True, capture_output=True, text=True).stdout


def repo_root() -> Path:
    """The MAIN worktree, so a receipt written from a linked worktree still files
    itself under the project rather than under a throwaway checkout."""
    common = git("rev-parse", "--path-format=absolute", "--git-common-dir").strip()
    return Path(common).parent


def make_dry_run(makeflags: str) -> bool:
    """True when MAKEFLAGS carries -n/--just-print/--dry-run/--recon. GNU make
    puts the single-letter flags first, as one word with no leading dash."""
    words = makeflags.split()
    if not words:
        return False
    if not words[0].startswith("-") and "n" in words[0]:
        return True
    return any(w in ("-n", "--just-print", "--dry-run", "--recon") for w in words)


def receipts_dir(root: Path) -> Path:
    """Same slug convention as the rest of ~/.claude/projects."""
    slug = re.sub(r"[^A-Za-z0-9]", "-", str(root.resolve()))
    path = Path.home() / ".claude" / "projects" / slug / "gate"
    path.mkdir(parents=True, exist_ok=True)
    return path


def tree_fingerprint() -> tuple[str, str]:
    """(state, digest) of everything HEAD does not already pin.

    Tracked edits by content, untracked files by name - enough that any change
    an editor makes between the run and the claim breaks the match.
    """
    status = git("status", "--porcelain=v1")
    digest = hashlib.sha256((status + git("diff", "HEAD")).encode()).hexdigest()[:16]
    return ("clean" if not status.strip() else "dirty"), digest


def scope_fingerprint(groups: list[list[str]]) -> str:
    """Digest of the files under the given pathspec groups, as they are now:
    what the index holds, what the working tree changes, what is untracked."""
    h = hashlib.sha256()
    for group in groups:
        h.update(git("ls-files", "-s", "--", *group).encode())
        h.update(git("diff", "HEAD", "--", *group).encode())
        h.update(git("status", "--porcelain=v1", "--", *group).encode())
        h.update(b"\0")
    return h.hexdigest()[:16]


def fork_point() -> str:
    """Several targets decide what to run from the diff with the fork point:
    when it moves, a step record no longer answers the same question."""
    for ref in ("origin/dev", "origin/master"):
        proc = subprocess.run(["git", "merge-base", ref, "HEAD"], capture_output=True, text=True)
        if proc.returncode == 0:
            return proc.stdout.strip()
    return ""


def step_key(step: str, command: list[str], head: str, digest: str) -> str:
    """What a green run of this target is good for. A scoped target is keyed on
    its files, any other on the exact HEAD and tree."""
    scope = STEP_SCOPES.get(step)
    state = scope_fingerprint(scope) if scope else f"{head}/{digest}"
    parts = [step, " ".join(command), os.environ.get("MAKEFLAGS", ""), fork_point(), state]
    return hashlib.sha256("\0".join(parts).encode()).hexdigest()[:24]


def head_info() -> tuple[str, str, str]:
    return (
        git("rev-parse", "HEAD").strip(),
        git("log", "-1", "--format=%s").strip(),
        git("rev-parse", "--abbrev-ref", "HEAD").strip(),
    )


def cmd_run(args: argparse.Namespace) -> int:
    if not args.command:
        sys.exit("gate-receipt: nothing to run (usage: run -- make pre-push)")
    if make_dry_run(os.environ.get("MAKEFLAGS", "")):
        # `make -n gate` still runs this recipe (it holds $(MAKE)), and the
        # sub-make only prints its steps and exits 0: a green receipt for a
        # gate that tested nothing, which the pre-push hook would then trust.
        sys.exit("gate-receipt: refusing to record a receipt under make -n (dry run tests nothing)")

    root = receipts_dir(repo_root())
    head, subject, branch = head_info()
    state, digest = tree_fingerprint()
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    log_path = root / f"{stamp}-{args.label}.log"

    started = time.time()
    print(f"→ gate-receipt: {' '.join(args.command)} on {head[:9]} ({state} tree, {digest})")
    with open(log_path, "w", encoding="utf-8") as log:
        proc = subprocess.Popen(
            args.command, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, bufsize=1
        )
        assert proc.stdout is not None
        for line in proc.stdout:
            sys.stdout.write(line)
            log.write(line)
        exit_code = proc.wait()
    duration = round(time.time() - started, 1)

    # The tree may have moved WHILE the gate ran (a shared checkout, a build
    # writing into it). A receipt that pinned only the "before" state would
    # certify a tree the gate never saw.
    state_after, digest_after = tree_fingerprint()
    head_after = git("rev-parse", "HEAD").strip()

    receipt = {
        "schema": SCHEMA,
        "label": args.label,
        "command": args.command,
        "exit_code": exit_code,
        "verdict": "green" if exit_code == 0 else "red",
        "head": head,
        "head_subject": subject,
        "branch": branch,
        "tree_state": state,
        "tree_fingerprint": digest,
        "tree_moved_during_run": (head_after != head or digest_after != digest),
        "started_at": datetime.fromtimestamp(started, timezone.utc).isoformat(timespec="seconds"),
        "duration_s": duration,
        "host": socket.gethostname(),
        "log": str(log_path),
    }
    (root / f"{stamp}-{args.label}.json").write_text(json.dumps(receipt, indent=2) + "\n")
    (root / f"latest-{args.label}.json").write_text(json.dumps(receipt, indent=2) + "\n")

    verdict = "✅ green" if exit_code == 0 else "❌ red"
    print(f"\n{verdict} - exit {exit_code} in {duration}s on {head[:9]} ({state} tree)")
    if receipt["tree_moved_during_run"]:
        print("⚠️  the working tree moved while the gate ran - this receipt certifies nothing.")
    print(f"   receipt: {root}/{stamp}-{args.label}.json")
    return exit_code


def cmd_steps(args: argparse.Namespace) -> int:
    if not args.steps or not args.command:
        sys.exit("gate-receipt: usage: steps <target>... -- make")
    if make_dry_run(os.environ.get("MAKEFLAGS", "")):
        sys.exit("gate-receipt: refusing to record a receipt under make -n (dry run tests nothing)")

    root = receipts_dir(repo_root())
    head, subject, branch = head_info()
    state, digest = tree_fingerprint()
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    log_path = root / f"{stamp}-{args.label}.log"
    records_path = root / f"steps-{args.label}.json"
    records = json.loads(records_path.read_text()) if records_path.exists() else {}
    fresh = os.environ.get("GATE_FRESH") == "1"

    started = time.time()
    print(f"→ gate-receipt: {len(args.steps)} steps on {head[:9]} ({state} tree, {digest})")
    exit_code = 0
    ran: list[dict] = []
    with open(log_path, "w", encoding="utf-8") as log:
        for step in args.steps:
            key = step_key(step, args.command, head, digest)
            known = records.get(step)
            if (
                not fresh
                and known
                and known.get("key") == key
                and time.time() - known.get("at", 0) < STEP_MAX_AGE_S
            ):
                line = f"↷ {step}: green for these files since {known['when']} ({known['duration_s']}s) - not run again\n"
                sys.stdout.write(line)
                log.write(line)
                ran.append({"step": step, "reused": True, "key": key, "from": known["when"]})
                continue
            step_started = time.time()
            proc = subprocess.Popen(
                [*args.command, step], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, bufsize=1
            )
            assert proc.stdout is not None
            for line in proc.stdout:
                sys.stdout.write(line)
                log.write(line)
            code = proc.wait()
            step_duration = round(time.time() - step_started, 1)
            ran.append({"step": step, "reused": False, "key": key, "exit_code": code, "duration_s": step_duration})
            if code != 0:
                exit_code = code
                records.pop(step, None)
                print(f"\n✗ {step} exited {code} - the steps after it did not run; `make gate` resumes from here")
                break
            # Only a step that saw the same files from start to end is kept.
            if step_key(step, args.command, git("rev-parse", "HEAD").strip(), tree_fingerprint()[1]) == key:
                records[step] = {
                    "key": key,
                    "at": step_started,
                    "when": datetime.fromtimestamp(step_started, timezone.utc).isoformat(timespec="seconds"),
                    "duration_s": step_duration,
                    "head": head,
                }
            records_path.write_text(json.dumps(records, indent=2) + "\n")
    records_path.write_text(json.dumps(records, indent=2) + "\n")
    duration = round(time.time() - started, 1)

    state_after, digest_after = tree_fingerprint()
    head_after = git("rev-parse", "HEAD").strip()
    receipt = {
        "schema": SCHEMA,
        "label": args.label,
        "command": [*args.command, *args.steps],
        "exit_code": exit_code,
        "verdict": "green" if exit_code == 0 else "red",
        "head": head,
        "head_subject": subject,
        "branch": branch,
        "tree_state": state,
        "tree_fingerprint": digest,
        "tree_moved_during_run": (head_after != head or digest_after != digest),
        "started_at": datetime.fromtimestamp(started, timezone.utc).isoformat(timespec="seconds"),
        "duration_s": duration,
        "host": socket.gethostname(),
        "log": str(log_path),
        "steps": ran,
    }
    (root / f"{stamp}-{args.label}.json").write_text(json.dumps(receipt, indent=2) + "\n")
    (root / f"latest-{args.label}.json").write_text(json.dumps(receipt, indent=2) + "\n")

    reused = sum(1 for r in ran if r["reused"])
    verdict = "✅ green" if exit_code == 0 else "❌ red"
    print(f"\n{verdict} - exit {exit_code} in {duration}s on {head[:9]} ({state} tree), {reused} of {len(args.steps)} steps reused")
    if receipt["tree_moved_during_run"]:
        print("⚠️  the working tree moved while the gate ran - this receipt certifies nothing.")
    print(f"   receipt: {root}/{stamp}-{args.label}.json")
    return exit_code


def cmd_status(args: argparse.Namespace) -> int:
    path = receipts_dir(repo_root()) / f"latest-{args.label}.json"
    if not path.exists():
        cmd = "make gate-full" if args.label == "pre-push" else "make gate"
        print(f"❔ no {args.label} receipt yet - run `{cmd}` before claiming anything is green.")
        return 1
    receipt = json.loads(path.read_text())
    head, _, _ = head_info()
    state, digest = tree_fingerprint()

    reasons = []
    if receipt["exit_code"] != 0:
        reasons.append(f"the recorded run exited {receipt['exit_code']}")
    if receipt["head"] != head:
        reasons.append(f"it ran on {receipt['head'][:9]}, HEAD is now {head[:9]}")
    if receipt["tree_fingerprint"] != digest:
        reasons.append(f"the working tree changed since ({receipt['tree_state']}/{receipt['tree_fingerprint']} then, {state}/{digest} now)")
    if receipt.get("tree_moved_during_run"):
        reasons.append("the tree moved while that gate ran")

    print(f"   command : {' '.join(receipt['command'])}")
    print(f"   exit    : {receipt['exit_code']}")
    print(f"   head    : {receipt['head']} ({receipt['head_subject'][:60]})")
    print(f"   tree    : {receipt['tree_state']} / {receipt['tree_fingerprint']}")
    print(f"   when    : {receipt['started_at']} ({receipt['duration_s']}s, {receipt['host']})")
    print(f"   log     : {receipt['log']}")
    if reasons:
        print(f"\n❌ NOT green for the current state: {'; '.join(reasons)}.")
        return 1
    print("\n✅ green, and for exactly this HEAD and this working tree.")
    return 0


def cmd_show(args: argparse.Namespace) -> int:
    path = receipts_dir(repo_root()) / f"latest-{args.label}.json"
    if not path.exists():
        print(f"no {args.label} receipt yet")
        return 1
    print(path.read_text(), end="")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--label", default=os.environ.get("GATE_LABEL", "pre-push"))
    sub = parser.add_subparsers(dest="mode", required=True)
    run = sub.add_parser("run")
    run.add_argument("command", nargs=argparse.REMAINDER)
    run.set_defaults(func=cmd_run)
    steps = sub.add_parser("steps")
    steps.add_argument("rest", nargs=argparse.REMAINDER)
    steps.set_defaults(func=cmd_steps)
    sub.add_parser("status").set_defaults(func=cmd_status)
    sub.add_parser("show").set_defaults(func=cmd_show)

    args = parser.parse_args()
    if args.mode == "run" and args.command and args.command[0] == "--":
        args.command = args.command[1:]
    if args.mode == "steps":
        cut = args.rest.index("--") if "--" in args.rest else len(args.rest)
        args.steps, args.command = args.rest[:cut], args.rest[cut + 1 :]
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())
