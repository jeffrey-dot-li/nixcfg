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
	minColumn = 26
	noteLines = 3 // Of a card's note on the board.
)

var columnNames = map[string]string{
	"todo": "TODO", "active": "ACTIVE", "inbox": "INBOX · on me", "blocked": "BLOCKED · on others", "done": "DONE",
}

func stateSpan(state string) span {
	switch state {
	case board.Working:
		return span{"● working", colGreen, true}
	case board.Waiting:
		return span{"◷ waiting", colMuted, true}
	case board.Asking:
		return span{"? asks you", colOrange, true}
	case board.Done:
		return span{"✓ finished", colBlue, true}
	case board.Failed:
		return span{"✗ failed", colRed, true}
	case board.Asleep:
		return span{"z asleep", colMuted, false}
	}
	return span{"○ idle", colText, false}
}

var reviewSpan = span{"◆ code to review", colAccent, true}

// summary says in one span how a card's threads are doing.
func summary(it board.Item) span {
	if it.Needs != nil {
		if it.Needs.WantsReview() {
			return reviewSpan
		}
		return stateSpan(it.Needs.State)
	}
	n := map[string]int{}
	for _, v := range it.Threads {
		n[v.State]++
	}
	count := func(state string) span {
		s := stateSpan(state)
		if n[state] > 1 {
			icon, word, _ := strings.Cut(s.text, " ")
			s.text = fmt.Sprintf("%s %d %s", icon, n[state], word)
		}
		return s
	}
	switch {
	case len(it.Threads) == 0:
		return span{"", colMuted, false}
	case n[board.Working] > 0:
		return count(board.Working)
	case it.Finished:
		return count(board.Done)
	case n[board.Waiting] > 0:
		return count(board.Waiting)
	case n[board.Asleep] == len(it.Threads):
		return stateSpan(board.Asleep)
	}
	return stateSpan(board.Idle)
}

// shortURL names a link: "PR tax#7329" for a pull request.
func shortURL(url string) string {
	rest := strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://")
	parts := strings.Split(rest, "/")
	if len(parts) >= 5 && parts[0] == "github.com" && parts[3] == "pull" {
		return "PR " + parts[2] + "#" + parts[4]
	}
	return rest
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
	if m.details && m.view != viewPlaces && m.view != viewHelp && m.view != viewPick && m.height >= 20 {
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
	case viewCard:
		body, bodyZones = m.drawCardView(h)
	case viewLoose:
		body, bodyZones = m.drawLoose(h)
	case viewPick:
		body, bodyZones = m.drawPick(h)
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
		if m.question != "" {
			left = []span{{" One-off: ", colAccent, true}, {m.question, colStrong, true}}
		}
	case m.view == viewCard:
		left = []span{{" Card", colAccent, true}}
		buttons = []button{{"Back esc", "esc"}}
	case m.view == viewLoose:
		left = []span{{" Threads on no card", colAccent, true}}
		buttons = []button{{"Back esc", "esc"}}
	case m.view == viewPick:
		left = []span{{" Put on a card: ", colAccent, true}, {m.thread.Title, colStrong, true}}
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
		buttons = []button{{"+Todo n", "n"}, {"One-off o", "o"}, {more, "m"}, {"Sessions s", "s"}, {"Librarian g", "g"}, {"Help ?", "?"}}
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
		if m.question != "" {
			hints = "Enter ask · type to filter or enter a path · Esc cancel"
		}
	case m.view == viewCard:
		hints = "Enter open · n new thread · + link · e edit · r reply · x take off · z sleep · d done · Space details"
	case m.view == viewLoose:
		hints = "Enter open · a put on a card · r reply · z sleep · Space details · Esc back"
	case m.view == viewPick:
		hints = "Enter choose · type to filter or name a new card · Esc cancel"
	case m.view == viewSessions:
		hints = "Enter open · / search · ←→ repo · a put on a card · Space details · o older · s board · q quit"
	case m.view == viewHelp:
		hints = "any key to go back"
	default:
		hints = m.boardHints()
	}
	bottom := line(m.width, colPanel, span{" " + hints, colText, false})

	switch {
	case m.asking != "":
		label := map[string]string{
			"todo": "New todo", "one-off": "Ask", "link": "URL", "reply": "Reply", "blocked": "Waiting on", "filter": "Search",
		}[m.asking]
		return []string{m.inputRow(" " + label + ": "), bottom}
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
		return "n new todo · o one-off · s past threads · m more columns · ? help · q quit"
	}
	if it.Needs != nil && it.Needs.WantsReview() {
		return "Enter open the agent · v review the code · r reply · x withdraw the request · Space details · ? all keys"
	}
	if it.Kind != "card" {
		hints := "Enter open · a put on a card · Space read it"
		if it.Kind == "one-off" {
			hints = "Space read it · r reply · x put away · a put on a card · Enter open"
		}
		return hints + " · ? all keys"
	}
	open := "Enter open"
	switch len(it.Threads) {
	case 0:
		open = "Enter start a thread"
	case 1:
	default:
		open = "Enter threads"
	}
	hints := []string{open, "e edit", "c card"}
	if it.Finished || it.Column == "inbox" {
		hints = append(hints, "x clear mark")
	}
	return strings.Join(append(hints, "d done", "b blocked", "Space details", "? all keys"), " · ")
}

