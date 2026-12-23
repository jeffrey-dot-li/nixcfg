// Command board-tui shows the board, the inbox and past Pi sessions in a terminal.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"board-tui/internal/board"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

const refreshEvery = 2 * time.Second

type view int

const (
	viewBoard view = iota
	viewSessions
	viewPlaces // Choosing where to start a card.
	viewHelp
)

type (
	tickMsg  struct{}
	itemsMsg struct {
		items []board.Item
		err   error
	}
	sessionsMsg struct {
		sessions []board.Session
		days     int
		err      error
	}
	placesMsg []place
	tailMsg   struct{ session, prompt, reply string }
	// doneMsg is the result of an action. retry repeats it with force.
	doneMsg struct {
		text   string
		err    error
		retry  tea.Cmd
		opened bool
	}
)

type place struct {
	dir  string
	repo bool
}

type model struct {
	inboxOnly     bool
	width, height int
	view          view

	items    []board.Item
	loaded   bool
	liveErr  error
	more     bool
	col, row int
	selID    string // Keeps the selection on its card when others move.
	details  bool
	tail     tailMsg

	sessions     []board.Session
	sessionsDays int
	sessionsErr  error
	loading      bool
	repo         string // "" for all.
	filter       string
	sess         int
	sessID       string

	places   []place
	place    int
	worktree bool
	starting board.Item

	input   textinput.Model
	asking  string // What the input line is for; "" when closed.
	target  board.Item
	message string
	failed  bool
	// retry is what pressing confirmKey again does.
	retry      tea.Cmd
	confirmKey string
	lastKey    string
}

func newModel(inboxOnly bool) model {
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 2000
	return model{inboxOnly: inboxOnly, input: in, width: 80, height: 24, worktree: true, sessionsDays: 30, col: 0}
}

func (m model) Init() tea.Cmd { return tea.Batch(loadItems, tick()) }

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

func loadItems() tea.Msg {
	items, err := board.Snapshot()
	return itemsMsg{items, err}
}

func loadSessions(days int) tea.Cmd {
	return func() tea.Msg {
		s, err := board.Sessions(days)
		return sessionsMsg{s, days, err}
	}
}

func loadPlaces() tea.Msg {
	sessions, err := board.Sessions(0)
	if err != nil {
		return doneMsg{err: err}
	}
	var out placesMsg
	for _, dir := range board.Places(sessions) {
		out = append(out, place{dir, board.IsRepo(dir)})
	}
	return out
}

func loadTail(session string) tea.Cmd {
	return func() tea.Msg {
		prompt, reply := board.Tail(board.SessionFile(session))
		return tailMsg{session, prompt, reply}
	}
}

// act runs an action that can be repeated with force when a limit stops it.
func act(text string, do func(force bool) error) tea.Cmd {
	run := func(force bool) tea.Msg {
		err := do(force)
		msg := doneMsg{text: text, err: err}
		if errors.Is(err, board.ErrWIP) || errors.Is(err, board.ErrWorking) {
			msg.retry = func() tea.Msg {
				return doneMsg{text: text, err: do(true)}
			}
		}
		return msg
	}
	return func() tea.Msg { return run(false) }
}

func (m model) columns() []string {
	switch {
	case m.inboxOnly:
		return []string{"inbox"}
	case m.more:
		return board.Columns
	}
	return []string{"active", "inbox", "blocked"}
}

func (m model) inColumn(col string) []board.Item {
	var out []board.Item
	for _, it := range m.items {
		if it.Column == col {
			out = append(out, it)
		}
	}
	return out
}

func (m model) selected() (board.Item, bool) {
	list := m.inColumn(m.columns()[m.col])
	if m.row < len(list) {
		return list[m.row], true
	}
	return board.Item{}, false
}

// settle keeps the selection valid. With follow it stays on the same card if
// that is still in the column; otherwise it stays in the same place.
func (m *model) settle(follow bool) {
	m.col = min(max(m.col, 0), len(m.columns())-1)
	list := m.inColumn(m.columns()[m.col])
	if follow {
		if i := slices.IndexFunc(list, func(it board.Item) bool { return it.ID == m.selID }); i >= 0 {
			m.row = i
		}
	}
	m.row = min(max(m.row, 0), max(len(list)-1, 0))
	m.selID = ""
	if it, ok := m.selected(); ok {
		m.selID = it.ID
	}
}

func (m model) shownSessions() []board.Session {
	var out []board.Session
	words := strings.Fields(strings.ToLower(m.filter))
	for _, s := range m.sessions {
		if m.repo != "" && s.Repo != m.repo {
			continue
		}
		text := strings.ToLower(s.Repo + " " + s.Title + " " + s.Dir + " " + s.ID)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			out = append(out, s)
		}
	}
	return out
}

