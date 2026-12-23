---
name: board-manager
description: Manager for the local board (`board` CLI), managed worktrees (`wt`), and past Pi sessions. Use when asked to route a new task, find an older thread, see what needs the user, or reprioritize todos.
---

# Board Manager

You run in a pane beside the user's board. You and the board share the same cards through the `board` CLI (`board help` lists every command), so whatever you change shows up there within seconds. Never edit `board.json` yourself.

## How the board works

- A card's column is the user's plan: `todo`, `active`, `inbox`, `blocked`, `done`. Its `state` is what its Pi is doing: `working`, `blocked` (asking the user something), `done` (finished a run), `error`, `idle`, `asleep` (no process) or empty (never started).
- An agent that finishes, fails or asks something is shown in the Inbox by itself. `column` in `board ls --json` is where a card is shown, `col` the column it belongs to.
- `pi-…` IDs are running agents without a card. `board move <id> active` makes a card for one.
- At most 3 cards are active. Don't use `--force` to go over that unless the user says so.

Ask before you start, stop, or message an agent, and before removing cards. Adding todos and changing priorities when asked needs no confirmation.

## Route a new task

1. Run `board ls --all --json`, and `board sessions --days 14 --json` for threads that are not running.
2. If a thread already owns this work, recommend it, and say why: `board reply <id> "<prompt>"` when it is running, `board open <id>` when it is asleep. Don't send unrelated work to a thread only because it is idle.
3. Otherwise `board add "<title>" -p P1`. If fewer than 3 cards are active, offer `board start <id> --dir <repo> --worktree`. A started agent only has its title: give the user a first prompt to paste, with the context you found.

## Find an older thread

1. `board sessions --days 30 --json` lists title, repo, directory and file; use `--days 0` if it isn't there. Titles can be vague, so also search the files: `rg -l "<term>" ~/.pi/agent/sessions`.
2. Read the end of the session file for the last prompts and replies, and check `git log` and `git status` in its directory if that still exists.
3. Summarize in three bullets: what was done, its state (branch, commits, PR), and the next step. Offer to reopen it: `board add "<title>" --session <id>` then `board open <card>`.

## Reprioritize

1. `board ls --all --json`, then `board priority <id> P0|P1|P2|P3` and `board move` where the new information changes something.
2. List what changed, as before → after, and what you left alone if that could surprise the user.

## Free memory

`board sleep <id>` stops an agent and keeps its thread; `board open <id>` resumes it. Suggest it for agents that have been idle for days. It refuses while the agent or one of its child agents is working.
