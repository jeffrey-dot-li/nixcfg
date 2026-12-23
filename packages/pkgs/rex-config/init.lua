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

-- ============================================================================
-- Workflow Actions (Board + Manager, Pull-Only Inbox Layer, Sidecar, Nvim Split)
-- ============================================================================

-- Open the 2-block native Rex "Board + Manager" window: compiled Go Bubbletea
-- Corral Board on left, named & persistent `board manager` Pi session on right.
rex.action{
  name = "board_workspace",
  title = "Open Board + Manager Window",
  run = function(_ctx)
    rex.session.new_window{
      label = "Board + Manager",
      layout = rex.layout.horizontal(0.68,
        rex.layout.block{ flavor = "com.superlogical.terminal.shell", options = { command = { "board-tui" } } },
        rex.layout.block{ flavor = "com.superlogical.terminal.shell", options = { command = { "board", "manager" } } }
      ),
    }
  end,
}

-- 2-second local Todo capture via native Rex input modal (zero context switch).
rex.action{
  name = "quick_todo",
  title = "Add Todo to Local Board",
  run = function(_ctx)
    local title = rex.ui.input{ prompt = "New Todo (saved to local board):" }
    if not title or title == "" then return end
    rex.exec{ "board", "add", title, "-p", "P1", "--col", "todo" }
  end,
}

-- Pull-only Inbox floating layer (session.new_layer) over any active window.
rex.action{
  name = "toggle_inbox_layer",
  title = "Open Pull-Only Inbox Layer",
  run = function(_ctx)
    rex.session.new_layer{
      layout = rex.layout.block{
        flavor = "com.superlogical.terminal.shell",
        options = { command = { "board-tui", "--inbox" } },
      },
    }
  end,
}

-- Sidecar file picker beside the focused Pi block: picks a file via fzf/fd
-- and injects `@path ` directly into the originating block (no auto-Enter!).
rex.action{
  name = "toggle_sidecar",
  title = "Sidecar: Pick File & Inject @path into Agent",
  run = function(ctx)
    if not ctx.block_id then return end
    local target_block = ctx.block_id
    local ok, pwd_res = pcall(rex.block.call, "com.superlogical.terminal", "pwd", {})
    local cwd = (ok and pwd_res and pwd_res.pwd) and pwd_res.pwd:gsub("^file://[^/]*", "") or "."
    local script = string.format(
      [[sel=$(fd --type f --hidden --exclude .git . %q 2>/dev/null | fzf --prompt="@inject > "); if [ -n "$sel" ]; then rex send -b %q "@${sel} "; fi]],
      cwd, target_block
    )
    rex.session.new_split{
      block_id = target_block,
      direction = "right",
      ratio = 0.25,
      layout = rex.layout.block{
        flavor = "com.superlogical.terminal.shell",
        options = { cwd = cwd, command = { "sh", "-c", script } },
      },
    }
  end,
}

-- Inline Nvim split right beside the focused Pi block in the same Rex window.
rex.action{
  name = "toggle_nvim_split",
  title = "Open Nvim Split Beside Focused Block",
  run = function(ctx)
    if not ctx.block_id then return end
    local ok, pwd_res = pcall(rex.block.call, "com.superlogical.terminal", "pwd", {})
    local cwd = (ok and pwd_res and pwd_res.pwd) and pwd_res.pwd:gsub("^file://[^/]*", "") or "."
    rex.session.new_split{
      block_id = ctx.block_id,
      direction = "right",
      ratio = 0.45,
      layout = rex.layout.block{
        flavor = "com.superlogical.terminal.shell",
        options = { cwd = cwd, command = { "nvim" } },
      },
    }
  end,
}

rex.bind("cmd+shift+n", "quick_todo")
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
