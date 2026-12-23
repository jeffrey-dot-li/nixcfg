#!/usr/bin/env python3
"""
wt — Managed Git Worktree CLI (Conductor + Zed model) for Rex + Pi.

- Single managed root: ~/.local/state/worktrees/<repo>/<slug>/
- 1:1 workspace <-> branch identity
- Owner lease stored in <wt-git-dir>/wt-owner.json (keeps working tree clean)
- Deterministic per-worktree WT_PORT (5100-5999) + untracked .context/ folder
- Safe GC (`wt gc`): reaps dead-owner + clean + merged worktrees; flags dirty/unmerged
"""

import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
from datetime import datetime, timezone
from pathlib import Path


def wt_root() -> Path:
    return Path(os.environ.get("WT_ROOT", Path.home() / ".local/state/worktrees")).expanduser().resolve()


def run(cmd, cwd=None, check=True):
    res = subprocess.run(cmd, cwd=cwd, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if check and res.returncode != 0:
        msg = (res.stderr or res.stdout or "").strip()
        raise SystemExit(f"error running {' '.join(cmd)}: {msg}")
    return res


def pid_alive(pid) -> bool:
    if not pid or not isinstance(pid, int) or pid <= 0:
        return False
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        return True


def slugify(branch: str) -> str:
    s = re.sub(r"[^a-zA-Z0-9._-]+", "-", branch.strip()).strip("-")
    return s[:64] or "wt"


def alloc_port(repo_name: str, slug: str) -> int:
    h = int(hashlib.sha256(f"{repo_name}/{slug}".encode()).hexdigest()[:8], 16)
    return 5100 + (h % 900)


def repo_top(path: str | None) -> Path:
    cwd = Path(path).expanduser().resolve() if path else Path.cwd()
    out = run(["git", "rev-parse", "--show-toplevel"], cwd=cwd).stdout.strip()
    return Path(out).resolve()


def git_dir_of(path: Path) -> Path:
    out = run(["git", "rev-parse", "--git-dir"], cwd=path).stdout.strip()
    p = Path(out)
    return p if p.is_absolute() else (path / p).resolve()


def owner_path(wt_path: Path) -> Path:
    return git_dir_of(wt_path) / "wt-owner.json"


def load_owner(wt_path: Path) -> dict | None:
    try:
        p = owner_path(wt_path)
        if p.exists():
            return json.loads(p.read_text())
    except Exception:
        pass
    return None


def save_owner(wt_path: Path, data: dict):
    p = owner_path(wt_path)
    tmp = p.with_suffix(".json.tmp")
    tmp.write_text(json.dumps(data, indent=2) + "\n")
    tmp.replace(p)


def detect_default_base(repo: Path) -> str:
    for ref in ("origin/main", "origin/master", "main", "master"):
        if run(["git", "rev-parse", "--verify", "--quiet", ref], cwd=repo, check=False).returncode == 0:
            return ref
    return "HEAD"


def ensure_context_excluded(wt_path: Path):
    ctx = wt_path / ".context"
    ctx.mkdir(exist_ok=True)
    common = run(["git", "rev-parse", "--git-common-dir"], cwd=wt_path).stdout.strip()
    excl = (Path(common) if Path(common).is_absolute() else (wt_path / common)) / "info/exclude"
    excl.parent.mkdir(parents=True, exist_ok=True)
    existing = excl.read_text() if excl.exists() else ""
    if ".context/" not in existing.splitlines():
        with excl.open("a") as f:
            if existing and not existing.endswith("\n"):
                f.write("\n")
            f.write(".context/\n")


def cmd_create(args):
    repo = repo_top(args.repo)
    repo_name = repo.name
    slug = slugify(args.branch)
    dest = wt_root() / repo_name / slug
    dest.parent.mkdir(parents=True, exist_ok=True)

    if dest.exists():
        own = load_owner(dest)
        if own and pid_alive(own.get("owner_pid")) and own.get("owner_session") != (args.session or ""):
            raise SystemExit(
                f"Worktree {dest} is actively owned by PID {own.get('owner_pid')} "
                f"(session {own.get('owner_session') or 'unknown'}). Refusing to collide."
            )
    else:
        base = args.base or detect_default_base(repo)
        branch_exists = run(
            ["git", "rev-parse", "--verify", "--quiet", f"refs/heads/{args.branch}"],
            cwd=repo,
            check=False,
        ).returncode == 0
        if branch_exists:
            run(["git", "worktree", "add", str(dest), args.branch], cwd=repo)
        else:
            run(["git", "worktree", "add", "-b", args.branch, str(dest), base], cwd=repo)

    ensure_context_excluded(dest)
    port = alloc_port(repo_name, slug)
    meta = {
        "branch": args.branch,
        "repo_name": repo_name,
        "canonical_repo": str(repo),
        "worktree_path": str(dest),
        "owner_session": args.session or os.environ.get("PI_SESSION_ID", ""),
        "owner_pid": args.pid or os.getppid(),
        "rex_window": os.environ.get("REX_WINDOW", ""),
        "rex_block": os.environ.get("REX_BLOCK", ""),
        "port": port,
        "goal": args.goal or "",
        "created_at": datetime.now(timezone.utc).isoformat(),
    }
    save_owner(dest, meta)

    if args.json:
        print(json.dumps(meta, indent=2))
    else:
        print(str(dest))


def iter_managed():
    root = wt_root()
    if not root.exists():
        return []
    entries = []
    for repo_dir in sorted(root.iterdir()):
        if not repo_dir.is_dir():
            continue
        for wt_dir in sorted(repo_dir.iterdir()):
            if not wt_dir.is_dir() or not (wt_dir / ".git").exists():
                continue
            own = load_owner(wt_dir) or {}
            dirty = bool(run(["git", "status", "--porcelain"], cwd=wt_dir, check=False).stdout.strip())
            branch = run(["git", "branch", "--show-current"], cwd=wt_dir, check=False).stdout.strip() or own.get("branch", "?")
            base = detect_default_base(wt_dir)
            merged = (
                run(["git", "merge-base", "--is-ancestor", "HEAD", base], cwd=wt_dir, check=False).returncode == 0
                if base != "HEAD"
                else False
            )
            alive = pid_alive(own.get("owner_pid"))
            entries.append({
                "repo": repo_dir.name,
                "branch": branch,
                "path": str(wt_dir),
                "canonical_repo": own.get("canonical_repo", ""),
                "owner_pid": own.get("owner_pid"),
                "owner_alive": alive,
                "owner_session": own.get("owner_session", ""),
                "port": own.get("port"),
                "dirty": dirty,
                "merged": merged,
                "goal": own.get("goal", ""),
            })
    return entries


def cmd_ls(args):
    items = iter_managed()
    if args.json:
        print(json.dumps(items, indent=2))
        return
    if not items:
        print(f"No managed worktrees in {wt_root()}")
        return
    for it in items:
        state = "LIVE" if it["owner_alive"] else "DEAD"
        dirty = "dirty" if it["dirty"] else "clean"
        merged = "merged" if it["merged"] else "unmerged"
        print(f"{it['repo']:<14} {it['branch']:<30} {state:<5} {dirty:<6} {merged:<9} port={it['port'] or '-':<5} {it['path']}")


def cmd_claim(args):
    target = Path(args.target).expanduser()
    if not target.exists():
        matches = [it for it in iter_managed() if it["branch"] == args.target]
        if not matches:
            raise SystemExit(f"Worktree not found: {args.target}")
        target = Path(matches[0]["path"])
    own = load_owner(target) or {}
    my_sess = args.session or os.environ.get("PI_SESSION_ID", "")
    if own and pid_alive(own.get("owner_pid")) and own.get("owner_session") and own.get("owner_session") != my_sess and not args.force:
        raise SystemExit(
            f"Refusing to claim {target}: live owner PID {own.get('owner_pid')} (session {own.get('owner_session')})."
        )
    own["owner_session"] = my_sess
    own["owner_pid"] = args.pid or os.getppid()
    own["rex_block"] = os.environ.get("REX_BLOCK", own.get("rex_block", ""))
    save_owner(target, own)
    print(f"Claimed {target}")


def cmd_gc(args):
    items = iter_managed()
    removed = 0
    flagged = 0
    for it in items:
        if it["owner_alive"]:
            continue
        if it["dirty"]:
            flagged += 1
            print(f"[SKIP dirty]    {it['repo']}/{it['branch']}  ({it['path']})")
            continue
        if not it["merged"] and not args.include_unmerged:
            flagged += 1
            print(f"[SKIP unmerged] {it['repo']}/{it['branch']}  ({it['path']})")
            continue
        if args.dry_run:
            print(f"[WOULD REMOVE]  {it['repo']}/{it['branch']}  ({it['path']})")
            removed += 1
            continue
        canon = Path(it["canonical_repo"]) if it["canonical_repo"] else None
        if canon and canon.exists():
            run(["git", "worktree", "remove", it["path"]], cwd=canon, check=False)
            run(["git", "worktree", "prune"], cwd=canon, check=False)
        if Path(it["path"]).exists():
            import shutil
            shutil.rmtree(it["path"])
        print(f"[REMOVED]       {it['repo']}/{it['branch']}")
        removed += 1
    print(f"wt gc: {removed} removed, {flagged} flagged.")


def cmd_check_canonical(args):
    p = repo_top(args.path)
    # A worktree has a `.git` FILE; a canonical checkout has a `.git` DIRECTORY
    # AND is outside WT_ROOT.
    is_managed = str(p).startswith(str(wt_root()) + os.sep)
    marked = (p / ".git/wt-canonical").exists()
    if marked or (not is_managed and (p / ".git").is_dir()):
        print(f"canonical: {p}")
        raise SystemExit(1)
    print(f"worktree: {p}")


def main():
    p = argparse.ArgumentParser(prog="wt", description="Managed git worktrees for Rex + Pi")
    sub = p.add_subparsers(dest="cmd", required=True)

    c = sub.add_parser("create", help="Create or claim a managed worktree for a branch")
    c.add_argument("branch")
    c.add_argument("--repo", default=None)
    c.add_argument("--base", default=None)
    c.add_argument("--session", default=None)
    c.add_argument("--pid", type=int, default=None)
    c.add_argument("--goal", default=None)
    c.add_argument("--json", action="store_true")
    c.set_defaults(fn=cmd_create)

    l = sub.add_parser("ls", help="List managed worktrees")
    l.add_argument("--json", action="store_true")
    l.set_defaults(fn=cmd_ls)

    cl = sub.add_parser("claim", help="Claim ownership of a worktree (fails if another live owner)")
    cl.add_argument("target")
    cl.add_argument("--session", default=None)
    cl.add_argument("--pid", type=int, default=None)
    cl.add_argument("--force", action="store_true")
    cl.set_defaults(fn=cmd_claim)

    g = sub.add_parser("gc", help="Garbage-collect dead + clean + merged worktrees")
    g.add_argument("--dry-run", action="store_true")
    g.add_argument("--include-unmerged", action="store_true")
    g.set_defaults(fn=cmd_gc)

    cc = sub.add_parser("check-canonical", help="Exit 1 if path is a canonical repo (not a managed worktree)")
    cc.add_argument("path", nargs="?", default=None)
    cc.set_defaults(fn=cmd_check_canonical)

    args = p.parse_args()
    args.fn(args)


if __name__ == "__main__":
    main()
