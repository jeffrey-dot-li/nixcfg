# Living Design Doc: Code Review, Attention & Agent Workflow

> Status: Brainstorming & Solution Design (living document — updated as we
> iterate) Stack: `nixcfg`, `rex`, `pi`, `nvim`

---

## 1. Goals & Problem Statement

Optimize the daily workflow across `nixcfg`, `rex`, `pi`, and `nvim` to
**efficiently and methodically review code** (own agents + teammates' PRs) while
**protecting human deep focus and judgment** instead of becoming an interrupt
handler for a list of tabs.

### Pain Points Inventory

1. **Split applications:** Coding agents (`pi`) run in Rex, but code review
   still happens in VS Code.
2. **Neovim proficiency gap:** Not yet fluent enough in `nvim` to match VS
   Code's review speed. Goal: close this gap over the holiday break.
3. **Agent worktree chaos:**
   - **Disk pollution:** Worktrees are left behind after tasks finish or PRs
     merge.
   - **No ownership / collisions:** Agents can unknowingly override each other's
     work in the same worktree.
   - **Directory hopping during review:** Reviewing agent code shouldn't require
     constantly `cd`-ing between scattered worktree directories. The main repo
     checkout (e.g., `~/ARRIS` on the VM) should stay **canonical**, with a
     clean way to switch between / inspect agent branches.
4. **Interrupt-driven tab cycling & shallow context switching:**
   - A flat list of agent tabs encourages a reactive loop: spin up an agent →
     cycle to whichever tab finished/asked a question → struggle to reload
     context → fire off a rushed, lower-quality reply → next tab.
   - Goal: balance parallel agentic workstreams with minimizing context
     switching so the _human_ does high-judgment work.
5. **Flat priority & ADHD-hostile notifications:**
   - All agent tabs look equally urgent; seeing a notification badge triggers an
     immediate urge to click and breaks focus on higher-priority work.
   - Priority and work context should be built into the UI itself.
6. **Cold-start disorientation when switching into an agent tab:**
   - Clicking into a tab only shows the bottom of the chat stream (a wall of
     text / solution / question). Often you don't immediately remember _what_
     you were working on or _what you last asked_.
7. **Impulsive dispatch, no WIP cap, and no project-agnostic intake
   ("mailbox"):**
   - Current habit: immediately grab the "most closely related" idle agent
     session and dispatch new ideas right away — polluting unrelated sessions
     and blowing past an optimal WIP limit.
   - Need a prioritized **"mailbox" / intake queue** that complements Linear
     (e.g. ARRIS Linear board `P-IINF-1661`) without replacing it, and works for
     non-Linear projects too (nixcfg, personal, etc.).
8. **Subagents polluting top-level tabs & notifications:**
   - Child agents currently render as regular top-level Rex tabs and fire the
     same completion notifications as primary agents.
   - Need _on-demand observability_ into subagents (to catch stuck/looping
     children when a 5-min task takes 15 min, which parent agents are bad at
     noticing) _without_ top-level tab clutter or notifications.
9. **Agent lifecycle, "hidden context" hoarding, and session retrieval:**
   - Currently 10–20 persistent `pi` sessions stay open on the VM across
     thousands of messages / many compactions (plus role agents like `Manager`,
     `PR-Review`), because domains have expensive "hidden context" (ARRIS
     cluster, CW cluster, internal CLIs, wandb, reading rollouts) and scanning
     open tab names is easier than searching/resuming closed sessions.
   - Blurs "active work" with "warm context cache," bloats the sidebar, and eats
     VM RAM.

### Editor & Review Tradeoffs (New Input)

- **Evaluated `loupe-for-rex`:** It does **not** embed VS Code — it's a
  standalone ~18 MB Go + Wails/WKWebView sibling app with CodeMirror 6 diffing
  that talks back to Rex via `loupe://` URLs (`block=$REX_BLOCK`). Great
  round-trip review-queue pattern, but still a second window outside Rex.
- **Standout in-Rex / Neovim alternatives to `lazygit` (VS Code Git sidebar
  feel):**
  - `scm.nvim` / `gitvim.nvim`: VS Code-shaped left-hand Git view
    (directory-grouped `Staged / Changes`, editable right-hand diff pane).
  - `codediff.nvim` + `review.nvim`: C port of VS Code's actual diff engine
    (live-syncing as agents edit!) + typed batched comments
    (`Note/Suggestion/Issue/Praise`) exported as `file:line` markdown.
  - `critique.nvim`: diff drawn as virtual text over real buffers (keeps
    LSP/Telescope working!), **"since last review" delta**, and
    suggest-by-editing.
  - `hunk` (TUI, endorsed by Mitchell Hashimoto & DHH) / `tuicr` / `Diffnote`
    (Rex floating pane with `g4` "changed since last send" rounds).
  - `Leaf` (Rex pane with Kitty graphics: diff/PR/plan review + visual design
    canvas).
- Previous workflow used `vscode-neovim` (`nvim` motions inside VS Code) + VS
  Code shortcuts (`⌘P`, etc.). Willing to relearn where worthwhile, but want to
  evaluate both paths honestly.
- **What VS Code currently beats `nvim` at (for Jeffrey):** the **left-hand Git
  view** (changed files, staging, diffs). `lazygit` in `nvim` feels hard and
  unintuitive to navigate.
- **What `nvim` beats VS Code at (for Jeffrey):** **Telescope** — far better
  search modes than VS Code's search.
- **Process shift:** Built an interactive **Pinterest Design Board** at
  `http://localhost:4173` surveying 24 real designs from Herdr, Rex plugins, and
  external review/workspace tools before deep prototyping.

### Side / Later (Non-P0)

- **Rex iOS over flaky mobile connections (Uber / train):** Rex over SSH (TCP)
  stalls and reconnects badly when cell towers switch or packets drop.
  Investigate direct Rex protocol / UDP / QUIC transport options later.

---

## 2. Research Findings

### Mitchell Hashimoto (The Peterman Pod, Dec 14, 2026 — `qHrXR1KYVjg`)

- **Reviewability at planning time:** Orchestrator breaks big work into small
  tasks (`T1`…`T100`), prompted for **atomically human-reviewable commits** (~4
  tasks/branch, never an 80k-line PR).
- **Worktrees + Rex dispatch + Review Inbox:** Tasks run in worktrees via Rex;
  finished work lands in a numbered **review inbox** rather than forcing
  directory/tab hunting.
- **Two-stage review:** Human approval (`accept T5`) triggers a second
  **adversarial review agent** before branch/PR creation.
- **Review Spectrum:** Calibrate rigor to _spec clarity + verification strength_
  (skip reading well-verified bindings; read every line of core low-level code).
- **Notification discipline (Feb 2026 interview):** Turns _off_ all agent
  notifications — "I choose when I interrupt the agent. It doesn't get to
  interrupt me."
- **Harness engineering:** Whenever an agent learns a gotcha or makes a mistake,
  encode it into repo docs/skills/scripts so future fresh sessions don't re-pay
  that cost.

### Herdr (`herdr.dev`)

- **Space-per-repo, Tab-per-task**, plus a sorted **Inbox**
  (`needs you → done → working → idle`).
- **Customizable UI via plain files** (`~/.config/herdr-app/` with layouts,
  board view, mods like per-tab elapsed timers).
- **Subagent reporting:** Helper agents report back to their _parent_
  (`<hc from="...">`), not to the user's top-level notification stream.

### Current VM Reality (`jeffrey-cohere-new` Rex snapshot)

- `Arris` session has **21 windows in a single flat list**:
  - 14 are unnamed (`Window c2c8ccf2`, etc.) — zero visible context.
  - 5 are child agents (`pr-shepherd`, `ci-flake-fixer`, `ARRIS-workloads-Vera`,
    `create-path-fixes`, `prod-replay-arm64`) sitting right beside primary
    agents.

### Rex Ecosystem & Native Capabilities

- **Native Rex:** Multiple sessions (`rex session`), cross-session window moves
  (`session.transfer_window`), Lua actions & Command Palette pickers
  (`rex.ui.pick` / `rex.ui.input`), event hooks
  (`rex.on("terminal.program_status_changed", ...)`), OSC 7501 Program Status
  (which our `pi` already emits), and **Lua blocks** in Rex 1.1 preview.
- **Relevant community Rex plugins:**
  - `session-sidebar` (pure Lua 5.1): 5-status triage, pinned tabs, Host/Status
    filters, cross-session moves.
  - `rex/inbox` (Rex 1.1 Lua block): unified inbox for OSC 7501 / notifications
    with per-terminal muting.
  - `Diffnote` / `DiffDeck`: terminal UI for reviewing git diffs & leaving line
    comments in a pane beside an agent.
  - `rex-sidebar`: Ratatui right-hand pane beside `pi` for Git changes, PR
    reviews, subagent progress, scripts.

### Linear Integration (`agent-fabric` MCP)

- ARRIS project (`P-IINF-1661`, team `IINF`) is directly readable and writable
  via `agent-fabric` (`linear_RetrieveEntities`, `linear_CreateIssue`,
  `linear_PostComment` — including PR comments).

---

## 3. Proposed Architecture (5-Layer Blueprint)

### Layer 1: Attention & Rex UI Architecture (solves #4, #5, #6, #8)

1. **Replace the 21-tab flat list with intentional Rex sessions + a soft WIP
   cap:**
   - `Active` — **2–4 high-priority threads max.** Only work you're actively
     driving right now.
   - `Review` — Your canonical `~/ARRIS` Review Desk running `nvim` (plus
     optional diff/PR tools).
   - `Roles` — Persistent catch-all/role agents (`Manager`, `PR-Review`).
   - `Subagents` — **All `child-agents` spawn here**, never in `Active`. Keeps
     them 1 keystroke away for inspection, completely out of your main tab list.
2. **Kill cold-start disorientation (#6) inside `pi`:**
   - **Dropped (Dec 23):** the pinned Goal / Last asked header was not useful in
     practice. Only the automatic window label stayed (`rex-window-label.ts`);
     the board's details panel (`Space`) shows a thread's last exchange.
   - A small `pi` extension (`thread-context.ts`) that:
     - Pins a **compact 2-line header** at the top of every `pi` session:
       `[P1 · branch] Goal: <1-line> | Last prompt: <truncated last user msg>`.
     - Auto-sets the Rex window label (via OSC / `rex window rename`) to
       `[P1] <short-goal>` so `Window c2c8ccf2` never happens again.
3. **Priority-aware, pull-based attention (#5):**
   - Suppress OSC 7501 / desktop notifications for `Subagents` and low-priority
     (`P2`/`P3`) threads.
   - Review/unblock agents on _your_ cadence via a **pull-based Inbox** (`rex`
     picker or `inbox` command sorted by `Priority → Blocked → Done`) rather
     than chasing red dots.
4. **Subagent stuck-detection without babysitting (#8):**
   - Add an automatic elapsed-time / stalled-child watchdog in `child-agents`
     (e.g., if a child runs >10–15 min with no reply, wake the _parent_ agent to
     inspect `rex capture` and report or steer it). You can still flip to the
     `Subagents` session anytime to peek.

### Layer 2: Project-Agnostic "Mailbox" / Intake Queue (solves #7)

- A lightweight, local-first CLI + structured store (e.g. `mb` CLI backed by
  `~/.local/state/mailbox/items.jsonl` or a small git-synced markdown/JSONL
  repo).
- **Zero-friction capture (2 seconds, no context switch):**
  - `mb add "fix flake in X" -p P1 --repo ARRIS` (or via a Rex Command Palette
    shortcut / `pi` command).
  - Completely project-agnostic (no first-party Linear integration; optional
    freeform `--ref` URL/ID at most).
- **WIP-gated pull:**
  - When an `Active` slot opens up, run `mb next` / `mb pick` to promote the
    highest-priority item into a worktree + `pi` session (fresh or resumed).

### Layer 3: Managed Worktrees & Canonical `~/ARRIS` Review Desk (solves #3)

- **Managed `wt` CLI** (used by humans, `pi`, and `child-agents`):
  - Single root: `~/.local/state/worktrees/<repo>/<slug>`.
  - Lease file `.wt-owner.json` (`session_id`, `pid`, `agent_name`, `branch`,
    `priority`, `goal`, `created_at`).
  - Guardrail: agents never edit `~/ARRIS` directly and refuse to enter a
    worktree owned by another live session.
  - `wt gc`: automatically removes worktrees whose owner is dead and whose
    branch is merged/clean (flags dirty orphans for review).
- **Canonical `~/ARRIS` Review Desk:**
  - `review <branch|pr#>` in `~/ARRIS`:
    - Default (zero-checkout): opens
      `nvim -c "DiffviewOpen origin/main...<branch>"` while `~/ARRIS` stays on
      `main`.
    - Deep mode (`review --checkout <branch|pr#>`): runs
      `git checkout --detach <branch>` in `~/ARRIS` (allowed even while the
      agent's worktree still has `<branch>` checked out!) for full LSP
      (`gd`/`gr`/`K`) and running tests, without risking commits onto the
      agent's live branch.
  - `review done`: returns `~/ARRIS` to `main`.

### Layer 4: Methodical Code Review in `nvim` + `Rex` (solves #1, #2)

- **Inside `packages/pkgs/nvim/default.nix`:**
  - Dedicated `<leader>r...` ("review") keymap group wrapping `diffview.nvim`
    (branch diff, commit-by-commit
    `:DiffviewFileHistory --range=origin/main..HEAD`, toggle file panel).
  - **Batched `nvim` → `pi` review comments:** visual-select lines →
    `<leader>rc` appends `path:start-end + note` to a review scratch buffer →
    `<leader>rs` sends the whole formatted review batch to the owning `pi` agent
    (via `rex send` or clipboard) in one turn.
  - **Teammates' GitHub PRs:** add `octo.nvim` (in nixpkgs) for full in-editor
    PR review (threads, line comments, Approve/Request Changes), or pair
    `review pr <num>` with `gh` / browser.
- **Holiday-Break Neovim Ramp-Up:**
  - Phase 1 (Week 1 — Read & Review only): force all code reviews into `nvim`
    inside Rex using only ~12 motions (`Diffview`, `]c`/`[c`, `gd`/`gr`/`K`,
    `Ctrl-o`/`Ctrl-i`, `Space f f`, `Space f g`, `Ctrl-w h/j/k/l`).
  - Phase 2 (Week 2 — Feedback loop): add PR commenting (`octo.nvim`) + batched
    `nvim` → `pi` comments.

### Layer 5: Agent Lifecycle & "Hidden Context" Strategy (solves #9)

Separate **reusable domain knowledge** from **active conversation state**:

1. **Externalize hidden context into Domain Skills / Playbooks (Harness
   Engineering):**
   - Create concise, modular skills/runbooks (e.g. `.pi/skills/arris-cluster/`,
     `cw-cluster/`, `wandb-rollouts/`) so a _fresh_ agent loads
     cluster/CLI/wandb knowledge in 1 cheap read instead of burning 50k tokens
     rediscovering it.
   - Habit: when an agent discovers a new quirk/gotcha, tell it "add that to the
     `<domain>` skill."
2. **Make closing idle tabs safe via a fast Session Picker (`pi-resume`):**
   - A fuzzy picker (fzf / Rex command palette) over `~/.pi/agent/sessions/`
     showing
     `[repo] <goal/title> · <branch> · <last-active> · <first/last prompt>`.
   - You no longer need 15 idle tabs open in Rex (and eating VM RAM) just to
     remember which session knows about X — close them when idle, resume in 2
     seconds if you ever need that exact conversation back.
3. **Clear 3-Archetype Agent Model:**
   - **Task agents** (`Active` session): tied to a mailbox item + dedicated
     worktree; ephemeral (closed & worktree GC'd after merge).
   - **Role agents** (`Roles` session): long-lived `Manager`, `PR-Review`.
   - **Subagents** (`Subagents` session): parent-owned, silent, inspectable on
     demand, watchdog-monitored.

---

## 4. Decisions Made & Hard Constraints

1. **Primary optimization target = Code Review** (explicitly prioritized _above_
   optimizing for writing code).
2. **Core platform = Rex** (not Herdr): chosen for Mitchell Hashimoto's long
   track record in developer tooling, durability, low rug-pull risk, and
   long-term hackability. We steal Herdr's best _ideas_ and build them on Rex.
3. **100% `nixcfg`-packaged & cross-machine:** everything we adopt or build must
   package cleanly in `nixcfg` so it installs identically on Mac (`co-applin`),
   the GCP VM (`jeffrey-cohere-new`), and Coder (`jeffrey-coder`) — no fragile
   `brew`-only or manual macOS-only installers.
4. **Dual-input (Keyboard + Mouse) with a gentle learning curve:**
   - Every action must be doable **keyboard-only** (so speed compounds as muscle
     memory builds),
   - **AND** genuinely comfortable **with a mouse** (clickable files, hunks,
     buttons, visible affordances) so you can ramp up gradually without hitting
     the "bounce off nvim back to VS Code" cliff.
5. **High bar on dependencies (maintainability):**
   - Prefer **durable, well-maintained upstream tools** or **small, self-owned
     code in `nixcfg`** (pure Rex Lua, small `pi` extensions, tiny CLIs) over
     sprawling, fast-churning 1-person beta plugins. Evaluate every external
     dependency carefully before adopting. ("LLMs don't solve maintenance" —
     matklad.)
6. **Editor direction = `nvim` inside Rex, borrowing VS Code's best review/UX
   ergonomics** (not staying in VS Code):
   - Leave VS Code behind; turn `nvim` in Rex into a matklad-style
     **Code-Reading & Review Workbench**.
   - Blend in the specific VS Code features that make review & ramp-up
     comfortable: clickable left-hand Git changed-files tree (replacing
     `lazygit` for review), full mouse support (`mouse=a`), gentle/familiar
     shortcuts where helpful, while keeping `nvim`'s superpowers (Telescope,
     LSP, Split+Go-to-Def, Universal Next/Prev).
7. **No first-party Linear integration in the IDE/UI:** Linear is only used for
   ARRIS at work (never in personal projects). Keep the mailbox/inbox completely
   project-agnostic (an optional freeform link/URL at most, no Linear API
   coupling).
8. **Design Board — KEEP: Attention Inbox** (from Herdr T3 / Command Center): a
   pull-based inbox showing only what needs your attention, with busy/settled
   agents folded out of the way.
9. **Design Board — KEEP: Nested Subagent Tree** (from `agents-plus` /
   `Agent Inbox`): subagents render as compact nested rows directly under their
   parent (with description + status, clickable to peek live output), never as
   top-level tabs.
10. **Design Board — KEEP: Corral-style Board as Main View** (local-first, no
    Linear backend):
    - Combines the Todo/Intake lane (dump new ideas without starting them
      immediately), active/review lanes, and per-card aging clocks into one main
      view.
    - **Explicit guardrail:** keep it dead-simple and local-first — do _not_
      over-engineer or re-implement Linear. Design the minimal data model & UX
      after finishing the board review.
11. **Design Board — KEEP: `rex-sidecar` File Tree + `@path` Injection:**
    toggleable file tree beside an agent pane where selecting a file/path
    injects `@path` directly into the originating agent's prompt (without
    auto-submitting).
12. **Design Board — KEEP: Conductor + Zed Worktree Model:**
    - 1:1 workspace ↔ branch identity (branch name as primary label, managed
      root + owner lease so agents never collide).
    - Worktrees grouped under one project header, auto-archived / GC'd when PR
      merges, optional untracked `.context/` for handoffs.
    - Canonical repo (`~/ARRIS`) stays human-owned; review branches via
      `git checkout --detach` so full LSP + Telescope + tests work without
      colliding with the agent's live worktree. (Details flexible as we
      implement.)
13. **Inbox Design (Herdr T3-style + Pull-Only / Silent Mode):**
    - Side pane showing only what needs attention now (blocked / ready to
      review), with busy (`Working N ›`) and finished (`Settled · Clear N`)
      folded away.
    - **Strict silent / pull-only mode while working or reviewing:** zero push
      notifications or interrupting badges; you only see pending items when you
      deliberately open/toggle the Inbox pane.
    - **Clearing rule (`Agent Inbox`):** items _stay_ in the Inbox until you
      explicitly reply/interact or dismiss them (never cleared by merely
      glancing).
    - **Dual action (`petekp Inbox` + jump):** supports both **inline
      quick-reply** (including clickable option pills for agent questions) _and_
      **click-to-jump** into the full thread (with its pinned Goal + Last Prompt
      banner).
14. **Code Review Workbench — Unified UI (No GitHub Web UI) + Swappable Diff
    Layer:**
    - **One unified review UI** in `nvim` for both own `pi` agents and
      teammates' GitHub PRs (flush batched comments either to the agent's Rex
      pane or to GitHub via `gh` — avoid GitHub's web UI).
    - **Clean separation:** build the durable workflow layer first (canonical
      `~/ARRIS` detached checkout, matklad reading motions, batched comments +
      "since last review" rounds), and keep the **diff viewer UI swappable** on
      top.
    - **Test both Option B (`codediff.nvim` + `review.nvim`) and Option C
      (`critique.nvim`)** against our `diffview.nvim` baseline on real reviews
      to pick the best mechanics.
15. **Agent-Native Board + `board-manager` Agent & Skill:**
    - The Corral board is backed by plain local files + a tiny CLI so both the
      UI and `pi` agents can read/mutate it directly.
    - A dedicated **`board-manager` agent** (with its own polished skill in
      `nixcfg`) lives alongside the board to handle:
      - **Task routing:** _"I have this new task — which active/dormant agent is
        best, or should I spin up a fresh worktree (+ which domain skill)?"_
      - **Memory / archaeology:** _"I worked on X ~3 days ago — find the thread
        and summarize where we left off."_
      - **Dynamic reprioritization:** _"I just learned X — reprioritize my TODO
        lane accordingly."_
16. **Board Columns — Focused 3-Column Default (`Active`, `Inbox`, `Blocked`):**
    - Default visible columns: **`ACTIVE`** (in progress), **`INBOX`** (blocked
      on _me_: agent questions + own agent diffs + teammates' PRs), and
      **`BLOCKED`** (blocked on _someone else_: external team, CI, PR review).
    - **`TODO`** and **`DONE`** are **hidden by default**, toggled together via
      a single **`More / Less` (`M`)** button in the global header (no extra
      sub-bar inside the Board). Capturing (`N`) still drops into `TODO`
      silently while hidden.
    - The right-hand `board-manager` agent is just a normal Rex block beside the
      Board — no custom show/hide hotkey needed; use standard Rex block
      navigation (`⌘⇧←/→` to switch blocks, `⌘↵` to zoom/fullscreen).
17. **Single Unified Component (`Inbox` Column === `Inbox` Side Drawer):**
    - The `Inbox` column on the Board and the pull-only `Inbox` side drawer are
      **literally the exact same UI component** (same cards: agent asks with
      inline option pills / quick-reply + diffs/PRs ready for `~/ARRIS` review,
      same stay-until-dismissed clearing rule, same nested subagents).
    - On the Board it lives as the middle column; when inside a `Thread` or
      `Review Desk`, `Inbox (I)` slides out that exact same component on demand.
18. **Work State ≠ Process State (Nothing Silently Moves to Dormant):**
    - The **Board** (`Active`, `Inbox`, `Blocked`, `Todo`, `Done`) is the
      durable source of truth for _what you are working on_ — never open Rex
      tabs.
    - **As built:** Pi's state is read from Rex and never stored. An agent that
      finishes, fails or asks something is _shown_ in the Inbox until you reply
      to, move or dismiss it; the card keeps its own column. Running agents
      without a card are shown too, marked "no card".
    - **Nothing leaves the Board automatically.** A card only moves to `Done`
      when you finish/archive it (or its PR merges).
    - **"Sleeping / 0 RAM" is purely an underlying process optimization, not a
      separate bucket:** a `Blocked` (or idle) card stays visibly on the Board
      so you never lose the plot, even if its `pi` process is stopped to save VM
      RAM — clicking `Open Thread` transparently runs `pi --session <id>` to
      wake it up.
    - Past finished work is still searchable anytime via `board-manager` ("find
      that thread from 3 days ago") or `D` (Done).
19. **Dedicated `Sessions Map` View (Toggleable Inside the Board Block — Lazy &
    Bounded):**
    - Lives as a toggleable view (`Board` ↔ `Sessions Map`) inside the Corral
      Board block — **not** its own Rex window, keeping the Rex sidebar minimal.
    - **Changed in use (Dec 23):** the 2D grid below left no room for titles and
      hid sessions behind "+N more", so it is now one searchable list grouped by
      the same time ranges, with `←`/`→` to pick a repo.
    - 2D swimlane kanban: **vertical axis = Repo** (`ARRIS`, `nixcfg`, etc.),
      **horizontal columns = how long since last active** (`Active / Today` ·
      `Dormant 1–3 Days` · `Dormant 4–7 Days` · `8–30 Days` · `1 Month+`
      collapsed).
    - **Performance constraint:** constructed **lazily on toggle** (zero
      background indexing cost, like `pi --resume`) and **bounded at 30 days by
      default** using fast `mtime` filtering — sessions older than 1 month
      aren't loaded unless explicitly requested.
20. **Review Desk File Tree (`Changed Tree` ↔ `Full Repo Tree` Toggle):**
    - Default left rail shows **changed files in a hierarchical VS Code-style
      tree view** (collapsible folders).
    - 1-click / 1-key toggle switches to the **full repo file tree** (Neo-tree)
      with **edited files highlighted**, making it effortless to open sibling
      files and read the whole subsystem.
21. **Deep Native Rex Integration (Windows & Multi-Block Workspaces, Not a
    Monolithic TUI):**
    - Build directly on Rex's native **`Session → Window → Block`** primitive
      rather than hiding everything inside one big TUI.
    - **1 Agent Task = 1 Rex Window:**
      - Main block = `pi` in its owned worktree (auto-labelled `[P0] branch`,
        emitting OSC 7501 including native parent/child `id=subagent/<name>`
        status + OSC 7577 resume).
      - Toggleable companion blocks in the _same_ Rex window via Lua hotkeys in
        `init.lua`: **Sidecar file tree (`⌘⇧E`)** injecting `@path` via Rex's
        native `com.superlogical.terminal.write` into the exact `pi` block ID;
        **inline `nvim` split (`⌘⇧G`)** beside `pi`; **pull-only `Inbox` drawer
        (`⌘⇧I`)** toggleable in any window.
    - **Dedicated Native Rex Windows for Global Views:**
      - `Board` window = Corral Board block + **`board-manager` `pi` block
        side-by-side** in one Rex window. Clicking a card calls Rex's native
        `window.focus` (or spawns a Rex window + `pi --session <id>` if sleeping
        at `0 RAM`).
      - `Review Desk` window = `nvim` in canonical `~/ARRIS`.
      - `Subagents` Rex session = separate session for `child-agents` (zero
        top-level tab clutter, still inspectable on demand; nested status
        reported on parent).
    - **Rex API alignment:** Rex `1.0.2` (API rev 32) already provides
      `com.superlogical.terminal.write`, `program_status` (with hierarchical
      `parent/child` IDs!), `program_resume_records`, `rex.ui.pick`,
      `client.tab.mute`, `client.navigate.back`, and `rex.on`. Keep Board/Inbox
      state in a clean CLI/JSON layer so the renderer can adopt Rex 1.1's native
      `rex.block_type` custom Lua blocks cleanly once we upgrade.
22. **Multi-Node Model = Per-Host Board + Manager (No Cross-Machine Sync in
    v1):**
    - Each machine (`jeffrey-cohere-new`, `co-applin`, `jeffrey-coder`) runs its
      own local `Board + Manager` backed by local `~/.local/state/board/` and
      local worktrees/sessions, all accessed from the same Rex.app sidebar on
      Mac.
    - Zero distributed state, zero sync conflicts, zero latency; `nixcfg` ships
      identical tooling to all three machines.
23. **Zero Chrome on Work Windows (`+ Todo` & `Inbox` Live on
    `Board + Manager`):**
    - Keep Agent windows and `Review Desk` completely clean and distraction-free
      (no persistent `+ Todo` or `Inbox` buttons on every window).
    - `+ Todo` and the `Inbox` column live on the `Board + Manager` window (with
      `⌘⇧P` Command Palette / `⌘⇧I` floating layer available on demand via
      keyboard if ever needed).
24. **Review Mechanism = `git review` (Actual Working-Tree Git State as the
    Diff):**
    - Build directly on Jeffrey's existing `git review` alias
      (`packages/wrapper-manager/git/gitconfig:74`): detach onto
      `$(git merge-base <base> <pr>)`, `git merge --squash <pr>`, `git reset`.
    - Makes the entire PR/branch appear as native working-tree changes — so
      **Neo-tree** highlights edited files in the full repo tree, **gitsigns**
      draws gutter markers in real LSP/Telescope buffers, and **diffview /
      codediff / critique** work out of the box with zero custom range plumbing.
    - **"Since Last Review" (Round 2)** is literally
      `git review <last-reviewed-sha> <pr>`!
    - Using `merge-base` instead of raw `<base>` guarantees zero merge conflicts
      even when `origin/main` has advanced.
25. **Review Pane = Just `nvim` in Lightweight "Review Mode" (No Heavy Custom
    Chrome):**
    - The `Review Desk` Rex window is literally plain `nvim` in `~/ARRIS`.
    - Entering Review Mode (`review <branch|pr#>`) runs `git review` and
      activates a lightweight Lua overlay: Changed Tree ↔ Full Neo-tree toggle,
      optional diff view (`diffview` / `codediff` / `critique`), statusline
      badge (`[REVIEW: branch · N comments]`), and `<leader>rc` / `<leader>rs`
      batched commenting (`→ pi` or `→ gh`). Everything else is just normal
      `nvim` (LSP, Telescope, Split+Go-to-Def).

### Revised after first use (Dec 23)

These replace the parts of the decisions above that they contradict.

- **Two primitives and a link.** A _card_ is something to keep track of: title,
  column, priority, one free-text note. A _thread_ is a Pi session. Cards link
  to any number of threads and URLs, and threads to any number of cards. A
  thread has one _current card_, which its questions show up on. No agent types,
  no fixed fields, no enforced WIP limit.
- **The board answers "what am I working on?"**, not "which agent just
  finished?". Cards stay where they are put; finishing only marks them. Threads
  without a card fold into one line. Rex's own notifications go off. As built: a
  question or a failure still _shows_ the card in the Inbox, until it is
  answered or cleared; `board move <card> inbox` is how a thread says its work
  is ready for review. `/card` in Pi puts a session on a card, and a thread
  started from a card is given its note and links.
- **Reviews open beside the agent.** A thread asks (`board request-review`), its
  card shows in the Inbox, and Enter opens Neovim beside its Pi. Finishing
  clears the request; the next review of that branch shows only what is new.
- **Reviewing is a conversation first, a batch second.** `Space p a` asks the
  agent about the selected code without leaving it; `Space R c` collects changes
  to send together. Paths in Pi's answers open in the Neovim beside it.
- **An open review follows the agent's commits.** Asking for a change while
  reading brings the fix into the same view: the reader stays on the same code,
  comments and edits are kept, and what changed is marked. An update that would
  touch a file the reader has edited waits for them.
- **Diffview is the diff viewer** (`Space R d`), with Neo-tree in place of its
  own file list. CodeDiff was dropped for its separate file list, and an attempt
  to draw the diff in the file's own window was dropped because its highlighting
  and change navigation were wrong.
- **Reviews happen in the main checkout, one at a time per repository.** Open: a
  review could get a worktree of its own, so that several don't wait for each
  other. It would lack installed dependencies, so language servers and tests may
  not work in it until those are set up.
- **One-off work gets its own thread** instead of the nearest idle agent:
  launched from anywhere, runs in the background, reports to the Inbox, and
  stops when dismissed. By default it investigates and drafts only; that is an
  instruction to the agent, not a lock.
- **Project knowledge lives in a library, not in long-lived chats.** nixcfg has
  the machinery (`library.ts`); the contents are a private directory per
  machine, `~/.local/share/library`, made or fetched with `library init`. Agents
  report corrections, and only the Librarian edits.
- **The Board Manager is now the Librarian**: one agent for the board and the
  library.

---

## 4.5 Code Review Philosophy (matklad-aligned)

Sources: _Two Kinds of Code Review_ (2021), _Two Workflow Tips_ (2024), _Vibe
Coding Terminal Editor_ (2025), _Look Out For Bugs_ (2025).

### Core Principles

1. **Diff-only review is superficial — real review reads the whole subsystem.**
   - Finding real bugs means building a precise mental model in your head and
     diffing your brain against git.
   - Therefore, our Review Desk **cannot** be a synthetic, read-only diff viewer
     alone: it **must** be a real checkout (`~/ARRIS` detached onto the branch)
     with full LSP, Telescope search, `git blame` / `git log -S`, and the
     ability to run tests or edit/try alternatives locally.
2. **Two non-linear reading frames must be effortless:**
   - **Follow the control flow:** `goto definition`, and specifically **Split +
     Go-To-Definition** (open the callee in a split while keeping the caller
     visible in front of you — beats popup peek widgets).
   - **Stare at the state:** jump to key structs/fields and search every
     creation/mutation site across the codebase (`gr` / Telescope `live_grep` /
     `lsp_references`).
3. **Low-cognitive-load navigation (gentle curve):**
   - **Which-key discoverable sequences** (already in `nvim` via `Space`) for
     infrequent actions.
   - **Universal Next/Prev repeater** (cycle whatever you last navigated —
     changes, diagnostics, search results, references, review comments — with
     one keypair instead of memorizing 6).
4. **Human in the Control Plane, not the Data Plane:**
   - Don't sit in a tight prompt-wait-correct loop with an agent; steer via
     mutable `spec.md`/`plan.md` + fast E2E verification, review at clean atomic
     commit boundaries, and keep review batches structured.
   - Distinguish **review for code quality** (agent PRs & core systems: deep
     subsystem reading, local verification) from **review for coders /
     mentorship** (teammates' PRs: architecture/values, bounded rounds, link
     docs rather than repeating 1:1).

---

## 5. Open Questions to Decide Next

1. **Build order / Phase 1 slice:** Which vertical slice do we spec and build in
   `nixcfg` first?
   - **Slice 1 (Code Review Workbench — #1 priority):** canonical `~/ARRIS`
     `review` CLI (`--detach`), matklad `nvim` reading motions
     (`Split + Go-to-Def`, `Stare at State`, `blame`/`log -S`, Universal
     Next/Prev), unified batched comments (`→ pi` or `→ gh PR`), and
     head-to-head test of `codediff.nvim + review.nvim` vs `critique.nvim` vs
     `diffview.nvim`.
   - **Slice 2 (Managed Worktrees `wt`):** single root, owner lease, auto-GC on
     merge, `child-agents` integration.
   - **Slice 3 (Rex UI + Agent-Native Board):** Corral 3-column Board + unified
     pull-only `Inbox` component + `board-manager` agent/skill + nested subagent
     tree + lazy 30-day `Sessions Map` + `pi` pinned Goal/Last-Prompt banner +
     `rex-sidecar`.
2. **Board storage scope:** Per-machine (`~/.local/state/board/` on VM / Mac /
   Coder independently) or a tiny git-synced repo so Mac + VM + Coder share one
   board?
3. **Rex rendering target for the Board & Inbox:**
   - **TUI pane inside Rex** (works on Rex 1.0.x _and_ 1.1+ across
     Mac/VM/Coder/iOS, full mouse + keyboard, e.g., lightweight
     Bubbletea/Ratatui/Python Textual or small local binary packaged in
     `nixcfg`), OR
   - **Rex 1.1+ native Lua custom block** (`rex.block_type`, zero child process,
     depends on upgrading Rex to 1.1 preview), OR
   - **Lightweight local web UI** (or TUI first, web optional).

## Waiting, finished and reviews (December 2026)

- **Waiting is not finished.** A thread that ended its turn while its own
  background tasks or child agents run shows as `◷ waiting` and stays where it
  is. Services that never end run with `notifyOnCompletion: false`, so they
  don't count.
- **Finished goes to the Inbox,** unless the user was looking at that pane when
  the run ended: otherwise every reply in a conversation would. It leaves when
  they reply or press `x`, not by being glanced at.
- **A review only exists if the agent asked for it,** with the `request_review`
  tool, which names the branch. It checks that branch out, so Enter never opens
  one: Enter goes to the agent, and `v` opens the review.
- `thread-status.ts` records what Pi's own status leaves out, in
  `~/.local/state/pi/threads/`. A Pi without it only marks its card, as before.
