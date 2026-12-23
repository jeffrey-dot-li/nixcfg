#!/usr/bin/env python3
"""
review — Canonical-repo code review CLI built on `git review` (squash-reset onto merge-base).

Puts any agent branch or GitHub PR into the canonical repo's working tree as live git state,
so Neo-tree, gitsigns, diffview/codediff/critique, LSP, and Telescope all work natively.
Tracks review rounds and pending batched comments in <git-dir>/review-state.json.
"""

import argparse
import json
import os
import subprocess
import sys
from datetime import datetime, timezone
from pathlib import Path


def run(cmd, check=True, capture=True):
    res = subprocess.run(
        cmd,
        text=True,
        stdout=subprocess.PIPE if capture else None,
        stderr=subprocess.PIPE if capture else None,
    )
    if check and res.returncode != 0:
        msg = (res.stderr or res.stdout or "").strip()
        raise SystemExit(f"error running {' '.join(cmd)}: {msg}")
    return res


def git_dir() -> Path:
    out = run(["git", "rev-parse", "--git-dir"]).stdout.strip()
    return Path(out).resolve()


def state_path() -> Path:
    return git_dir() / "review-state.json"


def load_state():
    p = state_path()
    if not p.exists():
        return None
    return json.loads(p.read_text())


def save_state(data: dict):
    p = state_path()
    tmp = p.with_suffix(".json.tmp")
    tmp.write_text(json.dumps(data, indent=2) + "\n")
    tmp.replace(p)


def is_dirty() -> bool:
    return bool(run(["git", "status", "--porcelain"]).stdout.strip())


def current_branch() -> str:
    res = run(["git", "symbolic-ref", "--short", "HEAD"], check=False)
    if res.returncode == 0 and res.stdout.strip():
        return res.stdout.strip()
    return "main"


def detect_default_base() -> str:
    for ref in ("origin/main", "origin/master", "main", "master"):
        if run(["git", "rev-parse", "--verify", "--quiet", ref], check=False).returncode == 0:
            return ref
    return "HEAD"


def resolve_sha(ref: str) -> str:
    return run(["git", "rev-parse", ref]).stdout.strip()


def apply_squash_review(base_ref: str, target_ref: str, use_merge_base: bool = True) -> tuple[str, str]:
    target_sha = resolve_sha(target_ref)
    if use_merge_base:
        base_sha = run(["git", "merge-base", base_ref, target_sha]).stdout.strip()
    else:
        base_sha = resolve_sha(base_ref)
    run(["git", "switch", "--detach", base_sha])
    run(["git", "merge", "--squash", target_sha])
    run(["git", "reset"])
    return base_sha, target_sha


def ensure_clean_or_active_review(force: bool):
    existing = load_state()
    if existing:
        # We are switching from one active review to another (or re-running a round):
        # safe to clean the previous review's squashed working tree.
        run(["git", "reset", "--hard"])
        run(["git", "clean", "-fd"])
        return existing
    if is_dirty() and not force:
        raise SystemExit(
            "Working tree has uncommitted changes (and no active review-state.json).\n"
            "Commit/stash your changes first, or pass --force."
        )
    return None


