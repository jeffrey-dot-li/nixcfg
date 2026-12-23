package main

import (
	"fmt"
	"strings"
	"time"

	"board-tui/internal/board"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	minColumn   = 26
	detailLines = 9
)

var columnNames = map[string]string{
	"todo": "TODO", "active": "ACTIVE", "inbox": "INBOX · on me", "blocked": "BLOCKED · on others", "done": "DONE",
}

func stateSpan(state string) span {
	switch state {
	case "working":
		return span{"● working", colGreen, true}
	case "blocked":
		return span{"? asks you", colOrange, true}
	case "done":
		return span{"✓ finished", colBlue, true}
	case "error":
		return span{"✗ error", colRed, true}
	case "idle":
		return span{"○ idle", colText, false}
	case "asleep":
		return span{"z asleep", colMuted, false}
	}
	return span{"· not started", colMuted, false}
}

func prioritySpan(p string) span {
	fg := colMuted
	switch p {
	case "P0":
		fg = colRed
	case "P1":
		fg = colOrange
	case "P2":
		fg = colBlue
	}
	return span{p, fg, true}
}

// draw renders the screen as exactly height rows of width cells, and says what
// can be clicked where.
func (m model) draw() ([]string, []zone) {
	header, zones := m.drawHeader()
	footer := m.drawFooter()
	var details []string
	if m.details && (m.view == viewBoard || m.view == viewSessions) && m.height >= 20 {
		details = m.drawDetails()
	}
	h := m.height - 1 - len(footer) - len(details)
	var body []string
	var bodyZones []zone
	switch m.view {
	case viewBoard:
		body, bodyZones = m.drawBoard(h)
	case viewSessions:
		body, bodyZones = m.drawSessions(h)
	case viewPlaces:
		body, bodyZones = m.drawPlaces(h)
	case viewHelp:
		body = drawHelp(m.width)
	}
	for _, z := range bodyZones {
		z.y0, z.y1 = z.y0+1, min(z.y1, h)+1
		zones = append(zones, z)
	}
	rows := append([]string{header}, fit(body, m.width, h)...)
	rows = append(append(rows, details...), footer...)
	return fit(rows, m.width, m.height), zones
}

func (m model) drawHeader() (string, []zone) {
	left := []span{{" Board", colAccent, true}}
	type button struct{ text, key string }
	var buttons []button
	switch {
	case m.view == viewPlaces:
		left = []span{{" Start: ", colAccent, true}, {m.starting.Title, colStrong, true}}
	case m.view == viewSessions:
		left = []span{{" Sessions", colAccent, true}}
		buttons = []button{{"Back to board s", "s"}}
	case m.inboxOnly:
		left = []span{{" Inbox", colAccent, true}}
		buttons = []button{{"Close esc", "esc"}}
	default:
		more := "More m"
		if m.more {
			more = "Less m"
		}
		buttons = []button{{"+Todo n", "n"}, {more, "m"}, {"Sessions s", "s"}, {"Help ?", "?"}}
	}
	var right []span
	total := 0
	for _, b := range buttons {
		total += len(b.text) + 2
	}
	var zones []zone
	x := m.width - total
	for _, b := range buttons {
		right = append(right, span{" " + b.text + " ", colText, false})
		zones = append(zones, zone{x0: x, x1: x + len(b.text) + 2, y1: 1, key: b.key})
		x += len(b.text) + 2
	}
	return split(m.width, colBar, left, right), zones
}

