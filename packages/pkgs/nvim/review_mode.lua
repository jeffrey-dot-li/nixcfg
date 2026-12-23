-- Matklad-aligned Code-Reading & Review Mode for Neovim
-- Works natively with `review` CLI (`packages/pkgs/workflow-tools/review.py`)
-- and `<git-dir>/review-state.json` (live working-tree git state via `git review`).

local M = {}

local ns = vim.api.nvim_create_namespace("nixcfg_review_mode")

-- ============================================================================
-- 1. Matklad Reading Motions (always active)
-- ============================================================================

-- Split + Go-To-Definition: keep caller open beside callee (beats peek popups)
vim.keymap.set("n", "<leader>gd", function()
  vim.cmd("vsplit")
  vim.lsp.buf.definition()
end, { desc = "Split + Go to definition (matklad)" })

-- Stare at State: grep symbol under cursor across the whole repo via Telescope
vim.keymap.set("n", "<leader>fw", function()
  local ok, builtin = pcall(require, "telescope.builtin")
  if ok then
    builtin.grep_string()
  else
    vim.cmd("grep " .. vim.fn.expand("<cword>"))
  end
end, { desc = "Stare at state: grep symbol under cursor" })

-- Historical "why": git log -S <symbol> (pickaxe search) in a scratch split
vim.keymap.set("n", "<leader>gS", function()
  local word = vim.fn.expand("<cword>")
  if word == "" then return end
  local out = vim.fn.systemlist({ "git", "log", "-S", word, "--oneline", "-n", "40" })
  if vim.v.shell_error ~= 0 or #out == 0 then
    vim.notify("git log -S " .. word .. ": no matches", vim.log.levels.INFO)
    return
  end
  vim.cmd("botright 14new")
  local buf = vim.api.nvim_get_current_buf()
  vim.bo[buf].buftype = "nofile"
  vim.bo[buf].bufhidden = "wipe"
  vim.bo[buf].swapfile = false
  vim.api.nvim_buf_set_lines(buf, 0, -1, false, out)
  vim.bo[buf].modifiable = false
  vim.keymap.set("n", "q", "<cmd>close<cr>", { buffer = buf, silent = true })
  vim.keymap.set("n", "<CR>", function()
    local line = vim.api.nvim_get_current_line()
    local sha = line:match("^(%x+)")
    if sha then
      vim.cmd("DiffviewOpen " .. sha .. "^!" )
    end
  end, { buffer = buf, silent = true, desc = "Open commit in Diffview" })
end, { desc = "git log -S <symbol> (pickaxe history)" })

-- Universal Next / Prev Repeater (<C-n> / <C-p> repeat the last navigation kind)
local nav_kind = "hunk"

local function jump_hunk(dir)
  nav_kind = "hunk"
  local ok, gs = pcall(require, "gitsigns")
  if ok then
    gs.nav_hunk(dir > 0 and "next" or "prev")
  end
end

local function jump_diag(dir)
  nav_kind = "diag"
  if dir > 0 then
    vim.diagnostic.goto_next()
  else
    vim.diagnostic.goto_prev()
  end
end

local function jump_qf(dir)
  nav_kind = "qf"
  pcall(vim.cmd, dir > 0 and "cnext" or "cprev")
end

local function jump_comment(dir)
  nav_kind = "comment"
  M.jump_comment(dir)
end

local function repeat_nav(dir)
  if nav_kind == "hunk" then jump_hunk(dir)
  elseif nav_kind == "diag" then jump_diag(dir)
  elseif nav_kind == "qf" then jump_qf(dir)
  elseif nav_kind == "comment" then jump_comment(dir)
  end
end

vim.keymap.set("n", "<C-n>", function() repeat_nav(1) end, { desc = "Universal Next (repeats last nav)" })
vim.keymap.set("n", "<C-p>", function() repeat_nav(-1) end, { desc = "Universal Prev (repeats last nav)" })
vim.keymap.set("n", "<leader>nc", function() jump_hunk(1) end, { desc = "Next git change (sets C-n/C-p)" })
vim.keymap.set("n", "<leader>ne", function() jump_diag(1) end, { desc = "Next diagnostic (sets C-n/C-p)" })
vim.keymap.set("n", "<leader>nq", function() jump_qf(1) end, { desc = "Next quickfix/search hit (sets C-n/C-p)" })
vim.keymap.set("n", "<leader>nr", function() jump_comment(1) end, { desc = "Next review comment (sets C-n/C-p)" })

