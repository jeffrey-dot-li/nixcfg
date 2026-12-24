package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"board-tui/internal/board"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func thread(id, state string) board.ThreadView {
	return board.ThreadView{
		Thread: board.Thread{Session: "s" + id, Title: "Thread " + id + " with a rather long title 日本語"}, State: state,
		Children: []board.Child{{Name: "one", State: board.Working}, {Name: "two"}},
	}
}

func item(id, col, state string, threads int) board.Item {
	it := board.Item{Kind: "card", Column: col}
	it.Card = board.Card{
		ID: id, Col: col, Title: "A fairly long title about 日本語 and things " + id, Priority: "P1", Repo: "ARRIS",
		Note: "Why this matters.\nDec 1: decided something that takes more than one line to write down properly", WaitingOn: "someone",
		URLs: []string{"https://github.com/o/tax/pull/7329", "https://example.com/a/very/long/path/that/does/not/fit"},
	}
	for i := range threads {
		it.Threads = append(it.Threads, thread(fmt.Sprintf("%s-%d", id, i), state))
	}
	if state == board.Asking && threads > 0 {
		it.Needs = &it.Threads[0]
		it.Needs.Msg = "Which database should I use for this, the old one or the new one?"
	}
	return it
}

func filled() model {
	m := newModel(false)
	m.loaded = true
	m.board.OneOffs = map[string]bool{"sL0": true}
	for i := range 12 {
		m.board.Items = append(m.board.Items, item(fmt.Sprint(i), board.Columns[i%5], board.Asking, i%6))
		m.board.Items = append(m.board.Items, item(fmt.Sprint(100+i), "active", board.Working, 1))
		m.board.Loose = append(m.board.Loose, thread(fmt.Sprintf("L%d", i), board.Done))
		m.sessions = append(m.sessions, board.Session{ID: fmt.Sprint(i), Repo: fmt.Sprintf("repository-%d", i%6), Title: "Session " + fmt.Sprint(i), LastUsed: time.Now().Add(-time.Duration(i*i) * 6 * time.Hour)})
	}
	rev := item("rev", "inbox", board.Idle, 1)
	rev.Threads[0].Review = &board.Review{Target: "feat/a-long-branch-name", Note: "Look at how the 日本語 text is cut, and at the locking"}
	rev.Needs = &rev.Threads[0]
	m.board.Items = append(m.board.Items, rev)
	one := item("one", "inbox", board.Asking, 1)
	one.Kind = "one-off"
	m.board.Items = append(m.board.Items, one)
	m.settle(false)
	m.settleSessions(false)
	return m
}

func press(m model, keys ...string) model {
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case " ":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
		}
		next, _ := m.Update(msg)
		m = next.(model)
	}
	return m
}

// Every screen must fill the terminal exactly: one extra cell wraps a row and
// pushes the header off the top.
func TestScreensFitExactly(t *testing.T) {
	screens := map[string]func(model) model{
		"board":    func(m model) model { return m },
		"more":     func(m model) model { return press(m, "m", "l", "l", "l", "l") },
		"details":  func(m model) model { return press(m, " ") },
		"help":     func(m model) model { return press(m, "?") },
		"input":    func(m model) model { return press(m, "n", "some text") },
		"message":  func(m model) model { m.say(strings.Repeat("a long message ", 20), true); return m },
		"sessions": func(m model) model { m.view = viewSessions; return press(m, "j", "l", "l") },
		"filter":   func(m model) model { m.view = viewSessions; return press(m, "/", "nothing like it") },
		"places": func(m model) model {
			m.view, m.places = viewPlaces, []place{{"/a/b", true}, {"/c", false}}
			return m
		},
		"one-off": func(m model) model {
			m.view, m.places, m.question = viewPlaces, []place{{"/a/b", true}}, "Why is it slow?"
			return m
		},
		"card":       func(m model) model { m.view, m.card = viewCard, "5"; return press(m, "j", "j") },
		"empty card": func(m model) model { m.view, m.card = viewCard, "0"; return m },
		"loose":      func(m model) model { return press(m, "u", "j", "j", " ") },
		"pick":       func(m model) model { return press(m, "u", "a", "thing") },
		"empty":      func(m model) model { m.board, m.sessions = board.Board{}, nil; m.settle(false); return m },
		"inbox":      func(m model) model { m.inboxOnly = true; m.settle(false); return m },
	}
	for name, open := range screens {
		for _, size := range [][2]int{{30, 10}, {52, 14}, {75, 26}, {80, 24}, {110, 32}, {211, 60}} {
			m := filled()
			m.width, m.height = size[0], size[1]
			rows := strings.Split(open(m).View(), "\n")
			if len(rows) != size[1] {
				t.Errorf("%s at %v: %d rows", name, size, len(rows))
			}
			for y, r := range rows {
				if w := ansi.StringWidth(r); w != size[0] {
					t.Errorf("%s at %v: row %d is %d cells: %q", name, size, y, w, ansi.Strip(r))
					break
				}
			}
		}
	}
}

func TestSelectedSessionIsAlwaysVisible(t *testing.T) {
	m := filled()
	m.view, m.width, m.height = viewSessions, 80, 10
	seen := map[string]bool{}
	for range m.sessions {
		screen := ansi.Strip(m.View())
		marked := ""
		for _, r := range strings.Split(screen, "\n") {
			if strings.HasPrefix(r, "▸ ") {
				marked = r
			}
		}
		if want := m.shownSessions()[m.sess].Title; !strings.Contains(marked, want) {
			t.Fatalf("selected %q is not visible:\n%s", want, screen)
		}
		seen[m.sessID] = true
		m = press(m, "j")
	}
	if len(seen) != len(m.sessions) {
		t.Errorf("j reached %d of %d sessions", len(seen), len(m.sessions))
	}
}

