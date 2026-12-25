# Pi

`default.nix` packages the upstream standalone Pi release and the default
third-party Pi packages. Packages are pinned to immutable Git revisions or npm
release archives. Pi supplies their SDK peer dependencies, while Nix installs
only required runtime files. Dependency lifecycle scripts are disabled.

## MCP schema compatibility

The Nix build patches `pi-mcp-adapter` to register Google's `google-duration`
format (protobuf duration strings such as `1.250s`) in both its draft-07 and
2020-12 validators. This removes the repeated unknown-format warning from
`agent-fabric`'s Google Cloud Logging tool without disabling format validation.
The patch is `patches/pi-mcp-google-duration.patch`; regression tests run with
Node 24 using `node tests/google-duration.mjs <patched-adapter-store-path>`.

## Managed packages

The current Nix-managed Pi packages are:

- local `pi-managed-resources` extensions and skills
- `commontraces` CLI (on Pi's `PATH`, see below)
- upstream `pi-commontraces` package (extension + skill, off by default, see
  below)
- `pi-background-task`
- `pi-web-access`
- `pi-mcp-adapter` (with a managed `playwright` server, see below)
- `pi-cc-extensions`
- `@juicesharp/rpiv-ask-user-question`
- `@juicesharp/rpiv-todo` (patched; adds `/reset-todo`, see below)

### Prompt-cache stability

A request reuses the provider's cached prefix only when everything before its
new messages is unchanged: system prompt, tool declarations, and earlier
messages. On the models here (custom `models.json` entries without
`supportsMidConvo*` compat flags, and the OpenAI Responses API, which has no
mid-conversation tool additions), any change to the active tool set re-sends the
whole conversation uncached. So the declared tool set is fixed when a session
starts, and anything optional goes through a fixed dispatcher (`mcp`,
`codemode`):

- The Nix-managed prompt text (`load-universal-agents.ts`,
  `load-local-agents.ts`, the child-agent note) goes into named
  `systemPromptOptions.sections`; returning a whole `systemPrompt` would replace
  the prompt on every run.
- pi-mcp-adapter runs with `settings.namespaceProxyTools: false`: its per-server
  `mcp__<server>` tools come and go as servers connect, fail, or re-authenticate
  (a failed `/mcp-adapter reconnect` removed one and cost a full re-send).
  `patches/pi-mcp-no-server-list.patch` also keeps server names out of the `mcp`
  tool's description (it says to call `mcp({ })`, which lists them), so
  installing, enabling, or disabling a server leaves it unchanged.
- pi-web-access runs with `"toolActivation": "eager"` in
  `<agent dir>/web-search.json` (set only when unset): the web tools are
  declared from the first request instead of being added by `web_enable`.
- `tool_search` stays off.

`extensions/cache-watch.ts` checks this. After each response it compares the
request with the previous one and warns when the earlier request is not an
unchanged prefix, naming the cause (`tools changed (+web_search)`,
`system
prompt changed`, `message 12 of 40 rewritten`, `model changed`) with the
cached tokens read. It also warns when nothing changed locally but the provider
read far less than the previous prompt from its cache (an expired entry).
`/compact` resets it silently; side requests (permission judge, cache warming)
are not counted. Events go to `~/.local/state/pi/cache-breaks.jsonl`.

Codemode is on by default (`defaultTools: ["+codemode"]`, set only when
`settings.json` has no `defaultTools`): the model can write a JavaScript script
that calls tools (`tools.bash(...)`, `tools.read(...)`, MCP tools) in parallel
and returns only what it needs. Calls from a script pass the same `tool_call`
handlers as the model's own, so pi-ask-permission gates each one (tested: manual
mode with no UI blocks a mutating `bash` inside an allowed script). They also
skip the 60-second background hand-off in `expand-bash-command.ts` (a call id
containing `/` comes from another tool): the script gets the command's real
result, bounded by its `timeout_ms`.

`pi-background-task` provides tmux-backed, non-blocking background terminals.
Agents use `task_start`, `task_status`, `task_logs`, `task_send`, `task_wait`,
and `task_kill`; `/bg-tasks` opens the live task dashboard. Output is captured
to durable, byte-pageable logs, completion notifications wake Pi by default, and
task visibility follows the current session tree across reload, resume, and fork
operations. A real Pi quit cancels jobs owned by that runtime. Runtime files are
kept outside project trees under
`${XDG_STATE_HOME:-~/.local/state}/pi/background-tasks/projects/<cwd-hash>/`, so
repositories do not need package-specific ignore rules. Set
`PI_BACKGROUND_TASK_STATE_DIR` to override the global state root.

The Nix package carries a small UX patch. Agent-launched jobs require a short
human-readable `name` in addition to the command. Dashboard rows display
`name — command`, and `x` stops the selected running task. Enter expands live
output, `r` refreshes, and Escape or `q` closes the dashboard. The wrapper adds
`tmux` and Node to Pi's `PATH` and directs the detached runner to Nix's Node
binary (the standalone Pi executable cannot act as a Node interpreter). Users do
not need to manage tmux sessions manually.

### Terminal inheritance

Background tasks start from the terminal Pi was launched in:

- **Working directory.** `task_start` runs in Pi's current directory unless
  `cwd` is given; a relative `cwd` is resolved against Pi's directory. A missing
  or unreadable directory is rejected before anything starts.
- **Environment.** Tasks receive Pi's full environment (`PROBE=1 pi` is visible
  as `$PROBE` in every task).
- **`PATH` order.** `pi-background-task` runs the command through the user's
  login shell (`$SHELL -lc`), and a login shell rebuilds `PATH` from the
  profile. That can bury entries that were first in the launching terminal, such
  as an activated virtualenv, a direnv or `nix shell` environment, or a
  version-manager shim, so a task could resolve `python` or `node` differently
  than Pi's shell. `patches/pi-background-task-inherit-path.patch` records Pi's
  `PATH` at task start and puts it back in front once the profile has run.
  Entries the profile adds after Pi's own stay available. This works for fish,
  bash and zsh, and for paths containing spaces or quotes.