func (m model) drawFooter() []string {
	var hints string
	switch {
	case m.asking != "":
		hints = "Enter save · Esc cancel"
		if m.asking == "filter" {
			hints = "Enter keep · Esc clear"
		}
	case m.view == viewPlaces:
		hints = "Enter start · Tab worktree on/off · type to filter or enter a path · Esc cancel"
	case m.view == viewSessions:
		hints = "Enter open · / search · ←→ repo · a add to board · Space details · o older · s board · q quit"
	case m.view == viewHelp:
		hints = "any key to go back"
	default:
		hints = m.boardHints()
	}
	bottom := line(m.width, colPanel, span{" " + hints, colText, false})

	switch {
	case m.asking != "":
		label := map[string]string{
			"todo": "New todo", "rename": "Title", "reply": "Reply", "blocked": "Waiting on", "filter": "Search",
		}[m.asking]
		in := m.input
		in.Width = max(m.width-len(label)-5, 5)
		in.TextStyle = lipgloss.NewStyle().Background(colCard).Foreground(colStrong)
		in.Cursor.Style = lipgloss.NewStyle().Foreground(colStrong)
		in.Cursor.TextStyle = in.TextStyle
		text := ansi.Truncate(in.View(), m.width-len(label)-3, "")
		pad := m.width - len(label) - 3 - ansi.StringWidth(text)
		return []string{line(len(label)+3, colCard, span{" " + label + ": ", colAccent, true}) + text + line(pad, colCard), bottom}
	case m.message != "":
		fg := colGreen
		if m.failed {
			fg = colOrange
		}
		var rows []string
		for _, l := range wrap(m.message, m.width-2, 2) {
			rows = append(rows, line(m.width, colPanel, span{" " + l, fg, true}))
		}
		return append(rows, bottom)
	case m.liveErr != nil:
		return []string{line(m.width, colPanel, span{" Cannot see running agents: " + m.liveErr.Error(), colOrange, true}), bottom}
	}
	return []string{bottom}
}

// boardHints names the keys that do something for the selected card.
func (m model) boardHints() string {
	it, ok := m.selected()
	if !ok {
		if m.inboxOnly {
			return "nothing needs you · Esc close"
		}
		return "n new todo · s past sessions · m more columns · ? help · q quit"
	}
	open := "Enter open"
	if it.SessionID == "" {
		open = "Enter start"
	}
	hints := []string{open}
	if it.Pi != nil && it.State != "blocked" {
		hints = append(hints, "r reply")
	}
	if it.Column == "inbox" {
		hints = append(hints, "x dismiss")
	}
	if it.Untracked {
		hints = append(hints, "a add to board")
	}
	hints = append(hints, "d done", "b blocked")
	if it.Pi != nil {
		hints = append(hints, "z sleep")
	}
	return strings.Join(append(hints, "Space details", "? all keys"), " · ")
}

func (m model) drawBoard(h int) ([]string, []zone) {
	cols := m.columns()
	// Show as many columns as fit, scrolled so the selected one is visible.
	n := min(max(m.width/minColumn, 1), len(cols))
	first := min(max(m.col-n+1, 0), len(cols)-n)
	if m.col < first {
		first = m.col
	}
	drawn := make([][]string, n)
	var zones []zone
	x := 0
	for i := range n {
		w := (m.width - (n - 1)) / n
		if i == n-1 {
			w = m.width - x
		}
		var z []zone
		drawn[i], z = m.drawColumn(first+i, w, h, first > 0 && i == 0, first+n < len(cols) && i == n-1)
		for _, c := range z {
			c.x0, c.x1 = x, x+w
			zones = append(zones, c)
		}
		x += w + 1
	}
	rows := make([]string, h)
	gap := line(1, colBg)
	for y := range h {
		parts := make([]string, n)
		for i := range drawn {
			parts[i] = drawn[i][y]
		}
		rows[y] = strings.Join(parts, gap)
	}
	return rows, zones
}