def cmd_start(args):
    prev = ensure_clean_or_active_review(args.force)
    return_branch = prev["return_branch"] if prev else current_branch()

    kind = "agent"
    pr_number = None
    pr_title = None
    target_ref = args.target
    base_ref = args.base

    if args.is_pr:
        kind = "pr"
        pr_number = int(args.target)
        local_ref = f"refs/review/pr-{pr_number}"
        print(f"Fetching PR #{pr_number}...")
        run(["git", "fetch", "origin", f"pull/{pr_number}/head:{local_ref}"])
        target_ref = local_ref
        if not base_ref:
            gh = run(
                ["gh", "pr", "view", str(pr_number), "--json", "baseRefName,title"],
                check=False,
            )
            if gh.returncode == 0 and gh.stdout.strip():
                meta = json.loads(gh.stdout)
                if meta.get("baseRefName"):
                    base_ref = f"origin/{meta['baseRefName']}"
                pr_title = meta.get("title")

    if not base_ref:
        base_ref = detect_default_base()

    # Support "Since Last Review" delta mode
    since_sha = args.since
    round_num = 1
    if prev and prev.get("target") == args.target:
        round_num = prev.get("round", 1)
        if args.delta and prev.get("prev_head_sha"):
            since_sha = prev["prev_head_sha"]

    if since_sha:
        base_sha, head_sha = apply_squash_review(since_sha, target_ref, use_merge_base=False)
        scope = "since-last"
    else:
        base_sha, head_sha = apply_squash_review(base_ref, target_ref, use_merge_base=True)
        scope = "full"

    new_state = {
        "kind": kind,
        "target": str(args.target),
        "title": pr_title or str(args.target),
        "pr_number": pr_number,
        "base_ref": base_ref,
        "base_sha": base_sha,
        "head_sha": head_sha,
        "prev_head_sha": (prev or {}).get("prev_head_sha"),
        "round": round_num,
        "scope": scope,
        "agent_block": args.agent_block or (prev or {}).get("agent_block") or "",
        "return_branch": return_branch,
        "updated_at": datetime.now(timezone.utc).isoformat(),
        "comments": (prev or {}).get("comments", []) if (prev and prev.get("target") == str(args.target)) else [],
    }
    save_state(new_state)

    stat = run(["git", "diff", "--shortstat"]).stdout.strip() or "no changes"
    print(f"Review ready [{kind}] {new_state['title']} (round {round_num}, {scope}): {stat}")
    if not args.no_nvim and not os.environ.get("NVIM"):
        os.execvp("nvim", ["nvim"])


def cmd_status(_args):
    st = load_state()
    if not st:
        print("No active review.")
        return
    print(f"Target:   {st['title']} ({st['kind']})")
    print(f"Round:    {st['round']} ({st['scope']})")
    print(f"Base SHA: {st['base_sha'][:10]} ({st['base_ref']})")
    print(f"Head SHA: {st['head_sha'][:10]}")
    if st.get("prev_head_sha"):
        print(f"Prev SHA: {st['prev_head_sha'][:10]}")
    if st.get("agent_block"):
        print(f"Agent:    rex block {st['agent_block']}")
    print(f"Comments: {len(st.get('comments', []))} pending")


def cmd_done(args):
    st = load_state()
    if not st and not args.force:
        raise SystemExit("No active review-state.json found (pass --force to reset anyway).")
    ret = (st or {}).get("return_branch", "main")
    run(["git", "reset", "--hard"])
    run(["git", "clean", "-fd"])
    if state_path().exists():
        state_path().unlink()
    run(["git", "switch", ret])
    print(f"Review finished — returned to {ret}.")


def main():
    # Support ergonomic forms:
    #   review pr 412 [...]
    #   review status
    #   review done [--force]
    #   review <branch> [--base ...] [--since ...] [--delta] [--agent-block ...] [--no-nvim]
    argv = sys.argv[1:]
    if not argv or argv[0] in ("-h", "--help"):
        print(
            "Usage:\n"
            "  review <branch> [--base REF] [--since SHA | --delta] [--agent-block ID] [--no-nvim]\n"
            "  review pr <number> [--base REF] [--since SHA | --delta] [--no-nvim]\n"
            "  review status\n"
            "  review done [--force]"
        )
        return

    if argv[0] == "status":
        cmd_status(None)
        return

    if argv[0] == "done":
        p = argparse.ArgumentParser(prog="review done")
        p.add_argument("--force", action="store_true")
        cmd_done(p.parse_args(argv[1:]))
        return

    is_pr = False
    if argv[0] == "pr":
        is_pr = True
        argv = argv[1:]

    p = argparse.ArgumentParser(prog="review pr" if is_pr else "review")
    p.add_argument("target", help="PR number" if is_pr else "Branch or commit ref to review")
    p.add_argument("--base", default=None, help="Base ref (default: origin/main)")
    p.add_argument("--since", default=None, help="Review delta since a specific commit SHA")
    p.add_argument("--delta", action="store_true", help="Review delta since last flushed review round")
    p.add_argument("--agent-block", default=None, help="Owning Rex block ID for flushing comments to pi")
    p.add_argument("--no-nvim", action="store_true", help="Set up working tree only, do not launch nvim")
    p.add_argument("--force", action="store_true", help="Overwrite dirty working tree")
    args = p.parse_args(argv)
    args.is_pr = is_pr
    cmd_start(args)


if __name__ == "__main__":
    main()