- **Crash on `task_kill`.** Task files are written atomically through a temp
  file named `<file>.<pid>.<ms>.tmp`, opened exclusively. Cancelling a task
  updates its `meta.json` twice (from `terminate()` and from the completion
  notifier); when both land in the same millisecond, the second open failed with
  `EEXIST`, an unhandled rejection from the notifier's timer, and Bun ended Pi.
  It needs a busy event loop to line the two up, which a project with thousands
  of old tasks provides. `patches/pi-background-task-unique-temp.patch` adds a
  random suffix to the temp name, and the timer-driven flush and status update
  catch their errors. Test:
  `node tests/background-task-temp.mjs <pi-background-task path>` (fails with
  `EEXIST` without the patch).
- **Slow startup in busy projects.** Task records are kept per project, one
  directory per Pi process, and nothing removes them, so a project collects
  every task every earlier Pi ran (ARRIS had 4,673 in 330 directories). Each
  `list("session")` (three at startup, one per task change) read all of them,
  looking each up by scanning every directory again, then kept the few on the
  current session branch: 3.5 s of blocking file checks alone.
  `patches/pi-background-task-branch-list.patch` looks up only the task ids the
  branch refers to (from its `task_start` and backgrounded `bash` results) plus
  the ones this process started, and reads each found task without searching
  again. History stays on disk, so `/bg-tasks all` still lists it; records from
  before branch metadata that the branch does not name are no longer shown.
  Test: `node tests/background-task-list.mjs <pi-background-task path>` (about
  20 ms for a 4,003-task project).

Tasks also see `PATH` as of the moment they start, not as of Pi's launch, so a
later `cd`/`direnv` change in the launching terminal does not apply to a running
Pi. Restart Pi from the environment you want. Tasks started by an older Pi build
keep the `PATH` they were started with.

`python3 tests/task-inherit-path.py <patched-package> <pi-binary>` starts real
tasks under fish, bash and zsh and checks `PATH` order and working directory; it
makes no model calls. Pass the unwrapped binary
(`<pi-unwrapped>/libexec/pi/pi`): the wrapper prepends tmux and node to `PATH`,
so the marker would not come first.

### Background task reminders

The additional `pi-background-task-reminders.patch` and
`background-task/reminders.js` add a `task_reminder` tool. Schedule a one-shot
check-in without a blocking tool call:

```json
{
  "taskId": "bg_...",
  "afterSeconds": 300,
  "message": "Expected to finish in five minutes; check progress and inspect logs",
  "cancelOnCompletion": true
}
```

For example, start a task with `timeoutSeconds: 600`, schedule this reminder,
then yield. Five minutes later it sends a visible follow-up message that
triggers an agent turn when idle, or queues after the active turn. It does not
modify, kill, restart, send input to, or change the task's timeout. The agent
receiving it retains its usual autonomy and tools.

`action` defaults to `schedule`; `action: "list"` lists pending reminders and
`action: "cancel", reminderId: "rem_..."` cancels only an alarm. `/bg-reminders`
shows pending reminders. Delays are integer seconds (1 through 604800), with at
most 100 pending reminders on the active branch. Scheduling checks that the task
is visible on the current branch and owned by the current Pi instance.

The default `cancelOnCompletion: true` cancels an alarm for any terminal task
status, including failure/cancellation/timeout. Set it to false to request a
check-in even if the task has finished. Normal completion notifications are
independent; keep them enabled.

Reminder state is stored as custom entries in the Pi session, not in task
metadata. Reload/resume preserves deadlines; timers are disposed on session
shutdown and replayed on startup and tree navigation. Reminders on inactive
branches/sessions are deferred until that same branch/session is active again;
overdue reminders then fire (or cancel if the task finished). Forks/new sessions
do not inherit the original session's alarms. Pi must be running to deliver
notifications: this is not a system scheduler or a guarantee that the model will
respond at the exact deadline. No per-reminder polling loop is used.

Tests: `node tests/task-reminders.mjs [background-task-store-path]` exercises
one-shot delivery, completion/manual cancellation, persistence/replay, session
and branch isolation, stale callbacks, validation, and notification retries.
`python3 tests/task-reminders-runtime.py <background-task-store-path> <pi-binary>`
checks the installed tool with real tmux jobs, responsive RPC requests, reload,
and persisted session entries. It captures notifications instead of making model
requests. The patch also guards existing status/completion callbacks against
using a stale extension context after reload.

The Pi configuration directory must remain writable because it also contains
authentication, sessions, model configuration, and user preferences. The wrapper
therefore does not replace `~/.pi/agent/settings.json` with an immutable Nix
store file. Before Pi starts, it instead merges the managed package store paths
into the existing `packages` array. It preserves unrelated settings and
packages, and replaces stale Nix paths or `npm:` entries for the packages
managed here. `PI_CODING_AGENT_DIR` is respected when it overrides the default
configuration directory.

The wrapper similarly merges the following shortcuts into writable
`keybindings.json`, preserving unrelated custom bindings:

- `Enter`: submit normally while idle; while the agent is busy, recognized
  commands execute immediately and all model-bound input (ordinary prompts,
  skills, and prompt templates) is rerouted to the follow-up queue
- `Ctrl+Enter`, `Shift+Enter`, or `Ctrl+J`: insert a newline
- `Option+Enter`: queue a steering message while the agent is busy, delivered
  after the current assistant turn finishes its tool calls
- `Ctrl+Q` or `Option+Up`: restore queued messages to the editor
- `Ctrl+Shift+X`: Pi's built-in copy (`app.message.copy`: the selected message
  in `/tree`, the sign-in URL on OAuth screens) and the scoped-model picker's
  "clear all", moved off `Ctrl+X` for the clipboard extension below
