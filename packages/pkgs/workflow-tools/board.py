#!/usr/bin/env python3
"""
board — Local-first, agent-native Corral Board & Lazy Sessions Map CLI for Rex + Pi.

Both the Rex UI (`board tui`) and the `board-manager` Pi agent read and mutate the
exact same JSON store (`~/.local/state/board/board.json`).
"""

import argparse
import json
import os
import re
import subprocess
import sys
import time
import uuid
from datetime import datetime, timezone
from pathlib import Path

WIP_CAP = 3
VALID_COLS = ("todo", "active", "inbox", "blocked", "done")
VALID_PRIOS = ("P0", "P1", "P2", "P3")


def board_path() -> Path:
    root = Path(os.environ.get("BOARD_STATE_DIR", Path.home() / ".local/state/board")).expanduser()
    root.mkdir(parents=True, exist_ok=True)
    return root / "board.json"


def load_board() -> dict:
    p = board_path()
    if not p.exists():
        return {"version": 1, "cards": []}
    return json.loads(p.read_text())


def save_board(data: dict):
    p = board_path()
    tmp = p.with_suffix(".json.tmp")
    tmp.write_text(json.dumps(data, indent=2) + "\n")
    tmp.replace(p)


def now_iso() -> str:
    return datetime.now(timezone.utc).isoformat()


def age_str(iso: str | None) -> str:
    if not iso:
        return "—"
    try:
        dt = datetime.fromisoformat(iso.replace("Z", "+00:00"))
        secs = max(0, int((datetime.now(timezone.utc) - dt).total_seconds()))
        if secs < 60:
            return f"{secs}s"
        if secs < 3600:
            return f"{secs // 60}m"
        if secs < 86400:
            return f"{secs // 3600}h"
        return f"{secs // 86400}d"
    except Exception:
        return "—"


def find_card(data: dict, cid: str) -> dict:
    for c in data["cards"]:
        if c["id"] == cid or c["id"].startswith(cid):
            return c
    raise SystemExit(f"Card not found: {cid}")


def run(cmd, check=False):
    return subprocess.run(cmd, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=check)


def slugify(text: str) -> str:
    s = re.sub(r"[^a-zA-Z0-9._-]+", "-", text.lower().strip()).strip("-")
    return s[:28] or "task"


# ---------------------------------------------------------------------------
# Subcommands
# ---------------------------------------------------------------------------

def cmd_add(args):
    data = load_board()
    cid = uuid.uuid4().hex[:6]
    card = {
        "id": cid,
        "title": args.title,
        "priority": args.priority,
        "col": args.col,
        "repo": args.repo,
        "branch": args.branch or "",
        "worktree": args.worktree or "",
        "skill": args.skill or "",
        "waiting_on": args.waiting or "",
        "pi_session_id": args.session or "",
        "rex_window": args.rex_window or "",
        "rex_block": args.rex_block or "",
        "sleeping": False,
        "created_at": now_iso(),
        "updated_at": now_iso(),
    }
    data["cards"].append(card)
    save_board(data)
    if args.json:
        print(json.dumps(card, indent=2))
    else:
        print(f"Added [{cid}] ({card['priority']} · {card['col']}) {card['title']}")


def cmd_ls(args):
    data = load_board()
    cols = VALID_COLS if args.all else ("active", "inbox", "blocked")
    cards = [c for c in data["cards"] if c["col"] in cols]
    cards.sort(key=lambda c: (VALID_COLS.index(c["col"]), VALID_PRIOS.index(c.get("priority", "P2")), c.get("created_at", "")))
    if args.json:
        print(json.dumps(cards, indent=2))
        return
    if not cards:
        print("Board empty (pass --all to include todo/done).")
        return
    for c in cards:
        sleep = "💤" if c.get("sleeping") else "● "
        br = c.get("branch") or "—"
        print(f"{c['id']}  {c['col']:<8} {c['priority']}  {sleep} {age_str(c.get('updated_at')):<4} {c.get('repo',''):<10} {br:<26} {c['title']}")


def cmd_move(args):
    data = load_board()
    card = find_card(data, args.id)
    if args.col == "active" and card["col"] != "active" and not args.force:
        active_n = sum(1 for c in data["cards"] if c["col"] == "active")
        if active_n >= WIP_CAP:
            raise SystemExit(f"WIP cap ({active_n}/{WIP_CAP}) reached! Pass --force to override.")
    card["col"] = args.col
    if args.waiting is not None:
        card["waiting_on"] = args.waiting
    card["updated_at"] = now_iso()
    save_board(data)
    print(f"Moved [{card['id']}] -> {args.col}")


def cmd_priority(args):
    data = load_board()
    card = find_card(data, args.id)
    card["priority"] = args.priority
    card["updated_at"] = now_iso()
    save_board(data)
    print(f"Updated [{card['id']}] priority -> {args.priority}")


