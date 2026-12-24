-- Rex config shared by every machine, managed in nixcfg
-- (packages/pkgs/rex-config). ~/.config/rex/init.lua links here through the
-- profile; set that up once per machine with `rex-config-link`.
--
-- Machine-specific settings, such as the hosts a work or personal laptop
-- connects to, go in ~/.config/rex/local.lua, which is not managed and is
-- loaded at the end.

-- Keys follow docs/keybindings.md: Rex, like every UI layer, binds only keys
-- with cmd (plus that file's allowlist); keys without cmd belong to the
-- programs in the terminal (pi, Neovim, the shell).

-- Rex defaults on program keys. pi jumps between messages with
-- ctrl+shift+up/down; move tabs with cmd keys instead.
rex.unbind("ctrl+shift+up")
rex.unbind("ctrl+shift+down")
rex.bind("alt+shift+cmd+[", "client.tab.move", { direction = "backward" })
rex.bind("alt+shift+cmd+]", "client.tab.move", { direction = "forward" })

-- Rename tab (kitty had ctrl+, ; ctrl keys belong to programs).
rex.bind("shift+cmd+r", "client.tab.rename")

-- Font size: Rex's defaults cmd+= / cmd+- / cmd+0. The ctrl variants migrated
-- from kitty were dropped: ctrl+- is pi's undo.

-- Resume pi sessions after Rex restarts (pi >= 1.7 reports `pi --session <id>`
-- over OSC 7577). Rex's flag-matching rules don't work for pi yet, so each
-- command shape pi reports needs its own rule; this one is plain `pi`. Named `pi`,
-- so it replaces the built-in `pi` rule newer Rex builds ship.
rex.set("resume.trust.pi", { command = { "pi", "--session", rex.match.uuid } })

-- Paste a clipboard image (screenshot, copied image, or image file copied in
-- Finder) as a file path; for a pane on another server it is uploaded over
-- Rex's own connection first, so pi on a VM can attach it. Text stays on cmd+v.
-- github.com/pablasso/rex-image-paste, pinned in default.nix.
dofile("@imagePaste@").setup()
rex.bind("cmd+shift+v", "image_paste")

-- Board, inbox and companion panes. The programs are nixcfg's workflow-tools,
-- by store path because the server's PATH may not have them. The Mac app runs
-- the actions of the Mac's config on every server's sessions (ctx.server is set
-- for another one), and there these store paths don't exist: see `installed`.
local shell = "com.superlogical.terminal.shell"
local board = "@workflowTools@/bin/board"
local board_tui = "@workflowTools@/bin/board-tui"

-- Rex calls return nil and a message on failure; without this an action that
-- fails looks like a key that does nothing.
local function check(result, err)
  if err ~= nil then error(err, 0) end
  return result
end

local function terminal(command, cwd, label)
  return rex.layout.block{ flavor = shell, label = label, options = { command = command, cwd = cwd } }
end

local function focused(ctx)
  if not ctx.block_id then error("no pane is focused", 0) end
  return ctx.block_id
end

-- The directory of the program in a pane, or of its shell.
local function cwd_of(block_id)
  local block = check(rex.block(block_id))
  local process = block:process{}
  if process and process.foreground and process.foreground.cwd then return process.foreground.cwd end
  local pwd = block:pwd{}
  return pwd and pwd.pwd and pwd.pwd:gsub("^file://[^/]*", "") or nil
end

-- A command for another machine: the program its own nixcfg profile has.
local function installed(name, ...)
  return {
    "sh", "-c",
    [[name=$1; shift
for dir in "$HOME/.nix-profile/bin" "/etc/profiles/per-user/$(id -un)/bin" /run/current-system/sw/bin; do
  if [ -x "$dir/$name" ]; then exec "$dir/$name" "$@"; fi
done
echo "$name is not installed on $(uname -n). Install or update nixcfg there." >&2
[ -t 2 ] && [ -z "$HIDDEN" ] && sleep 30
exit 127]],
    "sh", name, ...
  }
end

local function board_program(ctx, ...)
  return ctx.server and installed("board-tui", ...) or { board_tui, ... }
end

-- Runs `board` on the machine the action is for. rex.exec only runs on this
-- one, so on another it runs in a terminal without a window.
local function run_board(ctx, ...)
  if not ctx.server then
    local r = check(rex.exec{ board, ... })
    if not r.ok then error(r.stderr, 0) end
    return
  end
  local block_id = check(rex.call("session.new_block", {
    session_id = ctx.session_id,
    flavor = shell,
    label = "board",
    options = {
      shell = "none",
      command = { "sh", "-c", [[out=$(HIDDEN=1 "$@" 2>&1); echo "BOARD-EXIT $? $out"; sleep 60]], "sh", table.unpack(installed("board", ...)) },
      size = { columns = 400, rows = 10 },
    },
  })).block_id
  local ok, err = pcall(function()
    local stop = os.time() + 20
    while os.time() < stop do
      local screen = check(rex.block(block_id)):format{ trim = true, unwrap = true }
      local code, out = (screen and screen.content or ""):match("BOARD%-EXIT (%d+) ?(.*)")
      if code == "0" then return end
      if code then error(out ~= "" and out or "board failed", 0) end
      check(rex.exec{ "sleep", "0.1" })
    end
    error("board did not answer on " .. ctx.server, 0)
  end)
  rex.call("block.close", { session_id = ctx.session_id, block_id = block_id })
  if not ok then error(err, 0) end
end

-- Finds an open board in any session, by its block's label: windows get renamed.
local function find_board()
  for _, session in ipairs(check(rex.call("session.list")).sessions or {}) do
    -- Another session can only be read once this connection is attached to it.
    local attached = rex.call("session.attach", { session_id = session.session_id })
    local view = attached and attached.view
    for _, window in ipairs(view and view.windows or {}) do
      for _, layer in ipairs(window.layers or {}) do
        for _, block in ipairs(layer.blocks or {}) do
          if block.label == "Board" then
            local target = { session_id = session.session_id, block_id = block.block_id }
            local process = rex.call("block.method", { session_id = target.session_id, block_id = target.block_id, method = "process", args = {} })
            if not process or process.child then return session.session_id, window.window_id end
            rex.call("block.close", target) -- It failed or ended, and only its last screen is left.
          end
        end
      end
    end
  end
end

rex.action{
  name = "board_workspace",
  title = "Open Board",
  run = function(ctx)
    local session_id, window_id = find_board()
    if not window_id then
      -- The board gets the whole window; g in it opens the Librarian beside it.
      local window = check(rex.session.new_window{ window_label = "Board", layout = terminal(board_program(ctx), nil, "Board") })
      session_id, window_id = ctx.session_id, window.window_id
    end
    -- The app does not follow the server's active window, so ask it to go there.
    if ctx.client_id then
      rex.client.queue("session.select", { session_id = session_id, window_id = window_id })
    else
      check(rex.session.focus_window{ session_id = session_id, window_id = window_id })
    end
  end,
}

-- Ask something without leaving what you are doing: a fresh agent looks into it
-- in the background, in this pane's directory, and answers in the inbox.
rex.action{
  name = "ask_one_off",
  title = "Ask a One-off Agent",
  run = function(ctx)
    local cwd = ctx.block_id and cwd_of(ctx.block_id) or (not ctx.server and os.getenv("HOME") or nil)
    if not cwd then error("could not tell which directory this pane is in", 0) end
    local where = cwd:gsub("^" .. os.getenv("HOME"), "~") .. (ctx.server and " on " .. ctx.server or "")
    local prompt = rex.ui.input{ prompt = "Ask in " .. where }
    if not prompt or prompt == "" then return end
    run_board(ctx, "ask", "--dir", cwd, "--", prompt)
  end,
}

rex.action{
  name = "quick_todo",
  title = "Add Todo to Board",
  run = function(ctx)
    local title = rex.ui.input{ prompt = "New todo" .. (ctx.server and " on " .. ctx.server or "") }
    if not title or title == "" then return end
    run_board(ctx, "add", "--", title)
  end,
}

-- The inbox floats over the current window; the same key closes it.
rex.action{
  name = "toggle_inbox_layer",
  title = "Show or Hide Inbox",
  run = function(ctx)
    local view = check(rex.session.view{})
    for _, window in ipairs(view.windows or {}) do
      for _, layer in ipairs(window.layers or {}) do
        for _, block in ipairs(layer.kind ~= "tiled" and layer.blocks or {}) do
          if block.label == "Inbox" then
            check(rex.session.close_layer{ layer_id = layer.layer_id })
            if window.window_id == view.active_window_id then return end
          end
        end
      end
    end
    check(rex.session.new_layer{
      bounds = { 0.55, 0.05, 0.42, 0.9 },
      focus = true,
      layout = terminal(board_program(ctx, "--inbox"), nil, "Inbox"),
    })
  end,
}

-- Pick a file next to an agent and type its @path into the prompt, without Enter.
rex.action{
  name = "toggle_sidecar",
  title = "Pick File and Insert @path",
  run = function(ctx)
    local target = focused(ctx)
    local cwd = cwd_of(target)
    check(rex.session.new_split{
      anchor_id = target,
      direction = "horizontal",
      side = "after",
      ratio = 0.7,
      focus = true,
      layout = terminal({
        "sh", "-c",
        [[file=$(fd --type f --hidden --exclude .git | fzf --prompt='@ ' --preview 'head -100 {}' --preview-window=down) && rex send -b "$1" -- "@$file "]],
        "sh", target,
      }, cwd),
    })
  end,
}

rex.action{
  name = "toggle_nvim_split",
  title = "Open Neovim Beside This Pane",
  run = function(ctx)
    local target = focused(ctx)
    check(rex.session.new_split{
      anchor_id = target,
      direction = "horizontal",
      side = "after",
      ratio = 0.5,
      focus = true,
      layout = terminal({ "nvim" }, cwd_of(target)),
    })
  end,
}

-- Move between panes and stay in full screen. Rex ends a zoom when focus leaves
-- the pane, so zoom the next one. Without a zoom this is Rex's own action.
for _, direction in ipairs({ "left", "right", "up", "down" }) do
  local name = "focus_keep_zoom_" .. direction
  rex.action{
    name = name,
    title = "Focus Pane " .. direction:gsub("^%l", string.upper) .. ", Keeping Full Screen",
    run = function(ctx)
      local zoomed = false
      for _, window in ipairs(check(rex.session.view{}).windows or {}) do
        if window.zoomed_block_id and window.zoomed_block_id == ctx.block_id then zoomed = true end
      end
      if zoomed or not ctx.client_id then
        check(rex.session.focus_direction{ direction = direction })
        if zoomed then check(rex.session.zoom_block{ zoom = true }) end
      else
        rex.client.queue("pane.focus." .. direction, {})
      end
    end,
  }
  rex.bind("cmd+alt+" .. direction, name)
end

rex.bind("cmd+shift+n", "quick_todo")
rex.bind("cmd+shift+o", "ask_one_off")
rex.bind("cmd+shift+i", "toggle_inbox_layer")
rex.bind("cmd+shift+e", "toggle_sidecar")
rex.bind("cmd+shift+g", "toggle_nvim_split")

-- Machine-local overrides, if present.
do
  local path = (os.getenv("XDG_CONFIG_HOME") or (os.getenv("HOME") .. "/.config")) .. "/rex/local.lua"
  local file = io.open(path, "r")
  if file then
    file:close()
    dofile(path)
  end
end