- `Escape`: Pi's existing immediate interrupt binding; it also restores queued
  messages to the editor
- `Ctrl+Shift+Up` / `Ctrl+Shift+Down`: jump to the previous / next marked
  message in fullscreen transcript mode. Pi's plain `Ctrl+Up`/`Ctrl+Down`
  defaults are dropped because macOS reserves them for Mission Control. Arrow
  keys arrive as standard escape sequences, so unlike Option+letter chords
  (which macOS turns into symbols such as `Ô`) they need no terminal remapping

`Ctrl+Q` is provided because integrated terminals may intercept or incorrectly
encode `Option+Up` before Pi receives it.

The wrapper also merges `bash` into `excludeRenderers` in writable
`pi-cc-extensions.json`. This keeps `pi-cc-extensions` from replacing Bash's
renderer, so the managed `expand-bash-command.ts` renderer owns the complete
command display. A single `Ctrl+O` then expands the full command and output
instead of opening pi-cc's separately truncated Input/Output preview, whose
second-level expansion is mouse-only in fullscreen mode.

The same Bash override caps foreground execution at **60 seconds**, and moves
calls that outlive it to the background instead of killing them
(`extensions/bash-background.ts`):

- **No `timeout`** (or a non-finite / non-positive one): the command runs like
  Pi's own Bash (same shell, detached process group, piped output, no terminal),
  and its output is also appended to a private temp file. If it is still running
  at 60 seconds it is handed to pi-background-task: the tool call returns the
  output so far plus "moved to background task `bg_…`", the process keeps
  running as Pi's child, and the task tracks it with completion notifications
  on. The result carries `details.backgroundTaskId`, which makes the task
  visible on that session branch like a `task_start` result.
- **Explicit `timeout`**: clamped to 60 seconds and killed at that time, as
  before. A timeout reports potential partial changes and directs the agent to
  inspect before retrying; nothing is restarted automatically.
- **Without pi-background-task** (e.g. `--no-extensions`) or if the hand-off
  fails, the call is killed at 60 seconds.

No reparenting is involved: `patches/pi-background-task-adopt.patch` adds
`TaskRegistry.adopt()` (reached through a `Symbol.for("pi-background-task.api")`
global, keyed by Pi session). The task's tmux pane runs `adopted-runner.js`,
which replays the temp file into the pane (so `task_logs` has the complete
stream, including the part already returned), and turns the exit status the Bash
backend writes on exit into the task result. `task_kill` signals the command's
process group directly (SIGINT, then SIGKILL). Differences from a `task_start`
task: no `task_send` (the command has no terminal), and if Pi crashes the task
ends as failed without an exit code. Like other tasks, it is stopped when Pi
quits.

The renderer shows `(timeout Ns)` for explicit timeouts and
`(background after 60s)` otherwise. Tool guidance and shared rules still prefer
`task_start` for work known to be long-running, followed by checking task
status/logs after completion. Shared rules specify a launch-then-yield workflow:
keep completion notifications on, do not immediately call `task_wait` or poll,
and finish the turn when no independent work remains. The completion
notification resumes the conversation. Blocking waits are reserved for explicit
user requests. This interaction policy is instructional; `task_wait` remains
available.

Shared rules and tool guidance also prohibit starting background/detached
processes via foreground Bash, even if the launch takes less than a minute: no
trailing `&`, `nohup`, `disown`, `setsid`, ad-hoc tmux/screen sessions, or
daemon/detach flags. Dev servers, port-forwards, tunnels, and watchers belong in
named `task_start` jobs. Run the actual service in the foreground inside the job
(e.g. `npm run dev`, not `nohup npm run dev &`), so its lifetime remains
tracked. Retain its task ID, stop it with `task_kill` when no longer needed, and
confirm terminal status. Session switches/reloads do not stop these jobs. This
is instruction-level policy, not shell syntax filtering or a guarantee against
programs that daemonize or otherwise escape process tracking.

This cap applies to the model-facing `bash` tool while the managed extension is
loaded, not user `!`/`!!` commands, other tools, or background tasks.
`PI_BASH_BACKGROUND_AFTER_SECONDS` lowers the threshold (for testing). Disabling
or replacing the extension bypasses it; this is a harness policy, not a security
sandbox. Process termination is initiated at the timeout; OS scheduling and
cleanup can make the tool's final result arrive slightly later.

Tests:

- `node tests/bash-timeout.mjs`: timeout clamping, delegation, renderer, and the
  wrapper's hand-off/fallback/explicit-timeout paths with a real process.
- `node tests/bash-background.mjs`: the backgrounding backend against real
  processes (fast commands, hand-off with full output and exit status, kill on
  explicit timeout, fallback, abort, exit during the hand-off).
- `node tests/background-task-adopt.mjs <patched pi-background-task path>`: a
  real registry and tmux adopting a process (logs, exit status, cleanup,
  `task_kill` stopping the group, branch visibility).
- For a real process-termination check, load `tests/bash-timeout-runtime.ts`
  explicitly using `pi --no-extensions -e <absolute-fixture-path>`, then run
  `/test-bash-timeout`. Without pi-background-task loaded it exercises the
  kill-at-60-seconds fallback; it takes about one minute and makes no model
  requests.

The managed `queue-input-follow-up.ts` extension swaps Pi's two busy-input
routes: ordinary Enter submissions become follow-ups, while the explicit
Option+Enter action becomes steering. Built-in and extension commands are
dispatched before the input event, so they remain immediate; ordinary prompts,
skills, and prompt templates wait until the active task settles unless sent with
Option+Enter.

## Playwright MCP (browser automation)