def cmd_rm(args):
    data = load_board()
    card = find_card(data, args.id)
    data["cards"] = [c for c in data["cards"] if c["id"] != card["id"]]
    save_board(data)
    print(f"Removed [{card['id']}] {card['title']}")


def cmd_start(args):
    data = load_board()
    card = find_card(data, args.id)
    active_n = sum(1 for c in data["cards"] if c["col"] == "active" and c["id"] != card["id"])
    if active_n >= WIP_CAP and not args.force:
        raise SystemExit(f"WIP cap ({active_n}/{WIP_CAP}) reached! Finish/sleep/move a card or pass --force.")

    branch = card.get("branch") or f"task/{slugify(card['title'])}"
    wt_path = card.get("worktree") or ""
    if not wt_path and args.repo_path:
        wt_cmd = ["wt", "create", branch, "--repo", args.repo_path, "--goal", card["title"]]
        if args.base:
            wt_cmd += ["--base", args.base]
        res = run(wt_cmd)
        if res.returncode != 0:
            raise SystemExit(f"wt create failed: {res.stderr.strip()}")
        wt_path = res.stdout.strip()

    cwd = wt_path or args.repo_path or str(Path.cwd())
    win_label = f"[{card['priority']}] {branch}"
    rex_res = run(["rex", "window", "new", win_label, "--cwd", cwd, "--json", "--", "pi"])
    if rex_res.returncode == 0 and rex_res.stdout.strip():
        try:
            created = json.loads(rex_res.stdout)
            card["rex_window"] = created.get("window_id") or created.get("window", {}).get("window_id", "")
        except Exception:
            pass

    card["branch"] = branch
    card["worktree"] = wt_path
    card["col"] = "active"
    card["sleeping"] = False
    card["updated_at"] = now_iso()
    save_board(data)
    print(f"Started [{card['id']}] in {cwd} ({win_label})")


def cmd_sleep(args):
    data = load_board()
    card = find_card(data, args.id)
    if card.get("rex_window"):
        run(["rex", "window", "close", card["rex_window"]])
    card["rex_window"] = ""
    card["sleeping"] = True
    card["updated_at"] = now_iso()
    save_board(data)
    print(f"Slept [{card['id']}] (0 RAM — card stays in '{card['col']}').")


def cmd_wake(args):
    data = load_board()
    card = find_card(data, args.id)
    cwd = card.get("worktree") or str(Path.cwd())
    label = f"[{card['priority']}] {card.get('branch') or card['title'][:28]}"
    pi_cmd = ["pi", "--session", card["pi_session_id"]] if card.get("pi_session_id") else ["pi"]
    res = run(["rex", "window", "new", label, "--cwd", cwd, "--json", "--", *pi_cmd])
    if res.returncode == 0 and res.stdout.strip():
        try:
            created = json.loads(res.stdout)
            card["rex_window"] = created.get("window_id") or created.get("window", {}).get("window_id", "")
        except Exception:
            pass
    card["sleeping"] = False
    card["updated_at"] = now_iso()
    save_board(data)
    print(f"Woke [{card['id']}] in {cwd}")


def cmd_focus(args):
    data = load_board()
    card = find_card(data, args.id)
    if card.get("rex_window") and not card.get("sleeping"):
        res = run(["rex", "window", "focus", card["rex_window"]])
        if res.returncode == 0:
            return
    # Transparently wake if sleeping or window gone
    cmd_wake(args)


# ---------------------------------------------------------------------------
# Lazy, mtime-bounded Pi Sessions Map (`board sessions --days 30`)
# ---------------------------------------------------------------------------

def scan_sessions(days: int = 30, repo_filter: str | None = None) -> list[dict]:
    sessions_root = Path(os.environ.get("PI_SESSIONS_DIR", Path.home() / ".pi/agent/sessions")).expanduser()
    if not sessions_root.exists():
        return []
    cutoff = time.time() - (days * 86400) if days > 0 else 0
    results = []
    for proj_dir in sessions_root.iterdir():
        if not proj_dir.is_dir():
            continue
        # Decode project dir name like --Users-jeffreyli-Documents-nixcfg-- -> nixcfg
        raw_name = proj_dir.name.strip("-")
        repo_name = raw_name.split("-")[-1] if raw_name else proj_dir.name
        if repo_filter and repo_filter.lower() not in repo_name.lower():
            continue
        for jf in proj_dir.glob("*.jsonl"):
            try:
                st = jf.stat()
            except OSError:
                continue
            if cutoff and st.st_mtime < cutoff:
                continue  # Fast mtime skip — never even opens files >30d!
            mins_ago = max(0, int((time.time() - st.st_mtime) / 60))
            title = jf.stem
            # Cheaply read first few lines to extract session name or first user prompt
            try:
                with jf.open("r", errors="ignore") as f:
                    for _ in range(25):
                        line = f.readline()
                        if not line:
                            break
                        if '"role":"user"' in line or '"role": "user"' in line:
                            obj = json.loads(line)
                            msg = obj.get("message", obj)
                            c = msg.get("content", "")
                            if isinstance(c, list):
                                c = " ".join(x.get("text", "") for x in c if isinstance(x, dict))
                            c = re.sub(r"\s+", " ", str(c)).strip()
                            if c and not c.startswith("/"):
                                title = c[:64]
                                break
            except Exception:
                pass
            if mins_ago < 1440:
                bucket = "today"
            elif mins_ago <= 4320:
                bucket = "1-3d"
            elif mins_ago <= 10080:
                bucket = "4-7d"
            elif mins_ago <= 43200:
                bucket = "8-30d"
            else:
                bucket = "1m+"
            results.append({
                "id": jf.stem,
                "repo": repo_name,
                "title": title,
                "mins_ago": mins_ago,
                "bucket": bucket,
                "path": str(jf),
            })
    results.sort(key=lambda r: (r["repo"], r["mins_ago"]))
    return results