func (m model) drawColumn(ci, w, h int, moreLeft, moreRight bool) ([]string, []zone) {
	name := m.columns()[ci]
	list := m.inColumn(name)
	count := fmt.Sprintf("%d ", len(list))
	if name == "active" {
		tracked := 0
		for _, it := range m.items {
			if it.Col == "active" && !it.Untracked {
				tracked++
			}
		}
		count = fmt.Sprintf("%d · limit %d/%d ", len(list), tracked, board.WIPCap)
	}
	fg, title := colText, columnNames[name]
	if ci == m.col {
		fg = colAccent
	}
	if moreLeft {
		title = "‹ " + title
	}
	if moreRight {
		count += "› "
	}
	rows := []string{split(w, colPanel, []span{{" " + title, fg, true}}, []span{{count, colMuted, false}})}
	body := h - 1

	if len(list) == 0 {
		text := map[string]string{
			"active": "Nothing running.", "inbox": "Nothing needs you.", "blocked": "Nothing waiting on others.",
			"todo": "Press n to add one.", "done": "Nothing finished yet.",
		}[name]
		if !m.loaded {
			text = "Loading…"
		}
		rows = append(rows, line(w, colPanel), line(w, colPanel, span{"  " + text, colMuted, false}))
	}

	cards := make([][]string, len(list))
	heights := make([]int, len(list))
	for i, it := range list {
		cards[i] = drawCard(it, w, ci == m.col && i == m.row)
		heights[i] = len(cards[i]) + 1
	}
	start := 0
	if ci == m.col && len(list) > 0 {
		start = scrollTo(heights, m.row, body-1)
	}
	var zones []zone
	y := 1
	for i := start; i < len(list); i++ {
		if left := h - y - 1; i > start && (heights[i] > left || (i < len(list)-1 && heights[i] > left-1)) {
			rows = append(rows, line(w, colPanel, span{fmt.Sprintf("  +%d more ↓", len(list)-i), colMuted, false}))
			break
		}
		zones = append(zones, zone{y0: y, y1: y + len(cards[i]), col: ci, row: i})
		rows = append(rows, cards[i]...)
		rows = append(rows, line(w, colPanel))
		y += heights[i]
	}
	if start > 0 {
		rows[0] = split(w, colPanel, []span{{" " + title, fg, true}}, []span{{fmt.Sprintf("↑%d · ", start), colMuted, false}, {count, colMuted, false}})
	}
	for len(rows) < h {
		rows = append(rows, line(w, colPanel))
	}
	return rows[:h], zones
}

func drawCard(it board.Item, w int, selected bool) []string {
	bg := colCard
	if selected {
		bg = colSelected
	}
	state := stateSpan(it.State)
	bar := span{"▌", state.fg, false}
	inner := w - 3
	row := func(spans ...span) string {
		return line(w-1, bg, append([]span{bar, {" ", colText, false}}, spans...)...) + line(1, colPanel)
	}

	right := prioritySpan(it.Priority)
	if it.Untracked {
		right = span{"no card", colMuted, false}
	}
	left := []span{state}
	if age := board.Age(it.Since); age != "" {
		left = append(left, span{" " + age, colMuted, false})
	}
	top := split(w-3, bg, left, []span{right, {" ", colText, false}})
	rows := []string{line(2, bg, bar) + top + line(1, colPanel)}

	for _, l := range wrap(it.Title, inner-1, 2) {
		rows = append(rows, row(span{l, colStrong, true}))
	}
	where := it.Repo
	if it.Branch != "" {
		where = strings.TrimPrefix(where+" · "+it.Branch, " · ")
	}
	if where != "" {
		rows = append(rows, row(span{where, colText, false}))
	}
	if it.Msg != "" {
		for _, l := range wrap(it.Msg, inner-1, 2) {
			rows = append(rows, row(span{l, state.fg, false}))
		}
	}
	if it.WaitingOn != "" {
		rows = append(rows, row(span{"waiting on " + it.WaitingOn, colOrange, false}))
	}
	for i, ch := range it.Children {
		if i == 3 && len(it.Children) > 4 {
			rows = append(rows, row(span{fmt.Sprintf("└ +%d more agents", len(it.Children)-i), colMuted, false}))
			break
		}
		s := stateSpan(ch.State)
		icon, _, _ := strings.Cut(s.text, " ")
		rows = append(rows, row(span{"└ ", colMuted, false}, span{icon + " ", s.fg, true}, span{ch.Name, colText, false}))
	}
	return rows
}

func dormancy(t time.Time) string {
	switch d := time.Since(t); {
	case d < 24*time.Hour:
		return "Last 24 hours"
	case d < 4*24*time.Hour:
		return "1–3 days ago"
	case d < 8*24*time.Hour:
		return "4–7 days ago"
	case d < 31*24*time.Hour:
		return "8–30 days ago"
	}
	return "Over a month ago"
}