// looseLine folds the threads on no card into one line.
func (m model) looseLine() string {
	threads, asked := 0, 0
	for _, v := range m.board.Loose {
		if m.board.OneOffs[v.Session] {
			asked++
		} else {
			threads++
		}
	}
	var parts []string
	if asked > 0 {
		parts = append(parts, fmt.Sprintf("%d one-off%s working", asked, plural(asked)))
	}
	if threads > 0 {
		parts = append(parts, fmt.Sprintf("%d thread%s on no card", threads, plural(threads)))
	}
	return strings.Join(parts, " · ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (m model) drawBoard(h int) ([]string, []zone) {
	if text := m.looseLine(); text != "" && !m.inboxOnly && h > 6 {
		rows, zones := m.drawColumns(h - 1)
		zones = append(zones, zone{x1: m.width, y0: h - 1, y1: h, key: "u"})
		return append(rows, split(m.width, colBg, []span{{"  " + text, colText, false}}, []span{{"show u ", colMuted, false}})), zones
	}
	return m.drawColumns(h)
}

func (m model) drawColumns(h int) ([]string, []zone) {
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
			"active": "Nothing in progress.", "inbox": "Nothing needs you.", "blocked": "Nothing waiting on others.",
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
	state := summary(it)
	bar := span{"▌", state.fg, false}
	inner := w - 3
	row := func(spans ...span) string {
		return line(w-1, bg, append([]span{bar, {" ", colText, false}}, spans...)...) + line(1, colPanel)
	}

	right := prioritySpan(it.Priority)
	if it.Kind != "card" {
		right = span{map[string]string{"one-off": "one-off", "thread": "no card"}[it.Kind], colMuted, false}
	}
	left := []span{state}
	if age := board.Age(it.Since); age != "" && state.text != "" {
		left = append(left, span{" " + age, colMuted, false})
	}
	if it.Repo != "" {
		sep := "  "
		if state.text == "" {
			sep = ""
		}
		left = append(left, span{sep + it.Repo, colText, false})
	}
	rows := []string{line(2, bg, bar) + split(w-3, bg, left, []span{{" ", colText, false}, right, {" ", colText, false}}) + line(1, colPanel)}

	for _, l := range wrap(it.Title, inner-1, 2) {
		rows = append(rows, row(span{l, colStrong, true}))
	}
	for _, l := range noteTail(it.Note, inner-1, noteLines) {
		rows = append(rows, row(span{l, colText, false}))
	}
	if it.Needs != nil && it.Needs.Msg != "" {
		for _, l := range wrap(it.Needs.Msg, inner-1, 2) {
			rows = append(rows, row(span{l, state.fg, false}))
		}
	}
	if it.Needs != nil && it.Needs.WantsReview() {
		r := it.Needs.Review
		for _, l := range wrap(strings.TrimSuffix(r.Name()+": "+r.Note, ": "), inner-1, 3) {
			rows = append(rows, row(span{l, colAccent, false}))
		}
	}
	if waiting := waitingFor(it); waiting != "" {
		rows = append(rows, row(span{waiting, colMuted, false}))
	}
	if it.WaitingOn != "" {
		rows = append(rows, row(span{"waiting on " + it.WaitingOn, colOrange, false}))
	}
	if len(it.Threads) > 1 {
		for i, v := range it.Threads {
			if i == 3 && len(it.Threads) > 4 {
				rows = append(rows, row(span{fmt.Sprintf("  +%d more threads", len(it.Threads)-i), colMuted, false}))
				break
			}
			rows = append(rows, row(threadSpans(v)...))
		}
	} else if len(it.Threads) == 1 {
		for _, ch := range it.Threads[0].Children {
			rows = append(rows, row(childSpans(ch)...))
		}
	}
	var links []string
	for _, u := range it.URLs {
		links = append(links, shortURL(u))
	}
	if len(links) > 0 {
		rows = append(rows, row(span{strings.Join(links, " · "), colBlue, false}))
	}
	return rows
}

// waitingFor says what a card's threads wait for by themselves.
func waitingFor(it board.Item) string {
	var names []string
	for _, v := range it.Threads {
		if v.State == board.Waiting && !v.Elsewhere {
			names = append(names, v.WaitingFor...)
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return "◷ for " + names[0]
	}
	return fmt.Sprintf("◷ for %s +%d", names[0], len(names)-1)
}

// noteTail is the end of a note: the newest lines are the ones to come back to.
func noteTail(note string, w, n int) []string {
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(note), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, wrap(l, w, 2)...)
		}
	}
	return lines[max(len(lines)-n, 0):]
}

