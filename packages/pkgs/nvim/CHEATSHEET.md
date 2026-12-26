# Neovim cheatsheet

Keys for the `nvim` package built here (`default.nix`). Leader is **Space**.
**`Space Space` finds any action by name** (VS Code ⌘⇧P): type what you want,
such as `split`, `rename` or `blame`. It shows the key, and `Enter` does it. Or press
Space and pause: which-key lists everything that follows.

`:cheatsheet` opens this page inside Neovim, and `:cheatsheet lazygit` goes to
that section (`Tab` completes the names). `:q` closes it.

## Files and search (VS Code ⌘P / ⌘⇧F)

| Keys                                | Does                                                                               |
| ----------------------------------- | ---------------------------------------------------------------------------------- |
| `Space f f`                         | Find file by name (⌘P)                                                             |
| `Space f g`                         | Search text in the project (⌘⇧F). Skips `.gitignore`d files                        |
| `Space f G`                         | Search panel like VS Code's sidebar: matches grouped under each file, with replace |
| `Space f W`                         | Search panel for the word under the cursor (or the selection in visual mode)       |
| `Space f o`                         | Search in the current file                                                         |
| `Space f b` / `Space f p`           | Switch between open files                                                          |
| `Space f r`                         | Reopen the last search                                                             |
| `Space f h`                         | Search help                                                                        |
| `Space f s`                         | Symbols in this file (treesitter)                                                  |
| `Space f v s` / `f v b` / `f v c w` | Git changed files / branches / commits                                             |
| `Space f l r` / `f l d`             | LSP references / diagnostics                                                       |
| `Space f l s b` / `f l s w`         | Document / workspace symbols                                                       |
| `Space t d s`                       | TODO comments                                                                      |

`Space f f` lists files in the tree's order until you type; then the best
matches come first.

Inside a picker: type to filter, `Ctrl-n`/`Ctrl-p` move, `Enter` open, `Ctrl-v`
vertical split, `Ctrl-x` horizontal split, `Ctrl-t` new tab, `Esc` close. Search
ignored files once with `:Telescope live_grep
additional_args={"--no-ignore"}`.

In the search panel (grug-far): type in Search (and optionally Replace, Files
Filter such as `*.py`, Paths); results update as you type. `Enter` on a result
opens it, `,r` replaces all, `,s` syncs edits made in the result lines back to
the files, `g?` lists the panel's keys, `,c` closes it.

## File tree (Neo-tree)

| Keys                  | Does                                                                                                                    |
| --------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| `Space v`             | Hide / show the sidebar: the full tree or the changed files, whichever you had                                          |
| `Enter`               | Open the file, or open / close the folder (`Space` is the leader here too)                                              |
| `Enter` on an image   | Shows it (`png`, `jpg`, `gif`, `webp`, `heic` …), also on a remote machine. Not in Neovim outside Rex, Ghostty or kitty |
| `P`                   | Preview mode: the file under the cursor shows in a float as you move; `P` or `Esc` closes it                            |
| `l`                   | Focus the preview to scroll it                                                                                          |
| `s` / `S` / `t`       | Open in a vertical split / horizontal split / new tab                                                                   |
| `a` / `d` / `r`       | Add (end with `/` for a folder) / delete / rename                                                                       |
| `c` / `m`             | Copy / move                                                                                                             |
| `H`                   | Show hidden files                                                                                                       |
| `/`                   | Find a file as you type; `Enter` opens it and brings the whole tree back                                                |
| `f`                   | Show only what matches, until you clear it. Case doesn't matter                                                         |
| `Ctrl-l`              | Clear the `f` filter                                                                                                    |
| `g a` / `g u` / `g r` | In the changed files (`Space R f`): stage / unstage / discard the file's changes (asks first)                           |
| `?`                   | All tree keys                                                                                                           |

`nvim .` opens the tree for the folder. The tree is never saved into a session,
so after a restore reopen it with `Space v`.

## Windows, files and terminals