func (m model) drawSessions(h int) ([]string, []zone) {
	// Repositories, scrolled so the chosen one is visible.
	tabs := []span{{" ", colText, false}}
	used := 1
	var zones []zone
	for _, r := range m.repos() {
		name := r
		if r == "" {
			name = "All"
		}
		s := span{" " + name + " ", colText, false}
		if r == m.repo {
			s.fg, s.bold = colAccent, true
			s.text = "[" + name + "]"
			for used+width([]span{s}) > m.width-2 && len(tabs) > 1 {
				used -= width(tabs[1:2])
				tabs = append(tabs[:1:1], tabs[2:]...)
			}
		}
		tabs = append(tabs, s)
		used += width([]span{s})
	}
	rows := []string{line(m.width, colPanel, tabs...)}

	list := m.shownSessions()
	var note string
	switch {
	case m.sessionsErr != nil:
		note = m.sessionsErr.Error()
	case m.loading && len(m.sessions) == 0:
		note = "Reading sessions…"
	case len(list) == 0 && m.filter != "":
		note = "No session matches “" + m.filter + "”."
		if m.repo != "" {
			note = "No " + m.repo + " session matches “" + m.filter + "”. ←→ changes the repository."
		}
	case len(list) == 0:
		note = "No sessions in the last 30 days. Press o for older ones."
	}
	if note != "" {
		return append(rows, line(m.width, colBg), line(m.width, colBg, span{"  " + note, colMuted, false})), nil
	}
	if m.filter != "" && m.asking != "filter" {
		rows = append(rows, line(m.width, colBg, span{fmt.Sprintf("  %d matching “%s” · Esc clears", len(list), m.filter), colMuted, false}))
	}

	state, tracked := map[string]string{}, map[string]bool{}
	for _, it := range m.items {
		if it.Pi != nil {
			state[it.SessionID] = it.State
		}
		tracked[it.SessionID] = !it.Untracked
	}
	repoW := 0
	for _, s := range list {
		repoW = max(repoW, ansi.StringWidth(s.Repo))
	}
	repoW = min(repoW, m.width/5, 24)

	// Each session is a block of its row and, for the first of a group, a heading.
	blocks := make([][]string, len(list))
	heights := make([]int, len(list))
	group := ""
	for i, s := range list {
		if g := dormancy(s.LastUsed); g != group {
			group = g
			blocks[i] = append(blocks[i], line(m.width, colBg, span{" " + g, colAccent, true}))
		}
		bg, mark := colBg, "  "
		if i == m.sess {
			bg, mark = colSelected, "▸ "
		}
		var right []span
		if st, ok := state[s.ID]; ok {
			right = append(right, stateSpan(st), span{" ", colText, false})
		}
		if tracked[s.ID] {
			right = append(right, span{"on board ", colMuted, false})
		}
		repo := ansi.Truncate(s.Repo, repoW, "…")
		repo += strings.Repeat(" ", repoW-ansi.StringWidth(repo))
		blocks[i] = append(blocks[i], split(m.width, bg, []span{
			{mark, colAccent, true},
			{fmt.Sprintf("%4s  ", board.Age(s.LastUsed)), colMuted, false},
			{repo + "  ", colBlue, false},
			{s.Title + " ", colStrong, i == m.sess},
		}, right))
		heights[i] = len(blocks[i])
	}
	room := h - len(rows)
	for i := scrollTo(heights, m.sess, room); i < len(list) && len(rows)+heights[i] <= h; i++ {
		rows = append(rows, blocks[i]...)
		zones = append(zones, zone{x1: m.width, y0: len(rows) - 1, y1: len(rows), row: i})
	}
	return rows, zones
}