func threadSpans(v board.ThreadView) []span {
	s := stateSpan(v.State)
	icon, _, _ := strings.Cut(s.text, " ")
	return []span{{icon + " ", s.fg, true}, {v.Title, colText, false}}
}

func childSpans(ch board.Child) []span {
	return append([]span{{"└ ", colMuted, false}}, threadSpans(board.ThreadView{Thread: board.Thread{Title: ch.Name}, State: ch.State})...)
}

// threadRow is a thread as a full-width row.
func (m model) threadRow(v board.ThreadView, selected bool) []string {
	bg, mark := colBg, "  "
	if selected {
		bg, mark = colSelected, "▸ "
	}
	s := stateSpan(v.State)
	right := []span{{board.RepoName(v.Dir) + " ", colMuted, false}}
	if m.board.OneOffs[v.Session] {
		right = append([]span{{"one-off  ", colMuted, false}}, right...)
	}
	if v.Review != nil {
		right = append([]span{{"◆ v reviews " + v.Review.Name() + "  ", colAccent, true}}, right...)
	}
	rows := []string{split(m.width, bg, []span{
		{mark, colAccent, true}, {fmt.Sprintf("%-11s", s.text), s.fg, s.bold},
		{fmt.Sprintf("%4s  ", board.Age(v.Since)), colMuted, false}, {v.Title + " ", colStrong, selected},
	}, right)}
	for _, ch := range v.Children {
		rows = append(rows, line(m.width, bg, append([]span{{"      ", colText, false}}, childSpans(ch)...)...))
	}
	return rows
}

// drawRows draws blocks of rows from a list, scrolled to the selected one.
func (m model) drawRows(rows []string, blocks [][]string, h int) ([]string, []zone) {
	heights := make([]int, len(blocks))
	for i, b := range blocks {
		heights[i] = len(b)
	}
	if len(blocks) == 0 {
		return rows, nil
	}
	var zones []zone
	sel := min(m.line, len(blocks)-1)
	for i := scrollTo(heights, sel, h-len(rows)); i < len(blocks) && len(rows)+heights[i] <= h; i++ {
		zones = append(zones, zone{x1: m.width, y0: len(rows), y1: len(rows) + heights[i], row: i})
		rows = append(rows, blocks[i]...)
	}
	return rows, zones
}

