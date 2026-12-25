# Key ownership

Who may bind which keys, so the UI around a terminal (VS Code, kitty, Rex) never
takes a key a program inside it (pi, Neovim, the shell) relies on.

## The rule: split by ⌘

| Layer                            | Owns                                                    | Configured in                                                                                                                 |
| -------------------------------- | ------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| 0. macOS                         | System shortcuts (below). Nobody binds these            | —                                                                                                                             |
| 1. UI shell: VS Code, kitty, Rex | **Every key with ⌘**, plus the allowlist below          | `packages/wrapper-manager/editors/config/keybindings.json`, `~/.config/kitty/kitty.conf`, `packages/pkgs/rex-config/init.lua` |
| 2. Programs: pi, Neovim, shell   | **Every key without ⌘**: ⌃, ⌥, ⌃⇧, ⌥⇧, ⇧ and plain keys | pi: `managedKeybindings` in `packages/wrapper-manager/pi/default.nix`; Neovim: `packages/pkgs/nvim/default.nix`               |

⌘ is the boundary because terminals don't pass it to programs, so a ⌘ binding in
a UI layer can never collide with one in pi or Neovim. Conversely, a UI binding
without ⌘ takes that key away from every program in the terminal.

When adding a key:

- In a UI layer: use ⌘. A non-⌘ key needs an entry in the allowlist, with the
  reason it's safe.
- In a program: never use ⌘ (it doesn't arrive anyway).
- Check the key isn't a macOS system shortcut.
- After a UI app updates, check its new defaults: a default on a non-⌘ key must
  be unbound in our config. Rex added ⌃⇧↑/↓ (move tab) in a recent update, which
  took pi's message jumps.

## One key, one meaning

A key does the same thing wherever it makes sense, so there is less to learn.
Before adding one, look for a key that already means this elsewhere and make it
work in the new place too; prefer a program's own default over a new key. Don't
add a second key for the same thing.

| Key          | Means                                                                                                              |
| ------------ | ------------------------------------------------------------------------------------------------------------------ |
| ⌃L in Neovim | Clear the search: highlights in a file, the filter in the file tree, the text in a picker or the tree's search box |

## macOS (layer 0)

⌘Space, ⌘Tab, ⌘Q, ⌘H, ⌘M, ⌘⇧3/4/5, ⌃⌘Q, and ⌃↑ / ⌃↓ / ⌃← / ⌃→ (Mission Control
and Spaces). Programs don't receive these either.

## Allowlist: non-⌘ keys a UI layer keeps

| Key                                             | Layer        | Does                  | Why it's safe                                                            |
| ----------------------------------------------- | ------------ | --------------------- | ------------------------------------------------------------------------ |
| ⌃Tab / ⌃⇧Tab                                    | Rex, VS Code | Next / previous tab   | pi and Neovim don't bind them                                            |
| ⌃\` / ⌃⇧\`                                      | VS Code      | Toggle / new terminal | Neither program uses ⌃\`                                                 |
| Rex copy mode keys (`h j k l`, `v`, `y`, `/` …) | Rex          | Copy mode             | Active only inside copy mode (⇧⌘C), not while a program has the keyboard |

## Pass-through keys

A UI key that types a program key (Rex `pane.send_key`) is a UI binding, but the
program key reaches every program in that pane, not just the one it was meant
for. Keep these rare and list them here with their side effects.

| Key          | Layer         | Sends                           | Side effects                                                   |
| ------------ | ------------- | ------------------------------- | -------------------------------------------------------------- |
| ⌘← / ⌘→ / ⌘⌫ | Rex (default) | Start / end of line, clear line | Same meaning in shells, pi and Neovim's insert mode            |
| ⌥← / ⌥→      | Rex (default) | Word left / right               | pi's `/tree` fold keys arrive as word moves; use ⌃← / ⌃→ there |

(Removed: ⌘[ / ⌘] → Ctrl-O / Ctrl-I for Neovim's jump list. In pi they toggled
tool output and acted as Tab. Use Ctrl-O / Ctrl-I in Neovim directly.)

## Custom UI keys

| Key                   | Layer | Does                                                                                                                                                               |
| --------------------- | ----- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| ⌥⇧⌘[ / ⌥⇧⌘]           | Rex   | Move tab backward / forward (replaces Rex's default ⌃⇧↑/↓)                                                                                                         |
| ⇧⌘R                   | Rex   | Rename tab                                                                                                                                                         |
| ⌥⌘← / ⌥⌘→ / ⌥⌘↑ / ⌥⌘↓ | Rex   | Focus the pane that way (Rex's default), staying in full screen if the current one is. Neovim's `Space p p`, clicked paths and opening a review do the same        |
| ⇧⌘V                   | Rex   | Paste the clipboard image as a file path, uploading it to the pane's server first; pi attaches it ([rex-image-paste](https://github.com/pablasso/rex-image-paste)) |
| ⇧⌘N                   | Rex   | Add a todo to the board                                                                                                                                            |
| ⇧⌘O                   | Rex   | Ask a one-off agent; its answer comes to the inbox                                                                                                                 |
| ⇧⌘I                   | Rex   | Show or hide the inbox over the current window                                                                                                                     |
| ⇧⌘E                   | Rex   | Pick a file and type its `@path` into the focused pane                                                                                                             |
| ⇧⌘G                   | Rex   | Open Neovim beside the focused pane, in its directory                                                                                                              |

## Where program keys live

| Program | Notable keys                                                                       | Reference                              |
| ------- | ---------------------------------------------------------------------------------- | -------------------------------------- |
| pi      | ⌃⇧↑/↓ jump between messages, ⌃- undo, ⌥↩ follow-up, ⌃X / ⌃⇧X copy, ⌃Q / ⌥↑ dequeue | `/hotkeys` in pi; `managedKeybindings` |
| Neovim  | Space leader, ⌃W windows, ⌃O / ⌃I jump list, ⌃\\ terminal                          | `packages/pkgs/nvim/CHEATSHEET.md`     |

## Not yet aligned

- kitty's defaults on ⌃⇧ (`kitty_mod`) are still active and overlap pi's ⌃⇧ keys
  when pi runs in kitty.
- VS Code's own default keybindings beyond the allowlist haven't been audited.
- Generating all three UI layers from one table, and a `nix flake check` that
  enforces this file, are planned.