func (m model) drawPlaces(h int) ([]string, []zone) {
	in := m.input
	in.Width = max(m.width-14, 5)
	in.TextStyle = lipgloss.NewStyle().Background(colCard).Foreground(colStrong)
	in.Cursor.Style = lipgloss.NewStyle().Foreground(colStrong)
	in.Cursor.TextStyle = in.TextStyle
	text := ansi.Truncate(in.View(), m.width-9, "")
	rows := []string{line(9, colCard, span{" Where:  ", colAccent, true}) + text + line(m.width-9-ansi.StringWidth(text), colCard)}

	list := m.shownPlaces()
	how := "[ ] new worktree: it works directly in the directory"
	if m.worktree {
		how = "[x] new worktree and branch, so other work there is not disturbed"
	}
	if m.place < len(list) && !list[m.place].repo {
		how = "Not a git repository, so it works directly in the directory"
	}
	zones := []zone{{x1: m.width, y0: 1, y1: 2, key: "tab"}}
	rows = append(rows, line(m.width, colBg, span{" " + how, colText, false}), line(m.width, colBg))
	if m.places == nil {
		return append(rows, line(m.width, colBg, span{"  Loading…", colMuted, false})), zones
	}
	if len(list) == 0 {
		return append(rows, line(m.width, colBg, span{"  No match. Type a path starting with / or ~/.", colMuted, false})), zones
	}
	first := max(0, m.place-(h-len(rows))+1)
	for i := first; i < len(list) && len(rows) < h; i++ {
		bg, mark := colBg, "  "
		if i == m.place {
			bg, mark = colSelected, "▸ "
		}
		zones = append(zones, zone{x1: m.width, y0: len(rows), y1: len(rows) + 1, row: i})
		rows = append(rows, line(m.width, bg, span{mark, colAccent, true}, span{board.ShortDir(list[i].dir), colStrong, i == m.place}))
	}
	return rows, zones
}

// drawDetails shows the last exchange of the selected thread.
func (m model) drawDetails() []string {
	rows := []string{line(m.width, colPanel, span{" Last exchange", colAccent, true})}
	id := m.detailSession()
	text := func(label, s string, n int) {
		for i, l := range wrap(strings.TrimSpace(s), m.width-8, n) {
			if i > 0 {
				label = "     "
			}
			rows = append(rows, line(m.width, colCard, span{" " + label + " ", colMuted, true}, span{l, colStrong, false}))
		}
	}
	switch {
	case id == "":
		text("", "Not started yet.", 1)
	case m.tail.session != id:
		text("", "Loading…", 1)
	case m.tail.prompt == "" && m.tail.reply == "":
		text("", "No messages yet.", 1)
	default:
		text("You: ", m.tail.prompt, 2)
		if m.tail.reply != "" {
			text("Pi:  ", m.tail.reply, detailLines-len(rows))
		}
	}
	for len(rows) < detailLines {
		rows = append(rows, line(m.width, colCard))
	}
	return rows[:detailLines]
}

func drawHelp(w int) []string {
	rows := []string{line(w, colBg)}
	for _, l := range [][2]string{
		{"Enter", "open: focus the agent, reopen a sleeping one, or start a todo"},
		{"r", "reply to the agent without leaving the board"},
		{"x", "dismiss from the Inbox until the agent needs you again"},
		{"X", "hide all agents without a card that finished over a day ago"},
		{"Space", "show the last exchange"},
		{"", ""},
		{"a i b t d", "move to Active, Inbox, Blocked, Todo or Done"},
		{"0 1 2 3", "set the priority"},
		{"e  D", "rename, or remove the card (its session is kept)"},
		{"z", "sleep: stop the agent to free memory; Enter resumes it"},
		{"", ""},
		{"n", "new todo"},
		{"s", "past sessions"},
		{"m", "show or hide Todo and Done"},
		{"q", "quit"},
		{"", ""},
		{"", "An agent that finishes, fails or asks something moves to the Inbox"},
		{"", "by itself, and goes back when you reply. “no card” marks a running"},
		{"", "agent that is not on the board; a adds it."},
	} {
		rows = append(rows, line(w, colBg, span{fmt.Sprintf("  %-10s ", l[0]), colAccent, true}, span{l[1], colText, false}))
	}
	return rows
}