func (m model) drawCardView(h int) ([]string, []zone) {
	it, ok := m.openCard()
	if !ok {
		return []string{line(m.width, colBg, span{"  This card is gone.", colMuted, false})}, nil
	}
	rows := []string{split(m.width, colCard, []span{{" " + it.Title, colStrong, true}}, []span{prioritySpan(it.Priority), {" " + it.Column + " ", colText, false}})}
	if it.WaitingOn != "" {
		rows = append(rows, line(m.width, colCard, span{" waiting on " + it.WaitingOn, colOrange, false}))
	}
	note := []string{}
	for _, l := range strings.Split(it.Note, "\n") {
		note = append(note, wrap(l, m.width-2, 20)...)
	}
	room := max(h-len(rows)-len(it.Threads)-len(it.URLs)-4, 3)
	if len(note) > room {
		note = append([]string{"… e shows all of it"}, note[len(note)-room+1:]...)
	}
	if it.Note == "" {
		note = []string{"No note. Press e to write why this matters and what is next."}
	}
	for _, l := range note {
		rows = append(rows, line(m.width, colCard, span{" " + l, colText, false}))
	}
	rows = append(rows, line(m.width, colBg))
	if len(it.Threads)+len(it.URLs) == 0 {
		return append(rows, line(m.width, colBg, span{"  No threads or links. n starts a thread, + adds a link.", colMuted, false})), nil
	}
	var blocks [][]string
	for i, v := range it.Threads {
		blocks = append(blocks, m.threadRow(v, i == m.line))
	}
	for i, u := range it.URLs {
		bg, mark := colBg, "  "
		if i+len(it.Threads) == m.line {
			bg, mark = colSelected, "▸ "
		}
		blocks = append(blocks, []string{line(m.width, bg, span{mark, colAccent, true}, span{"↗ ", colBlue, true}, span{shortURL(u), colBlue, false})})
	}
	return m.drawRows(rows, blocks, h)
}

func (m model) drawLoose(h int) ([]string, []zone) {
	rows := []string{line(m.width, colBg)}
	if len(m.board.Loose) == 0 {
		return append(rows, line(m.width, colBg, span{"  Every running thread is on a card.", colMuted, false})), nil
	}
	var blocks [][]string
	for i, v := range m.board.Loose {
		blocks = append(blocks, m.threadRow(v, i == m.line))
	}
	return m.drawRows(rows, blocks, h)
}

func (m model) drawPick(h int) ([]string, []zone) {
	rows := []string{m.inputRow(" Card:  "), line(m.width, colBg)}
	var blocks [][]string
	row := func(i int, spans ...span) {
		bg, mark := colBg, "  "
		if i == m.line {
			bg, mark = colSelected, "▸ "
		}
		blocks = append(blocks, []string{line(m.width, bg, append([]span{{mark, colAccent, true}}, spans...)...)})
	}
	cards := m.pickable()
	for i, it := range cards {
		row(i, prioritySpan(it.Priority), span{"  " + it.Title, colStrong, i == m.line}, span{"  " + it.Repo, colMuted, false})
	}
	title := strings.TrimSpace(m.input.Value())
	if title == "" {
		title = m.thread.Title
	}
	row(len(cards), span{"+ New card: ", colGreen, true}, span{title, colStrong, false})
	return m.drawRows(rows, blocks, h)
}