Agents can drive a real browser themselves, so they do not need manual
screenshots to iterate on a website. The wrapper adds a `playwright` entry to
pi-mcp-adapter's global file (`<Pi agent dir>/mcp-adapter.json`) on every
launch, pointing at a Nix-built `playwright-mcp` (`playwright-mcp.nix`, from
nixpkgs, version-matched to its browsers). **It is switched off by default**
(see below). Agents reach it through the `mcp` tool:
`mcp({ connect: "playwright" })` starts the server (a listing alone does not
connect it after a fresh `/mcp-adapter enable` and `/reload`), and
`mcp({ server: "playwright" })` then lists the 23 tools. The adapter prefixes
them with the server name (`playwright_browser_navigate`,
`playwright_browser_snapshot`, `playwright_browser_click`,
`playwright_browser_type`, `playwright_browser_take_screenshot`,
`playwright_browser_console_messages`, `playwright_browser_network_requests`,
`playwright_browser_evaluate`, ...); the bare `browser_*` name only works when
`server: "playwright"` is passed as well. The shared `AGENTS.md` tells them when
and how to use it.

What an agent gets that a screenshot does not: an accessibility snapshot as text
with element refs it can click or type into, console messages, failed network
requests, and viewport control. A screenshot is still available and is returned
inline to models that accept images.

Defaults and why:

- **Off until you enable it.** The entry ships with `"disabled": true`, so
  agents are not offered the tools and nothing starts. It stays visible in
  `/mcp`. To turn it on for the current project, run
  `/mcp-adapter enable playwright` (or toggle it in the `/mcp` panel with
  `ctrl+d` and save), then `/reload`. That writes `"disabled": false` for
  `playwright` to the project's `.pi/mcp-adapter.json`, so the choice is per
  project and survives restarts. Because that project file changes the server,
  the adapter asks once per project before the first connection (the prompt
  defaults to "Don't allow"; approve it). Unattended sessions can pass
  `--mcp-project-servers allow`; `/mcp-adapter disable playwright` and `/reload`
  turns it off and stops the browser. The `.pi/` directory is not git-ignored by
  default. To enable it everywhere, set `"disabled": false` on the `playwright`
  entry in `<Pi agent dir>/mcp-adapter.json`; the launch-time merge only adds
  `disabled: true` when the key is absent, so deleting the key turns it back
  off. The browser files are installed with Pi either way (about 600 MB);
  disabling only stops it being offered or started.
- **Chromium only, headless.** No Firefox or WebKit, which keeps the closure at
  about 630 MB instead of 1.4 GB, and no browser window, so it works on VMs
  without a display and does not take focus on macOS. Set
  `PLAYWRIGHT_MCP_HEADLESS=0` in the environment Pi starts from to watch it.
- **Throwaway profile.** The browser starts with an in-memory profile: no saved
  logins, cookies or history, and nothing carries between sessions. For a
  persistent profile, set `PLAYWRIGHT_MCP_USER_DATA_DIR`.