-- ============================================================================
-- 2. Review Mode State (<git-dir>/review-state.json)
-- ============================================================================

local function get_git_root()
  local out = vim.fn.systemlist({ "git", "rev-parse", "--show-toplevel" })
  if vim.v.shell_error ~= 0 or not out[1] then return nil end
  return out[1]
end

local function get_state_path()
  local out = vim.fn.systemlist({ "git", "rev-parse", "--git-dir" })
  if vim.v.shell_error ~= 0 or not out[1] then return nil end
  local gd = out[1]
  if not gd:match("^/") then
    gd = vim.fn.getcwd() .. "/" .. gd
  end
  return gd .. "/review-state.json"
end

local function load_state()
  local p = get_state_path()
  if not p or vim.fn.filereadable(p) == 0 then return nil, p end
  local lines = vim.fn.readfile(p)
  local ok, data = pcall(vim.fn.json_decode, table.concat(lines, "\n"))
  if not ok or type(data) ~= "table" then return nil, p end
  data.comments = data.comments or {}
  return data, p
end

local function save_state(data, p)
  if not p then return end
  local encoded = vim.fn.json_encode(data)
  vim.fn.writefile({ encoded }, p)
end

local function rel_path(buf)
  local root = get_git_root()
  local name = vim.api.nvim_buf_get_name(buf)
  if not root or name == "" then return name end
  if name:sub(1, #root + 1) == root .. "/" then
    return name:sub(#root + 2)
  end
  return name
end

-- Render pending comments as inline virtual text on the current buffer
function M.refresh_marks(buf)
  buf = buf or vim.api.nvim_get_current_buf()
  if not vim.api.nvim_buf_is_valid(buf) then return end
  vim.api.nvim_buf_clear_namespace(buf, ns, 0, -1)
  local st = load_state()
  if not st then return end
  local rp = rel_path(buf)
  local line_count = vim.api.nvim_buf_line_count(buf)
  for _, c in ipairs(st.comments) do
    if c.file == rp and c.start_line and c.start_line >= 1 and c.start_line <= line_count then
      local tag = string.format("  💬 [%s] %s", c.type or "note", c.text or "")
      vim.api.nvim_buf_set_extmark(buf, ns, c.start_line - 1, 0, {
        virt_text = { { tag, "DiagnosticWarn" } },
        virt_text_pos = "eol",
      })
    end
  end
  local status = M.status_string()
  if status ~= "" then
    pcall(vim.api.nvim_set_option_value, "winbar", "%#DiagnosticWarn#" .. status .. "%*", { scope = "local", win = 0 })
  else
    pcall(vim.api.nvim_set_option_value, "winbar", "", { scope = "local", win = 0 })
  end
end

function M.status_string()
  local st = load_state()
  if not st then return "" end
  return string.format("[REVIEW: %s · R%d · %d comments]", st.title or st.target or "?", st.round or 1, #(st.comments or {}))
end
_G.ReviewModeStatus = M.status_string

vim.api.nvim_create_autocmd({ "BufEnter", "BufWritePost" }, {
  callback = function(args)
    M.refresh_marks(args.buf)
  end,
})

-- ============================================================================
-- 3. Review Mode Actions (<leader>R...)
-- ============================================================================

-- Toggle Changed Files Tree <-> Full Repo Tree (Neo-tree, Decision #20)
local tree_mode = "changed"
vim.keymap.set("n", "<leader>Rf", function()
  if tree_mode == "changed" then
    tree_mode = "full"
    vim.cmd("Neotree filesystem left reveal")
    vim.notify("Review Tree: Full Repo (edited files highlighted)", vim.log.levels.INFO)
  else
    tree_mode = "changed"
    vim.cmd("Neotree git_status left")
    vim.notify("Review Tree: Changed Files", vim.log.levels.INFO)
  end
end, { desc = "Review: toggle Changed Tree <-> Full Repo Tree" })

-- Toggle side-by-side Diffview (swappable diff UI layer)
local diffview_open = false
vim.keymap.set("n", "<leader>Rd", function()
  if diffview_open then
    diffview_open = false
    pcall(vim.cmd, "DiffviewClose")
  else
    diffview_open = true
    vim.cmd("DiffviewOpen")
  end
end, { desc = "Review: toggle Diffview side-by-side" })

vim.keymap.set("n", "<leader>RD", "<cmd>CodeDiff<cr>", { desc = "Review: open CodeDiff (VS Code diff engine)" })

-- Add typed comment on current line or visual range (works on ANY line!)
local function add_comment(start_line, end_line)
  local st, sp = load_state()
  if not st then
    -- Allow ad-hoc commenting even if `review` CLI wasn't used
    st = {
      kind = "agent",
      target = vim.fn.systemlist({ "git", "branch", "--show-current" })[1] or "HEAD",
      round = 1,
      agent_block = "",
      comments = {},
    }
    sp = get_state_path()
  end
  local buf = vim.api.nvim_get_current_buf()
  local file = rel_path(buf)
  if file == "" then
    vim.notify("Save or open a file inside the repo first.", vim.log.levels.WARN)
    return
  end

  vim.ui.select({ "issue", "suggestion", "question", "nit" }, { prompt = "Comment type:" }, function(ctype)
    if not ctype then return end
    local loc = start_line == end_line and string.format("%s:%d", file, start_line)
      or string.format("%s:%d-%d", file, start_line, end_line)
    vim.ui.input({ prompt = string.format("[%s] %s > ", ctype, loc) }, function(text)
      if not text or vim.trim(text) == "" then return end
      table.insert(st.comments, {
        file = file,
        start_line = start_line,
        end_line = end_line,
        type = ctype,
        text = vim.trim(text),
      })
      save_state(st, sp)
      M.refresh_marks(buf)
      vim.notify(string.format("Added [%s] on %s (%d pending)", ctype, loc, #st.comments), vim.log.levels.INFO)
    end)
  end)
end

vim.keymap.set("n", "<leader>Rc", function()
  local l = vim.fn.line(".")
  add_comment(l, l)
end, { desc = "Review: add typed comment on line" })

vim.keymap.set("v", "<leader>Rc", function()
  local l1 = vim.fn.line("v")
  local l2 = vim.fn.line(".")
  if l1 > l2 then l1, l2 = l2, l1 end
  vim.api.nvim_feedkeys(vim.api.nvim_replace_termcodes("<Esc>", true, false, true), "n", false)
  add_comment(l1, l2)
end, { desc = "Review: add typed comment on visual range" })

-- Delete comment on current line
vim.keymap.set("n", "<leader>Rx", function()
  local st, sp = load_state()
  if not st or #st.comments == 0 then return end
  local buf = vim.api.nvim_get_current_buf()
  local rp = rel_path(buf)
  local l = vim.fn.line(".")
  local kept, removed = {}, 0
  for _, c in ipairs(st.comments) do
    if c.file == rp and c.start_line <= l and l <= (c.end_line or c.start_line) then
      removed = removed + 1
    else
      table.insert(kept, c)
    end
  end
  st.comments = kept
  save_state(st, sp)
  M.refresh_marks(buf)
  vim.notify(string.format("Removed %d comment(s) (%d remaining)", removed, #kept), vim.log.levels.INFO)
end, { desc = "Review: remove comment on current line" })

-- Jump between pending review comments
local comment_idx = 0
function M.jump_comment(dir)
  local st = load_state()
  if not st or #st.comments == 0 then
    vim.notify("No pending review comments.", vim.log.levels.INFO)
    return
  end
  comment_idx = ((comment_idx - 1 + dir) % #st.comments) + 1
  local c = st.comments[comment_idx]
  local root = get_git_root() or vim.fn.getcwd()
  vim.cmd("edit " .. vim.fn.fnameescape(root .. "/" .. c.file))
  vim.api.nvim_win_set_cursor(0, { c.start_line, 0 })
end

-- List & jump to pending comments
vim.keymap.set("n", "<leader>Rl", function()
  local st = load_state()
  if not st or #st.comments == 0 then
    vim.notify("No pending review comments.", vim.log.levels.INFO)
    return
  end
  local items = {}
  for i, c in ipairs(st.comments) do
    local loc = c.start_line == (c.end_line or c.start_line)
      and string.format("%s:%d", c.file, c.start_line)
      or string.format("%s:%d-%d", c.file, c.start_line, c.end_line)
    table.insert(items, string.format("%d. [%s] %s — %s", i, c.type, loc, c.text))
  end
  vim.ui.select(items, { prompt = M.status_string() }, function(_, idx)
    if not idx then return end
    local c = st.comments[idx]
    local root = get_git_root() or vim.fn.getcwd()
    vim.cmd("edit " .. vim.fn.fnameescape(root .. "/" .. c.file))
    vim.api.nvim_win_set_cursor(0, { c.start_line, 0 })
  end)
end, { desc = "Review: list & jump to pending comments" })

-- Flush batched comments (-> owning pi Rex block OR -> GitHub PR via gh)
vim.keymap.set("n", "<leader>Rs", function()
  local st, sp = load_state()
  if not st or #st.comments == 0 then
    vim.notify("No pending review comments to send.", vim.log.levels.WARN)
    return
  end

  local lines = { string.format("Review feedback (round %d on %s):", st.round or 1, st.target or "branch") }
  for i, c in ipairs(st.comments) do
    local loc = c.start_line == (c.end_line or c.start_line)
      and string.format("%s:%d", c.file, c.start_line)
      or string.format("%s:%d-%d", c.file, c.start_line, c.end_line)
    table.insert(lines, string.format("%d. [%s] `%s`: %s", i, c.type, loc, c.text))
  end
  local batch = table.concat(lines, "\n")

  -- Always copy to system clipboard as safety net
  pcall(vim.fn.setreg, "+", batch)

  if st.kind == "pr" and st.pr_number then
    vim.ui.select({ "COMMENT", "REQUEST_CHANGES", "APPROVE" }, {
      prompt = string.format("Submit %d comment(s) to GitHub PR #%d:", #st.comments, st.pr_number),
    }, function(event)
      if not event then return end
      local flag = event == "APPROVE" and "--approve" or (event == "REQUEST_CHANGES" and "--request-changes" or "--comment")
      local res = vim.fn.system({ "gh", "pr", "review", tostring(st.pr_number), flag, "--body", batch })
      if vim.v.shell_error ~= 0 then
        vim.notify("gh pr review failed (batch copied to clipboard): " .. res, vim.log.levels.ERROR)
        return
      end
      st.prev_head_sha = st.head_sha
      st.round = (st.round or 1) + 1
      st.comments = {}
      save_state(st, sp)
      M.refresh_marks()
      vim.notify(string.format("Submitted review to PR #%d (%s)!", st.pr_number, event), vim.log.levels.INFO)
    end)
    return
  end

  -- Own agent: send directly to Rex block if known (no --submit so user reviews before Enter)
  if st.agent_block and st.agent_block ~= "" and vim.fn.executable("rex") == 1 then
    local res = vim.fn.system({ "rex", "send", "-b", st.agent_block, batch })
    if vim.v.shell_error == 0 then
      st.prev_head_sha = st.head_sha
      st.round = (st.round or 1) + 1
      st.comments = {}
      save_state(st, sp)
      M.refresh_marks()
      vim.notify("Sent review batch to agent Rex block " .. st.agent_block .. " (and copied to clipboard).", vim.log.levels.INFO)
      return
    end
  end

  -- Fallback: copied to clipboard & advance round
  st.prev_head_sha = st.head_sha
  st.round = (st.round or 1) + 1
  st.comments = {}
  save_state(st, sp)
  M.refresh_marks()
  vim.notify("Copied review batch to clipboard (round advanced for next delta)!", vim.log.levels.INFO)
end, { desc = "Review: flush batched comments (-> pi block or gh PR)" })

-- Show current review status
vim.keymap.set("n", "<leader>Ri", function()
  local s = M.status_string()
  vim.notify(s ~= "" and s or "No active review (run `review <branch>` or `review pr <num>`).", vim.log.levels.INFO)
end, { desc = "Review: show active review status" })
