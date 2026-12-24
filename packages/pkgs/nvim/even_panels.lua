-- Keeps the panels in proportion when the terminal changes size, as when Rex
-- zooms a pane. Neovim takes the space from one panel and does not give it
-- back, so after narrow and wide again one of them is a sliver.
--
-- Panels with a fixed width (the file tree) keep theirs, including one set by
-- hand; the others are made equal.
local group = vim.api.nvim_create_augroup("nixcfg_even_panels", { clear = true })

local function fixed_windows()
  return vim.tbl_filter(function(win)
    return vim.wo[win].winfixwidth and vim.api.nvim_win_get_config(win).relative == ""
  end, vim.api.nvim_tabpage_list_wins(0))
end

local function even()
  vim.t.uneven = false
  for _, win in ipairs(fixed_windows()) do
    local want = vim.w[win].kept_width
    if want then vim.api.nvim_win_set_width(win, math.min(want, math.max(1, math.floor(vim.o.columns / 2)))) end
  end
  vim.cmd("wincmd =")
  for _, win in ipairs(fixed_windows()) do
    vim.w[win].given_width = vim.api.nvim_win_get_width(win)
  end
end

vim.api.nvim_create_autocmd("VimResized", {
  group = group,
  callback = function()
    for _, tab in ipairs(vim.api.nvim_list_tabpages()) do
      vim.t[tab].uneven = true
    end
    even()
  end,
})

vim.api.nvim_create_autocmd("TabEnter", {
  group = group,
  callback = function()
    if vim.t.uneven then even() end
  end,
})

-- A width that was not given above was chosen: by the plugin or by hand.
vim.api.nvim_create_autocmd("WinResized", {
  group = group,
  callback = function()
    if vim.t.uneven then return end
    for _, win in ipairs(fixed_windows()) do
      local width = vim.api.nvim_win_get_width(win)
      if width ~= vim.w[win].given_width then
        vim.w[win].kept_width, vim.w[win].given_width = width, width
      end
    end
  end,
})
