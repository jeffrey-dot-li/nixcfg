; extends
; Parts that VS Code colours by themselves (vscode_theme.lua). An invalid query
; here would leave the language without colours: open a file after changing it.

(string
  [
    "\""
    "'"
  ] @string.quote)

(template_string "`" @string.quote)

[
  "const"
  "let"
  "var"
  "=>"
] @keyword.type

"export" @keyword
