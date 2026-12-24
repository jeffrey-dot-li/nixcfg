-- The mouse wheel moves both sides of a diff, whichever the pointer is over.
-- Vim scrolls the window under the pointer, and the other side only follows if
-- that one has the focus. The focus stays where it is.
local function scroll_diff(win, keys)
  local was = vim.api.nvim_get_current_win()
  vim.cmd("noautocmd call win_gotoid(" .. win .. ")")
  vim.cmd("normal! " .. keys)
  vim.cmd("syncbind")
  vim.cmd("noautocmd call win_gotoid(" .. was .. ")")
end

for wheel, scroll in pairs({ ["<ScrollWheelDown>"] = "<C-e>", ["<ScrollWheelUp>"] = "<C-y>" }) do
  vim.keymap.set("n", wheel, function()
    local win = vim.fn.getmousepos().winid
    local lines = vim.o.mousescroll:match("ver:(%d+)") or "3"
    if win == 0 or win == vim.api.nvim_get_current_win() or not vim.wo[win].diff or lines == "0" then return wheel end
    local keys = lines .. vim.keycode(scroll)
    if vim.wo.diff then return keys end -- the focused side takes the other along
    vim.schedule(function()
      if vim.api.nvim_win_is_valid(win) then scroll_diff(win, keys) end
    end)
    return "<Ignore>"
  end, { expr = true, desc = "Scroll, both sides of a diff together" })
end
