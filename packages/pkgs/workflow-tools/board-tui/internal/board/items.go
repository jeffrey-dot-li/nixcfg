package board

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// States of a thread. Pi reports the first five; the board adds the others.
const (
	Working = "working"
	Asking  = "blocked" // It waits for an answer.
	Done    = "done"    // It finished a run.
	Failed  = "error"
	Idle    = "idle"
	Asleep  = "asleep"  // It has no process.
	Waiting = "waiting" // It ended its turn until its own tasks or agents finish.
)

// ThreadView is a thread as shown: joined with what its Pi is doing.
type ThreadView struct {
	Thread
	State    string    `json:"state"`
	Msg      string    `json:"msg,omitempty"`
	Since    time.Time `json:"since,omitzero"`
	Pi       *LivePi   `json:"pi,omitempty"`
	Children []Child   `json:"children,omitempty"`
	// Review is what the thread asks the user to review.
	Review *Review `json:"review,omitempty"`
	// WaitingFor names the tasks and agents it waits for.
	WaitingFor []string `json:"waiting_for,omitempty"`
	// Unseen says its last run ended while the user was not looking.
	Unseen bool `json:"unseen,omitempty"`
	// Elsewhere says the thread is working on another card than this one: its
	// questions and results show there.
	Elsewhere bool `json:"elsewhere,omitempty"`
	// starting is the Rex session of the thread's block while Pi is not up in it.
	starting string
}

// Item is what the board shows as one card: a card, a one-off's answer, or a
// thread without a card that needs an answer.
type Item struct {
	Card
	Kind    string       `json:"kind"` // card, one-off or thread
	Column  string       `json:"column"`
	Threads []ThreadView `json:"threads,omitempty"`
	// Needs is the thread that put the item in the Inbox.
	Needs *ThreadView `json:"needs,omitempty"`
	// Finished says a thread finished since the card was last acknowledged.
	Finished bool      `json:"finished,omitempty"`
	Since    time.Time `json:"since,omitzero"`
}

// Board is everything there is to show.
type Board struct {
	Items []Item
	// Loose are the running threads without a card, and one-offs still at work.
	Loose []ThreadView
	// OneOffs are the sessions that were started as one-offs.
	OneOffs map[string]bool
}

const loosePrefix = "pi-"

// WantsReview reports whether what it needs is a review, rather than an answer.
func (v ThreadView) WantsReview() bool { return v.Review != nil && !v.asks() }

// asks reports whether it needs an answer on the card it is shown on.
func (v ThreadView) asks() bool { return needsAnswer(v.State) && !v.Elsewhere }

func needsAnswer(state string) bool { return state == Asking || state == Failed }

// settle tells a thread that only paused from one that finished.
func (v *ThreadView) settle(live Live) {
	if v.State != Done {
		return
	}
	r, known := live.Reports[v.Session]
	v.WaitingFor = r.Waiting
	for _, ch := range v.Children {
		if ch.State == Working {
			v.WaitingFor = append(v.WaitingFor, ch.Name)
		}
	}
	if len(v.WaitingFor) > 0 {
		v.State = Waiting
	}
	v.Unseen = known && !r.SettledAt.IsZero() && !r.Watched
}

