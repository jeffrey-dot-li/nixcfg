# Child agents: spec (draft for review)

Replaces pi-subagents. A child agent is an ordinary Pi session that a parent
session started and controls. Nothing else is special about it.

## Principles

- **A child is a normal session.** Same wrapper, extensions, AGENTS.md and tool
  rules (60-second Bash with background hand-off, background tasks, reminders).
  Ending a turn means idle, not done; an idle child waits for a background-task
  notice, a message from its parent, or input typed in its tab.
- **The parent owns the lifecycle.** It starts, messages, compacts, re-models
  and stops its children; the children report back with one tool.
- **Minimize blocking.** There are no foreground runs. The parent starts a child
  and keeps working or ends its turn; a child's reply wakes it.
- **Observable.** Every child is visible (a Rex tab where possible) and listed,
  with its state, in its parent.

## Tools

### Parent: `agent`

One tool, with an `action`:

| Action      | Arguments                                                                    | Does                                                                           |
| ----------- | ---------------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| `spawn`     | `task`, optional `name`, `model`, `thinking`, `tools`, `cwd`, `instructions` | Starts a child and gives it `task`; returns its `id`, `name` and where it runs |
| `send`      | `id`, `message`, `mode`: `steer` (default) or `follow_up`                    | Messages a child; an idle child starts a turn                                  |
| `list`      | optional `id`                                                                | Children with state, model, context use, age, last reply, location             |
| `compact`   | `id`, optional `instructions`                                                | Compacts the child's context                                                   |
| `configure` | `id`, `model` and/or `thinking`                                              | Switches the child's model or thinking level                                   |
| `stop`      | `id`                                                                         | Ends the child and closes its tab                                              |

`tools` adjusts the default set: `["+mcp__*", "-bash"]` adds or removes, a list
without signs replaces it.

### Child: `reply_to_parent`

`reply_to_parent({ message, final })`. Each call is delivered to the parent as a
message that wakes it (a steer when busy; queued replies arrive together, since
`steeringMode` is `all`). `final: true` marks the child done: `list` shows it as
finished, and the parent usually stops it. A child that ends its turn without
calling it has reported nothing.

## Default child

- **Model:** `agent-control-plane/oss/deepseek-v4-1-flash-1214`, thinking
  `high`. `spawn` overrides model, thinking, tools and instructions.
- **Tools:** the normal session's tools, minus `pi_messenger` (no board), MCP
  tools (`mcp`, `mcp__*`), `agent` (no grandchildren), and `ask_user_question`
  (ask the parent instead). `spawn`'s `tools` can grant any of them back.
- **Instructions:** the usual AGENTS.md, plus a short note: who the parent is,
  that `reply_to_parent` is the only way to report, and to finish with
  `final: true`.
- **Session:** saved like any session (resumable with `pi --session`), named
  after the child (`/name`), tagged with its parent's session id.

## Where children run

1. **Rex tab** when a Rex server is reachable: in the parent's own Rex session
   if the parent runs in Rex (`REX_BLOCK`), else in a Rex session named
   `agents: <project folder>`. Opened without focus
   (`rex window new <name> --focus=false -- pi …`). The tab title shows the name
   and state (`worker-auth · busy`). You can watch or type at any time.
2. **Headless** otherwise (e.g. the Coder workspace): `pi --mode rpc`, kept
   alive by the parent's extension. Watch through `/agents` and the saved
   transcript.

Both run the same child extension and the same control channel below, so the
parent treats them alike.

## Control channel

Mailbox directories under `~/.local/state/pi/agents/<parent session id>/`:

- `parent/` is the parent's inbox (replies, state changes);
- `<child id>/inbox/` is a child's inbox (task, messages, control commands);
- `<child id>/status.json` is written by the child: state (`starting`, `busy`,
  `idle`, `finished`, `stopped`), model, thinking, context use, tokens, last
  reply, Rex block id or pid, heartbeat time.

Messages are written atomically (temporary file, then rename) and picked up by a
directory watcher plus a rescan every few seconds, so a missed event only delays
delivery. Addresses are session ids, never names, so renames cannot break
delivery.

## Lifecycle

- **Spawn:** create the mailbox, start the child, deliver `task` as its first
  prompt once it reports `idle`.
- **Parent reload or resume** (VS Code reload, `/resume`): the parent's
  extension finds its children by session id and reconnects; the children keep
  running. (Headless children survive only if their process does; see open
  questions.)
- **Parent quits:** it stops all its children.
- **Child stops** (`stop`, or the child's tab is closed): its status becomes
  `stopped` and the parent is told once.
- **Orphans** (parent crashed and never came back): a child whose parent's
  heartbeat is stale for 30 minutes stops itself.

## Observability

- **Footer:** `agents 3 · 2 busy · 1 idle` while a session has children.
- **`/agents`:** a picker of children (state, model, context, age, last reply);
  choosing one offers: show in Rex, send a message, compact, stop.
- **`agent({ action: "list" })`:** the same for the model.
- **Replies in the transcript** are styled like incoming board messages:
  `⇠ worker-auth` (and `final` when it is), with a Markdown body.

## Removed

- pi-subagents: the package, `subagents.*` settings, its patches (including
  Rex's five and the check-in throttle), fleet TUI, workflows, chains, missions,
  watchdog, acceptance gates, check-ins and foreground runs.
- Agent profiles: `agents/*.md` and the `subagents.agentOverrides` model tiers.
  The three local profiles (`pr-manager`, `pr-shepherd`, `monitor`) became
  skills under `skills/`, which a parent tells a child to load.
- Child special cases in nixcfg: the plain-Bash branch in
  `expand-bash-command.ts`, the "Running as a subagent" note in
  `load-universal-agents.ts`, and the `PI_SUBAGENT_CHILD` checks (replaced by
  the new child marker, `PI_AGENT_PARENT`).

## Rollout

1. Build the extension next to pi-subagents (different tool names, so both
   load), with unit tests for the mailbox and lifecycle.
2. Live tests: a Rex-tab child and a headless child that start a background
   task, idle, get the notice, reply interim and final; parent reload while a
   child runs; parent quit stops children.
3. Remove pi-subagents and the items above (done).

## Open questions

- **Headless children across parent reloads.** An RPC child dies with the
  process holding its stdin. Either accept that (headless children end on a VS
  Code reload) or keep them under tmux like background tasks so they survive.
- **`monitor` and `pr-shepherd`.** Both are removed with the other profiles;
  their prompts could live on as `instructions` text the parent passes, or as
  skills.
- **Nesting.** Off by default (no `agent` tool in children); grantable per
  spawn.