// inputRow is a text field across the screen.
func (m model) inputRow(label string) string {
	n := len(label)
	in := m.input
	in.Width = max(m.width-n-2, 5)
	in.TextStyle = lipgloss.NewStyle().Background(colCard).Foreground(colStrong)
	in.Cursor.Style = lipgloss.NewStyle().Foreground(colStrong)
	in.Cursor.TextStyle = in.TextStyle
	text := ansi.Truncate(in.View(), m.width-n, "")
	return line(n, colCard, span{label, colAccent, true}) + text + line(m.width-n-ansi.StringWidth(text), colCard)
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
	see := func(v board.ThreadView, card bool) {
		if v.Pi != nil {
			state[v.Session] = v.State
		}
		tracked[v.Session] = tracked[v.Session] || card
	}
	for _, it := range m.board.Items {
		for _, v := range it.Threads {
			see(v, it.Kind == "card")
		}
	}
	for _, v := range m.board.Loose {
		see(v, false)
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
			right = append(right, span{"on a card ", colMuted, false})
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
	rows := []string{m.inputRow(" Where:  ")}

	list := m.shownPlaces()
	how := "[ ] new worktree: it works directly in the directory"
	if m.worktree {
		how = "[x] new worktree and branch, so other work there is not disturbed"
	}
	if m.place < len(list) && !list[m.place].repo {
		how = "Not a git repository, so it works directly in the directory"
	}
	if m.question != "" {
		how = "It only looks, and changes nothing there"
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

// drawDetails shows the last exchange of the selected thread. A one-off gets
// more room: its last message is the answer.
func (m model) drawDetails() []string {
	height := 9
	id := m.detailSession()
	if v, _ := m.selectedThread(); id == "" {
		id = v.Session
	}
	if m.board.OneOffs[id] || m.inboxOnly {
		height = max(height, m.height*3/5)
	}
	rows := []string{line(m.width, colPanel, span{" Last exchange", colAccent, true})}
	text := func(label, s string, n int) {
		for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
			for _, w := range wrap(l, m.width-8, max(n, 1)) {
				if n <= 0 {
					return
				}
				rows = append(rows, line(m.width, colCard, span{" " + label + " ", colMuted, true}, span{w, colStrong, false}))
				label, n = "     ", n-1
			}
		}
	}
	switch {
	case id == "":
		text("", "No thread yet.", 1)
	case m.tail.session != id:
		text("", "Loading…", 1)
	case m.tail.prompt == "" && m.tail.reply == "":
		text("", "No messages yet.", 1)
	default:
		text("You: ", m.tail.prompt, 2)
		if m.tail.reply != "" {
			text("Pi:  ", m.tail.reply, height-len(rows))
		}
	}
	for len(rows) < height {
		rows = append(rows, line(m.width, colCard))
	}
	return rows[:height]
}

func drawHelp(w int) []string {
	rows := []string{line(w, colBg)}
	for _, l := range [][2]string{
		{"Enter", "go to the card's thread; choose one, or start the first"},
		{"c", "the card: note, threads and links"},
		{"e", "edit the title and note in your editor"},
		{"+", "add a link, such as a pull request"},
		{"a i b t d", "move to Active, Inbox, Blocked, Todo or Done"},
		{"0 1 2 3", "priority"},
		{"x", "clear the mark, or put away a one-off"},
		{"v", "open the code review its agent asked for, beside it"},
		{"r", "reply to its thread from here"},
		{"z", "sleep: stop the thread's Pi to free memory; Enter resumes it"},
		{"Space", "show the last exchange"},
		{"D", "remove the card (its threads are kept)"},
		{"", ""},
		{"n", "new todo"},
		{"o", "one-off: ask something in the background; the answer comes to the Inbox"},
		{"u", "running threads on no card; a puts one on a card"},
		{"s", "past threads"},
		{"m", "show or hide Todo and Done"},
		{"g", "go to the Librarian, or open it beside the board"},
		{"", ""},
		{"", "Cards stay where you put them, and show in the Inbox while a thread asks you"},
		{"", "something, failed, asks for a code review, or finished while you were not"},
		{"", "looking. One that waits for its own tasks or agents is not finished."},
	} {
		rows = append(rows, line(w, colBg, span{fmt.Sprintf("  %-10s ", l[0]), colAccent, true}, span{l[1], colText, false}))
	}
	return rows
}
