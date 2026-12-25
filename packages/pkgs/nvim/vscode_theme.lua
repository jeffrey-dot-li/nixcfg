-- Match the VS Code theme ("My Custom Theme" in
-- packages/wrapper-manager/editors/config/theme/theme.json, plus the
-- editor.tokenColorCustomizations in settings.base.json, which win in VS Code).
-- Solarized Light is the base; the custom colours below are applied on top,
-- to both treesitter groups and LSP semantic tokens, because VS Code has
-- semantic highlighting on.
local c = {
  bg = "#fdf6e3",
  bg_alt = "#eee8d5", -- current line, selection, gutter, panels
  -- The theme sets no editor.foreground or foreground, so VS Code uses its own
  -- defaults for a light theme: plain text, and text in the sidebar.
  fg = "#333333",
  fg_sidebar = "#616161",
  cursor = "#657b83",
  comment = "#93a1a1",
  line_nr = "#9ca8a6",
  line_nr_active = "#6f7776",
  -- Custom overrides (settings.base.json)
  func = "#07b641",
  variable = "#d345b2",
  member = "#36b2bf", -- variable.other
  type = "#da8b26",
  punct = "#859900",
  json_key = "#869a02",
  -- Solarized accents the theme keeps
  keyword = "#859900",
  storage = "#268bd2", -- def, class (storage.type)
  import = "#cb4b16",
  string = "#2aa198",
  regexp = "#d30102",
  number = "#d33682",
  builtin = "#b58900", -- constant.language, support.type.primitive
  constant = "#cb4b16",
  -- editorBracketHighlight.foreground1-5
  brackets = { "#da70d6", "#87c8fa", "#39ff14", "#f9e64f", "#ffa500" },
}

