-- More colours for Lean. lean.nvim's syntax file knows the commands and little
-- else, so most of a proof is plain text. A tree-sitter grammar exists, but
-- projects extend Lean's syntax (Aeneas does) and it cannot parse those files.
-- These go by how a name is written; Lean's server then marks what it knows
-- better (local variables, fields, a project's own tactics).
local rules = [==[
  " Types and namespaces: Core, Std.Usize, α
  syn match leanTypeName "[[:alnum:]_']\@1<!\u[[:alnum:]_']*"
  syn match leanTypeName "[[:alnum:]_']\@1<![αβγδσ][[:digit:]₀-₉']*"
  " Names after a dot. They start at the dot, or a keyword would win: `admit` in
  " Core.admit, `end` in self.end.
  syn match leanDot "\." contained
  " A field: c.running.val
  syn match leanField "[[:alnum:]_')\]]\@1<=\.[[:lower:]_][[:alnum:]_'!?]*" contains=leanDot
  " A function or theorem in a namespace: Core.take_starting, Slot.runs
  syn match leanQualified "\%([[:alnum:]_']\@1<!\u[[:alnum:]_']*\)\@80<=\.[[:lower:]_][[:alnum:]_'!?]*" contains=leanDot
  " A constructor: .Free, .zero
  syn match leanConstructor "[[:alnum:]_')\].]\@1<!\.\a[[:alnum:]_']*" contains=leanDot
  " A numeral with its type: 0#usize
  syn match leanNumber "[[:alnum:]_']\@1<!\d\+#\a[[:alnum:]]*"
  syn match leanOp "[⊢∣∘⊆∈∉∪∩⟹⇒∑∏]"

  syn keyword leanTactic intro intros rintro exact exacts apply refine constructor cases rcases obtain induction
  syn keyword leanTactic generalizing simp simpa simp_all simp_arith dsimp only rw rwa unfold omega decide native_decide
  syn keyword leanTactic norm_num ring ring_nf linarith nlinarith positivity ext funext congr subst injection contradiction
  syn keyword leanTactic exfalso left right exists use specialize generalize rename_i clear revert split split_ifs
  syn keyword leanTactic by_cases by_contra push_cast norm_cast exact_mod_cast field_simp aesop trivial rfl assumption
  syn keyword leanTactic all_goals any_goals repeat first case next skip done symm trans calc conv change delta
  syn keyword leanTactic grind bv_decide bv_omega fin_cases interval_cases nomatch nofun termination_by decreasing_by
  " Aeneas
  syn keyword leanTactic step progress scalar_tac scalar_eq_nf simp_lists simp_scalar bv_tac zify natify
]==]

local links = {
  leanTypeName = "@type",
  leanDot = "Operator",
  leanField = "@property",
  leanQualified = "@function",
  leanConstructor = "@property",
  leanTactic = "@keyword",
  leanModifier = "@keyword",
  ["@lsp.type.keyword.lean"] = "@keyword",
  ["@lsp.type.variable.lean"] = "@property", -- as in the other languages (vscode_theme.lua)
  ["@lsp.type.function.lean"] = "@function",
}

local group = vim.api.nvim_create_augroup("nixcfg_lean_colours", { clear = true })
vim.api.nvim_create_autocmd("Syntax", {
  group = group,
  pattern = "lean",
  callback = function(args)
    -- After lean.nvim's file, which starts by clearing what is there.
    vim.schedule(function()
      if not vim.api.nvim_buf_is_valid(args.buf) then return end
      vim.api.nvim_buf_call(args.buf, function() vim.cmd(rules) end)
      for name, target in pairs(links) do vim.api.nvim_set_hl(0, name, { link = target }) end
    end)
  end,
})