func TestSelectedCardIsAlwaysVisible(t *testing.T) {
	m := filled()
	m.width, m.height = 80, 16
	for range m.inColumn("active") {
		it, _ := m.selected()
		found := false
		_, zones := m.draw()
		for _, z := range zones {
			found = found || (z.key == "" && z.col == m.col && z.row == m.row)
		}
		if !found {
			t.Fatalf("card %s is selected but not drawn", it.ID)
		}
		m = press(m, "j")
	}
}

func TestClicksHitWhatIsDrawn(t *testing.T) {
	m := filled()
	m.width, m.height = 110, 40
	_, zones := m.draw()
	click := func(z zone) model {
		next, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: z.x0, Y: z.y1 - 1})
		return next.(model)
	}
	rows := strings.Split(ansi.Strip(m.View()), "\n")
	for _, z := range zones {
		if z.key != "" {
			// The header is ASCII, so cells and bytes are the same.
			if text := rows[z.y0][z.x0:z.x1]; !strings.HasSuffix(strings.TrimSpace(text), z.key) {
				t.Errorf("the zone of %q covers %q", z.key, text)
			}
			continue
		}
		if z.col == m.col && z.row == m.row {
			continue // Would open it.
		}
		if got := click(z); got.col != z.col || got.row != z.row {
			t.Errorf("clicking %+v selected %d,%d", z, got.col, got.row)
		}
	}
}

func TestSelectionFollowsItsCard(t *testing.T) {
	m := press(filled(), "j", "j")
	id := m.selID
	b := m.board
	b.Items = append([]board.Item{item("new", "active", board.Working, 1)}, b.Items...)
	next, _ := m.Update(itemsMsg{board: b})
	if got := next.(model).selID; got != id {
		t.Errorf("selection moved from %s to %s when a card was added above it", id, got)
	}
}

func TestEveryRowOfAListIsReachable(t *testing.T) {
	for name, m := range map[string]model{"loose": press(filled(), "u"), "pick": press(filled(), "u", "a")} {
		m.width, m.height = 80, 12
		seen := map[int]bool{}
		for range m.lines() {
			_, zones := m.draw()
			for _, z := range zones {
				if z.key == "" && z.row == m.line {
					seen[m.line] = true
				}
			}
			next, _ := m.press("down")
			m = next.(model)
		}
		if len(seen) != m.lines() {
			t.Errorf("%s: %d of %d rows are shown when selected", name, len(seen), m.lines())
		}
	}
}

func TestEnterOnACard(t *testing.T) {
	for threads, want := range map[int]view{0: viewPlaces, 1: viewBoard, 3: viewCard} {
		m := newModel(false)
		m.board.Items = []board.Item{item("a", "active", board.Done, threads)}
		m.settle(false)
		if got := press(m, "enter").view; got != want {
			t.Errorf("Enter on a card with %d threads opened view %d, want %d", threads, got, want)
		}
	}
}

func TestOneOffsStayOutOfTheSessionList(t *testing.T) {
	m := filled()
	m.board.OneOffs = map[string]bool{"3": true}
	if n := len(m.shownSessions()); n != 11 {
		t.Errorf("%d sessions shown, want 11", n)
	}
	m.filter = "session 3"
	if !slices.ContainsFunc(m.shownSessions(), func(s board.Session) bool { return s.ID == "3" }) {
		t.Error("a search did not find the one-off")
	}
}

func TestShortURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/cohere-ai/tax/pull/7329/changes#diff": "PR tax#7329",
		"https://example.com/x":                                   "example.com/x",
	} {
		if got := shortURL(in); got != want {
			t.Errorf("shortURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKeysThatArriveTogether(t *testing.T) {
	if a, b := press(filled(), "jjj"), press(filled(), "j", "j", "j"); a.selID != b.selID || a.row != 3 {
		t.Errorf("jjj selected row %d, want 3", a.row)
	}
}

func TestForcingNeedsTheSameKeyAgain(t *testing.T) {
	m := press(filled(), "z")
	ran := false
	next, _ := m.Update(doneMsg{err: board.ErrWorking, retry: func() tea.Msg { ran = true; return nil }})
	m = next.(model)
	if other := press(m, "j"); other.retry != nil {
		t.Error("another key did not cancel the confirmation")
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("z")})
	if cmd == nil {
		t.Fatal("pressing the key again did nothing")
	}
	if cmd(); !ran {
		t.Error("pressing the key again did not force the action")
	}
}

// A review checks out a branch, so only v on a request opens one.
func TestOnlyVOpensAReview(t *testing.T) {
	open := func(review *board.Review, key string) string {
		m := newModel(false)
		m.loaded, m.width, m.height = true, 120, 40
		it := item("rev", "inbox", board.Done, 1)
		it.Threads[0].Review = review
		it.Needs = &it.Threads[0]
		m.board.Items = []board.Item{it}
		m.settle(false)
		return press(m, "tab", key).message
	}
	asked := &board.Review{Target: "feat"}
	if got := open(asked, "enter"); strings.Contains(got, "review") {
		t.Errorf("Enter on a request: %q", got)
	}
	if got := open(asked, "v"); !strings.Contains(got, "Opening the review of feat") {
		t.Errorf("v on a request: %q", got)
	}
	if got := open(nil, "v"); !strings.Contains(got, "not asked for a review") {
		t.Errorf("v without a request: %q", got)
	}
}