// repos lists the sessions' repositories, most recently used first, after "" for all.
func (m model) repos() []string {
	out := []string{""}
	for _, s := range m.sessions {
		if !slices.Contains(out, s.Repo) {
			out = append(out, s.Repo)
		}
	}
	return out
}

func (m *model) settleSessions(follow bool) {
	list := m.shownSessions()
	if follow {
		if i := slices.IndexFunc(list, func(s board.Session) bool { return s.ID == m.sessID }); i >= 0 {
			m.sess = i
		}
	}
	m.sess = min(max(m.sess, 0), max(len(list)-1, 0))
	m.sessID = ""
	if m.sess < len(list) {
		m.sessID = list[m.sess].ID
	}
}

func (m model) shownPlaces() []place {
	var out []place
	text := strings.TrimSpace(m.input.Value())
	for _, p := range m.places {
		if strings.Contains(strings.ToLower(p.dir), strings.ToLower(text)) || strings.Contains(board.ShortDir(p.dir), text) {
			out = append(out, p)
		}
	}
	if strings.HasPrefix(text, "/") || strings.HasPrefix(text, "~/") {
		if dir := board.ExpandHome(text); isDir(dir) && !slices.ContainsFunc(out, func(p place) bool { return p.dir == dir }) {
			out = append([]place{{dir, board.IsRepo(dir)}}, out...)
		}
	}
	return out
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// detailSession is the session the details panel is about.
func (m model) detailSession() string {
	if m.view == viewSessions {
		return m.sessID
	}
	if it, ok := m.selected(); ok {
		return it.SessionID
	}
	return ""
}

func (m model) refreshTail() tea.Cmd {
	if id := m.detailSession(); m.details && id != "" {
		return loadTail(id)
	}
	return nil
}

func (m *model) say(text string, failed bool) { m.message, m.failed = text, failed }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case tickMsg:
		// The next tick waits for this load, so slow loads cannot pile up.
		return m, func() tea.Msg { return tickedMsg{loadItems().(itemsMsg)} }

	case tickedMsg:
		next, cmd := m.Update(msg.itemsMsg)
		return next, tea.Batch(cmd, tick())

	case itemsMsg:
		m.liveErr, m.loaded = msg.err, true
		if msg.items != nil || msg.err == nil {
			m.items = msg.items
		}
		m.settle(true)
		return m, m.refreshTail()

	case sessionsMsg:
		if msg.days == m.sessionsDays {
			m.sessions, m.sessionsErr, m.loading = msg.sessions, msg.err, false
			if !slices.Contains(m.repos(), m.repo) {
				m.repo = ""
			}
			m.settleSessions(true)
		}
		return m, m.refreshTail()

	case placesMsg:
		m.places = msg
		m.place = 0
		// Start with the repository the card already names.
		for i, p := range m.shownPlaces() {
			if m.starting.Repo != "" && board.RepoName(p.dir) == m.starting.Repo {
				m.place = i
				break
			}
		}

	case tailMsg:
		m.tail = msg

	case doneMsg:
		m.retry = msg.retry
		switch {
		case msg.retry != nil:
			m.confirmKey = m.lastKey
			m.say(sentence(msg.err)+". Press "+keyName(m.confirmKey)+" again to do it anyway.", true)
		case msg.err != nil:
			m.say(sentence(msg.err), true)
		default:
			m.say(msg.text, false)
			if msg.opened && m.inboxOnly {
				return m, tea.Quit
			}
		}
		return m, loadItems

	case tea.MouseMsg:
		return m.mouse(msg)

	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

type tickedMsg struct{ itemsMsg }

func sentence(err error) string {
	s := err.Error()
	return strings.ToUpper(s[:1]) + s[1:]
}

func keyName(k string) string {
	if k == "enter" {
		return "Enter"
	}
	return k
}

func (m model) mouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress || m.asking != "" {
		return m, nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		return m.press("up")
	case tea.MouseButtonWheelDown:
		return m.press("down")
	case tea.MouseButtonLeft:
	default:
		return m, nil
	}
	_, zones := m.draw()
	for _, z := range slices.Backward(zones) {
		if !z.has(msg.X, msg.Y) {
			continue
		}
		if z.key != "" {
			return m.press(z.key)
		}
		// A click selects; a click on the selection opens it.
		switch m.view {
		case viewBoard:
			if z.col == m.col && z.row == m.row {
				return m.press("enter")
			}
			m.col, m.row = z.col, z.row
			m.settle(false)
		case viewSessions:
			if z.row == m.sess {
				return m.press("enter")
			}
			m.sess = z.row
			m.settleSessions(false)
		case viewPlaces:
			if z.row == m.place {
				return m.press("enter")
			}
			m.place = z.row
		}
		return m, m.refreshTail()
	}
	return m, nil
}