- **Output outside the project.** Screenshots and saved snapshots go to
  `${XDG_STATE_HOME:-~/.local/state}/pi/playwright-mcp` rather than
  `.playwright-mcp/` in the repository (Playwright's default), and old files are
  evicted past 256 MiB. Override with `PLAYWRIGHT_MCP_OUTPUT_DIR` and
  `PLAYWRIGHT_MCP_OUTPUT_MAX_SIZE`.
- **Lazy, with an idle timeout.** The browser starts on first use and the
  adapter closes the server, and with it the browser, after ten idle minutes
  (`idleTimeout`). The next call starts a fresh page. Quitting Pi also stops it.
- **Proxy tool, not 23 extra tools.** Direct tools would add their schemas to
  every session's prompt. To make some direct, toggle them in `/mcp`; the
  adapter stores that as `directTools` on the `playwright` entry, which the
  launch-time merge preserves.

The merge resets `command`, `lifecycle` and `idleTimeout` on the managed entry
so the store path stays current, and sets `disabled: true` only when that key is
absent. Everything else in the file is kept: other servers, `settings`, and
extra keys on `playwright` such as `directTools`. To change a managed key for
one project, override it in that project's `.pi/mcp-adapter.json`, which takes
precedence.

Why `mcp-adapter.json` and not Pi's `mcp.json`: since Pi 0.99 the adapter also
reads `<Pi agent dir>/mcp.json`, but translates it from Pi's schema, where a
server is switched off with `enabled: false` and `disabled`, `lifecycle` and
`idleTimeout` do not exist, so those keys were silently dropped and the server
was always on. Older wrappers wrote the entry to `mcp.json`; the launch-time
merge moves it to `mcp-adapter.json`, keeping user keys such as `disabled` and
`directTools`, and leaves the other servers in `mcp.json` alone. Any
`PLAYWRIGHT_MCP_*` variable in Pi's environment reaches the server.

Security: the browser can reach anything the machine can, including localhost
and private networks, and `browser_evaluate` and `browser_run_code_unsafe` run
arbitrary code. Page content is untrusted input and a prompt-injection route,
which the shared rules tell agents to treat accordingly. Playwright's
`--allowed-origins` and `--blocked-origins` are not a security boundary.
`file://` URLs and paths outside the workspace are blocked by default. The
server is skipped on platforms where nixpkgs does not provide `playwright-mcp`.

Tests (no model calls):

- `python3 tests/playwright-mcp.py <playwright-mcp binary> --expect-clean-cwd`
  drives the server over stdio against a local page and checks headless mode,
  output location, and that no browser outlives the server.
- `python3 tests/playwright-mcp-pi.py <pi wrapper>` runs the same flow through
  Pi's MCP adapter with a throwaway config. It checks the `mcp-adapter.json`
  merge and the move out of a legacy `mcp.json`, that it is off by default and
  starts nothing, that `/mcp-adapter enable` plus reload turns it on for a
  project, and that `/mcp-adapter disable` plus reload stops the browser.

Both were run on aarch64-darwin. The Linux builds come from the same nixpkgs
expressions but have not been run here.

## Parallel tool calls

Pi runs sibling tool calls from one assistant message concurrently by default
(see "tool_call" in Pi's `docs/extensions.md`). Calls start in message order but
finish in any order, so a `bash` call issued alongside a `write` or `edit` can
run before the file exists. The only built-in ordering is a per-file queue:
`write` and `edit` calls to the _same_ path are serialized with each other.
`read`, `bash`, and other tools do not wait on that queue. Results are still
shown and returned to the model in message order, which can make it look as
though calls ran sequentially.

The shared `AGENTS.md` and the managed Bash tool guidance tell agents to make
dependent calls in a later message (or combine them into one `bash` command),
use parallel calls only for independent work, and treat a missing file or stale
read from a sibling call as a likely ordering artifact. This is
instruction-level guidance; Pi's parallel execution is unchanged.

## Layered instructions

Edit `packages/wrapper-manager/pi/AGENTS.md` in nixcfg for defaults shared by
all Nix-managed Pi installations. The managed `load-universal-agents.ts`
extension reads the packaged file at session startup (including reload and
resume) and prepends it to the existing system prompt before each agent run. It
resolves the file relative to the installed extension, not the cwd or home
directory. Empty files contribute nothing, and no model call is triggered.

Pi still loads the machine's writable `~/.pi/agent/AGENTS.md` (or the equivalent
under `PI_CODING_AGENT_DIR`) and project context files normally. Neither is
replaced or symlinked. The universal rules explicitly allow machine/project
rules to specialize or override them. Put only shared defaults in the packaged
file; machine-specific settings and secrets belong outside nixcfg/the store.
After editing the shared file, rebuild and launch the updated Pi wrapper; an
already-running process needs `/reload` to pick up the updated package paths.

The managed `load-local-agents.ts` extension searches upward from Pi's working
directory for the Git root and appends a non-empty root `agents.local.md` or
`AGENTS.local.md` to the system prompt on every agent turn. These private local
instructions layer after Pi's standard `AGENTS.md` context, work when Pi starts
from a repository subdirectory, and are globally ignored by the managed Git
configuration.

The footer is drawn by pi-cc-extensions (`enableCustomFooter`), laid out for
half-width VS Code panes in `managedCcFooter`, which is written to
`<Pi agent dir>/pi-cc-extensions.json` on every launch. It has two lines, with
the most important chips first because lines truncate from the right:

```
Claude Opus 5.5 ◔ medium · 64%/1.0M · cache 99% · $0.12
nixcfg · main · 1 bg task · MCP 0/1 · Pi Workflow · 535 msgs
```

`patches/pi-cc-extensions-compact-footer.patch` shows the model's display name
instead of `provider/id`, the context percentage without a bar gauge, and the
Git branch without `[status](+add −del)`, and drops the session name from the
cwd chip (the `session-info` chip shows it). Nerd Font icons and the token-rate
chip are off. Plugin chips are `setStatus` keys (`pi-background-task`, `mcp`,
`session-info`); unlisted ones are appended to line 2. pi-mcp-adapter's
`mcpFooterStatus` defaults to `compact` (`MCP <connected>/<enabled>`) in
`mcp-adapter.json` when unset. To change the layout, edit `managedCcFooter`: the
pi-cc config panel's footer changes are reset on the next launch. The earlier
`@smoose/pi-footer` package was removed, because pi-cc-extensions' footer
replaced it; the wrapper drops its leftover `footer` setting.

### Compact transcript view

pi-cc-extensions' `mode` can be `on` (default), `compact` or `off`; switch it in
`/ccstyle` (Style). It is not managed, so the choice persists. In `compact` mode
each turn's tool calls fold into one clickable summary row
(`Ran for 11s,
bash×2, read×1 · click to show more`; Ctrl+O expands every turn),
edits and writes keep their single lines, and while a turn runs the row previews
its current tool or thinking. `patches/pi-cc-extensions-compact-one-line.patch`
makes a finished turn fold to that row alone: upstream keeps the last tool card
under it, and its repaint calls `ctx.ui.requestRender`, which Pi's extension UI
context does not have (the patch requests one through `ctx.ui.setStatus`). It
also drops the separate `│ Ran 1 command, read 1 file` agent-summary line in
compact mode, where the row already shows the counts.

## Neovim beside Pi

In a Rex window with both, `review.ts` adds `/review` (opens the review of this
session's work in Neovim), and `file-links.ts` makes paths such as
`src/store.go:120` in messages clickable. Pi opens clicked links with `open`;
the wrapper puts a stand-in for it first on Pi's `PATH` that hands these links
to `beside open` and passes everything else on. Neovim's half is
`packages/pkgs/nvim/beside.lua`. In a terminal that is not Rex, both are off.

## Library

`library.ts` gives every session the same project knowledge, whatever directory
it starts in. This repository has the machinery only: which library a machine
uses, and what is in it, is private. It is a plain directory,
`~/.local/share/library` (or `PI_LIBRARY`); keeping it in git is optional.

```fish
library init             # an empty one
library init <git-url>   # or fetch yours on a new machine
library status           # what sessions get from it, and what is missing
```

Restart Pi after changing any of these:

- `INDEX.md`: a short overview, added to the system prompt.
- `skills/`: the library's own skills.
- `skills.txt`: skills in other repositories, one skill or folder per line. Only
  what is listed is loaded, besides a repository's own `.agents/skills` when Pi
  starts inside it.

## Agent message board (pi-messenger)

[pi-messenger](https://github.com/nicobailon/pi-messenger) puts the Pi sessions
on a machine on one board: presence (who is online, in which project and branch,
doing what), DMs and broadcasts, file reservations, an activity feed, and the
`/messenger` chat overlay, where you take part too (`@Name msg`, `@all msg`).
Agents use the `pi_messenger` tool. A message to an idle session starts a turn;
a busy one gets it as a steer. Its context arrives as a message, not a
system-prompt change, so the prompt cache is unaffected.

The wrapper seeds `~/.pi/agent/pi-messenger.json` when it is missing (edit it
freely afterwards): every interactive top-level Pi joins on start
(`autoRegister`), Crew does not pop its overlay open, and the per-session send
budget at the default level is 100 instead of 10.
`patches/pi-messenger-archive-and-autojoin.patch` adds two things:

- **A durable archive.** Inbox files are deleted on delivery and the project
  feed keeps only 200-character previews of the last 50 events, so every
  delivered message is also appended in full to
  `~/.pi/agent/messenger/archive/<YYYY-MM>.jsonl` (`id`, `ts`, `from`, `to`,
  `cwd`, `replyTo`, `text`). For example:

  ```sh
  jq -r 'select(.cwd | endswith("/ARRIS")) | "\(.ts) \(.from)→\(.to): \(.text)"' ~/.pi/agent/messenger/archive/*.jsonl
  rg -i 'decision' ~/.pi/agent/messenger/archive/
  ```

- **Agents are named after their session.** An agent joins under its Pi session
  name instead of a random one (`PR review: auth` becomes `PR-review-auth`;
  unusable characters are dropped, at most 40 characters), and naming or
  renaming the session with `/name` renames the agent, inbox included. A clash
  gets pi-messenger's usual suffix (`work2`); an unnamed session keeps a random
  name until it is named; `PI_AGENT_NAME` still pins a fixed name. The rename
  moves the inbox watcher to the new inbox, as pi-messenger's own `rename`
  action does; without that, an idle agent never woke for messages sent to its
  new name.
- **Clearer transcript** (`render.ts`). An incoming message looks like a user
  prompt: the user-message background, a `✉ Sender → you · 2m ago` header and a
  Markdown body, so it is clear a message from outside started the turn. Each
  `pi_messenger` call is one line (`✉ → Rex: Thanks…`, `⚑ reserve src/`,
  `☰ list agents`); expanding (`Ctrl+O`) shows the whole message and result,
  and a failed call shows its error on a second line. The wrapper adds
  `pi_messenger` to pi-cc-extensions' `excludeRenderers` so this rendering is
  used instead of its tool card.
- **No lost half-written messages.** Messages are written to a temporary file
  and renamed into the inbox, and an inbox file that does not parse yet is
  retried for 5 seconds instead of deleted. Test:
  `node --experimental-strip-types tests/messenger-rename-wake.mjs <pi-messenger path>`.
- **No auto-join for child agents** (`PI_AGENT_PARENT`) **or headless runs**
  (`pi -p`), which would crowd the roster with short-lived peers. They can still
  join with `pi_messenger({ action: "join" })`.

Limits: one machine (the board is files under `~/.pi/agent/messenger`), and no
mailbox for offline agents: a message to an agent that has left fails.

## Child agents

`extensions/child-agents/` (design: `child-agents-spec.md`) replaced
pi-subagents with a simpler model: a child agent is an ordinary Pi session that
a parent session starts and controls. It has the same wrapper, extensions,
AGENTS.md and tool rules (60-second Bash with background hand-off, background
tasks); ending a turn leaves it idle, waiting for a background-task notice, a
message from its parent, or input typed in its tab.

- **Parent:** the `agent` tool (`spawn`, `send`, `list`, `compact`, `configure`,
  `stop`, `resume`), `/agents` (pick a child: show its Rex tab, message,
  compact, stop; or resume a stopped one), and a footer count
  (`agents 2 · 1 busy · 1 done`).
- **Resume:** a stopped child keeps its session. The stop notice, `stop`, `list`
  and `/agents` show its session id;
  `agent({ action: "resume", id,
  message })` relaunches it as
  `pi --session <its file>` with the same id, name, mailbox, model and tools
  (saved in `meta.json` at spawn), and delivers `message` once it has started.
- **Child:** `reply_to_parent({ message, final })`, the only way it reports.
  Each reply reaches the parent as a steer (styled like a prompt,
  `⇠ name update|final`): it wakes an idle parent and reaches a busy one at its
  next tool boundary. `final: true` marks the child done, and the parent then
  stops it. Messages to a child (`agent send`, `/agents`) steer too by default;
  `mode: "follow_up"` waits for the child's current run to end.
- **Defaults:** `agent-control-plane/oss/deepseek-v4-1-flash-1214`, thinking
  `high`; the normal tools minus `pi_messenger`, MCP (`mcp`, `mcp__*`; the
  adapter connects lazily, so its servers never start), `agent` (no
  grandchildren) and `ask_user_question`. `spawn` takes `model`, `thinking`,
  `instructions` (appended to the child's system prompt) and `tools`
  (`["+mcp__*"]` grants, `["-bash"]` removes, plain names replace the set,
  dropping background tasks and the rest; `reply_to_parent` is always kept). The
  tool tells the model to omit `tools` unless the task needs a change.
- **Where:** a Rex tab when a Rex server answers (the parent's Rex session if it
  runs in Rex, else a session `agents: <project>`), opened without focus and
  titled `name · busy|idle|done`; otherwise a detached tmux session
  `pi-agent-<id>` (`tmux attach -t pi-agent-<id>`).
- **Channel:** mailbox files under
  `~/.local/state/pi/agents/<parent session
  id>/` (`parent/` inbox,
  `<child>/inbox/`, `<child>/status.json`, `meta.json`), addressed by ids,
  written atomically, read on directory events and a 3-second rescan.
- **Lifecycle:** a parent reload or resume reattaches to its children; a child
  whose parent's process has been gone for 5 minutes stops itself (a VS Code
  reload ends the process the same way a quit does, so it cannot stop children
  at once).

Tests: `node --experimental-strip-types tests/child-agents.mjs` (mailbox, tool
arguments, names). Roles that used to be pi-subagents profiles are skills a
child loads (see [Skills](#skills-pr-manager-pr-shepherd-monitor)).

## Tool timing

`extensions/tool-timing.ts` tells the model how long slow tool calls took. A
call lasting 5 s or more ends its result with one line such as `[7.2s]`,
`[2m14s]` or `[1h02m]`; faster calls are unchanged, so routine tool use costs no
tokens. Timing starts after earlier `tool_call` handlers (a permission check)
and ends at `tool_result`. Calls made by another tool are left alone, since
their results go to that tool. The footer is stored with the result, so replays
and the prompt cache are unaffected. Test: `node tests/tool-timing.mjs`.

The managed `clipboard-tools.ts` extension copies source text rather than the
rendered screen. Fullscreen mouse selection copies rendered rows, so wrapped
paragraphs arrive with hard line breaks and indentation; Pi ships as a prebuilt
binary, so that path is not patched here. Instead:

- `Ctrl+X` with text in the editor cuts it to the clipboard and clears the
  editor, to set a half-written prompt aside while answering something else;
  paste it back later. With an empty editor it copies the last assistant
  response, like Pi's built-in `Ctrl+X`. Pi reserves the built-in copy key from
  extensions, so `app.message.copy` moves to `Ctrl+Shift+X`.
- `/clip` lists the last response and the last 20 messages, newest first, each
  followed by its fenced code blocks (without the fences), and copies the chosen
  one's source text.

### Manual tool approval

`pi-ask-permission` asks before tool calls: yes, always yes (for a command
prefix, this session/project/everywhere) or deny, with an optional note the
model reads. The wrapper seeds
`<agent dir>/extensions/pi-ask-permission/config.json` when it is missing with
`mode: "auto"` and `workspace.outside: "allow"`, so sessions run without
prompts. To try a model you do not trust, switch the session with
`/perm mode manual` (or Alt+M); reads and read-only bash still run on their own.
`/perm` opens its settings, which then own the file.

Manual mode is supervisor mode: the seeded config enables the package's judge
with DeepSeek V4.1 Flash (`agent-control-plane/oss/deepseek-v4-1-flash-1214`,
through Pi's model registry) for every tool. Each call the agent model makes is
reviewed first; a confident approval runs (the transcript shows
`◈ approved …
97% · risk 0.00`), a confident denial blocks it and tells the
agent, and an unsure answer, timeout (30 s) or error asks you. `auto` sessions
never reach the judge. `/perm judge off` keeps manual approval without the
supervisor, `/perm judge log` lists its decisions, and `/perm judge test` checks
the model.

## Validating Pi toolchain changes

A Nix build proves packaging, but it does not prove that a changed tool chain
works in a live Pi runtime. `/reload` is also insufficient when the change
affects wrapper environment variables, executable lookup, startup hooks, or
extension module state. The current parent process may retain stale state.

This project authorizes one child agent for runtime validation when Pi tools,
extensions, package wiring, or tool schemas change. After `nix build .#pi`,
spawn one child (`agent spawn`, default model) as the test operator. The child
must launch the newly built `./result/bin/pi` as a separate process, exercise
exactly one named capability, and report the result to the parent. Use a
disposable/no-session runtime where practical, and do not let the validation
child edit the implementation under test.

Give the child a narrow acceptance contract containing:

- the single behavior to test and its expected observable result;
- the exact new Pi executable/package path to exercise;
- required setup and cleanup, including terminating spawned processes;
- bounded evidence to return: tool result, completion event, relevant log tail,
  and exit/status information;
- a requirement to report failure honestly rather than infer success from
  registration, type checking, or a successful Nix build.

For asynchronous tools, validate the complete lifecycle: start, live inspection
when relevant, terminal completion, automatic wake-up/delivery, and cleanup. Use
native completion notifications or bounded wait primitives rather than
sleep-and-poll loops. The parent retains acceptance authority, applies any
fixes, and reruns the focused validation in another fresh Pi process. Keep this
test to one child and one capability unless the operator explicitly requests a
broader delegated test matrix.

## Skills: pr-manager, pr-shepherd, monitor

`skills/` ships in `pi-managed-resources`, so every session (parents and
children) lists these skills; a parent tells a child to load one in its task
(`task: "Load the pr-shepherd skill and follow it. ..."`), and a session can be
given one with `/skill:<name>`. They were pi-subagents profiles; the model and
thinking a profile pinned are now chosen at spawn, as each skill says.

- **`pr-manager`** (a top-level session on Claude Opus): takes pull requests
  from other agents, holds them in a "ready to review" list until the operator
  approves them, and gets approved ones merged through one `pr-shepherd` child.
  It counts an approval given by the operator (in a session or on GitHub) or
  relayed by the PR's author agent; anything else it confirms with the operator.
  It routes non-minor review findings and real failures back to each PR's author
  agent, orders PRs that overlap or gate each other, and tells authors and the
  operator about merges and de-queues. It does not review code and does not do
  the mechanical merge work.
- **`pr-shepherd`** (a child on DeepSeek V4.1 Flash, thinking `medium`): the
  last mile for approved PRs: CI, minor review threads, merging main in, arming
  and watching the merge queue. It arms only after both review bots have
  completed on the head with no unresolved threads, disables auto-merge before
  pushing to an armed PR, sends behaviour, design and security findings to its
  parent unresolved, re-queues at most twice and only for catalogued flakes,
  waits in background tasks of at most ten minutes, and always ends with a final
  report (`reply_to_parent`, `final: true`). Its HTTPS fallback runs
  `GIT_CONFIG_GLOBAL=/dev/null git -c 'credential.helper=!gh auth
  git-credential' push https://...`:
  the global gitconfig rewrites every `https://github.com/` URL to SSH, and no
  `-c` option undoes that.
- **`monitor`** (a child on `gpt-6-luna`, thinking `low`): observes exactly one
  already-running task, treats the first consistent snapshot as the baseline,
  suppresses routine progress, and reports the first unexpected condition (or
  terminal completion) to its parent without diagnosis or remediation. Its
  read-only behaviour is a prompt-enforced policy, not a sandbox: it keeps
  `bash` to inspect tmux, processes, logs and Git, and that tool can mutate.
  Spawn it with `tools: ["-edit", "-write"]` to drop the file tools.

## commontraces (opt-in skill, off by default)

`commontraces` shares coding-agent sessions as public-domain traces on
https://commontraces.org. It is **off for every session by default** and is
enabled per session:

- `/commontraces on` — appends `{enabled: true}` to the session branch and
  reloads; the upstream `commontraces` skill is then contributed through
  `resources_discover`, so the model sees it and `/skill:commontraces` works.
- `/commontraces off` — the reverse (`{enabled: false}` and reload).
- `/commontraces status` — says whether it is on for the active branch.
- `/commontraces share` — injects a user message naming the current session file
  and asks the agent to follow the commontraces skill. The message explicitly
  says the command is not approval to upload: the agent must show what it would
  share and wait for your answer before cleaning, uploading or publishing
  anything.
- `/commontraces upload` — cleans the current session and uploads it as a
  **private draft** (`commontraces upload <session file> --yes --json`, never
  `--publish`), after a confirmation dialog when the UI allows one. It reports
  the draft/review URLs, or the CLI's refusal reason; nothing is published.

The choice is a `commontraces` custom entry on the session branch (no entry
means off), so reload, resume, and fork keep it, and a new session starts off.
`/tree` updates the toggle state from the active branch (and warns to run
`/reload` when that branch's setting differs from the already-loaded skill). The
session file comes from `ctx.sessionManager.getSessionFile()`; ephemeral
sessions (`--no-session`) and sessions not yet written to disk are refused.
Nothing runs or uploads on a turn boundary: only these commands (or an agent you
asked to share, following the skill) invoke the CLI.

The CLI and the Pi package come from the same pinned upstream revision:
`packages/pkgs/commontraces/default.nix` packages `commontraces.py` and adds it
to Pi's `PATH` (its wrapper puts `uv` and Python on `PATH` so
`commontraces model install` can create its cache venv); `piCommontraces` in
`default.nix` packages upstream's `package.json`,
`pi/extensions/commontraces.ts` and `pi/skills/commontraces/SKILL.md` as a
store-path Pi package. Upstream keeps the skill out of its package manifest so
the extension can contribute it only after `/commontraces on`. A Nix store copy
is read-only, so the CLI's daily self-update declines to run; update both pinned
revisions together.

The extension's unit and RPC tests live upstream in `pi/tests/`. nixcfg adds an
integration check against the wrapper and its merged settings:

`python3 tests/commontraces-pi.py <pi wrapper>` drives a real RPC-mode Pi with a
throwaway config: `skill:commontraces` is absent at startup while the other
packaged skills remain, `/commontraces on` loads it, and `/commontraces
off`
unloads it.

## MCP OAuth on headless SSH hosts

`pi-mcp-adapter` stores OAuth credentials in the operating system's secure
credential store by default. A headless Linux or SSH session can have a D-Bus
session address without an available or unlocked Secret Service keyring. In that
case, authentication fails with an error similar to:

```text
Failed to read OAuth credentials from the OS secure credential store
```

Use the adapter's externally keyed encrypted-file backend on such hosts. Add
this setting to the existing global MCP configuration, normally
`~/.config/mcp/mcp.json`:

```json
{
  "settings": {
    "oauthCredentialStore": "encrypted-file"
  }
}
```

Generate a separate 32-byte key and restrict its permissions. Do not put this
key in Git, a Nix derivation, or the MCP JSON file:

```sh
mkdir -p ~/.config/pi-mcp-adapter
umask 077
openssl rand -base64 32 > ~/.config/pi-mcp-adapter/oauth-file-key
chmod 600 ~/.config/pi-mcp-adapter/oauth-file-key
```

Export the key before starting Pi. For Fish, create
`~/.config/fish/conf.d/pi-mcp-oauth.fish`:

```fish
set -l key_file "$HOME/.config/pi-mcp-adapter/oauth-file-key"
if test -r "$key_file"
    set -gx PI_MCP_ADAPTER_OAUTH_FILE_KEY (string trim < "$key_file")
end
```

For Bash or another POSIX shell, place the equivalent in the appropriate private
login-shell configuration:

```sh
key_file="$HOME/.config/pi-mcp-adapter/oauth-file-key"
if [ -r "$key_file" ]; then
  export PI_MCP_ADAPTER_OAUTH_FILE_KEY="$(tr -d '\n' < "$key_file")"
fi
```

Start a new shell, or source the new shell fragment, then authenticate:

```text
/mcp-auth <server>
```

When Pi runs over SSH, open the displayed authorization URL in a local browser.
If the final localhost callback page cannot connect, copy its entire URL from
the browser address bar and paste it into the same Pi authentication flow.
Verify the result with `/mcp reconnect <server>` and `/mcp status`.

Encrypted credentials are stored under `~/.pi/agent/mcp-oauth-encrypted/` (or
the selected `PI_CODING_AGENT_DIR`). Back up the key separately if credentials
must survive host migration. Losing or rotating it only requires authenticating
again.

## Updating packages

Do not update managed packages with `pi update --extensions`; their versions are
owned by Nix. To update one:

1. Change its version and pinned commit in `default.nix`.
2. Update the source `hash` and `npmDepsHash` values.
3. Build and verify Pi:

   ```sh
   nix build .#pi
   ./result/bin/pi list
   ```

Use `lib.fakeHash` temporarily for a changed hash and copy the `got:
sha256-...`
value from the failed build.

The package lockfiles include development and host peer dependencies that are
not part of the runtime closure. The package normalization removes those
entries, including unneeded local development links, before Nix computes and
installs the npm dependency set. Keep this normalization when updating the
packages unless the upstream lockfile structure and runtime requirements have
been reviewed.

## Known issues

- [pi-vscode fullscreen footer drawn at the top](pi-vscode-footer-at-top.md):
  seen once after the open-sessions change, went away by itself; what was ruled
  out and how to investigate if it returns.
