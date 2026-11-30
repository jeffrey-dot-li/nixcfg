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

-- Machine-local overrides, if present.
do
  local path = (os.getenv("XDG_CONFIG_HOME") or (os.getenv("HOME") .. "/.config")) .. "/rex/local.lua"
  local file = io.open(path, "r")
  if file then
    file:close()
    dofile(path)
  end
end