func (m model) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	if m.asking != "" {
		switch k {
		case "esc":
			if m.asking == "filter" {
				m.filter = ""
				m.settleSessions(true)
			}
			m.asking = ""
			return m, nil
		case "enter":
			return m.answer(strings.TrimSpace(m.input.Value()))
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		if m.asking == "filter" {
			m.filter = m.input.Value()
			m.sess = 0
			m.settleSessions(false)
		}
		return m, cmd
	}
	if m.view == viewPlaces {
		switch k {
		case "esc", "enter", "up", "down", "tab":
		default:
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			m.place = 0
			return m, cmd
		}
	}
	// Keys typed or repeated quickly can arrive together as one message.
	if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 {
		if msg.Paste {
			return m, nil
		}
		var next tea.Model = m
		var cmds []tea.Cmd
		for _, r := range msg.Runes {
			var cmd tea.Cmd
			next, cmd = next.(model).key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			cmds = append(cmds, cmd)
		}
		return next, tea.Batch(cmds...)
	}
	return m.press(k)
}

// ask opens the input line.
func (m model) ask(what, value string, it board.Item) (tea.Model, tea.Cmd) {
	m.asking, m.target = what, it
	m.input.SetValue(value)
	m.input.CursorEnd()
	return m, m.input.Focus()
}

func (m model) answer(text string) (tea.Model, tea.Cmd) {
	what, it := m.asking, m.target
	m.asking = ""
	if what == "filter" {
		return m, nil
	}
	if text == "" && what != "blocked" {
		return m, nil
	}
	switch what {
	case "todo":
		m.lastKey = "n"
		return m, act("Added to Todo: "+text, func(bool) error {
			_, err := board.Add(board.Card{Title: text}, false)
			return err
		})
	case "rename":
		return m, act("Renamed", func(bool) error { return board.SetTitle(it.ID, text) })
	case "reply":
		return m, act("Sent to "+it.Title, func(bool) error { return board.Reply(it, text) })
	case "blocked":
		return m, act("Moved to Blocked", func(bool) error { return board.MoveItem(it, "blocked", text, false) })
	}
	return m, nil
}

func (m model) press(k string) (tea.Model, tea.Cmd) {
	retry := m.retry
	m.retry, m.message, m.failed = nil, "", false
	if retry != nil && k == m.confirmKey {
		return m, retry
	}
	m.lastKey = k

	switch m.view {
	case viewHelp:
		m.view = viewBoard
		return m, nil
	case viewPlaces:
		return m.pressPlaces(k)
	case viewSessions:
		return m.pressSessions(k)
	}
	return m.pressBoard(k)
}

func (m model) pressBoard(k string) (tea.Model, tea.Cmd) {
	n := len(m.columns())
	switch k {
	case "q":
		return m, tea.Quit
	case "esc":
		if m.inboxOnly {
			return m, tea.Quit
		}
		m.details = false
		return m, nil
	case "left", "h":
		m.col--
		m.settle(false)
		return m, m.refreshTail()
	case "right", "l":
		m.col++
		m.settle(false)
		return m, m.refreshTail()
	case "tab":
		m.col = (m.col + 1) % n
		m.settle(false)
		return m, m.refreshTail()
	case "up", "k":
		m.row--
		m.settle(false)
		return m, m.refreshTail()
	case "down", "j":
		m.row++
		m.settle(false)
		return m, m.refreshTail()
	case " ":
		m.details = !m.details
		return m, m.refreshTail()
	case "?":
		m.view = viewHelp
		return m, nil
	}
	if !m.inboxOnly {
		switch k {
		case "m":
			// Keep the same column selected; its number changes.
			col := m.columns()[m.col]
			m.more = !m.more
			m.col = max(slices.Index(m.columns(), col), 0)
			m.settle(true)
			return m, nil
		case "s":
			m.view, m.loading = viewSessions, true
			return m, loadSessions(m.sessionsDays)
		case "n":
			return m.ask("todo", "", board.Item{})
		}
	}

	if k == "X" {
		stale := board.Stale(m.items)
		if len(stale) == 0 {
			m.say("No agent without a card finished over a day ago.", false)
			return m, nil
		}
		m.confirmKey = "X"
		m.retry = act(fmt.Sprintf("Hid %d agents. They keep running; Sessions still lists them.", len(stale)), func(bool) error { return board.Dismiss(stale...) })
		m.say(fmt.Sprintf("Hide %d agents without a card that finished over a day ago? Press X again.", len(stale)), true)
		return m, nil
	}

	it, ok := m.selected()
	if !ok {
		return m, nil
	}
	move := func(col, name string) tea.Cmd {
		return act("Moved to "+name, func(force bool) error { return board.MoveItem(it, col, "", force) })
	}
	switch k {
	case "enter":
		if it.SessionID == "" {
			m.view, m.starting, m.places, m.worktree = viewPlaces, it, nil, true
			m.input.SetValue("")
			return m, tea.Batch(m.input.Focus(), loadPlaces)
		}
		return m, func() tea.Msg {
			text, err := board.Open(it)
			return doneMsg{text: text, err: err, opened: true}
		}
	case "r":
		switch {
		case it.Pi == nil:
			m.say("It is not running. Press Enter to open it.", true)
		case it.State == "blocked":
			m.say("It is asking a question. Press Enter to open it and answer.", true)
		default:
			return m.ask("reply", "", it)
		}
	case "x":
		return m, act("Dismissed until it needs you again", func(bool) error { return board.Dismiss(it) })
	case "z":
		return m, act("Asleep. Enter brings it back.", func(force bool) error { return board.Sleep(it, force) })
	case "a":
		return m, move("active", "Active")
	case "i":
		return m, move("inbox", "Inbox")
	case "t":
		return m, move("todo", "Todo")
	case "d":
		return m, move("done", "Done")
	case "b":
		return m.ask("blocked", it.WaitingOn, it)
	case "0", "1", "2", "3", "e", "D":
		if it.Untracked {
			m.say("It has no card yet. Press a to add it to Active.", true)
			return m, nil
		}
		switch k {
		case "e":
			return m.ask("rename", it.Title, it)
		case "D":
			m.confirmKey = "D"
			m.retry = act("Removed the card. Its session is kept.", func(bool) error { return board.Remove(it.ID) })
			m.say("Remove this card? Press D again.", true)
			return m, nil
		}
		return m, act("Priority P"+k, func(bool) error { return board.SetPriority(it.ID, "P"+k) })
	}
	return m, nil
}

