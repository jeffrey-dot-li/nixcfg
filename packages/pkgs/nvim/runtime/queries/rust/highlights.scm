; extends
; Parts that VS Code colours by themselves (vscode_theme.lua). An invalid query
; here would leave the language without colours: open a file after changing it.

(string_literal _ @string.quote
  (#any-of? @string.quote "\"" "b\"" "c\""))
