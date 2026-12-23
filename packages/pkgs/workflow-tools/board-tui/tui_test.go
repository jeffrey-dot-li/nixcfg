package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"board-tui/internal/board"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func item(id, col, state string) board.Item {
	it := board.Item{Column: col, State: state}
	it.Card = board.Card{ID: id, Col: col, Title: "A fairly long title about 日本語 and things " + id, Priority: "P1", Repo: "ARRIS", Branch: "feat/some-long-branch", SessionID: "s" + id}
	it.Msg = "Which database should I use for this, the old one or the new one?"
	it.Children = []board.Child{{Name: "one", State: "working"}, {Name: "two"}, {Name: "three"}, {Name: "four"}, {Name: "five"}}
	return it
}

func filled() model {
	m := newModel(false)
	m.loaded = true
	for i := range 12 {
		m.items = append(m.items, item(fmt.Sprint(i), board.Columns[i%5], "blocked"))
		m.items = append(m.items, item(fmt.Sprint(100+i), "active", "working"))
		m.sessions = append(m.sessions, board.Session{ID: fmt.Sprint(i), Repo: fmt.Sprintf("repository-%d", i%6), Title: "Session " + fmt.Sprint(i), LastUsed: time.Now().Add(-time.Duration(i*i) * 6 * time.Hour)})
	}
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
		"empty": func(m model) model { m.items, m.sessions = nil, nil; m.settle(false); return m },
		"inbox": func(m model) model { m.inboxOnly = true; m.settle(false); return m },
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
	items := append([]board.Item{item("new", "active", "working")}, m.items...)
	next, _ := m.Update(itemsMsg{items: items})
	if got := next.(model).selID; got != id {
		t.Errorf("selection moved from %s to %s when a card was added above it", id, got)
	}
}

func TestKeysThatArriveTogether(t *testing.T) {
	if a, b := press(filled(), "jjj"), press(filled(), "j", "j", "j"); a.selID != b.selID || a.row != 3 {
		t.Errorf("jjj selected row %d, want 3", a.row)
	}
}

func TestLimitNeedsTheSameKeyAgain(t *testing.T) {
	m := press(filled(), "l", "a")
	ran := false
	next, _ := m.Update(doneMsg{err: board.ErrWIP, retry: func() tea.Msg { ran = true; return nil }})
	m = next.(model)
	if other := press(m, "j"); other.retry != nil {
		t.Error("another key did not cancel the confirmation")
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if cmd == nil {
		t.Fatal("pressing the key again did nothing")
	}
	if cmd(); !ran {
		t.Error("pressing the key again did not force the action")
	}
}