// Join puts the stored board and the live state together. title names a running
// Pi by its session.
func Join(f *File, live Live, title func(LivePi) string) Board {
	used := map[string]bool{}
	view := func(t Thread) ThreadView {
		v := ThreadView{Thread: t, State: Asleep, Children: live.Children[t.Session], Review: f.review(t.Session)}
		for i := range live.Pis {
			p := &live.Pis[i]
			id := p.SessionID()
			if (id != "" && id == t.Session) || (id == "" && t.Block != "" && p.Block == t.Block) {
				used[p.Block] = true
				v.Pi, v.State, v.Since = p, p.State, p.Since
				v.settle(live)
				if needsAnswer(p.State) {
					v.Msg = p.Msg // Otherwise it is only the session's name.
				}
				if name := title(*p); name != "" && id != "" {
					v.Title = name // It may have been renamed.
				}
				return v
			}
		}
		if b, ok := live.Open[t.Block]; ok && t.Block != "" {
			v.State, v.starting = Idle, b.RexSession
		}
		return v
	}

	b := Board{OneOffs: map[string]bool{}}
	for _, c := range f.Cards {
		it := Item{Card: c, Kind: "card", Column: c.Col}
		needs := 0
		for _, t := range c.Threads {
			v := view(t)
			if v.Review != nil {
				if on := f.reviewCard(*v.Review); on != "" && on != c.ID {
					v.Review = nil
				}
			}
			if on := f.currentCard(t.Session); on != "" && on != c.ID {
				v.Elsewhere, v.Msg = true, ""
			}
			it.Threads = append(it.Threads, v)
			fresh := !v.Elsewhere && v.Since.After(c.AckedAt)
			rank := 0
			if fresh && v.State == Done {
				it.Finished = true
			}
			if v.Since.After(it.Since) {
				it.Since = v.Since
			}
			switch {
			case fresh && v.asks():
				rank = 3
			case v.Review != nil && c.Col != "done":
				rank = 2
			case fresh && v.State == Done && v.Unseen && c.Col != "done":
				rank = 1
			}
			if rank > needs { // Of several threads: a question before a review before a result.
				needs, it.Needs, it.Column = rank, &v, "inbox"
			}
		}
		b.Items = append(b.Items, it)
	}
	for _, o := range f.OneOffs {
		b.OneOffs[o.Session] = true
		if o.Closed {
			continue
		}
		v := view(o.Thread)
		if v.Review == nil && (v.State == Working || v.State == Waiting || v.State == Idle) {
			b.Loose = append(b.Loose, v)
			continue
		}
		b.Items = append(b.Items, looseItem("one-off", v))
	}
	for i := range live.Pis {
		p := &live.Pis[i]
		id := p.SessionID()
		if used[p.Block] || id == "" || id == live.Librarian || live.ChildIDs[id] {
			continue
		}
		v := view(Thread{Session: id, Title: title(*p), Dir: p.Dir})
		if needsAnswer(v.State) || v.Review != nil {
			b.Items = append(b.Items, looseItem("thread", v))
		} else {
			b.Loose = append(b.Loose, v)
		}
	}
	slices.SortStableFunc(b.Items, func(a, b Item) int {
		if c := slices.Index(Columns, a.Column) - slices.Index(Columns, b.Column); c != 0 {
			return c
		}
		return strings.Compare(a.Priority+"~", b.Priority+"~") // Without one: last.
	})
	slices.SortStableFunc(b.Loose, func(a, b ThreadView) int { return b.Since.Compare(a.Since) })
	return b
}

func looseItem(kind string, v ThreadView) Item {
	return Item{
		Kind: kind, Column: "inbox", Threads: []ThreadView{v}, Needs: &v, Since: v.Since,
		Card: Card{ID: loosePrefix + v.Session, Title: v.Title, Col: "inbox", Repo: RepoName(v.Dir)},
	}
}

// Snapshot loads the board and the live state. A Rex error is returned along
// with the board, which then shows no running threads.
func Snapshot() (Board, error) {
	f, err := Load()
	if err != nil {
		return Board{}, err
	}
	live, err := LoadLive()
	if err != nil {
		err = liveError{err}
	}
	return Join(f, live, sessionTitle), err
}

// liveError means that only the live state is missing.
type liveError struct{ error }

// OnlyLive reports whether the board itself was loaded despite err.
func OnlyLive(err error) bool { _, ok := err.(liveError); return ok }

var (
	titlesMu sync.Mutex
	titles   = map[string]string{}
)

// sessionTitle names a running Pi by its session name or else its first prompt.
func sessionTitle(p LivePi) string {
	titlesMu.Lock()
	defer titlesMu.Unlock()
	if p.Msg != "" && !needsAnswer(p.State) {
		return p.Msg // The session name.
	}
	id := p.SessionID()
	if t := titles[id]; t != "" {
		return t
	}
	t := p.Label
	if path := SessionFile(id); path != "" {
		if first := firstTitle(path); first != "" {
			t = first
		}
	}
	titles[id] = t
	return t
}

// FindThread finds a running or linked thread by the beginning of its session
// ID, with or without the pi- that the board shows.
func (b Board) FindThread(id string) (ThreadView, error) {
	id = strings.TrimPrefix(id, loosePrefix)
	found := map[string]ThreadView{}
	add := func(v ThreadView) {
		if id != "" && strings.HasPrefix(v.Session, id) {
			// On several cards: the view that has its review, or its questions.
			if was, ok := found[v.Session]; ok && (was.Review != nil || (v.Review == nil && v.Elsewhere)) {
				return
			}
			found[v.Session] = v
		}
	}
	for _, it := range b.Items {
		for _, v := range it.Threads {
			add(v)
		}
	}
	for _, v := range b.Loose {
		add(v)
	}
	if len(found) > 1 {
		return ThreadView{}, fmt.Errorf("%q matches more than one thread", id)
	}
	for _, v := range found {
		return v, nil
	}
	return ThreadView{}, fmt.Errorf("no thread %q", id)
}

// FindItem finds an item by its ID or the beginning of it.
func (b Board) FindItem(id string) (Item, error) {
	var found []Item
	for _, it := range b.Items {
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
