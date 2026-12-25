-- `:cheatsheet` opens CHEATSHEET.md the way `:help` opens a help page, and
-- `:cheatsheet lazygit` goes to that section, or else to where it is mentioned.
local sheet = "@cheatsheet@"

local function headings()
  local out = {}
  for _, line in ipairs(vim.fn.readfile(sheet)) do
    local title = line:match("^##+ (.*)")
    if title then out[#out + 1] = title end
  end
  return out
end

vim.api.nvim_create_user_command("Cheatsheet", function(args)
  local win
  for _, w in ipairs(vim.api.nvim_tabpage_list_wins(0)) do
    if vim.bo[vim.api.nvim_win_get_buf(w)].buftype == "help" then win = w end
  end
  if win then
    vim.api.nvim_set_current_win(win)
  else
    vim.cmd("split")
    if vim.api.nvim_win_get_height(0) < vim.o.helpheight then vim.cmd("resize " .. vim.o.helpheight) end
  end
  vim.cmd("keepalt edit " .. vim.fn.fnameescape(sheet))
  vim.bo.buflisted = false
  vim.bo.modifiable = false
  vim.bo.readonly = true
  vim.bo.buftype = "help" -- so `:help` uses this window next, and it isn't saved in a session
  vim.wo[0][0].wrap = false -- the tables are wide
  if args.args == "" then return end
  local text = "\\c\\V" .. vim.fn.escape(args.args, "\\")
  vim.api.nvim_win_set_cursor(0, { 1, 0 })
  if vim.fn.search("\\v^##+ .*" .. text, "cW") == 0 and vim.fn.search(text, "cW") == 0 then
    vim.notify("Not in the cheatsheet: " .. args.args, vim.log.levels.WARN)
  end
  vim.cmd("normal! zt")
end, {
  nargs = "?",
  desc = "Keys and commands of this Neovim",
  complete = function(start)
    return vim.tbl_filter(function(title) return title:lower():find(start:lower(), 1, true) ~= nil end, headings())
  end,
})

-- Neovim's own commands are lower case, and only those may be.
vim.cmd([[cnoreabbrev <expr> cheatsheet getcmdtype() == ":" && getcmdline() ==# "cheatsheet" ? "Cheatsheet" : "cheatsheet"]])
