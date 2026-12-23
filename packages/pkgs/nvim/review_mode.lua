-- Reading motions and Review Mode.
--
-- `review <branch>` / `review pr <n>` (packages/pkgs/workflow-tools/board-tui/cmd/review)
-- shows a branch as uncommitted changes in this checkout and describes it in
-- <git-dir>/review-state.json. This file adds batched comments to that state
-- and sends them to the agent's Rex block or to the GitHub PR.
--
-- Tests: review_mode_test.lua.

local M = {}
_G.ReviewMode = M

local map = vim.keymap.set
local ns = vim.api.nvim_create_namespace("nixcfg_review_mode")

local function info(msg) vim.notify(msg, vim.log.levels.INFO) end
local function warn(msg) vim.notify(msg, vim.log.levels.WARN) end

-- Runs a command; returns stdout, or nil and the error output.
local function run(cmd, stdin)
  local ok, res = pcall(function() return vim.system(cmd, { text = true, stdin = stdin }):wait() end)
  if not ok then return nil, tostring(res) end
  if res.code ~= 0 then return nil, vim.trim(res.stderr ~= "" and res.stderr or res.stdout) end
  return res.stdout
end

-- ============================================================================
-- 1. State
-- ============================================================================

local repos = {} -- cwd -> { root, state path, batch path }

local function repo()
  local cwd = vim.fn.getcwd()
  if not repos[cwd] then
    local out = run({ "git", "rev-parse", "--show-toplevel", "--absolute-git-dir" })
    local root, dir = (out or ""):match("^([^\n]+)\n([^\n]+)")
    if not root then return nil end
    repos[cwd] = { root = root, state = dir .. "/review-state.json", batch = dir .. "/review-last-batch.md" }
  end
  return repos[cwd]
end

local function save_state(st)
  local path = repo().state
  if #st.comments == 0 and not st.head_sha then -- comments outside a review
    os.remove(path)
    return
  end
  vim.fn.writefile({ vim.fn.json_encode(st) }, path .. ".tmp")
  assert(vim.uv.fs_rename(path .. ".tmp", path))
end

-- Comments are extmarks while their file is open, so they follow edits.
local marks = {} -- buf -> { extmark id -> comment id }

local known_head -- the version the marks belong to

local function read_state()
  local r = repo()
  if not r or vim.fn.filereadable(r.state) == 0 then return nil end
  local ok, st = pcall(vim.json.decode, table.concat(vim.fn.readfile(r.state), "\n"), { luanil = { object = true } })
  if not ok or type(st) ~= "table" then
    vim.notify("Cannot read " .. r.state, vim.log.levels.ERROR)
    return nil
  end
  st.comments = st.comments or {}
  if st.head_sha == "" then st.head_sha = nil end
  return st
end

-- Reads the state, with the comments where their marks are now.
local function load_state()
  local st = read_state()
  if not st then return nil end
  if st.head_sha ~= known_head then -- `review update` has moved the comments
    known_head, marks = st.head_sha, {}
  end
  local by_id, moved = {}, false
  for _, c in ipairs(st.comments) do
    if c.id then by_id[c.id] = c end
  end
  for buf, ids in pairs(marks) do
    for mark, id in pairs(vim.api.nvim_buf_is_loaded(buf) and ids or {}) do
      local pos = vim.api.nvim_buf_get_extmark_by_id(buf, ns, mark, { details = true })
      local c = by_id[id]
      if c and pos[1] then
        local first, last = pos[1] + 1, math.max(pos[1], pos[3].end_row or 0) + 1
        moved = moved or c.start_line ~= first or c.end_line ~= last
        c.start_line, c.end_line = first, last
      end
    end
  end
  if moved then save_state(st) end
  return st
end

