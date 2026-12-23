package main

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Solarized Light with buttercream panels, as in
// packages/wrapper-manager/editors/config/theme/theme.json.
const (
	colBg       = lipgloss.Color("#fdf6e3")
	colPanel    = lipgloss.Color("#eee8d5")
	colBar      = lipgloss.Color("#ddd6c1")
	colCard     = lipgloss.Color("#fffbf2")
	colSelected = lipgloss.Color("#dfca88")
	colText     = lipgloss.Color("#586e75")
	colStrong   = lipgloss.Color("#3b4b50")
	colMuted    = lipgloss.Color("#839496")
	colAccent   = lipgloss.Color("#8a6800")
	colRed      = lipgloss.Color("#dc322f")
	colOrange   = lipgloss.Color("#cb4b16")
	colBlue     = lipgloss.Color("#268bd2")
	colGreen    = lipgloss.Color("#859900")
)

// span is a piece of text in one style.
type span struct {
	text string
	fg   lipgloss.Color
	bold bool
}

func width(spans []span) int {
	n := 0
	for _, s := range spans {
		n += ansi.StringWidth(s.text)
	}
	return n
}

// line draws spans on a background, cut or padded to exactly w cells. Everything
// on screen goes through it, so no row can wrap or leave a gap in a background.
func line(w int, bg lipgloss.Color, spans ...span) string {
	var b strings.Builder
	left := w
	for _, s := range spans {
		if left <= 0 {
			break
		}
		text := ansi.Truncate(s.text, left, "…")
		left -= ansi.StringWidth(text)
		b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(s.fg).Bold(s.bold).Render(text))
	}
	if left > 0 {
		b.WriteString(lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", left)))
	}
	return b.String()
}

// split draws spans at both ends of a line. The right side is kept when space is short.
func split(w int, bg lipgloss.Color, left, right []span) string {
	r := min(width(right), w)
	return line(w-r, bg, left...) + line(r, bg, right...)
}

// wrap breaks text into at most n lines of w cells, marking a cut with "…".
func wrap(text string, w, n int) []string {
	if w <= 0 || n <= 0 {
		return nil
	}
	lines := strings.Split(ansi.Wrap(text, w, ""), "\n")
	if len(lines) > n {
		lines = lines[:n]
		lines[n-1] = ansi.Truncate(strings.TrimRight(lines[n-1], " ")+" …", w, "…")
	}
	return lines
}

// fit pads or cuts rows to exactly h lines of w cells.
func fit(rows []string, w, h int) []string {
	for len(rows) < h {
		rows = append(rows, line(w, colBg))
	}
	return rows[:max(h, 0)]
}

// zone is a clickable rectangle; the end coordinates are exclusive.
type zone struct {
	x0, y0, x1, y1 int
	key            string // Acts like pressing this key, or
	col, row       int    // selects this place.
}

func (z zone) has(x, y int) bool { return x >= z.x0 && x < z.x1 && y >= z.y0 && y < z.y1 }

// scrollTo picks the first of the blocks with these heights to draw, so that
// block sel is fully visible within h lines.
func scrollTo(heights []int, sel, h int) int {
	first, used := sel, 0
	for i := sel; i >= 0; i-- {
		used += heights[i]
		if used > h {
			break
		}
		first = i
	}
	return max(first, 0)
}
