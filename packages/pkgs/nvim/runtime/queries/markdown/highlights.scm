; extends
; Parts that VS Code colours by themselves (vscode_theme.lua). An invalid query
; here would leave the language without colours: open a file after changing it.

(list_item (paragraph) @markup.list.text)

[
  (atx_h1_marker)
  (atx_h2_marker)
  (atx_h3_marker)
  (atx_h4_marker)
  (atx_h5_marker)
  (atx_h6_marker)
] @markup.marker