-- Path of a buffer relative to the repo, or nil if it isn't a file in it.
local function rel_path(buf)
  local r, name = repo(), vim.api.nvim_buf_get_name(buf)
  if not r or name == "" or vim.bo[buf].buftype ~= "" or name:match("^%a[%w+.-]*://") then return nil end
  local dir = vim.uv.fs_realpath(vim.fs.dirname(name))
  if not dir then return nil end
  local path = dir .. "/" .. vim.fs.basename(name)
  return path:sub(1, #r.root + 1) == r.root .. "/" and path:sub(#r.root + 2) or nil
end

local function loc(c, first, last)
  first, last = first or c.start_line, last or c.end_line
  return first == last and ("%s:%d"):format(c.file, first) or ("%s:%d-%d"):format(c.file, first, last)
end

-- The comment's type in a format, or nothing if it has none.
local function tag(c, format) return c.type and format:format(c.type) or "" end

local updates = {} -- what changed since you last looked: { file, first, last }

local function status(st)
  if not st then return "" end
  local n = ("%d comment%s"):format(#st.comments, #st.comments == 1 and "" or "s")
  if not st.head_sha then return ("[%s · %s]"):format(n, st.target or "") end
  local new = #updates > 0 and (" · %d updated"):format(#updates) or ""
  return ("[REVIEW · %s · R%d · %s%s]"):format(n, st.round or 1, st.title or st.target or "?", new)
end

-- ============================================================================
-- 2. Display: comments at the end of their line, status in the winbar
-- ============================================================================

local update_ns = vim.api.nvim_create_namespace("nixcfg_review_updates")

local function draw(buf, st)
  vim.api.nvim_buf_clear_namespace(buf, ns, 0, -1)
  vim.api.nvim_buf_clear_namespace(buf, update_ns, 0, -1)
  marks[buf] = nil
  local file = st and (#st.comments > 0 or #updates > 0) and rel_path(buf)
  if not file then return end
  for _, u in ipairs(updates) do
    if u.file == file then
      for line = u.first, math.min(u.last, vim.api.nvim_buf_line_count(buf)) do
        vim.api.nvim_buf_set_extmark(buf, update_ns, line - 1, 0, { number_hl_group = "ReviewUpdated", priority = 200 })
      end
    end
  end
  marks[buf] = {}
  local count = vim.api.nvim_buf_line_count(buf)
  for _, c in ipairs(st.comments) do
    if c.file == file then
      local first, last = math.min(c.start_line, count), math.min(c.end_line, count)
      local range = first ~= last and (" L%d-%d"):format(first, last) or ""
      local mark = vim.api.nvim_buf_set_extmark(buf, ns, first - 1, 0, {
        end_row = last - 1,
        end_col = 0,
        end_right_gravity = true, -- a line added before the last one grows the range
        virt_text = { { ("  💬 %s%s%s"):format(tag(c, "[%s] "), range ~= "" and range:sub(2) .. " " or "", c.text), "DiagnosticWarn" } },
        virt_text_pos = "eol",
      })
      -- Don't track a comment beyond the end of the file: it would lose its line.
      if c.id and c.end_line <= count then marks[buf][mark] = c.id end
    end
  end
end

local function is_diff_tab(tab)
  for _, win in ipairs(vim.api.nvim_tabpage_list_wins(tab)) do
    local name = vim.api.nvim_buf_get_name(vim.api.nvim_win_get_buf(win))
    if name:match("^diffview:") or name:match("^codediff:") then return true end
  end
  return false
end

vim.api.nvim_set_hl(0, "ReviewUpdated", { fg = "#fdf6e3", bg = "#268bd2", bold = true, default = true })

local bar_start = "%#DiagnosticWarn#%<["

local function draw_winbar(win, st)
  local current = vim.api.nvim_get_option_value("winbar", { win = win })
  -- Leave the winbars of other plugins (toggleterm, Diffview, dap-ui) alone.
  if current ~= "" and not vim.startswith(current, bar_start) then return end
  local show = st
    and rel_path(vim.api.nvim_win_get_buf(win))
    and vim.api.nvim_win_get_config(win).relative == ""
    and not is_diff_tab(vim.api.nvim_win_get_tabpage(win)) -- it would put the two sides one line apart
  local bar = show and "%#DiagnosticWarn#%<" .. status(st):gsub("%%", "%%%%") .. "%*" or ""
  if bar ~= current then pcall(vim.api.nvim_set_option_value, "winbar", bar, { scope = "local", win = win }) end
end

function M.refresh(st)
  st = st or load_state()
  local seen = {}
  for _, win in ipairs(vim.api.nvim_list_wins()) do
    local buf = vim.api.nvim_win_get_buf(win)
    if not seen[buf] then draw(buf, st) end
    seen[buf] = true
    draw_winbar(win, st)
  end
end

local group = vim.api.nvim_create_augroup("nixcfg_review_mode", {})
vim.api.nvim_create_autocmd("BufReadPost", { -- the marks are gone after a reload
  group = group,
  callback = function(args)
    marks[args.buf] = nil
    vim.schedule(M.refresh)
  end,
})
vim.api.nvim_create_autocmd("BufUnload", { -- keep the positions before the marks go
  group = group,
  callback = function(args)
    if marks[args.buf] then
      if not vim.bo[args.buf].modified then load_state() end
      marks[args.buf] = nil
    end
  end,
})
vim.api.nvim_create_autocmd({ "BufEnter", "BufWinEnter", "BufWritePost", "FocusGained" }, {
  group = group,
  callback = function() M.refresh() end,
})

-- ============================================================================
-- 3. Comments
-- ============================================================================

local function add_comment(first, last)
  local buf = vim.api.nvim_get_current_buf()
  local file = rel_path(buf)
  if not file then
    warn("Comments go on files of this repo. In a diff, use the right-hand (working tree) side.")
    return
  end
  local c = { id = tostring(vim.uv.hrtime()), file = file, start_line = first, end_line = last }
  vim.ui.input({ prompt = ("Comment on %s > "):format(loc(c)) }, function(text)
    text = vim.trim(text or "")
    -- "nit: rename this" gives the comment a type.
    local ctype, rest = text:match("^(%a+):%s+(.+)$")
    if ctype and vim.list_contains({ "issue", "suggestion", "question", "nit" }, ctype:lower()) then
      c.type, text = ctype:lower(), rest
    end
    if text == "" then return end
    c.text = text
    local st = load_state()
    if not st then -- comments work without `review` too
      local branch = vim.trim(run({ "git", "branch", "--show-current" }) or "")
      st = { kind = "agent", target = branch ~= "" and branch or "HEAD", round = 1, comments = {} }
    end
    table.insert(st.comments, c)
    save_state(st)
    M.refresh(st)
    info(("Added a comment on %s (%d to send)"):format(loc(c), #st.comments))
  end)
end

local function remove_comment()
  local st, file, line = load_state(), rel_path(0), vim.fn.line(".")
  local kept = {}
  for _, c in ipairs(st and st.comments or {}) do
    if not (c.file == file and c.start_line <= line and line <= c.end_line) then table.insert(kept, c) end
  end
  if not st or #kept == #st.comments then
    info("No review comment on this line.")
    return
  end
  local removed = #st.comments - #kept
  st.comments = kept
  save_state(st)
  M.refresh(st)
  info(("Removed %d comment(s) (%d remaining)"):format(removed, #kept))
end

-- Shows a file at a line, in a window meant for files: not the tree, a
-- terminal or one side of a diff (unless the file is already there).
local function open_at(file, line)
  local wins = { vim.api.nvim_get_current_win() }
  vim.list_extend(wins, vim.api.nvim_tabpage_list_wins(0))
  vim.list_extend(wins, vim.api.nvim_list_wins())
  local shown, usable
  for i, win in ipairs(wins) do
    local buf = vim.api.nvim_win_get_buf(win)
    local tab = vim.api.nvim_win_get_tabpage(win)
    if vim.api.nvim_win_get_config(win).relative == "" and vim.bo[buf].buftype == "" then
      if tab == vim.api.nvim_get_current_tabpage() and rel_path(buf) == file then shown = shown or win end
      if not is_diff_tab(tab) then usable = usable or win end
    end
  end
  vim.cmd("normal! m'")
  if shown or usable then
    vim.api.nvim_set_current_win(shown or usable)
  else
    vim.cmd("tabnew")
  end
  if not shown then
    local buf = vim.fn.bufadd(repo().root .. "/" .. file)
    vim.bo[buf].buflisted = true
    vim.api.nvim_win_set_buf(0, buf)
  end
  vim.api.nvim_win_set_cursor(0, { math.min(line, vim.api.nvim_buf_line_count(0)), 0 })
  vim.cmd("normal! zv")
end

local function before(file_a, line_a, file_b, line_b)
  if file_a ~= file_b then return file_a < file_b end
  return line_a < line_b
end

local function sort_comments(st)
  table.sort(st.comments, function(a, b) return before(a.file, a.start_line, b.file, b.start_line) end)
end

-- The comments in file and line order, or nil (with a message) if there are none.
local function sorted_comments()
  local st = load_state()
  if not st or #st.comments == 0 then
    info("No pending review comments.")
    return nil
  end
  sort_comments(st)
  return st.comments, st
end

local function jump_comment(dir)
  local list = sorted_comments()
  if not list then return end
  local file, line = rel_path(0) or "", vim.fn.line(".")
  local target = dir > 0 and list[1] or list[#list]
  for i = dir > 0 and 1 or #list, dir > 0 and #list or 1, dir do
    local c = list[i]
    local beyond
    if dir > 0 then
      beyond = before(file, line, c.file, c.start_line)
    else
      beyond = before(c.file, c.start_line, file, line)
    end
    if beyond then
      target = c
      break
    end
  end
  open_at(target.file, target.start_line)
end

local function list_comments()
  local list, st = sorted_comments()
  if not list then return end
  vim.ui.select(list, {
    prompt = status(st),
    format_item = function(c) return ("%s%s — %s"):format(tag(c, "[%s] "), loc(c), c.text) end,
  }, function(c)
    if c then open_at(c.file, c.start_line) end
  end)
end

-- ============================================================================
-- 4. Sending
-- ============================================================================

-- The reviewer may have edited files, but the agent and GitHub know only the
-- reviewed commit: translate a comment's lines to that version of the file.
local function reviewed_lines(st, c)
  local old = st.head_sha and run({ "git", "show", st.head_sha .. ":" .. c.file })
  if not old then return c.start_line, c.end_line end
  local path, new, buf = repo().root .. "/" .. c.file, nil, nil
  for _, b in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_loaded(b) and rel_path(b) == c.file then buf = b end
  end
  if buf then
    new = table.concat(vim.api.nvim_buf_get_lines(buf, 0, -1, false), "\n") .. "\n"
  elseif vim.fn.filereadable(path) == 1 then
    new = table.concat(vim.fn.readfile(path), "\n") .. "\n"
  else
    return c.start_line, c.end_line
  end
  local hunks = vim.text.diff(old, new, { result_type = "indices" })
  local function translate(line)
    local shift = 0
    for _, h in ipairs(hunks) do
      local old_start, old_count, new_start, new_count = unpack(h)
      if new_count > 0 and line >= new_start and line < new_start + new_count then -- on an edited line
        return math.max(1, old_start + math.max(0, math.min(line - new_start, old_count - 1)))
      end
      if line >= new_start + math.max(new_count, 1) then shift = shift + old_count - new_count end
    end
    return line + shift
  end
  return translate(c.start_line), translate(c.end_line)
end

-- GitHub takes line comments only inside the PR's diff hunks (with 3 lines of
-- context) and rejects the whole review otherwise. file -> list of {first, last}.
local function pr_hunks(st)
  local base = run({ "git", "merge-base", st.base_ref, st.head_sha })
  local diff = base and run({
    "git", "-c", "core.quotePath=false", "diff", "-M", "-U3", "--no-color", "--no-ext-diff", "--no-textconv",
    "--src-prefix=a/", "--dst-prefix=b/", vim.trim(base), st.head_sha,
  })
  local hunks, file, old_left, new_left = {}, nil, 0, 0
  for line in vim.gsplit(diff or "", "\n", { plain = true }) do
    local kind = line:sub(1, 1)
    if old_left > 0 or new_left > 0 then -- inside a hunk
      if kind == "+" then
        new_left = new_left - 1
      elseif kind == "-" then
        old_left = old_left - 1
      elseif kind ~= "\\" then
        old_left, new_left = old_left - 1, new_left - 1
      end
    elseif line:match("^%+%+%+ ") then
      file = line:match("^%+%+%+ b/([^\t]*)")
    else
      local old_count, first, count = line:match("^@@ %-%d+,?(%d*) %+(%d+),?(%d*) @@")
      if first and file then
        old_left, new_left = tonumber(old_count) or 1, tonumber(count) or 1
        hunks[file] = hunks[file] or {}
        table.insert(hunks[file], { tonumber(first), tonumber(first) + new_left - 1 })
      end
    end
  end
  return hunks
end

-- Payload of POST /repos/{owner}/{repo}/pulls/{n}/reviews.
local function pr_payload(st, event)
  local hunks, inline, rest = pr_hunks(st), {}, {}
  for _, c in ipairs(st.comments) do
    local first, last = reviewed_lines(st, c)
    local in_diff = false
    for _, h in ipairs(hunks[c.file] or {}) do
      in_diff = in_diff or (h[1] <= first and last <= h[2])
    end
    if in_diff then
      local item = { path = c.file, line = last, side = "RIGHT", body = tag(c, "**%s:** ") .. c.text }
      if first ~= last then item.start_line, item.start_side = first, "RIGHT" end
      table.insert(inline, item)
    else
      table.insert(rest, ("- `%s` %s%s"):format(loc(c, first, last), tag(c, "**%s:** "), c.text))
    end
  end
  local body
  if #rest > 0 then
    body = "Comments outside the diff:\n\n" .. table.concat(rest, "\n")
  elseif event ~= "APPROVE" then -- GitHub requires a body for the other events
    body = ("%d inline comment%s."):format(#inline, #inline == 1 and "" or "s")
  end
  return { commit_id = st.head_sha, event = event, body = body, comments = #inline > 0 and inline or nil }
end

local function batch_text(st)
  local lines = { ("Review feedback (round %d on %s):"):format(st.round or 1, st.target or "branch") }
  if st.head_sha then
    lines[1] = ("Review feedback (round %d on %s; line numbers as of %s):"):format(st.round, st.target, st.head_sha:sub(1, 10))
  end
  for i, c in ipairs(st.comments) do
    local first, last = reviewed_lines(st, c)
    table.insert(lines, ("%d. %s`%s`: %s"):format(i, tag(c, "[%s] "), loc(c, first, last), c.text))
  end
  return table.concat(lines, "\n")
end

local function finish_round(st, msg)
  st.prev_head_sha = st.head_sha
  st.seen_head_sha, updates = nil, {} -- mark what comes in answer to these
  st.round = (st.round or 1) + 1
  st.comments = {}
  save_state(st)
  M.refresh(st.head_sha and st or nil)
  info(msg)
end

local function send_to_github(st)
  local n = #st.comments
  -- Without comments only an approval has something to say.
  local events = n > 0 and { "COMMENT", "REQUEST_CHANGES", "APPROVE" } or { "APPROVE" }
  vim.ui.select(events, {
    prompt = ("Submit %d comment(s) to GitHub PR #%d as:"):format(n, st.pr_number),
  }, function(event)
    if not event then return end
    local _, err = run({
      "gh", "api", "--method", "POST", ("repos/{owner}/{repo}/pulls/%d/reviews"):format(st.pr_number), "--input", "-",
    }, vim.json.encode(pr_payload(st, event)))
    if err then
      vim.notify("GitHub did not accept the review; your comments are kept.\n" .. err, vim.log.levels.ERROR)
      return
    end
    finish_round(st, ("Submitted review to PR #%d (%s)."):format(st.pr_number, event))
  end)
end

local function send()
  local st = load_state()
  if not st or (#st.comments == 0 and not st.pr_number) then
    warn("No pending review comments to send.")
    return
  end
  sort_comments(st)
  if #st.comments > 0 then
    local batch = batch_text(st)
    vim.fn.writefile(vim.split(batch, "\n"), repo().batch)
    pcall(vim.fn.setreg, "+", batch)
  end
  if st.kind == "pr" and st.pr_number then return send_to_github(st) end

  -- The agent beside this window, unless the review names another one.
  local beside = run({ "beside", "pi", st.agent_block or "" })
  if beside then
    local block = vim.trim(beside)
    if run({ "beside", "paste", block }, batch_text(st)) then
      finish_round(st, "Pasted the comments into the agent's prompt; press Enter there to send them.")
      return
    end
  end

  local block = st.agent_block
  if not block or block == "" then
    finish_round(st, "No agent in this window: copied the comments to the clipboard (also in " .. repo().batch .. ").")
    return
  end
  -- Sent as a paste and without Enter: you read it in the prompt and submit it.
  local text = "\27[200~" .. batch_text(st):gsub("\27", "") .. "\27[201~"
  local _, err = run({ "rex", "send", "-b", block, text })
  if not err then
    finish_round(st, "Pasted the comments into Rex block " .. block .. "; press Enter there to submit.")
    return
  end
  vim.notify("Could not send to Rex block " .. block .. ": " .. err, vim.log.levels.ERROR)
  vim.ui.select({ "Keep the comments", "Finish the round, I'll paste them myself" }, {
    prompt = "The comments are on the clipboard:",
  }, function(_, i)
    if i == 2 then finish_round(st, "Round finished (comments also in " .. repo().batch .. ").") end
  end)
end

-- ============================================================================
-- 5. Views
-- ============================================================================

local function toggle_tree()
  local source
  for _, win in ipairs(vim.api.nvim_tabpage_list_wins(0)) do
    source = source or vim.b[vim.api.nvim_win_get_buf(win)].neo_tree_source
  end
  if source == "git_status" then
    vim.cmd("Neotree filesystem left reveal")
  else
    vim.cmd("Neotree git_status left")
  end
end

-- The diff is drawn where the file is: the tree and every other window stay as
-- they are, and the diff follows the file you open. Two layouts:
--   split   the version before the changes in a window to the left
--   inline  removed lines shown between the real ones, for a narrow window
local diff = {} -- layout, and for split: tab, file (window), base (window), path

local function base_text(path)
  local at = run({ "git", "-C", repo().root, "show", "HEAD:" .. path })
  if at then return at end
  -- A renamed file: compare it with what it was called before.
  for line in vim.gsplit(run({ "git", "-C", repo().root, "-c", "core.quotePath=false", "diff", "-M", "--name-status", "--diff-filter=R", "HEAD" }) or "", "\n") do
    local old, new = line:match("^R%d*\t([^\t]+)\t(.+)$")
    if new == path then return run({ "git", "-C", repo().root, "show", "HEAD:" .. old }) end
  end
end

local function valid(win) return win and vim.api.nvim_win_is_valid(win) end

local function leave_diff(win)
  vim.api.nvim_win_call(win, function() vim.cmd("diffoff") end)
  vim.wo[win].winhighlight = ""
  vim.wo[win].foldenable = vim.go.foldenable
  vim.w[win].in_place_diff = nil
end

local function close_base()
  if valid(diff.file) then
    leave_diff(diff.file)
  end
  local base = diff.base
  diff.base, diff.path = nil, nil
  if valid(base) then pcall(vim.api.nvim_win_close, base, true) end
end

local function show_split()
  local buf = vim.api.nvim_win_get_buf(diff.file)
  local path = rel_path(buf)
  if path == diff.path and valid(diff.base) then return end
  local text = path and base_text(path)
  close_base()
  if not text then return end -- a new file has nothing to compare with

  local base = vim.api.nvim_create_buf(false, true)
  vim.api.nvim_buf_set_lines(base, 0, -1, false, vim.split((text:gsub("\n$", "")), "\n"))
  vim.bo[base].bufhidden = "wipe"
  vim.bo[base].modifiable = false
  vim.bo[base].tabstop = vim.bo[buf].tabstop
  vim.api.nvim_buf_set_name(base, ("before://%d/%s"):format(base, path))
  -- Highlighting only: setting the filetype would start plugins for it too.
  local lang = vim.treesitter.language.get_lang(vim.bo[buf].filetype)
  if not (lang and pcall(vim.treesitter.start, base, lang)) then vim.bo[base].syntax = vim.bo[buf].filetype end

  diff.path = path
  diff.base = vim.api.nvim_open_win(base, false, { split = "left", win = diff.file })
  vim.w[diff.file].in_place_diff = true
  for win, colours in pairs({
    [diff.base] = "DiffAdd:DiffOld,DiffChange:DiffOld,DiffText:DiffOldText,DiffDelete:DiffFiller",
    [diff.file] = "DiffAdd:DiffNew,DiffChange:DiffNew,DiffText:DiffNewText,DiffDelete:DiffFiller",
  }) do
    vim.api.nvim_win_call(win, function() vim.cmd("diffthis") end)
    vim.wo[win].foldenable = false -- keep the unchanged code in view
    vim.wo[win].foldcolumn = "0"
    vim.wo[win].winhighlight = colours
  end
  diff.base_buf = base
  -- Both sides need a bar, or they would be one line apart.
  if vim.wo[diff.file].winbar ~= "" then vim.wo[diff.base].winbar = "%#Comment#before" end
  if vim.api.nvim_win_get_cursor(diff.file)[1] == 1 then -- just opened: go to the first change
    local now = table.concat(vim.api.nvim_buf_get_lines(buf, 0, -1, false), "\n") .. "\n"
    local first = vim.text.diff(text, now, { result_type = "indices" })[1]
    if first then
      vim.api.nvim_win_set_cursor(diff.file, { math.max(1, first[3]), 0 })
      vim.api.nvim_win_call(diff.file, function() vim.cmd("normal! zz") end)
    end
  end
end

local function inline(on)
  local gs = require("gitsigns")
  gs.toggle_linehl(on)
  gs.toggle_word_diff(on)
  gs.toggle_deleted(on)
end

-- The window that shows a file, preferring the current one.
local function file_window()
  local wins = { vim.api.nvim_get_current_win() }
  vim.list_extend(wins, vim.api.nvim_tabpage_list_wins(0))
  for _, win in ipairs(wins) do
    if vim.api.nvim_win_get_config(win).relative == "" and rel_path(vim.api.nvim_win_get_buf(win)) then return win end
  end
end

-- Precognition's hints take up a line, which would put the sides one apart.
local hints_were
local function hide_hints(hide)
  local ok, hints = pcall(require, "precognition")
  if not ok then return end
  if hide and hints.is_visible() then
    hints_were = true
    hints.hide()
  elseif not hide and hints_were then
    hints_were = nil
    hints.show()
  end
end

local function diff_off()
  hide_hints(false)
  if diff.layout == "inline" then inline(false) end
  if diff.layout == "split" then close_base() end
  diff = {}
end

local function diff_on(layout)
  local win = file_window()
  if not win then
    info("Open a file from the tree first.")
    return
  end
  layout = layout or (vim.api.nvim_win_get_width(win) >= 150 and "split" or "inline")
  diff = { layout = layout, file = win, tab = vim.api.nvim_get_current_tabpage() }
  if layout == "inline" then
    inline(true)
  else
    hide_hints(true)
    show_split()
  end
end

local function follow_file()
  if diff.layout == "split" and not valid(diff.file) then diff_off() end
  if diff.layout == "split" and vim.api.nvim_get_current_tabpage() == diff.tab then
    -- Whatever is opened from the side before the changes (the tree, a search and
    -- go-to-definition use the window you were in) belongs in the file's window.
    if valid(diff.base) and vim.api.nvim_win_get_buf(diff.base) ~= diff.base_buf then
      local buf = vim.api.nvim_win_get_buf(diff.base)
      local cursor = vim.api.nvim_win_get_cursor(diff.base)
      local focused = vim.api.nvim_get_current_win() == diff.base
      leave_diff(diff.base)
      vim.api.nvim_win_set_buf(diff.file, buf)
      vim.api.nvim_win_set_cursor(diff.file, cursor)
      if focused then vim.api.nvim_set_current_win(diff.file) end
      diff.path = nil
    end
    if rel_path(vim.api.nvim_win_get_buf(diff.file)) then show_split() end
  end
  -- Other windows can end up with the diff's options: one split off from it, or
  -- one showing a file that was in it, as Neovim remembers options per file.
  for _, win in ipairs(vim.api.nvim_tabpage_list_wins(0)) do
    if win ~= diff.file and win ~= diff.base or diff.layout ~= "split" or not valid(diff.base) then
      if vim.wo[win].winhighlight:find("DiffFiller", 1, true) then leave_diff(win) end
    end
  end
end

vim.api.nvim_create_autocmd({ "BufWinEnter", "BufEnter", "WinNew" }, { group = group, callback = vim.schedule_wrap(follow_file) })
vim.api.nvim_create_autocmd("WinClosed", {
  group = group,
  callback = function(args)
    local win = tonumber(args.match)
    if diff.layout == "split" and (win == diff.file or (win == diff.base and diff.base)) then vim.schedule(diff_off) end
  end,
})

-- The cursor animation opens floating windows, and one that appears while
-- Diffview closes its tab makes that fail with E445. Pause it in Diffview tabs.
local smear_was
vim.api.nvim_create_autocmd("User", {
  group = group,
  pattern = "DiffviewViewEnter",
  callback = function()
    local ok, smear = pcall(require, "smear_cursor")
    if ok and smear_was == nil then smear_was, smear.enabled = smear.enabled, false end
  end,
})
vim.api.nvim_create_autocmd("TabEnter", {
  group = group,
  callback = vim.schedule_wrap(function()
    if smear_was ~= nil and not require("diffview.lib").get_current_view() then
      require("smear_cursor").enabled, smear_was = smear_was, nil
    end
  end),
})

-- ============================================================================
-- 6. Updates: an open review follows the agent's commits
-- ============================================================================

-- The changed places between two versions, by their lines in the second.
local function changes(from, to)
  local out, file = {}, nil
  local text = run({
    "git", "-C", repo().root, "-c", "core.quotePath=false", "diff", "-U0", "--no-color", "--no-ext-diff",
    "--src-prefix=a/", "--dst-prefix=b/", from, to,
  })
  for line in vim.gsplit(text or "", "\n", { plain = true }) do
    file = line:match("^%+%+%+ b/([^\t]*)") or file
    local first, count = line:match("^@@ %-%d+,?%d* %+(%d+),?(%d*) @@")
    if first and file then
      first, count = math.max(1, tonumber(first)), tonumber(count) or 1
      table.insert(out, { file = file, first = first, last = first + math.max(count, 1) - 1 })
    end
  end
  return out
end

-- Loads the new versions of open files, with every window still on the same code.
local function reload_files()
  for _, buf in ipairs(vim.api.nvim_list_bufs()) do
    local name = vim.api.nvim_buf_get_name(buf)
    if vim.api.nvim_buf_is_loaded(buf) and rel_path(buf) and not vim.bo[buf].modified and vim.fn.filereadable(name) == 1 then
      local old, views = vim.api.nvim_buf_get_lines(buf, 0, -1, false), {}
      for _, win in ipairs(vim.fn.win_findbuf(buf)) do
        views[win] = vim.api.nvim_win_call(win, vim.fn.winsaveview)
      end
      vim.bo[buf].autoread = true
      vim.cmd("silent! checktime " .. buf)
      local new = vim.api.nvim_buf_get_lines(buf, 0, -1, false)
      if not vim.deep_equal(old, new) then
        local hunks = vim.text.diff(table.concat(old, "\n") .. "\n", table.concat(new, "\n") .. "\n", { result_type = "indices" })
        local function moved(line)
          local to = line
          for _, h in ipairs(hunks) do
            local at, n, new_n = h[1], h[2], h[4]
            if n > 0 and line >= at and line < at + n then return h[3] end
            if line >= at + math.max(n, 1) then to = to + new_n - n end
          end
          return to
        end
        for win, view in pairs(views) do
          local above = view.lnum - view.topline
          view.lnum = math.max(1, math.min(moved(view.lnum), #new))
          view.topline = math.max(1, view.lnum - above)
          vim.api.nvim_win_call(win, function() vim.fn.winrestview(view) end)
        end
      end
    end
  end
end

local shown -- head and base that are on screen
local waiting -- an update that could not be applied yet, so it is said once

local function show_update(st)
  local before = shown.head
  shown = { head = st.head_sha, base = st.base_sha }
  updates = changes(st.seen_head_sha or before, st.head_sha)
  reload_files()
  if diff.layout == "split" then
    diff.path = nil -- the version before the changes may be another one now
    show_split()
  end
  M.refresh()
  pcall(function() require("gitsigns").refresh() end)
  pcall(function() require("neo-tree.sources.manager").refresh("git_status") end)
  local files, seen = {}, {}
  for _, c in ipairs(changes(before, st.head_sha)) do
    if not seen[c.file] then table.insert(files, vim.fs.basename(c.file)) end
    seen[c.file] = true
  end
  info(("The agent updated %s. Space n u goes through the changes."):format(#files > 0 and #files <= 4 and table.concat(files, ", ") or #files .. " files"))
end

local function apply_update(st, head)
  if waiting == head then return end
  local unsaved = {}
  for _, buf in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_loaded(buf) and vim.bo[buf].modified then
      local path = rel_path(buf)
      if path then unsaved[path] = true end
    end
  end
  for _, c in ipairs(next(unsaved) and changes(st.head_sha, head) or {}) do
    if unsaved[c.file] then
      waiting = head
      warn("The agent changed " .. c.file .. ", where you have unsaved changes. Save or undo them, then run :ReviewUpdate.")
      return
    end
  end
  load_state() -- stores where the comments are now
  local _, err = run({ "review", "update" })
  if err then
    waiting = head
    warn("The agent has a new version, but " .. err:gsub("^review: ", "") .. "\n:ReviewUpdate tries again.")
    return
  end
  waiting = nil
  local new = load_state()
  if new and new.head_sha ~= shown.head then show_update(new) end
end

function M.check_for_update()
  local st = read_state()
  if not st or not st.head_sha then
    shown, updates = nil, {}
    return
  end
  if not shown then
    shown = { head = st.head_sha, base = st.base_sha }
    updates = st.seen_head_sha and changes(st.seen_head_sha, st.head_sha) or {}
    M.refresh()
  end
  -- Not while you type, or are in a prompt or a list.
  if vim.api.nvim_get_mode().mode ~= "n" or vim.api.nvim_win_get_config(0).relative ~= "" then return end
  if st.head_sha ~= shown.head then -- updated from outside, such as the board
    show_update(load_state())
    return
  end
  if st.kind == "pr" then return end -- that needs the network: :ReviewUpdate
  vim.system({ "git", "-C", repo().root, "rev-parse", "--verify", "--quiet", "refs/heads/" .. st.target .. "^{commit}" }, { text = true }, vim.schedule_wrap(function(res)
    local head = vim.trim(res.stdout or "")
    if res.code == 0 and head ~= "" and shown and head ~= shown.head and vim.api.nvim_get_mode().mode == "n" then apply_update(st, head) end
  end))
end

if #vim.api.nvim_list_uis() > 0 or not vim.list_contains(vim.v.argv, "--headless") then
  local busy = false
  vim.uv.new_timer():start(500, 2000, vim.schedule_wrap(function()
    if busy then return end
    busy = true
    pcall(M.check_for_update)
    busy = false
  end))
end

vim.api.nvim_create_user_command("ReviewUpdate", function()
  local st = read_state()
  if not st or not st.head_sha then return info("No active review.") end
  waiting = nil
  shown = shown or { head = st.head_sha, base = st.base_sha }
  apply_update(st, "newest")
  waiting = nil
  local now = read_state()
  if now and now.head_sha == st.head_sha then info("Nothing new.") end
end, { desc = "Get the newest version of what is reviewed" })

local function mark_seen()
  local st = load_state()
  if not st or #updates == 0 then
    info("Nothing is marked as updated.")
    return
  end
  st.seen_head_sha, updates = nil, {}
  save_state(st)
  M.refresh(st)
end

local function jump_update(dir)
  if #updates == 0 then
    info("Nothing is marked as updated.")
    return
  end
  local file, line = rel_path(0) or "", vim.fn.line(".")
  local target = dir > 0 and updates[1] or updates[#updates]
  for i = dir > 0 and 1 or #updates, dir > 0 and #updates or 1, dir do
    local u = updates[i]
    local beyond
    if dir > 0 then beyond = before(file, line, u.file, u.first) else beyond = before(u.file, u.first, file, line) end
    if beyond then
      target = u
      break
    end
  end
  open_at(target.file, target.first)
end

-- `review` starts nvim with this.
vim.api.nvim_create_user_command("ReviewStart", function()
  local function open() vim.schedule(function() vim.cmd("Neotree git_status left") end) end
  if vim.v.vim_did_enter == 1 then
    open()
  else
    vim.api.nvim_create_autocmd("VimEnter", { group = group, once = true, callback = open })
  end
end, { desc = "Open the review's changed files" })

map("n", "<leader>Rf", toggle_tree, { desc = "Review: toggle changed files / full repo tree" })
map("n", "<leader>Rd", function()
  if diff.layout then diff_off() else diff_on() end
end, { desc = "Review: show / hide the diff in this window" })
map("n", "<leader>RD", function()
  local other = diff.layout == "split" and "inline" or diff.layout == "inline" and "split" or nil
  diff_off()
  diff_on(other)
end, { desc = "Review: diff side by side / inline" })
map("n", "<leader>Rc", function()
  local line = vim.fn.line(".")
  add_comment(line, line)
end, { desc = "Review: comment on this line" })
map("x", "<leader>Rc", function()
  local a, b = vim.fn.line("v"), vim.fn.line(".")
  -- "x": leave visual mode now; a queued Esc would cancel the prompt.
  vim.api.nvim_feedkeys(vim.keycode("<Esc>"), "nx", false)
  add_comment(math.min(a, b), math.max(a, b))
end, { desc = "Review: comment on the selected lines" })
map("n", "<leader>Rx", remove_comment, { desc = "Review: remove comment on this line" })
map("n", "<leader>Rl", list_comments, { desc = "Review: list and jump to pending comments" })
map("n", "<leader>Rs", send, { desc = "Review: send comments (agent's Rex block or GitHub PR)" })
map("n", "<leader>Ru", mark_seen, { desc = "Review: the updates are read, clear their marks" })
map("n", "<leader>Ri", function()
  local st = load_state()
  info(st and status(st) or "No active review (run `review <branch>` or `review pr <num>`).")
end, { desc = "Review: show status" })

-- ============================================================================
-- 7. Reading motions (always active)
-- ============================================================================

-- Keep the caller visible beside the definition.
map("n", "<leader>gd", function()
  if #vim.lsp.get_clients({ bufnr = 0, method = "textDocument/definition" }) == 0 then
    warn("No language server for this file.")
    return
  end
  vim.lsp.buf.definition({
    on_list = function(list)
      local item = list.items[1]
      if not item then return end
      vim.cmd("vsplit")
      local buf = item.bufnr or vim.fn.bufadd(item.filename)
      vim.bo[buf].buflisted = true
      vim.api.nvim_win_set_buf(0, buf)
      vim.api.nvim_win_set_cursor(0, { item.lnum, item.col - 1 })
      vim.cmd("normal! zv")
      if #list.items > 1 then
        vim.fn.setqflist({}, " ", list)
        info(("%d definitions; Space n q goes through them"):format(#list.items))
      end
    end,
  })
end, { desc = "Split + go to definition" })

map("n", "<leader>fw", function()
  require("telescope.builtin").grep_string({ word_match = "-w", cwd = (repo() or {}).root })
end, { desc = "Grep symbol under cursor across the repo" })

map("n", "<leader>gS", function()
  local word = vim.fn.expand("<cword>")
  if word == "" then return end
  local cmd = { "git", "log", "-S", word, "--oneline", "-n", "40", "HEAD" }
  local st = read_state() -- HEAD is the base during a review: add the branch's commits
  if st and st.head_sha then table.insert(cmd, st.head_sha) end
  info("Searching history for " .. word .. "…")
  vim.system(cmd, { text = true }, vim.schedule_wrap(function(res)
    local lines = vim.split(vim.trim(res.stdout or ""), "\n")
    if res.code ~= 0 or lines[1] == "" then
      info("git log -S " .. word .. ": " .. (res.code ~= 0 and vim.trim(res.stderr) or "no matches"))
      return
    end
    vim.cmd("botright 14new")
    local buf = vim.api.nvim_get_current_buf()
    vim.bo[buf].buftype = "nofile"
    vim.bo[buf].bufhidden = "wipe"
    vim.bo[buf].swapfile = false
    vim.api.nvim_buf_set_lines(buf, 0, -1, false, lines)
    vim.bo[buf].modifiable = false
    map("n", "q", "<cmd>close<cr>", { buffer = buf, silent = true })
    map("n", "<CR>", function()
      local sha = vim.api.nvim_get_current_line():match("^(%x+)")
      if sha then vim.cmd("DiffviewOpen " .. sha .. "^!") end
    end, { buffer = buf, silent = true, desc = "Open commit in Diffview" })
  end))
end, { desc = "Commits that added or removed this symbol (git log -S)" })

-- Ctrl-n / Ctrl-p repeat whichever of these was used last.
local jumps = {
  hunk = function(dir) require("gitsigns").nav_hunk(dir > 0 and "next" or "prev") end,
  diag = function(dir) vim.diagnostic.jump({ count = dir, float = true }) end,
  qf = function(dir)
    local ok, err = pcall(vim.cmd, dir > 0 and "cnext" or "cprev")
    if not ok then info((err:gsub("^.-(E%d+:)", "%1"))) end
  end,
  comment = jump_comment,
  update = jump_update,
}
local last_jump = "hunk"

for key, jump in pairs({
  c = { "hunk", "git change in this file" },
  e = { "diag", "diagnostic" },
  q = { "qf", "quickfix entry" },
  r = { "comment", "review comment" },
  u = { "update", "place the agent updated" },
}) do
  map("n", "<leader>n" .. key, function()
    last_jump = jump[1]
    jumps[last_jump](1)
  end, { desc = "Next " .. jump[2] .. " (Ctrl-n/Ctrl-p repeat)" })
end
map("n", "<C-n>", function() jumps[last_jump](1) end, { desc = "Next (repeats the last Space n …)" })
map("n", "<C-p>", function() jumps[last_jump](-1) end, { desc = "Previous (repeats the last Space n …)" })

-- vim-visual-multi takes Ctrl-n when it loads, after this file. Multi-cursor
-- starts with gb instead, as in VSCodeVim.
vim.g.VM_maps = vim.tbl_extend("keep", { ["Find Under"] = "gb", ["Find Subword Under"] = "gb" }, vim.g.VM_maps or {})