func (m model) pressSessions(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "q":
		return m, tea.Quit
	case "esc", "s":
		if k == "esc" && m.filter != "" {
			m.filter = ""
			m.settleSessions(true)
			return m, nil
		}
		m.view = viewBoard
		return m, m.refreshTail()
	case "/":
		return m.ask("filter", m.filter, board.Item{})
	case "up", "k":
		m.sess--
	case "down", "j":
		m.sess++
	case "pgup":
		m.sess -= 10
	case "pgdown":
		m.sess += 10
	case "left", "h", "right", "l", "tab":
		repos := m.repos()
		step := 1
		if k == "left" || k == "h" {
			step = len(repos) - 1
		}
		m.repo = repos[(slices.Index(repos, m.repo)+step)%len(repos)]
		m.sess = 0
	case "o":
		m.sessionsDays = 30 - m.sessionsDays
		m.loading = true
		return m, loadSessions(m.sessionsDays)
	case " ":
		m.details = !m.details
	case "enter", "a":
		list := m.shownSessions()
		if m.sess >= len(list) {
			return m, nil
		}
		s := list[m.sess]
		if k == "a" {
			return m, act("Added to Active: "+s.Title, func(force bool) error {
				_, err := board.TrackSession(s, "active", force)
				return err
			})
		}
		return m, func() tea.Msg {
			text, _, err := board.OpenSession(s)
			return doneMsg{text: text, err: err, opened: true}
		}
	}
	m.settleSessions(false)
	return m, m.refreshTail()
}

func (m model) pressPlaces(k string) (tea.Model, tea.Cmd) {
	list := m.shownPlaces()
	switch k {
	case "esc":
		m.view = viewBoard
	case "up":
		m.place = max(m.place-1, 0)
	case "down":
		m.place = min(m.place+1, max(len(list)-1, 0))
	case "tab":
		m.worktree = !m.worktree
	case "enter":
		if m.place >= len(list) {
			return m, nil
		}
		p, card := list[m.place], m.starting
		m.view = viewBoard
		o := board.StartOptions{Dir: p.dir, Worktree: m.worktree && p.repo}
		m.say("Starting "+card.Title+"…", false)
		return m, act("Started "+card.Title, func(force bool) error {
			o := o
			o.Force = force
			_, err := board.Start(card.ID, o)
			return err
		})
	}
	return m, nil
}

func (m model) View() string {
	rows, _ := m.draw()
	return strings.Join(rows, "\n")
}

func main() {
	inbox := flag.Bool("inbox", false, "show only the inbox, and quit after opening something")
	flag.Parse()
	if _, err := tea.NewProgram(newModel(*inbox), tea.WithAltScreen(), tea.WithMouseCellMotion()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "board-tui:", err)
		os.Exit(1)
	}
}
