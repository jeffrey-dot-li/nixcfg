; extends
; Parts that VS Code colours by themselves (vscode_theme.lua). An invalid query
; here would leave the language without colours: open a file after changing it.

(interpreted_string_literal "\"" @string.quote)

(import_spec
  path: (interpreted_string_literal
    (interpreted_string_literal_content) @type))
