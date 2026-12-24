// Command board-tui shows the board, the inbox and past Pi sessions in a terminal.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	viewPlaces // Choosing where a new thread works.
	viewHelp
	viewCard  // One card with its threads and links.
	viewLoose // Running threads on no card.
	viewPick  // Choosing a card for a thread.
)

type (
	tickMsg  struct{}
	itemsMsg struct {
		board board.Board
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
	editedMsg struct {
		card, path string
		err        error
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

	board    board.Board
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
	question string // The one-off to start, instead of a thread on a card.

	card   string // The card in viewCard.
	line   int    // The selected row of viewCard, viewLoose and viewPick.
	thread board.ThreadView
	back   view // Where viewPick and viewPlaces return to.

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
	b, err := board.Snapshot()
	return itemsMsg{b, err}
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

// act runs an action that can be repeated with force when an agent is working.
func act(text string, do func(force bool) error) tea.Cmd {
	run := func(force bool) tea.Msg {
		err := do(force)
		msg := doneMsg{text: text, err: err}
		if errors.Is(err, board.ErrWorking) {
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
	for _, it := range m.board.Items {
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
		if m.board.OneOffs[s.ID] && len(words) == 0 {
			continue // Only a search finds them, so they don't crowd the list.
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
	if v, ok := m.selectedThread(); ok {
		return v.Session
	}
	return ""
}

// selectedThread is the thread that acting on the selection means.
func (m model) selectedThread() (board.ThreadView, bool) {
	switch m.view {
	case viewCard:
		if it, ok := m.openCard(); ok && m.line < len(it.Threads) {
			return it.Threads[m.line], true
		}
	case viewLoose:
		if m.line < len(m.board.Loose) {
			return m.board.Loose[m.line], true
		}
	default:
		if it, ok := m.selected(); ok {
			if it.Needs != nil {
				return *it.Needs, true
			}
			if len(it.Threads) == 1 {
				return it.Threads[0], true
			}
			// Of several, the one that did something last.
			var last board.ThreadView
			for _, v := range it.Threads {
				if last.Session == "" || v.Since.After(last.Since) {
					last = v
				}
			}
			return last, false
		}
	}
	return board.ThreadView{}, false
}

func (m model) openCard() (board.Item, bool) {
	for _, it := range m.board.Items {
		if it.ID == m.card {
			return it, true
		}
	}
	return board.Item{}, false
}

// pickable lists the cards a thread can go on: the unfinished ones that match.
func (m model) pickable() []board.Item {
	var out []board.Item
	text := strings.ToLower(strings.TrimSpace(m.input.Value()))
	for _, it := range m.board.Items {
		if it.Kind == "card" && it.Col != "done" && strings.Contains(strings.ToLower(it.Title+" "+it.Repo), text) {
			out = append(out, it)
		}
	}
	// Most likely it belongs to something in progress.
	slices.SortStableFunc(out, func(a, b board.Item) int {
		rank := func(it board.Item) int {
			if it.Col == "todo" {
				return 1
			}
			return 0
		}
		return rank(a) - rank(b)
	})
	return out
}

// lines is the number of rows to select from in the list views.
func (m model) lines() int {
	switch m.view {
	case viewCard:
		it, _ := m.openCard()
		return len(it.Threads) + len(it.URLs)
	case viewLoose:
		return len(m.board.Loose)
	case viewPick:
		return len(m.pickable()) + 1
	}
	return 0
}

func (m model) refreshTail() tea.Cmd {
	id := m.detailSession()
	if v, _ := m.selectedThread(); id == "" {
		id = v.Session
	}
	if m.details && id != "" {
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
		if msg.err == nil || board.OnlyLive(msg.err) {
			m.board = msg.board
		}
		m.settle(true)
		m.line = min(m.line, max(m.lines()-1, 0))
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
			if m.question == "" && m.starting.Repo != "" && board.RepoName(p.dir) == m.starting.Repo {
				m.place = i
				break
			}
		}

	case tailMsg:
		m.tail = msg

	case editedMsg:
		return m, act("Saved", func(bool) error { return saveEdited(msg) })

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
		case viewCard, viewLoose, viewPick:
			if z.row == m.line {
				return m.press("enter")
			}
			m.line = z.row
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
	if m.view == viewPlaces || m.view == viewPick {
		switch k {
		case "esc", "enter", "up", "down", "tab":
		default:
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			m.place, m.line = 0, 0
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
	what, it, v := m.asking, m.target, m.thread
	m.asking = ""
	if what == "filter" || (text == "" && what != "blocked") {
		return m, nil
	}
	switch what {
	case "todo":
		return m, act("Added to Todo: "+text, func(bool) error {
			_, err := board.Add(board.Card{Title: text})
			return err
		})
	case "one-off":
		m.question = text
		return m.choosePlace(board.Item{}, false)
	case "link":
		return m, act("Linked", func(bool) error { return board.LinkURL(it.ID, text) })
	case "reply":
		return m, act("Sent to "+v.Title, func(bool) error { return board.Reply(v, text) })
	case "blocked":
		return m, act("Moved to Blocked", func(bool) error { return board.Move(it.ID, "blocked", text) })
	}
	return m, nil
}

// choosePlace asks where a new thread should work.
func (m model) choosePlace(it board.Item, worktree bool) (tea.Model, tea.Cmd) {
	m.back = m.view
	m.view, m.starting, m.places, m.worktree = viewPlaces, it, nil, worktree
	m.input.SetValue("")
	return m, tea.Batch(m.input.Focus(), loadPlaces)
}

// pickCard asks which card a thread belongs to.
func (m model) pickCard(v board.ThreadView) (tea.Model, tea.Cmd) {
	m.back = m.view
	m.view, m.thread, m.line = viewPick, v, 0
	m.input.SetValue("")
	return m, m.input.Focus()
}

func openThread(v board.ThreadView, card string) tea.Cmd {
	return func() tea.Msg {
		text, err := board.Open(v, card)
		return doneMsg{text: text, err: err, opened: true}
	}
}

// edit opens a card's title and note in the user's editor.
func edit(it board.Item) tea.Cmd {
	fh, err := os.CreateTemp("", "card-*.md")
	if err == nil {
		_, err = fmt.Fprintf(fh, "# %s\n\n%s\n", it.Title, it.Note)
		err = errors.Join(err, fh.Close())
	}
	if err != nil {
		return func() tea.Msg { return doneMsg{err: err} }
	}
	editor := strings.Fields(os.Getenv("EDITOR"))
	if len(editor) == 0 {
		editor = []string{"nvim"}
	}
	if filepath.Base(editor[0]) == "nvim" {
		editor = append(editor, "--cmd", "let g:auto_session_enabled = v:false")
	}
	cmd := exec.Command(editor[0], append(editor[1:], fh.Name())...)
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editedMsg{it.ID, fh.Name(), err} })
}

func saveEdited(msg editedMsg) error {
	defer os.Remove(msg.path)
	if msg.err != nil {
		return fmt.Errorf("editor: %w", msg.err)
	}
	raw, err := os.ReadFile(msg.path)
	if err != nil {
		return err
	}
	title, note, _ := strings.Cut(strings.TrimSpace(string(raw)), "\n")
	if err := board.SetTitle(msg.card, strings.TrimSpace(strings.TrimLeft(title, "#"))); err != nil {
		return err
	}
	return board.SetNote(msg.card, note)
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
	case viewCard, viewLoose, viewPick:
		return m.pressList(k)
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
		case "o":
			return m.ask("one-off", "", board.Item{})
		case "u":
			m.view, m.line = viewLoose, 0
			return m, m.refreshTail()
		case "g":
			return m, func() tea.Msg {
				text, err := board.OpenLibrarian()
				return doneMsg{text: text, err: err}
			}
		}
	}

	it, ok := m.selected()
	if !ok {
		return m, nil
	}
	if k == "x" {
		text := "Marks cleared"
		if it.Kind == "one-off" {
			text = "Put away. Sessions finds it with a search."
		}
		return m, act(text, func(bool) error { return board.Dismiss(it) })
	}
	v, one := m.selectedThread()
	if it.Needs != nil && it.Needs.WantsReview() && k == "enter" {
		k = "v" // That is what it is in the Inbox for.
	}
	if k == "enter" && it.Kind == "card" {
		switch {
		case len(it.Threads) == 0:
			m.question = ""
			return m.choosePlace(it, true)
		case !one:
			k = "c"
		default:
			return m, openThread(v, it.ID)
		}
	}
	if (k == "r" || k == "z") && it.Kind == "card" && !one {
		if len(it.Threads) == 0 {
			m.say("It has no thread yet. Press Enter to start one.", true)
			return m, nil
		}
		k = "c" // Choose which.
	}
	card := ""
	if it.Kind == "card" {
		card = it.ID
	}
	if next, cmd, done := m.pressThread(k, v, card); done {
		return next, cmd
	}
	if it.Kind != "card" {
		if strings.Contains("aibtdce+D0123", k) {
			if k == "a" {
				return m.pickCard(v)
			}
			m.say("It is on no card. Press a to put it on one.", true)
		}
		return m, nil
	}
	return m.pressCard(k, it)
}

// pressThread handles the keys that act on one thread.
func (m model) pressThread(k string, v board.ThreadView, card string) (tea.Model, tea.Cmd, bool) {
	if v.Session == "" {
		return m, nil, false
	}
	switch k {
	case "enter":
		return m, openThread(v, card), true
	case "v":
		if v.Review == nil {
			m.say("It has not asked for a review.", true)
			return m, nil, true
		}
		m.say("Opening the review of "+v.Review.Name()+"…", false)
		return m, func() tea.Msg {
			text, err := board.OpenReview(v, card)
			return doneMsg{text: text, err: err, opened: true}
		}, true
	case "r":
		switch {
		case v.Pi == nil:
			m.say("It is not running. Press Enter to open it.", true)
		case v.State == board.Asking:
			m.say("It is asking a question. Press Enter to open it and answer.", true)
		default:
			m.thread = v
			next, cmd := m.ask("reply", "", board.Item{})
			return next, cmd, true
		}
		return m, nil, true
	case "z":
		return m, act("Asleep. Enter brings it back.", func(force bool) error { return board.Sleep(v, force) }), true
	}
	return m, nil, false
}

// pressCard handles the keys that act on a card.
func (m model) pressCard(k string, it board.Item) (tea.Model, tea.Cmd) {
	move := func(col, name string) tea.Cmd {
		return act("Moved to "+name, func(bool) error { return board.Move(it.ID, col, "") })
	}
	switch k {
	case "c":
		m.view, m.card, m.line = viewCard, it.ID, 0
		return m, m.refreshTail()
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
	case "e":
		return m, edit(it)
	case "+":
		return m.ask("link", "", it)
	case "D":
		m.confirmKey = "D"
		m.retry = act("Removed the card. Its threads are kept.", func(bool) error { return board.Remove(it.ID) })
		m.say("Remove this card? Press D again.", true)
	case "0", "1", "2", "3":
		return m, act("Priority P"+k, func(bool) error { return board.SetPriority(it.ID, "P"+k) })
	}
	return m, nil
}

// pressList handles the views that are one list: a card, the loose threads,
// and choosing a card.
func (m model) pressList(k string) (tea.Model, tea.Cmd) {
	it, ok := m.openCard()
	if m.view == viewCard && !ok {
		m.view = viewBoard // It was removed meanwhile.
		return m, nil
	}
	switch k {
	case "q":
		if m.view != viewPick {
			return m, tea.Quit
		}
	case "esc":
		if m.view == viewPick {
			m.view, m.line = m.back, 0
		} else {
			m.view = viewBoard
		}
		return m, m.refreshTail()
	case "up", "k":
		m.line = max(m.line-1, 0)
		return m, m.refreshTail()
	case "down", "j":
		m.line = min(m.line+1, max(m.lines()-1, 0))
		return m, m.refreshTail()
	case " ":
		m.details = !m.details
		return m, m.refreshTail()
	}

	if m.view == viewPick {
		if k != "enter" {
			return m, nil
		}
		v, cards, i, title := m.thread, m.pickable(), m.line, strings.TrimSpace(m.input.Value())
		m.view, m.line = viewBoard, 0
		if i < len(cards) {
			return m, act("Linked to "+cards[i].Title, func(bool) error { return board.Link(cards[i].ID, v.Thread, false) })
		}
		if title == "" {
			title = v.Title
		}
		return m, act("New card: "+title, func(bool) error {
			_, err := board.Add(board.Card{Title: title, Col: "active", Threads: []board.Thread{v.Thread}})
			return err
		})
	}

	v, isThread := m.selectedThread()
	if m.view == viewLoose {
		switch k {
		case "u":
			m.view = viewBoard
			return m, m.refreshTail()
		case "a":
			if isThread {
				return m.pickCard(v)
			}
			return m, nil
		case "x":
			if isThread && m.board.OneOffs[v.Session] {
				return m, act("Stopped the one-off", func(force bool) error { return board.CloseOneOff(v, force) })
			}
			return m, nil
		}
		next, cmd, _ := m.pressThread(k, v, "")
		return next, cmd
	}

	switch k {
	case "c":
		m.view = viewBoard
		return m, m.refreshTail()
	case "n":
		m.question = ""
		return m.choosePlace(it, true)
	}
	if isThread {
		if k == "x" {
			return m, act("Taken off the card", func(bool) error { return board.Unlink(it.ID, v.Session) })
		}
		if next, cmd, done := m.pressThread(k, v, it.ID); done {
			return next, cmd
		}
	} else if i := m.line - len(it.Threads); i >= 0 && i < len(it.URLs) {
		url := it.URLs[i]
		switch k {
		case "enter":
			return m, act("Opened "+url, func(bool) error { return exec.Command("rex", "open", url).Run() })
		case "x":
			return m, act("Taken off the card", func(bool) error { return board.Unlink(it.ID, url) })
		}
	}
	return m.pressCard(k, it)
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
			return m.pickCard(board.ThreadView{Thread: board.Thread{Session: s.ID, Title: s.Title, Dir: s.Dir}})
		}
		return m, func() tea.Msg {
			text, err := board.OpenSession(s)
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
		m.view = m.back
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
		p, card, question := list[m.place], m.starting, m.question
		m.view = viewBoard
		if question != "" {
			return m, act("Asked. The answer comes to the Inbox.", func(bool) error {
				_, err := board.Ask(question, p.dir)
				return err
			})
		}
		o := board.StartOptions{Dir: p.dir, Worktree: m.worktree && p.repo}
		m.say("Starting "+card.Title+"…", false)
		return m, func() tea.Msg {
			text, err := board.Start(card.ID, o)
			return doneMsg{text: text, err: err, opened: true}
		}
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
