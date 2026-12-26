-- Space Space: find any action by name and do it, like VS Code's command
-- palette. It lists every key that has a description, plus these, which are
-- built into Neovim (or commands without a key) and so are not in its key list.
local builtin = {
  -- Splits
  { "<C-w>v", "Split side by side (vertical split, split right)" },
  { "<C-w>s", "Split top and bottom (horizontal split, split down)" },
  { "<C-w>q", "Close this split (window)" },
  { "<C-w>o", "Close all other splits (windows), keep this one" },
  { "<C-w>h", "Go to the split on the left (focus window)" },
  { "<C-w>l", "Go to the split on the right (focus window)" },
  { "<C-w>k", "Go to the split above (focus window)" },
  { "<C-w>j", "Go to the split below (focus window)" },
  { "<C-w>=", "Make all splits the same size (equal windows)" },
  { "<C-w>H", "Move this split to the far left" },
  { "<C-w>L", "Move this split to the far right" },
  { "<C-w>x", "Swap this split with the next one" },
  { "<C-w>T", "Move this split into its own tab page" },
  -- Files
  { ":w<CR>", "Save this file (write)" },
  { ":wa<CR>", "Save all files (write)" },
  { ":qa<CR>", "Quit Neovim (exit, close everything)" },
  { ":e<CR>", "Reload this file from disk" },
  { "<C-^>", "Back to the previous file (last buffer)" },
  { ":DiffviewFileHistory %<CR>", "History of this file (git log)" },
  { ":DiffviewFileHistory<CR>", "History of the repository (git log)" },
  -- Getting around
  { "<C-o>", "Go back to where you were (jump back)" },
  { "<C-i>", "Go forward again (jump forward)" },
  { "gg", "Go to the top of the file (first line)" },
  { "G", "Go to the bottom of the file (last line)" },
  { "%", "Go to the matching bracket" },
  { "/", "Search in this file, matches highlighted (find)" },
  { "n", "Next search match" },
  { "N", "Previous search match" },
  { "*", "Search for the word under the cursor" },
  { "<C-l>", "Clear the search highlight" },
  -- Editing
  { "u", "Undo" },
  { "<C-r>", "Redo" },
  { "ggVG", "Select all" },
  { "V", "Select whole lines" },
  { "<C-v>", "Select a block (column selection)" },
  { "yy", "Copy this line (yank)" },
  { "dd", "Delete this line (cut)" },
  { "p", "Paste after the cursor" },
  { ">>", "Indent this line" },
  { "<lt><lt>", "Unindent this line (outdent)" },
  { "J", "Join with the next line" },
  { "za", "Fold or unfold here (toggle fold)" },
  { "z=", "Spelling suggestions for this word" },
  -- Language servers
  { ":lsp restart<CR>", "Restart the language server (LSP, Lean): it is stuck or shows old errors" },
  -- Help
  { ":Cheatsheet<CR>", "Open the cheatsheet (help, keyboard shortcuts)" },
  { ":Telescope commands<CR>", "Find a command by name" },
}

local function shown(keys)
  local text = keys:gsub("^ ", "Space "):gsub("<lt>", "<"):gsub("<CR>$", "")
  text = text:gsub("^Space (.+)$", function(rest) return "Space " .. rest:gsub("(.)", "%1 "):gsub(" $", "") end)
  return (text:gsub("<[Cc]%-(.-)>", function(key) return "Ctrl-" .. (#key == 1 and key:lower() or key) .. " " end):gsub(" $", ""))
end

local function actions()
  local out, seen = {}, {}
  local function add(keys, desc)
    if seen[keys] or not desc or desc == "" or keys:find("^<Plug>") or keys:find("Mouse") or keys:find("Wheel") then return end
    seen[keys] = true
    out[#out + 1] = { keys = keys, desc = desc }
  end
  for _, map in ipairs(vim.api.nvim_buf_get_keymap(0, "n")) do add(map.lhs, map.desc) end
  for _, map in ipairs(vim.api.nvim_get_keymap("n")) do add(map.lhs, map.desc) end
  for _, item in ipairs(builtin) do add(item[1], item[2]) end
  return out
end

-- In a normal window, so it can be searched; q closes it. y copies the whole
-- message under the cursor, without the level and time in front, and what y
-- copies here goes to the system clipboard.
vim.keymap.set("n", "<leader>tm", function()
  local list = require("noice.config").options.commands.history
  local opts = vim.tbl_extend("force", { history = true, sort = true }, list.filter_opts or {})
  local messages = {}
  for _, message in ipairs(require("noice.message.manager").get(list.filter, opts)) do
    local height = require("noice.text.format").format(message, list.opts.format):height()
    messages[#messages + 1] = { text = vim.trim(message:content()), height = height }
  end
  if #messages == 0 then return vim.notify("No messages yet") end
  vim.cmd("Noice history")
  if vim.bo.filetype ~= "noice" then return end
  vim.keymap.set("n", "y", function()
    local line, first = vim.fn.line("."), 1
    for _, message in ipairs(messages) do
      local last = first + message.height - 1
      if line <= last then
        vim.fn.setreg('"', message.text)
        vim.fn.setreg("+", message.text)
        vim.hl.range(0, vim.api.nvim_create_namespace("copied_message"), "IncSearch", { first - 1, 0 }, { last - 1, -1 }, { regtype = "V", timeout = 200 })
        return
      end
      first = last + 1
    end
  end, { buffer = true, nowait = true, desc = "Copy this message" })
  vim.keymap.set("x", "y", '"+y', { buffer = true, nowait = true, desc = "Copy the selection" })
end, { desc = "Show past messages (notifications, errors, warnings, status, log)" })

vim.keymap.set("n", "<leader><space>", function()
  local width = 0
  local list = actions()
  for _, a in ipairs(list) do width = math.max(width, math.min(28, vim.fn.strdisplaywidth(shown(a.keys)))) end
  local line = require("telescope.pickers.entry_display").create({ separator = "  ", items = { { width = width }, { remaining = true } } })
  require("telescope.pickers").new({ previewer = false }, {
    prompt_title = "What do you want to do?",
    finder = require("telescope.finders").new_table({
      results = list,
      entry_maker = function(a)
        return {
          value = a,
          ordinal = a.desc .. " " .. shown(a.keys),
          display = function() return line({ { shown(a.keys), "Special" }, a.desc }) end,
        }
      end,
    }),
    sorter = require("telescope.config").values.generic_sorter({}),
    attach_mappings = function(prompt)
      local act = require("telescope.actions")
      act.select_default:replace(function()
        local entry = require("telescope.actions.state").get_selected_entry()
        act.close(prompt)
        if not entry then return end
        -- As if typed, once the picker is gone and we are out of insert mode.
        vim.schedule(function() vim.api.nvim_feedkeys(vim.keycode(entry.value.keys), "t", false) end)
      end)
      return true
    end,
  }):find()
end, { desc = "Find an action by name (command palette)" })
