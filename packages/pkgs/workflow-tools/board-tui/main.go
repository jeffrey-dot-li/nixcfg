package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const wipCap = 3

// Solarized Light + Rex Buttercream palette (matches packages/wrapper-manager/editors/config/theme/theme.json)
var (
	colBg       = lipgloss.Color("#fdf6e3")
	colElev     = lipgloss.Color("#eee8d5")
	colTopbar   = lipgloss.Color("#ddd6c1")
	colCard     = lipgloss.Color("#fffbf2")
	colSelected = lipgloss.Color("#dfca88")
	colBorder   = lipgloss.Color("#c4bba3")
	colText     = lipgloss.Color("#586e75")
	colStrong   = lipgloss.Color("#3b4b50")
	colMuted    = lipgloss.Color("#93a1a1")
	colGold     = lipgloss.Color("#b58900")
	colBrown    = lipgloss.Color("#584c27")
	colRed      = lipgloss.Color("#dc322f")
	colOrange   = lipgloss.Color("#cb4b16")
	colBlue     = lipgloss.Color("#268bd2")
	colGreen    = lipgloss.Color("#859900")
	colViolet   = lipgloss.Color("#6c71c4")
)

type Card struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Priority    string `json:"priority"`
	Col         string `json:"col"`
	Repo        string `json:"repo"`
	Branch      string `json:"branch"`
	Worktree    string `json:"worktree"`
	Skill       string `json:"skill"`
	WaitingOn   string `json:"waiting_on"`
	PiSessionID string `json:"pi_session_id"`
	RexWindow   string `json:"rex_window"`
	Sleeping    bool   `json:"sleeping"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type BoardFile struct {
	Version int    `json:"version"`
	Cards   []Card `json:"cards"`
}

type SessionItem struct {
	ID      string `json:"id"`
	Repo    string `json:"repo"`
	Title   string `json:"title"`
	MinsAgo int    `json:"mins_ago"`
	Bucket  string `json:"bucket"`
	Path    string `json:"path"`
}

type tickMsg time.Time
type sessionsLoadedMsg []SessionItem
type statusMsg string

type model struct {
	inboxOnly     bool
	showMore      bool
	sessionsView  bool
	loadedOlder   bool
	addingTodo    bool
	todoInput     textinput.Model
	cards         []Card
	sessions      []SessionItem
	sessionsReady bool
	selCol        int
	selRow        int
	sessCol       int
	sessRow       int
	width         int
	height        int
	status        string
}

func boardPath() string {
	dir := os.Getenv("BOARD_STATE_DIR")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state", "board")
	}
	return filepath.Join(dir, "board.json")
}

func loadCards() []Card {
	raw, err := os.ReadFile(boardPath())
	if err != nil {
		return nil
	}
	var bf BoardFile
	if err := json.Unmarshal(raw, &bf); err != nil {
		return nil
	}
	return bf.Cards
}

func prioRank(p string) int {
	switch p {
	case "P0":
		return 0
	case "P1":
		return 1
	case "P2":
		return 2
	default:
		return 3
	}
}

func ageStr(iso string) string {
	if iso == "" {
		return "—"
	}
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return "—"
	}
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func fetchSessionsCmd(days int) tea.Cmd {
	return func() tea.Msg {
		out, err := exec.Command("board", "sessions", "--days", fmt.Sprintf("%d", days), "--json").Output()
		if err != nil {
			return sessionsLoadedMsg(nil)
		}
		var items []SessionItem
		_ = json.Unmarshal(out, &items)
		return sessionsLoadedMsg(items)
	}
}

func openSessionInRexCmd(s SessionItem) tea.Cmd {
	return func() tea.Msg {
		label := fmt.Sprintf("[%s] %s", s.Repo, s.Title)
		if len(label) > 42 {
			label = label[:41] + "…"
		}
		out, err := exec.Command("rex", "window", "new", label, "--", "pi", "--session", s.Path).CombinedOutput()
		if err != nil {
			return statusMsg("rex error: " + strings.TrimSpace(string(out)))
		}
		return statusMsg("Opened session in Rex: " + s.Repo)
	}
}

func runBoardCmd(args ...string) tea.Cmd {
	return func() tea.Msg {
		out, err := exec.Command("board", args...).CombinedOutput()
		if err != nil {
			return statusMsg(strings.TrimSpace(string(out)))
		}
		return statusMsg(strings.TrimSpace(string(out)))
	}
}

func initialModel(inboxOnly bool) model {
	ti := textinput.New()
	ti.Placeholder = "New Todo title (Enter to save, Esc to cancel)..."
	ti.CharLimit = 140
	ti.Width = 56
	return model{
		inboxOnly: inboxOnly,
		todoInput: ti,
		cards:     loadCards(),
		width:     110,
		height:    34,
	}
}

func (m model) Init() tea.Cmd {
	return tickCmd()
}

func (m model) visibleCols() []string {
	if m.inboxOnly {
		return []string{"inbox"}
	}
	if m.showMore {
		return []string{"todo", "active", "inbox", "blocked", "done"}
	}
	return []string{"active", "inbox", "blocked"}
}

func (m model) cardsInCol(col string) []Card {
	var out []Card
	for _, c := range m.cards {
		if c.Col == col {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return prioRank(out[i].Priority) < prioRank(out[j].Priority)
	})
	return out
}

func (m *model) clampSelection() {
	cols := m.visibleCols()
	if m.selCol >= len(cols) {
		m.selCol = len(cols) - 1
	}
	if m.selCol < 0 {
		m.selCol = 0
	}
	list := m.cardsInCol(cols[m.selCol])
	if len(list) == 0 {
		m.selRow = 0
	} else if m.selRow >= len(list) {
		m.selRow = len(list) - 1
	}
	if m.selRow < 0 {
		m.selRow = 0
	}
}

func (m model) sessionBuckets() []string {
	if m.loadedOlder {
		return []string{"today", "1-3d", "4-7d", "8-30d", "1m+"}
	}
	return []string{"today", "1-3d", "4-7d", "8-30d"}
}

func (m model) sessionsInBucket(bucket string) []SessionItem {
	var out []SessionItem
	for _, s := range m.sessions {
		if s.Bucket == bucket {
			out = append(out, s)
		}
	}
	return out
}

func (m *model) clampSessionSel() {
	buckets := m.sessionBuckets()
	if m.sessCol >= len(buckets) {
		m.sessCol = len(buckets) - 1
	}
	if m.sessCol < 0 {
		m.sessCol = 0
	}
	list := m.sessionsInBucket(buckets[m.sessCol])
	if len(list) == 0 {
		m.sessRow = 0
	} else if m.sessRow >= len(list) {
		m.sessRow = len(list) - 1
	}
	if m.sessRow < 0 {
		m.sessRow = 0
	}
}

func (m model) selectedSession() *SessionItem {
	buckets := m.sessionBuckets()
	if m.sessCol < 0 || m.sessCol >= len(buckets) {
		return nil
	}
	list := m.sessionsInBucket(buckets[m.sessCol])
	if m.sessRow < 0 || m.sessRow >= len(list) {
		return nil
	}
	s := list[m.sessRow]
	return &s
}

func (m model) selectedCard() *Card {
	cols := m.visibleCols()
	if m.selCol < 0 || m.selCol >= len(cols) {
		return nil
	}
	list := m.cardsInCol(cols[m.selCol])
	if m.selRow < 0 || m.selRow >= len(list) {
		return nil
	}
	c := list[m.selRow]
	return &c
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tickMsg:
		m.cards = loadCards()
		m.clampSelection()
		return m, tickCmd()

	case sessionsLoadedMsg:
		m.sessions = msg
		m.sessionsReady = true
		m.clampSessionSel()
		return m, nil

	case statusMsg:
		m.cards = loadCards()
		m.clampSelection()
		if string(msg) != "" {
			m.status = string(msg)
		}
		return m, nil

	case tea.MouseMsg:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			// Top bar click zones (row 0-1)
			if msg.Y <= 1 && !m.inboxOnly {
				if msg.X >= m.width-34 && msg.X < m.width-20 {
					m.showMore = !m.showMore
					m.clampSelection()
					return m, nil
				}
				if msg.X >= m.width-20 {
					m.sessionsView = !m.sessionsView
					if m.sessionsView && !m.sessionsReady {
						return m, fetchSessionsCmd(30)
					}
					return m, nil
				}
			}
			// Column + card click
			if !m.sessionsView && msg.Y >= 3 {
				cols := m.visibleCols()
				colW := max(1, (m.width-2)/len(cols))
				ci := (msg.X - 1) / colW
				if ci >= 0 && ci < len(cols) {
					m.selCol = ci
					ri := (msg.Y - 4) / 6
					list := m.cardsInCol(cols[ci])
					if ri >= 0 && ri < len(list) {
						m.selRow = ri
					}
					m.clampSelection()
				}
			}
		}
		return m, nil

	case tea.KeyMsg:
		if m.addingTodo {
			switch msg.String() {
			case "esc":
				m.addingTodo = false
				m.todoInput.Reset()
				return m, nil
			case "enter":
				title := strings.TrimSpace(m.todoInput.Value())
				m.addingTodo = false
				m.todoInput.Reset()
				if title != "" {
					return m, runBoardCmd("add", title, "-p", "P1", "--col", "todo")
				}
				return m, nil
			default:
				var cmd tea.Cmd
				m.todoInput, cmd = m.todoInput.Update(msg)
				return m, cmd
			}
		}

		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "esc":
			if m.inboxOnly {
				return m, tea.Quit
			}
			if m.sessionsView {
				m.sessionsView = false
				return m, nil
			}
		case "r":
			m.cards = loadCards()
			m.clampSelection()
			if m.sessionsView {
				days := 30
				if m.loadedOlder {
					days = 0
				}
				return m, fetchSessionsCmd(days)
			}
			m.status = "Refreshed."
			return m, nil
		case "m", "M":
			if !m.inboxOnly && !m.sessionsView {
				m.showMore = !m.showMore
				m.clampSelection()
			}
		case "o", "O":
			if m.sessionsView {
				m.loadedOlder = !m.loadedOlder
				m.sessionsReady = false
				days := 30
				if m.loadedOlder {
					days = 0
				}
				return m, fetchSessionsCmd(days)
			}
		case "s", "S":
			if !m.inboxOnly {
				m.sessionsView = !m.sessionsView
				if m.sessionsView && !m.sessionsReady {
					return m, fetchSessionsCmd(30)
				}
			}
		case "n", "N":
			if !m.inboxOnly && !m.sessionsView {
				m.addingTodo = true
				m.todoInput.Focus()
				return m, textinput.Blink
			}
		case "left", "h":
			if m.sessionsView {
				if m.sessCol > 0 {
					m.sessCol--
					m.clampSessionSel()
				}
			} else if m.selCol > 0 {
				m.selCol--
				m.clampSelection()
			}
		case "right", "l", "tab":
			if m.sessionsView {
				buckets := m.sessionBuckets()
				m.sessCol = (m.sessCol + 1) % len(buckets)
				m.clampSessionSel()
			} else {
				cols := m.visibleCols()
				m.selCol = (m.selCol + 1) % len(cols)
				m.clampSelection()
			}
		case "down", "j":
			if m.sessionsView {
				m.sessRow++
				m.clampSessionSel()
			} else {
				m.selRow++
				m.clampSelection()
			}
		case "up", "k":
			if m.sessionsView {
				if m.sessRow > 0 {
					m.sessRow--
					m.clampSessionSel()
				}
			} else if m.selRow > 0 {
				m.selRow--
				m.clampSelection()
			}
		case "enter":
			if m.sessionsView {
				if s := m.selectedSession(); s != nil {
					return m, openSessionInRexCmd(*s)
				}
				return m, nil
			}
			if c := m.selectedCard(); c != nil {
				if c.Col == "todo" {
					return m, runBoardCmd("start", c.ID)
				}
				return m, runBoardCmd("focus", c.ID)
			}
		case "z":
			if c := m.selectedCard(); c != nil {
				return m, runBoardCmd("sleep", c.ID)
			}
		case "d":
			if c := m.selectedCard(); c != nil {
				return m, runBoardCmd("move", c.ID, "done")
			}
		case "b":
			if c := m.selectedCard(); c != nil {
				return m, runBoardCmd("move", c.ID, "blocked")
			}
		case "i":
			if c := m.selectedCard(); c != nil {
				return m, runBoardCmd("move", c.ID, "inbox")
			}
		}
	}
	return m, nil
}

func prioBadge(p string, bg lipgloss.Color) string {
	fg := colMuted
	switch p {
	case "P0":
		fg = colRed
	case "P1":
		fg = colOrange
	case "P2":
		fg = colBlue
	}
	return lipgloss.NewStyle().Bold(true).Foreground(fg).Background(bg).Render(p)
}

func (m model) renderHeader() string {
	activeN := len(m.cardsInCol("active"))
	wipColor := colGreen
	if activeN >= wipCap {
		wipColor = colOrange
	}
	title := "CORRAL BOARD"
	if m.inboxOnly {
		title = "INBOX (ON ME)"
	} else if m.sessionsView {
		title = "SESSIONS MAP (LAZY <=30d)"
	}
	left := lipgloss.NewStyle().Bold(true).Background(colTopbar).Foreground(colBrown).Render(" " + title)
	wip := lipgloss.NewStyle().Bold(true).Background(colTopbar).Foreground(wipColor).Render(fmt.Sprintf("ACTIVE %d/%d", activeN, wipCap))

	var right string
	if m.inboxOnly {
		right = lipgloss.NewStyle().Background(colTopbar).Foreground(colText).Render("[Enter] Focus  [d] Done  [Esc] Close ")
	} else {
		moreLbl := "More [M]"
		if m.showMore {
			moreLbl = "Less [M]"
		}
		mapLbl := "Sessions [S]"
		if m.sessionsView {
			mapLbl = "← Board [S]"
		}
		sp := lipgloss.NewStyle().Background(colTopbar).Foreground(colBrown)
		right = sp.Render("+Todo [N]  ") + wip + sp.Render(fmt.Sprintf("  %s  %s ", moreLbl, mapLbl))
	}

	gap := max(1, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	bar := left + lipgloss.NewStyle().Background(colTopbar).Render(strings.Repeat(" ", gap)) + right
	return lipgloss.NewStyle().
		Background(colTopbar).
		Foreground(colBrown).
		Width(m.width).
		MaxWidth(m.width).
		MaxHeight(1).
		Render(bar)
}

func (m model) renderCard(c Card, innerLaneW int, selected bool) string {
	// innerLaneW is the interior width of the lane. Card border takes 2 chars, padding takes 2 chars.
	cardContentW := max(10, innerLaneW-4)
	borderCol := colBorder
	bg := colCard
	if selected {
		borderCol = colGold
		bg = colSelected
	}
	sp := lipgloss.NewStyle().Background(bg)
	stateChip := lipgloss.NewStyle().Background(bg).Foreground(colGreen).Bold(true).Render("● live")
	if c.Sleeping {
		stateChip = lipgloss.NewStyle().Background(bg).Foreground(colMuted).Render("zZ 0 RAM")
	}
	age := lipgloss.NewStyle().Background(bg).Foreground(colMuted).Render(ageStr(c.UpdatedAt))
	top := sp.Width(cardContentW).Render(prioBadge(c.Priority, bg) + sp.Render(" ") + stateChip + sp.Render("  ") + age)

	title := lipgloss.NewStyle().Background(bg).Bold(true).Foreground(colStrong).Width(cardContentW).Render(c.Title)

	metaParts := []string{}
	if c.Repo != "" {
		metaParts = append(metaParts, c.Repo)
	}
	if c.Branch != "" {
		metaParts = append(metaParts, c.Branch)
	}
	meta := lipgloss.NewStyle().Background(bg).Foreground(colText).Width(cardContentW).Render(strings.Join(metaParts, " · "))

	lines := []string{top, title, meta}
	if c.WaitingOn != "" {
		lines = append(lines, lipgloss.NewStyle().Background(bg).Foreground(colOrange).Width(cardContentW).Render("wait: "+c.WaitingOn))
	}
	body := strings.Join(lines, "\n")

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderCol).
		BorderBackground(colElev).
		Background(bg).
		Foreground(colStrong).
		Width(innerLaneW - 2).
		Padding(0, 1).
		Render(body)
}

func (m model) renderBoardView() string {
	cols := m.visibleCols()
	n := len(cols)
	// Leave (n-1) 1-char gutters between columns; each column's border adds +2 to Lipgloss Width/Height.
	gutters := n - 1
	outerColW := max(14, (m.width-gutters)/n)
	innerColW := max(12, outerColW-2)
	outerLaneH := max(8, m.height-2)
	if m.addingTodo {
		outerLaneH = max(6, m.height-5)
	}
	innerLaneH := max(6, outerLaneH-2)

	var renderedCols []string
	for ci, cname := range cols {
		list := m.cardsInCol(cname)
		label := strings.ToUpper(cname)
		if cname == "inbox" {
			label = "INBOX (ON ME)"
		} else if cname == "blocked" {
			label = "BLOCKED (OTHERS)"
		} else if cname == "active" {
			label = fmt.Sprintf("ACTIVE (%d/%d)", len(list), wipCap)
		} else {
			label = fmt.Sprintf("%s (%d)", label, len(list))
		}

		headStyle := lipgloss.NewStyle().Bold(true).Foreground(colBrown).Padding(0, 1).MaxWidth(innerColW)
		if ci == m.selCol {
			headStyle = headStyle.Foreground(colGold).Underline(true)
		}
		var parts []string
		parts = append(parts, headStyle.Render(label))
		if len(list) == 0 {
			parts = append(parts, lipgloss.NewStyle().Foreground(colMuted).Padding(1, 1).Render("(empty)"))
		} else {
			maxCards := max(1, (innerLaneH-2)/6)
			for ri, c := range list {
				if ri >= maxCards {
					parts = append(parts, lipgloss.NewStyle().Foreground(colMuted).Padding(0, 1).Render(fmt.Sprintf("+%d more...", len(list)-ri)))
					break
				}
				parts = append(parts, m.renderCard(c, innerColW, ci == m.selCol && ri == m.selRow))
			}
		}

		lane := lipgloss.NewStyle().
			Background(colElev).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colBorder).
			Width(innerColW).
			Height(innerLaneH).
			MaxHeight(outerLaneH).
			Render(strings.Join(parts, "\n"))
		if ci > 0 {
			renderedCols = append(renderedCols, lipgloss.NewStyle().Background(colBg).Width(1).Height(outerLaneH).Render(" "))
		}
		renderedCols = append(renderedCols, lane)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, renderedCols...)
}

func (m model) renderSessionsView() string {
	if !m.sessionsReady {
		return lipgloss.NewStyle().Foreground(colText).Padding(2, 2).Render("Loading Pi sessions...")
	}
	buckets := m.sessionBuckets()
	bucketLabels := map[string]string{
		"today": "Today (<24h)",
		"1-3d":  "1–3 Days",
		"4-7d":  "4–7 Days",
		"8-30d": "8–30 Days",
		"1m+":   "1 Month+",
	}
	byRepo := map[string]map[string][]SessionItem{}
	var repos []string
	for _, s := range m.sessions {
		if _, ok := byRepo[s.Repo]; !ok {
			byRepo[s.Repo] = map[string][]SessionItem{}
			repos = append(repos, s.Repo)
		}
		byRepo[s.Repo][s.Bucket] = append(byRepo[s.Repo][s.Bucket], s)
	}
	sort.Strings(repos)
	if len(repos) == 0 {
		return lipgloss.NewStyle().Foreground(colMuted).Padding(2, 2).Render("No Pi sessions found in last 30 days (press [O] to load 1m+).")
	}

	sel := m.selectedSession()
	repoW := 14
	gutters := len(buckets)
	outerCellW := max(14, (m.width-repoW-gutters)/len(buckets))
	innerCellW := max(12, outerCellW-2)

	hdrCells := []string{lipgloss.NewStyle().Bold(true).Background(colTopbar).Foreground(colBrown).Width(repoW).Padding(0, 1).Render("REPO")}
	for bi, b := range buckets {
		st := lipgloss.NewStyle().Bold(true).Background(colTopbar).Foreground(colBrown).Width(outerCellW).Padding(0, 1)
		if bi == m.sessCol {
			st = st.Foreground(colGold).Underline(true)
		}
		hdrCells = append(hdrCells, " ", st.Render(bucketLabels[b]))
	}
	rows := []string{lipgloss.JoinHorizontal(lipgloss.Top, hdrCells...)}

	maxRepos := max(1, (m.height-5)/5)
	for ri, r := range repos {
		if ri >= maxRepos {
			rows = append(rows, lipgloss.NewStyle().Foreground(colMuted).Padding(0, 1).Render(fmt.Sprintf("+%d more repos...", len(repos)-ri)))
			break
		}
		rLbl := r
		if len(rLbl) > repoW-2 {
			rLbl = rLbl[:repoW-3] + "…"
		}
		cells := []string{lipgloss.NewStyle().Bold(true).Background(colElev).Foreground(colBrown).Width(repoW).Padding(0, 1).Render(rLbl)}
		for bi, b := range buckets {
			items := byRepo[r][b]
			var lines []string
			for i, it := range items {
				if i >= 3 {
					lines = append(lines, lipgloss.NewStyle().Background(colCard).Foreground(colMuted).Render(fmt.Sprintf("+%d more", len(items)-i)))
					break
				}
				t := it.Title
				if len(t) > innerCellW-4 {
					t = t[:innerCellW-5] + "…"
				}
				isSel := sel != nil && sel.ID == it.ID && bi == m.sessCol
				if isSel {
					lines = append(lines, lipgloss.NewStyle().Background(colSelected).Foreground(colStrong).Bold(true).Width(innerCellW-2).Render("▸ "+t))
				} else {
					lines = append(lines, lipgloss.NewStyle().Background(colCard).Foreground(colStrong).Width(innerCellW-2).Render("• "+t))
				}
			}
			if len(lines) == 0 {
				lines = append(lines, lipgloss.NewStyle().Background(colCard).Foreground(colMuted).Render("—"))
			}
			borderC := colBorder
			if bi == m.sessCol {
				borderC = colGold
			}
			cells = append(cells, " ", lipgloss.NewStyle().
				Background(colCard).
				Border(lipgloss.RoundedBorder()).
				BorderForeground(borderC).
				BorderBackground(colBg).
				Width(innerCellW).
				Padding(0, 1).
				Render(strings.Join(lines, "\n")))
		}
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, cells...))
	}
	return lipgloss.NewStyle().Height(max(6, m.height-2)).MaxHeight(max(6, m.height-2)).Render(strings.Join(rows, "\n"))
}

func (m model) View() string {
	var parts []string
	parts = append(parts, m.renderHeader())

	if m.addingTodo {
		box := lipgloss.NewStyle().
			Background(colCard).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colGold).
			Padding(0, 1).
			Render("New Todo: " + m.todoInput.View())
		parts = append(parts, box)
	}

	if m.sessionsView {
		parts = append(parts, m.renderSessionsView())
	} else {
		parts = append(parts, m.renderBoardView())
	}

	foot := " h/j/k/l · [Enter] Focus/Start · [z] Sleep · [i] Inbox · [b] Blocked · [d] Done · [q] Quit"
	if m.sessionsView {
		foot = " h/l column · j/k session · [Enter] Resume in Rex Window · [O] Toggle 1m+ · [S] ← Board · [q] Quit"
	}
	if m.status != "" {
		foot = " " + m.status + "  | " + foot
	}
	parts = append(parts, lipgloss.NewStyle().Background(colElev).Foreground(colText).Width(m.width).MaxWidth(m.width).MaxHeight(1).Render(foot))

	return lipgloss.NewStyle().Background(colBg).Foreground(colText).Width(m.width).Height(m.height).MaxHeight(m.height).Render(strings.Join(parts, "\n"))
}

func main() {
	inboxOnly := flag.Bool("inbox", false, "Render only the Inbox (On Me) column (for Rex floating layer)")
	flag.Parse()

	p := tea.NewProgram(initialModel(*inboxOnly), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "board-tui: %v\n", err)
		os.Exit(1)
	}
}
