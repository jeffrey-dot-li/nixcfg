package board

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Item is a card as shown: the stored card joined with what its Pi is doing.
// A running Pi without a card is an item too, with Untracked set, so nothing
// that runs is missing from the board.
type Item struct {
	Card
	Untracked bool `json:"untracked,omitempty"`
	// Column is where the item is shown. It is the card's own column unless the
	// agent needs you, which shows it in the Inbox.
	Column string `json:"column"`
	// State is Pi's: working, blocked (asks you something), done, error or idle;
	// asleep when the thread has no process; "" when it was never started.
	State    string    `json:"state"`
	Msg      string    `json:"msg,omitempty"`
	Since    time.Time `json:"since,omitzero"`
	Pi       *LivePi   `json:"pi,omitempty"`
	Children []Child   `json:"children,omitempty"`
	// starting is the Rex session of the card's block while Pi is not up in it yet.
	starting string
}

const untrackedPrefix = "pi-"

func needsYou(state string) bool {
	return state == "blocked" || state == "done" || state == "error"
}

// Items joins the board with the live state. title names a session without a card.
func Items(f *File, live Live, title func(LivePi) string) []Item {
	used := map[string]bool{}
	find := func(c Card) *LivePi {
		for i := range live.Pis {
			p := &live.Pis[i]
			id := p.SessionID()
			if (id != "" && id == c.SessionID) || (id == "" && c.RexBlock != "" && p.Block == c.RexBlock) {
				used[p.Block] = true
				return p
			}
		}
		return nil
	}
	fill := func(it *Item, p *LivePi, acked time.Time) {
		it.Column = it.Col
		it.Children = live.Children[it.SessionID]
		if p == nil {
			return
		}
		it.Pi, it.State, it.Msg, it.Since = p, p.State, p.Msg, p.Since
		if it.State != "blocked" && it.State != "error" {
			it.Msg = "" // Otherwise it is only the session name.
		}
		if needsYou(p.State) && p.Since.After(acked) {
			it.Column = "inbox"
		}
	}

	var items []Item
	for _, c := range f.Cards {
		it := Item{Card: c}
		p := find(c)
		fill(&it, p, c.AckedAt)
		if p == nil {
			switch {
			case live.Open[c.RexBlock] != "":
				it.State, it.starting = "idle", live.Open[c.RexBlock]
			case c.SessionID != "":
				it.State = "asleep"
			}
		}
		items = append(items, it)
	}
	for i := range live.Pis {
		p := &live.Pis[i]
		id := p.SessionID()
		if used[p.Block] || id == "" || id == live.Librarian || live.ChildIDs[id] {
			continue
		}
		if f.Dismissed[id].After(p.Since) {
			continue // Until it does something new.
		}
		it := Item{Untracked: true, Card: Card{
			ID: untrackedPrefix + id, Title: title(*p), Col: "active",
			Repo: RepoName(p.Dir), Dir: p.Dir, SessionID: id,
		}}
		fill(&it, p, time.Time{})
		items = append(items, it)
	}
	slices.SortStableFunc(items, func(a, b Item) int {
		if c := slices.Index(Columns, a.Column) - slices.Index(Columns, b.Column); c != 0 {
			return c
		}
		// Cards without a priority (untracked) come last.
		if c := strings.Compare(a.Priority+"~", b.Priority+"~"); c != 0 || a.Column != "inbox" {
			return c
		}
		return b.Since.Compare(a.Since)
	})
	return items
}

// Snapshot loads the board and the live state. A Rex error is returned along
// with the items, which then show no running processes.
func Snapshot() ([]Item, error) {
	f, err := Load()
	if err != nil {
		return nil, err
	}
	live, err := LoadLive()
	return Items(f, live, sessionTitle), err
}

var (
	titlesMu sync.Mutex
	titles   = map[string]string{}
)

// sessionTitle names a running Pi by its session name or else its first prompt.
func sessionTitle(p LivePi) string {
	titlesMu.Lock()
	defer titlesMu.Unlock()
	if p.Msg != "" && p.State != "blocked" && p.State != "error" {
		return p.Msg // The session name.
	}
	id := p.SessionID()
	if t := titles[id]; t != "" {
		return t
	}
	t := p.Label
	if path := SessionFile(id); path != "" {
		if t2 := firstTitle(path); t2 != "" {
			t = t2
		}
	}
	titles[id] = t
	return t
}

// ItemByID finds an item by card ID (or prefix) or, for a running Pi without a
// card, by its pi-<session> ID.
func ItemByID(id string) (Item, error) {
	items, err := Snapshot()
	if items == nil && err != nil {
		return Item{}, err
	}
	var found []Item
	for _, it := range items {
		if it.ID == id {
			return it, nil
		}
		if id != "" && strings.HasPrefix(it.ID, id) {
			found = append(found, it)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return Item{}, fmt.Errorf("no card %q", id)
	}
	return Item{}, fmt.Errorf("%q matches more than one card", id)
}
