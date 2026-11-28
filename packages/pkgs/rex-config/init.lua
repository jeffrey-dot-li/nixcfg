-- Rex config shared by every machine, managed in nixcfg
-- (packages/pkgs/rex-config). ~/.config/rex/init.lua links here through the
-- profile; set that up once per machine with `rex-config-link`.
--
-- Machine-specific settings, such as the hosts a work or personal laptop
-- connects to, go in ~/.config/rex/local.lua, which is not managed and is
-- loaded at the end.

-- Bindings migrated from kitty.
-- kitty.conf:604  map ctrl+, set_tab_title
rex.bind("ctrl+,", "client.tab.rename")

-- kitty.conf:1164-1168  change_font_size
rex.bind("ctrl+=", "client.font.increase")
rex.bind("ctrl+-", "client.font.decrease")
rex.bind("ctrl+shift+=", "client.font.increase")
rex.bind("ctrl+shift+-", "client.font.decrease")
rex.bind("ctrl+0", "client.font.reset")

-- kitty.conf:1301-1302  VS Code-style jump back / forward for Neovim
rex.bind("cmd+[", "pane.send_key", { key = "ctrl+o" })
rex.bind("cmd+]", "pane.send_key", { key = "ctrl+i" })

-- Resume pi sessions after Rex restarts (pi >= 1.7 reports `pi --session <id>`
-- over OSC 7577). Rex's flag-matching rules don't work for pi yet, so each
-- command shape pi reports needs its own rule; this one is plain `pi`. Named `pi`,
-- so it replaces the built-in `pi` rule newer Rex builds ship.
rex.set("resume.trust.pi", { command = { "pi", "--session", rex.match.uuid } })

-- Machine-local overrides, if present.
do
  local path = (os.getenv("XDG_CONFIG_HOME") or (os.getenv("HOME") .. "/.config")) .. "/rex/local.lua"
  local file = io.open(path, "r")
  if file then
    file:close()
    dofile(path)
  end
end