| Keys                            | Does                                                                                                                                     |
| ------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| `Ctrl-w h/j/k/l`                | Focus left / down / up / right (`Ctrl-w w` cycles)                                                                                       |
| `Ctrl-w v` / `Ctrl-w s`         | Split vertically / horizontally (`:vsp` / `:sp`)                                                                                         |
| `Ctrl-w =`                      | Make the splits equal (also happens by itself when the terminal changes size). Drag a border, or `Ctrl-w <` / `>` / `-` / `+`, to resize |
| `Ctrl-w q` / `Ctrl-w o`         | Close this split / keep only this one                                                                                                    |
| `Space b n` / `Space b p`       | Next / previous open file (also `]b` / `[b`)                                                                                             |
| `Space b c`                     | Pick a file from the tab bar: press the red letter that appears on it                                                                    |
| `Space b d`                     | Close this file and keep the split. If it has unsaved changes: `s` save, `i` ignore them, `c` cancel                                     |
| `Ctrl-^`                        | Back to the file you were in before (again: return)                                                                                      |
| `Space t w`                     | Wrap long lines in this file, or stop again. Off by default: scroll sideways, or `z L` / `z H` for half a screen right / left            |
| `Ctrl-\`                        | Toggle the terminal at the bottom (VS Code ⌃\`)                                                                                          |
| `Space t 1`…`t 4`               | Numbered terminals                                                                                                                       |
| `Ctrl-Esc` (or `Ctrl-\ Ctrl-n`) | Leave terminal typing mode, so `Ctrl-w` works                                                                                            |
| `Space t t`                     | Toggle terminal (from terminal mode too)                                                                                                 |

## Code (LSP; Python uses basedpyright)

| Keys                  | Does                                                                                          |
| --------------------- | --------------------------------------------------------------------------------------------- |
| `K`                   | Type and docs of the symbol under the cursor (on a folded line: peek the fold)                |
| `Ctrl-k` (insert)     | Signature help while typing a call                                                            |
| `gd` / `gD`           | Go to definition / declaration (`Ctrl-]` is the same as `gd`). `Ctrl-t` or `Ctrl-o` goes back |
| `gr` / `gi`           | References / implementations                                                                  |
| `Space l g t`         | Go to the type's definition                                                                   |
| `Space r`             | Rename                                                                                        |
| `Space a`             | Code action                                                                                   |
| `Ctrl-f`              | Format (files also format on save)                                                            |
| `Space e`             | Show the diagnostic under the cursor                                                          |
| `Space j` / `Space k` | Next / previous diagnostic (also `]d` / `[d`)                                                 |
| `:lsp restart`        | Restart the language server of this file, if it is stuck or keeps showing an old error        |

Inline type hints: `:lua vim.lsp.inlay_hint.enable(true)` (`false` to hide).

## Git

| Keys                                | Does                                                                                                                                       |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `Ctrl-n` / `Ctrl-p`                 | Next / previous of whatever you last jumped to: `Space n c` changes in this file, `n e` diagnostics, `n q` quickfix, `n r` review comments |
| `Space g S`                         | Commits that added or removed the symbol under the cursor (`git log -S`; `Enter` opens one in Diffview)                                    |
| `Space g g`                         | lazygit (stage, commit, push)                                                                                                              |
| `]c` / `[c`                         | Next / previous change in the file                                                                                                         |
| `Space h P`                         | Preview this change                                                                                                                        |
| `Space h d` / `Space h D`           | Diff this file / the project                                                                                                               |
| `Space h s` / `Space h r`           | Stage / reset this hunk (`h S` / `h R`: whole file)                                                                                        |
| `Space h u`                         | Undo staging a hunk                                                                                                                        |
| `Space h b` / `Space t b`           | Blame this line / toggle inline blame                                                                                                      |
| `Space t d`                         | Toggle showing deleted lines                                                                                                               |
| `:DiffviewOpen`                     | Side-by-side diff of all changes (`:DiffviewClose`)                                                                                        |
| `:DiffviewFileHistory %`            | This file's history                                                                                                                        |
| `]x` / `[x`                         | Jump between merge conflicts                                                                                                               |
| `Space c o` / `c t` / `c b` / `c 0` | Take ours / theirs / both / none                                                                                                           |

## Lean

Opening a `.lean` file shows a panel with the goals and hypotheses at the
cursor; move through a proof to see them change. A bar at the left edge marks
what Lean is still checking. In a side-by-side diff the panel stays
closed until you press `, i`. The usual keys (`gd`, `gr`, `K`) work.

| Keys    | Does                                                                     |
| ------- | ------------------------------------------------------------------------ |
| `, i`   | Hide / show the panel                                                    |
| `, p`   | Freeze the panel on what it shows now                                    |
| `, x`   | Pin this place, to compare its goals with those elsewhere (`, c` clears) |
| `, Tab` | Go into the panel; there `K` or `Enter` on a term shows its type         |
| `, \`   | How to type the symbol under the cursor                                  |
| `, r`   | Restart Lean for this file, after a file it imports changed              |

It needs `lake` (from elan) and the project's dependencies; if a file it imports
isn't built yet, it asks whether to build it (`restart`).
If you install or build something while Lean is open, it may keep reporting the
old error: `:lsp restart`. (`, r` is not enough for that.)

## With the agent beside you (`Space p`)

In a Rex window that has both Pi and Neovim (`Cmd-Shift-G` opens Neovim beside a
pane), on a line or a selection:

| Keys            | Does                                                                        |
| --------------- | --------------------------------------------------------------------------- |
| `Space p a`     | Ask the agent about this code. You stay here; the answer appears beside you |
| `Space p p`     | Put a reference to it into the agent's prompt, and go there to write        |
| `Cmd-Shift-←/→` | Move between the two (Rex)                                                  |

Click a path such as `store.go:120` in the agent's answer to open it here.

## Reviewing (`review`)

An agent asks for a review through the board: Enter on its card in the Inbox
opens it beside the agent. `/review` in Pi does the same. Ask about things as
you read with `Space p a`; collect changes you want with `Space R c`.

`review <branch>` or `review pr <number>` in a shell puts the branch into this
checkout as uncommitted changes and opens Neovim on the changed files, so the
tree, change markers, diff views, search and LSP all work on the real code. When
you quit Neovim it asks whether you are finished; `review done` does the same,
and goes back to the branch you were on. Edits you made meanwhile are moved to a
stash, which `review done` names.

| Keys                      | Does                                                                                                                                                                                                       |
| ------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Space R f`               | Changed files ↔ full repo tree                                                                                                                                                                             |
| `Space R d`               | Side-by-side diff (Diffview) with your file tree: pick files there (again: close it). A file that did not change, or an image, opens by itself. `Tab` / `Shift-Tab` go to the next / previous changed file |
| `Space R D`               | Show the diff inline, in the files themselves: removed lines appear between the others (again: hide it). In Diffview it closes that and shows the same place inline                                        |
| `Space R c`               | Comment on this line, or on the selected lines. Start with `nit:`, `question:`, `issue:` or `suggestion:` to give it a type. In a diff use the right-hand side                                             |
| `Space R l` / `Space n r` | List the comments / jump to the next one                                                                                                                                                                   |
| `Space R x`               | Remove the comment on this line                                                                                                                                                                            |
| `Space R s`               | Send all comments and finish the round                                                                                                                                                                     |
| `Space n u`               | Next place the agent updated while you were reading (blue line numbers)                                                                                                                                    |
| `Space R u`               | You have read the updates: clear their marks                                                                                                                                                               |
| `Space R i`               | Show the review's status                                                                                                                                                                                   |
| `Space g d`               | Definition in a split, with the caller still visible                                                                                                                                                       |
| `Space f w`               | Every use of the symbol under the cursor (whole word, whole repo)                                                                                                                                          |

`Space R s` submits a PR review through `gh`, with comments outside the diff in
the review's body. For a branch it pastes the comments into the agent's prompt
beside you without pressing Enter; with no agent in the window they go to the
clipboard. The last batch is also in `.git/review-last-batch.md`. If sending
fails, the comments stay.

While a review is open it follows the agent's commits: you stay on the same
code, your comments and edits are kept, and changed lines get a blue number. If
you have changed the same file yourself, it says so and waits (`:ReviewUpdate`).
For a PR, `:ReviewUpdate` fetches the newest version.

From the board or `/review`, the next review of the same branch shows only what
changed since the last one (in a shell: `review <branch> --continue`).
`review --help` lists the other options.

## lazygit (`Space g g`)

lazygit opens in a floating terminal over the editor; `q` quits it and closes
the float (`Space g g` toggles it from the editor). Keys go to lazygit whenever
its float is focused: it always enters terminal mode, and Space reaches lazygit
at once instead of waiting for a `Space …` mapping. `?` lists every key for the
panel you're in.

Moving around:

| Keys                       | Does                                                                      |
| -------------------------- | ------------------------------------------------------------------------- |
| `Tab` / `←` `→`            | Next / previous panel (Status, Files, Branches, Commits, Stash)           |
| `1`…`5`                    | Jump to that panel; `0` focuses the diff on the right                     |
| `[` / `]`                  | Previous / next tab within a panel (e.g. Local branches / Remotes / Tags) |
| `j` / `k`, `PgUp` / `PgDn` | Move in a list / scroll the diff                                          |
| `Enter`                    | Open the item: a file's hunks, a commit's files, a branch's commits       |
| `Esc`                      | Back out of a view, popup or filter                                       |
| `/`                        | Filter the current list                                                   |
| `+` / `_`                  | Bigger / smaller layout (cycle through half and full screen)              |
| `z` / `Z`                  | Undo / redo the last git action (uses the reflog)                         |
| `:`                        | Run a shell command                                                       |
| `@`                        | Command log: the git commands lazygit ran                                 |

Files panel:

| Keys            | Does                                                           |
| --------------- | -------------------------------------------------------------- |
| `Space`         | Stage / unstage the file                                       |
| `a`             | Stage / unstage everything                                     |
| `c` / `C`       | Commit (message box) / commit in your editor                   |
| `A`             | Amend the last commit with what's staged                       |
| `w`             | Commit without running hooks                                   |
| `s` / `S`       | Stash all changes / stash options (staged only, keep index, …) |
| `d` / `D`       | Discard this file's changes / reset options (hard, soft, nuke) |
| `e` / `o`       | Edit the file / open it with the default app                   |
| `i`             | Add the file to `.gitignore`                                   |
| `P` / `p` / `f` | Push / pull / fetch                                            |

Staging individual lines (press `Enter` on a file):

| Keys                         | Does                                        |
| ---------------------------- | ------------------------------------------- |
| `Space`                      | Stage / unstage the selected line           |
| `a`                          | Toggle selecting the whole hunk             |
| `v` (or `Shift-↑`/`Shift-↓`) | Select a range of lines, then `Space`       |
| `Tab`                        | Switch between the unstaged and staged side |
| `←` `→` / `h` `l`            | Previous / next hunk                        |
| `E`                          | Edit the hunk in your editor                |
| `Esc`                        | Back to the file list                       |

Branches panel:

| Keys          | Does                                                         |
| ------------- | ------------------------------------------------------------ |
| `Space` / `c` | Check out the branch / check out by name                     |
| `-`           | Check out the previous branch                                |
| `n`           | New branch from the selected one                             |
| `M` / `r`     | Merge into / rebase the current branch onto the selected one |
| `R`           | Rename                                                       |
| `f`           | Fast-forward the branch to its upstream                      |
| `u`           | Set or unset the upstream                                    |
| `o`           | Create a pull request                                        |
| `d`           | Delete                                                       |

Commits panel:

| Keys                | Does                                                                 |
| ------------------- | -------------------------------------------------------------------- |
| `r`                 | Reword the commit message                                            |
| `s` / `f`           | Squash into the commit below / mark as fixup (message dropped)       |
| `F`                 | Create a `fixup!` commit for the selected commit from staged changes |
| `A`                 | Amend the selected commit with what's staged                         |
| `Ctrl-j` / `Ctrl-k` | Move the commit down / up                                            |
| `i`                 | Start an interactive rebase from here                                |
| `t`                 | Revert                                                               |
| `C` then `V`        | Copy commit(s) for cherry-pick, then paste onto the current branch   |
| `g`                 | Reset to this commit (soft, mixed, hard)                             |
| `y`                 | Copy the hash, message, URL, …                                       |
| `Space`             | Check out the commit (detached)                                      |

Stash panel: `Space` applies, `g` pops, `d` drops, `r` renames.

Rex keeps `Ctrl-Tab` / `Ctrl-Shift-Tab` for switching its own tabs; plain `Tab`
goes to lazygit.

## Moving and editing

| Keys                             | Does                                                                                                                                                                              |
| -------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `s`                              | Flash: type the characters you see, then the label to jump there                                                                                                                  |
| `S`                              | Flash treesitter: select a whole node (function, block, argument)                                                                                                                 |
| `gz` + motion + char             | Surround, e.g. `gziw"` puts quotes around a word                                                                                                                                  |
| `gzz` + char                     | Surround the line                                                                                                                                                                 |
| `gzd` + char / `gzr` + old + new | Delete / replace a surrounding pair                                                                                                                                               |
| `gb`                             | Multi-cursor: select the word (or selection), then `n` / `N` add the next / previous match, `q` skips one, `Esc` ends                                                             |
| `gcc` / `gc` + motion            | Toggle comment on a line / over a motion (`gc` in visual)                                                                                                                         |
| `zM` / `zR` / `za`               | Fold to the top level / open all / toggle one                                                                                                                                     |
| `Ctrl-u` / `Ctrl-d`              | Smooth scroll half a page                                                                                                                                                         |
| `Space t a`                      | Turn animations off or on (smooth scrolling, the trail behind the cursor), for a slow connection                                                                                  |
| `Space t m`                      | Show past messages, newest first: errors and notifications that closed too fast. `y` copies the whole message to the system clipboard (or what you selected with `v`), `q` closes |
| `Ctrl-l`                         | Clear the search: highlights in a file, the filter in the tree, the text in a picker                                                                                              |
| `[ Space` / `] Space`            | Add an empty line above / below                                                                                                                                                   |

Precognition shows where `w`, `b`, `e` and friends would jump on the current
line.

## Clipboard and registers

| Keys          | Does                                      |
| ------------- | ----------------------------------------- |
| `"+y` / `"+p` | Copy to / paste from the system clipboard |
| `Space y`     | Swap the `"` and `+` registers            |

On the Mac this uses `pbcopy`/`pbpaste`. Over SSH, copying goes through the
terminal (OSC 52) and reaches the Mac; in terminals that don't answer clipboard
reads (Rex), `"+p` pastes what this Neovim last copied, so paste from the Mac
with Cmd+V instead.

## Sessions

auto-session saves the open files per folder when you quit and restores them
when you open that folder again (`nvim .`). Saved sessions live in
`~/.local/share/nvf/sessions/`.

| Command                            | Does                         |
| ---------------------------------- | ---------------------------- |
| `:SessionSave` / `:SessionRestore` | Save / restore now           |
| `:SessionDelete`                   | Forget this folder's session |
| `:SessionSearch`                   | Pick a saved session         |

## Debugging (DAP)

| Keys                              | Does                   |
| --------------------------------- | ---------------------- |
| `Space d b`                       | Toggle a breakpoint    |
| `Space d c`                       | Start / continue       |
| `Space d g j` / `d g i` / `d g o` | Step over / into / out |
| `Space d g c`                     | Run to the cursor      |
| `Space d h`                       | Hover a value          |
| `Space d r`                       | Toggle the REPL        |
| `Space d q` / `Space d R`         | Stop / restart         |

## Colours

The theme matches VS Code's "My Custom Theme" (Solarized Light plus the custom
function, variable and type colours); see `vscode_theme.lua`.