local function apply()
  local hl = function(group, spec)
    vim.api.nvim_set_hl(0, group, spec)
  end

  -- Editor
  hl("Normal", { fg = c.fg, bg = c.bg })
  hl("NormalNC", { fg = c.fg, bg = c.bg })
  hl("NeoTreeNormal", { fg = c.fg_sidebar, bg = c.bg })
  hl("NeoTreeNormalNC", { fg = c.fg_sidebar, bg = c.bg })
  hl("CursorLine", { bg = c.bg_alt })
  -- VS Code uses bg_alt for selections too, but hides the current-line
  -- highlight under them; Neovim draws both, so a selection on the cursor
  -- line would vanish. One step darker keeps it visible.
  hl("Visual", { bg = "#e0d9c4" })
  hl("LineNr", { fg = c.line_nr, bg = c.bg_alt })
  hl("CursorLineNr", { fg = c.line_nr_active, bg = c.bg_alt, bold = true })
  hl("SignColumn", { bg = c.bg_alt })
  hl("FoldColumn", { fg = c.line_nr, bg = c.bg_alt })
  hl("Cursor", { fg = c.bg, bg = c.cursor })

  -- Syntax (legacy groups, used where treesitter has no parser)
  hl("Comment", { fg = c.comment, italic = true })
  hl("String", { fg = c.string })
  hl("Number", { fg = c.number })
  hl("Float", { fg = c.number })
  hl("Boolean", { fg = c.builtin })
  hl("Constant", { fg = c.constant })
  hl("Identifier", { fg = c.variable })
  hl("Function", { fg = c.func })
  hl("Type", { fg = c.type })
  hl("Keyword", { fg = c.keyword })
  hl("Statement", { fg = c.keyword })
  hl("Conditional", { fg = c.keyword })
  hl("Repeat", { fg = c.keyword })
  hl("Include", { fg = c.import })
  hl("Delimiter", { fg = c.punct })

  -- Treesitter
  local ts = {
    ["@comment"] = { fg = c.comment, italic = true },
    ["@string"] = { fg = c.string },
    ["@string.documentation"] = { fg = c.string },
    ["@string.regexp"] = { fg = c.regexp },
    ["@string.escape"] = { fg = c.constant },
    ["@number"] = { fg = c.number },
    ["@number.float"] = { fg = c.number },
    ["@boolean"] = { fg = c.builtin },
    ["@constant"] = { fg = c.constant },
    ["@constant.builtin"] = { fg = c.builtin },
    ["@variable"] = { fg = c.variable },
    ["@variable.parameter"] = { fg = c.variable },
    ["@variable.builtin"] = { fg = c.storage }, -- self, cls (variable.language)
    ["@variable.member"] = { fg = c.member },
    ["@property"] = { fg = c.member },
    ["@function"] = { fg = c.func },
    ["@function.call"] = { fg = c.func },
    ["@function.method"] = { fg = c.func },
    ["@function.method.call"] = { fg = c.func },
    ["@function.builtin"] = { fg = c.func },
    ["@constructor"] = { fg = c.type },
    ["@type"] = { fg = c.type },
    ["@type.definition"] = { fg = c.type },
    ["@type.builtin"] = { fg = c.builtin },
    ["@module"] = { fg = c.type }, -- entity.name
    ["@attribute"] = { fg = c.type },
    ["@keyword"] = { fg = c.keyword },
    ["@keyword.function"] = { fg = c.storage }, -- def
    ["@keyword.type"] = { fg = c.storage }, -- class
    ["@keyword.import"] = { fg = c.import },
    ["@keyword.return"] = { fg = c.keyword },
    ["@keyword.conditional"] = { fg = c.keyword },
    ["@keyword.repeat"] = { fg = c.keyword },
    ["@keyword.exception"] = { fg = c.keyword },
    ["@keyword.operator"] = { fg = c.keyword },
    ["@operator"] = { fg = c.keyword },
    ["@punctuation.delimiter"] = { fg = c.punct },
    ["@punctuation.bracket"] = { fg = c.punct },
    ["@punctuation.special"] = { fg = c.punct },
    ["@property.json"] = { fg = c.json_key },
    ["@markup.heading"] = { fg = c.storage, bold = true },
    ["@markup.raw"] = { fg = c.string },
    ["@markup.list"] = { fg = c.builtin },
    ["@markup.quote"] = { fg = c.keyword },
    ["@markup.strong"] = { fg = c.number, bold = true },
    ["@markup.italic"] = { fg = c.number, italic = true },
    ["@diff.plus"] = { fg = "#219186" },
    ["@diff.minus"] = { fg = "#dc322f" },
    ["@diff.delta"] = { fg = c.constant },
  }
  for group, spec in pairs(ts) do
    hl(group, spec)
  end

  -- VS Code's Go and TypeScript grammars call almost every name
  -- variable.other, so only parameters get the "variables" colour there.
  for _, lang in ipairs({ "go", "typescript", "tsx", "javascript" }) do
    for _, group in ipairs({ "@variable", "@constant", "@variable.member", "@property" }) do
      hl(group .. "." .. lang, { fg = c.member })
    end
    hl("@variable.parameter." .. lang, { fg = c.variable })
    hl("@lsp.type.variable." .. lang, { fg = c.member })
  end
  hl("@type.builtin.go", { fg = c.storage })
  hl("@lsp.typemod.type.defaultLibrary.go", { fg = c.storage })

  -- LSP semantic tokens: same colours, so they don't override the above.
  local lsp = {
    ["@lsp.type.function"] = "@function",
    ["@lsp.type.method"] = "@function.method",
    ["@lsp.type.variable"] = "@variable",
    ["@lsp.type.parameter"] = "@variable.parameter",
    ["@lsp.type.property"] = "@property",
    ["@lsp.type.class"] = "@type",
    ["@lsp.type.type"] = "@type",
    ["@lsp.type.typeParameter"] = "@type",
    ["@lsp.type.enum"] = "@type",
    ["@lsp.type.interface"] = "@type",
    ["@lsp.type.struct"] = "@type",
    ["@lsp.type.namespace"] = "@module",
    ["@lsp.type.decorator"] = "@attribute",
    ["@lsp.type.selfParameter"] = "@variable.builtin",
    ["@lsp.type.clsParameter"] = "@variable.builtin",
    ["@lsp.type.builtinConstant"] = "@constant.builtin",
    ["@lsp.type.keyword"] = "@keyword",
  }
  for group, target in pairs(lsp) do
    hl(group, { link = target })
  end

  -- Diffs: a background only, so the code keeps its colours.
  hl("DiffAdd", { bg = "#e6edcb" })
  hl("DiffChange", { bg = "#f3eac8" })
  hl("DiffText", { bg = "#e8d58f" })
  hl("DiffDelete", { fg = "#dc322f", bg = "#f9dfd3" })
  -- Changes shown inline (gitsigns), like VS Code: green for new, red for old.
  hl("GitSignsAddLn", { bg = "#e6edcb" })
  hl("GitSignsChangeLn", { bg = "#e6edcb" })
  hl("GitSignsAddLnInline", { bg = "#cbdd9f" })
  hl("GitSignsChangeLnInline", { bg = "#cbdd9f" })
  hl("GitSignsDeleteLnInline", { bg = "#cbdd9f" })
  hl("GitSignsDeleteVirtLn", { bg = "#f9dfd3" })
  hl("GitSignsDeleteVirtLnInLine", { bg = "#f2bfae" })

  -- Bracket pairs (rainbow-delimiters), like editorBracketHighlight.
  local names = { "Red", "Yellow", "Blue", "Orange", "Green", "Violet", "Cyan" }
  for i, name in ipairs(names) do
    hl("RainbowDelimiter" .. name, { fg = c.brackets[((i - 1) % #c.brackets) + 1] })
  end
end

vim.o.background = "light"
vim.cmd("colorscheme solarized")
apply()
-- Keep the overrides if the colorscheme is reloaded.
vim.api.nvim_create_autocmd("ColorScheme", { pattern = "solarized*", callback = apply })