def cmd_sessions(args):
    items = scan_sessions(days=args.days, repo_filter=args.repo)
    if args.json:
        print(json.dumps(items, indent=2))
        return
    if not items:
        print(f"No Pi sessions active in last {args.days} days.")
        return
    cur_repo = None
    for it in items:
        if it["repo"] != cur_repo:
            cur_repo = it["repo"]
            print(f"\n=== {cur_repo} ===")
        print(f"  [{it['bucket']:<5}] {it['id'][:12]}  {it['title']}")


# ---------------------------------------------------------------------------
# Manager launcher (`board manager`) & Go Bubbletea TUI (`board tui`)
# ---------------------------------------------------------------------------

BOARD_MANAGER_SKILL = "@boardManagerSkill@"


def cmd_manager(_args):
    session_file = board_path().parent / "manager-session.jsonl"
    cmd = ["pi", "--session", str(session_file), "--name", "Board Manager"]
    if BOARD_MANAGER_SKILL and Path(BOARD_MANAGER_SKILL).exists():
        cmd += ["--append-system-prompt", BOARD_MANAGER_SKILL]
    os.execvp("pi", cmd)


def run_tui(inbox_only: bool = False):
    cmd = ["board-tui", "--inbox"] if inbox_only else ["board-tui"]
    os.execvp("board-tui", cmd)


def main():
    p = argparse.ArgumentParser(prog="board", description="Agent-native Corral Board & Lazy Sessions Map")
    sub = p.add_subparsers(dest="cmd", required=True)

    a = sub.add_parser("add")
    a.add_argument("title")
    a.add_argument("-p", "--priority", default="P1", choices=VALID_PRIOS)
    a.add_argument("--col", default="todo", choices=VALID_COLS)
    a.add_argument("--repo", default="ARRIS")
    a.add_argument("--branch", default="")
    a.add_argument("--worktree", default="")
    a.add_argument("--skill", default="")
    a.add_argument("--waiting", default="")
    a.add_argument("--session", default="")
    a.add_argument("--rex-window", default="")
    a.add_argument("--rex-block", default="")
    a.add_argument("--json", action="store_true")
    a.set_defaults(fn=cmd_add)

    l = sub.add_parser("ls")
    l.add_argument("--all", action="store_true")
    l.add_argument("--json", action="store_true")
    l.set_defaults(fn=cmd_ls)

    m = sub.add_parser("move")
    m.add_argument("id")
    m.add_argument("col", choices=VALID_COLS)
    m.add_argument("--waiting", default=None)
    m.add_argument("--force", action="store_true")
    m.set_defaults(fn=cmd_move)

    pr = sub.add_parser("priority")
    pr.add_argument("id")
    pr.add_argument("priority", choices=VALID_PRIOS)
    pr.set_defaults(fn=cmd_priority)

    rm = sub.add_parser("rm")
    rm.add_argument("id")
    rm.set_defaults(fn=cmd_rm)

    st = sub.add_parser("start")
    st.add_argument("id")
    st.add_argument("--repo-path", default=None)
    st.add_argument("--base", default=None)
    st.add_argument("--force", action="store_true")
    st.set_defaults(fn=cmd_start)

    sl = sub.add_parser("sleep")
    sl.add_argument("id")
    sl.set_defaults(fn=cmd_sleep)

    wk = sub.add_parser("wake")
    wk.add_argument("id")
    wk.set_defaults(fn=cmd_wake)

    fc = sub.add_parser("focus")
    fc.add_argument("id")
    fc.set_defaults(fn=cmd_focus)

    ss = sub.add_parser("sessions")
    ss.add_argument("--days", type=int, default=30)
    ss.add_argument("--repo", default=None)
    ss.add_argument("--json", action="store_true")
    ss.set_defaults(fn=cmd_sessions)

    tu = sub.add_parser("tui")
    tu.add_argument("--inbox", action="store_true")
    tu.set_defaults(fn=lambda a: run_tui(inbox_only=a.inbox))

    mg = sub.add_parser("manager")
    mg.set_defaults(fn=cmd_manager)

    args = p.parse_args()
    args.fn(args)


if __name__ == "__main__":
    main()
