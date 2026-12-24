-- Neovim beside Pi in one Rex window. `beside` (packages/pkgs/workflow-tools)
-- finds the other one; this file is Neovim's half:
--   Space p a  ask Pi about this code and stay here
--   Space p p  put a reference into Pi's prompt and go there
-- and it lets Pi open files here: a click on a path in an answer calls
-- Beside.open through this Neovim's socket.

local M = {}
_G.Beside = M

local block = vim.env.REX_BLOCK

-- The same path as NvimSocket in board-tui/internal/board/beside.go.
if block and not vim.list_contains(vim.v.argv, "--headless") then
  local dir = ("/tmp/rex-nvim-%d"):format(vim.uv.getuid())
  vim.uv.fs_mkdir(dir, 448) -- 0700
  local stat = vim.uv.fs_lstat(dir)
  -- /tmp is shared: only use a directory that is ours alone.
  if stat and stat.type == "directory" and stat.uid == vim.uv.getuid() and stat.mode % 64 == 0 then
    local socket = ("%s/%s.sock"):format(dir, block:gsub("^block:", ""))
    if not pcall(vim.fn.serverstart, socket) then
      -- Left by a Neovim that was killed, or in use by one around this one.
      if not pcall(function() vim.fn.chanclose(vim.fn.sockconnect("pipe", socket)) end) then
        os.remove(socket)
        pcall(vim.fn.serverstart, socket)
      end
    end
  end
end

-- Shows a file at a line, in a window meant for files.
function M.open(path, line)
  vim.schedule(function()
    if vim.api.nvim_get_mode().mode ~= "n" then vim.cmd.stopinsert() end
    if _G.ReviewMode and _G.ReviewMode.show_in_diff(path, line) then return end
    local target
    local wins = { vim.api.nvim_get_current_win() }
    vim.list_extend(wins, vim.api.nvim_tabpage_list_wins(0))
    for _, win in ipairs(wins) do
      local buf = vim.api.nvim_win_get_buf(win)
      local usable = vim.api.nvim_win_get_config(win).relative == ""
        and vim.bo[buf].buftype == ""
        and not vim.wo[win].diff
      if usable and (not target or vim.api.nvim_buf_get_name(buf) == path) then target = win end
    end
    vim.cmd("normal! m'") -- Ctrl-o comes back
    if target then
      vim.api.nvim_set_current_win(target)
    else
      vim.cmd("tabnew")
    end
    local buf = vim.fn.bufadd(path)
    vim.bo[buf].buflisted = true
    vim.api.nvim_win_set_buf(0, buf)
    vim.api.nvim_win_set_cursor(0, { math.max(1, math.min(line, vim.api.nvim_buf_line_count(0))), 0 })
    vim.cmd("normal! zvzz")
  end)
  return ""
end

local function warn(msg) vim.notify(msg, vim.log.levels.WARN) end

-- What the cursor or the selection is on: a reference such as /a/b.go:12-15 (or
-- :12:5-20 for part of a line), and those lines.
local function here()
  local buf = vim.api.nvim_get_current_buf()
  local path = vim.api.nvim_buf_get_name(buf)
  if path == "" or vim.bo[buf].buftype ~= "" or path:match("^%a[%w+.-]*://") then
    warn("Not a file. In a diff, use the right-hand (working tree) side.")
    return
  end
  local mode = vim.fn.mode()
  local a, b = vim.fn.getpos("v"), vim.fn.getpos(".")
  if mode:match("^[vV\22]") then
    vim.api.nvim_feedkeys(vim.keycode("<Esc>"), "nx", false)
  else
    a = b
  end
  if a[2] > b[2] or (a[2] == b[2] and a[3] > b[3]) then a, b = b, a end
  local lines = vim.api.nvim_buf_get_lines(buf, a[2] - 1, b[2], false)
  local range
  if mode == "v" and not (a[3] == 1 and b[3] >= #lines[#lines]) then
    range = a[2] == b[2] and ("%d:%d-%d"):format(a[2], a[3], b[3]) or ("%d:%d-%d:%d"):format(a[2], a[3], b[2], b[3])
  else
    range = a[2] == b[2] and tostring(a[2]) or ("%d-%d"):format(a[2], b[2])
  end
  return { ref = path .. ":" .. range, lines = lines, ft = vim.bo[buf].filetype, selected = mode:match("^[vV\22]") ~= nil }
end

local function beside(args, text, on_ok)
  vim.system(vim.list_extend({ "beside" }, args), { stdin = text, text = true }, vim.schedule_wrap(function(res)
    if res.code == 0 then
      if on_ok then on_ok() end
      return
    end
    vim.fn.setreg('"', text)
    warn(vim.trim(res.stderr) .. "\nYour text is kept: paste it with p.")
  end))
end

local max_lines = 40

function M.ask()
  local at = here()
  if not at then return end
  vim.ui.input({ prompt = ("Ask about %s > "):format(at.ref:gsub("^.*/", "")) }, function(question)
    question = vim.trim(question or "")
    if question == "" then return end
    local text = { question, "", "About `" .. at.ref .. "`:" }
    if #at.lines <= max_lines then
      local fence = "```"
      while table.concat(at.lines, "\n"):find(fence, 1, true) do fence = fence .. "`" end
      table.insert(text, fence .. at.ft)
      vim.list_extend(text, at.lines)
      table.insert(text, fence)
    end
    beside({ "ask" }, table.concat(text, "\n"), function() vim.notify("Asked. The answer appears beside you.") end)
  end)
end

function M.reference()
  local at = here()
  if at then beside({ "paste" }, at.ref .. " ") end
end

vim.keymap.set({ "n", "x" }, "<leader>pa", M.ask, { desc = "Pi: ask about this code, stay here" })
vim.keymap.set({ "n", "x" }, "<leader>pp", M.reference, { desc = "Pi: put a reference into its prompt" })
