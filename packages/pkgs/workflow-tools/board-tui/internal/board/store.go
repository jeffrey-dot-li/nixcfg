// Package board is the shared core of the `board` CLI and `board-tui`: the card
// store, live Pi state read from Rex, the session index, and the actions on them.
package board

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

var (
	Columns    = []string{"todo", "active", "inbox", "blocked", "done"}
	Priorities = []string{"P0", "P1", "P2", "P3"}
)

// Card is something the user wants to keep track of. It links to any number of
// threads (Pi sessions) and URLs. Nothing here says whether a Pi is running:
// that is read from Rex each time (see Item).
type Card struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Priority  string   `json:"priority"`
	Col       string   `json:"col"`
	Note      string   `json:"note,omitempty"`
	Repo      string   `json:"repo,omitempty"`
	WaitingOn string   `json:"waiting_on,omitempty"`
	Threads   []Thread `json:"threads,omitempty"`
	URLs      []string `json:"urls,omitempty"`
	// AckedAt hides marks older than it, such as "finished".
	AckedAt   time.Time `json:"acked_at,omitzero"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Thread is a Pi session.
type Thread struct {
	Session string `json:"session"`
	Title   string `json:"title,omitempty"`
	Dir     string `json:"dir,omitempty"`
	// Block is the block the board opened for it. It identifies the thread's Pi
	// until Pi reports its session, which it does after the first message.
	Block string `json:"block,omitempty"`
}

// OneOff is a thread started for a single question. It works in the background
// and is on no card; its answer is shown in the Inbox until it is dismissed.
type OneOff struct {
	Thread
	Prompt    string    `json:"prompt"`
	StartedAt time.Time `json:"started_at"`
	// Closed one-offs are kept only so that Sessions can tell them apart.
	Closed bool `json:"closed,omitempty"`
}

type File struct {
	Version int      `json:"version"`
	Cards   []Card   `json:"cards"`
	OneOffs []OneOff `json:"one_offs,omitempty"`
	// Current is the card a thread is working on now, by session: its questions
	// are shown on that card only.
	Current map[string]string `json:"current,omitempty"`
	// Reviews are what threads ask the user to review.
	Reviews []Review `json:"reviews,omitempty"`
}

// StateDir is where the board keeps its files.
func StateDir() string {
	if d := os.Getenv("BOARD_STATE_DIR"); d != "" {
		return d
	}
	return filepath.Join(stateHome(), "board")
}

func stateHome() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return d
	}
	return filepath.Join(home(), ".local", "state")
}

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func boardPath() string { return filepath.Join(StateDir(), "board.json") }

// LibrarianSession is the Librarian's Pi session file.
func LibrarianSession() string { return filepath.Join(StateDir(), "librarian-session.jsonl") }

// Load reads the board. A missing file is an empty board; an unreadable one is
// an error, so that it is never overwritten by an empty board.
func Load() (*File, error) {
	raw, err := os.ReadFile(boardPath())
	if errors.Is(err, os.ErrNotExist) {
		return &File{Version: version}, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", boardPath(), err)
	}
	if f.Version < version {
		if err := f.upgrade(raw); err != nil {
			return nil, fmt.Errorf("%s: %w", boardPath(), err)
		}
	}
	return &f, nil
}

const version = 2

// upgrade reads a version 1 board, where a card had exactly one thread.
func (f *File) upgrade(raw []byte) error {
	var old struct {
		Cards []struct {
			Session string `json:"pi_session_id"`
			Dir     string `json:"dir"`
			Block   string `json:"rex_block"`
		} `json:"cards"`
	}
	if err := json.Unmarshal(raw, &old); err != nil {
		return err
	}
	for i, c := range old.Cards {
		if c.Session != "" {
			f.Cards[i].Threads = []Thread{{Session: c.Session, Title: f.Cards[i].Title, Dir: c.Dir, Block: c.Block}}
		}
	}
	f.Version = version
	return nil
}

// Mutate changes the board under a lock, so the UI, the CLI and the Librarian
// agent can write at the same time without losing each other's changes.
func Mutate(change func(*File) error) error {
	if err := os.MkdirAll(StateDir(), 0o755); err != nil {
		return err
	}
	lock, err := os.OpenFile(boardPath()+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	f, err := Load()
	if err != nil {
		return err
	}
	if err := change(f); err != nil {
		return err
	}
	return writeJSON(boardPath(), f)
}

func writeJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(raw, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Find returns the card with this ID or unique ID prefix.
func (f *File) Find(id string) (*Card, error) {
	var found *Card
	for i := range f.Cards {
		c := &f.Cards[i]
		if c.ID == id {
			return c, nil
		}
		if id != "" && strings.HasPrefix(c.ID, id) {
			if found != nil {
				return nil, fmt.Errorf("%q matches more than one card", id)
			}
			found = c
		}
	}
	if found == nil {
		return nil, fmt.Errorf("no card %q", id)
	}
	return found, nil
}

func checkCol(col string) error {
	if !slices.Contains(Columns, col) {
		return fmt.Errorf("unknown column %q (want %s)", col, strings.Join(Columns, ", "))
	}
	return nil
}

func checkPriority(p string) error {
	if !slices.Contains(Priorities, p) {
		return fmt.Errorf("unknown priority %q (want %s)", p, strings.Join(Priorities, ", "))
	}
	return nil
}

// Add puts a new card on the board and returns it.
func Add(c Card) (Card, error) {
	c.Title = strings.TrimSpace(c.Title)
	if c.Title == "" {
		return c, errors.New("a card needs a title")
	}
	if c.Priority == "" {
		c.Priority = "P1"
	}
	if c.Col == "" {
		c.Col = "todo"
	}
	if err := errors.Join(checkCol(c.Col), checkPriority(c.Priority)); err != nil {
		return c, err
	}
	now := time.Now()
	c.ID, c.CreatedAt, c.UpdatedAt, c.AckedAt = newID(), now, now, now
	threads := c.Threads
	c.Threads = nil
	err := Mutate(func(f *File) error {
		f.Cards = append(f.Cards, c)
		added := &f.Cards[len(f.Cards)-1]
		for _, t := range threads {
			f.link(added, t, false)
		}
		c = *added
		return nil
	})
	return c, err
}

// link adds a thread to a card. That becomes the thread's current card if asked,
// or if it has none: a card made on the side does not take over its questions.
func (f *File) link(c *Card, t Thread, current bool) {
	if was := f.currentCard(t.Session); current || was == "" {
		f.setCurrent(t.Session, c.ID)
	} else {
		f.setCurrent(t.Session, was)
	}
	if i := slices.IndexFunc(c.Threads, func(x Thread) bool { return x.Session == t.Session }); i >= 0 {
		if t.Block != "" {
			c.Threads[i].Block = t.Block
		}
	} else {
		c.Threads = append(c.Threads, t)
	}
	if c.Repo == "" && t.Dir != "" {
		c.Repo = RepoName(t.Dir)
	}
	// A one-off that got a card is an ordinary thread from now on.
	f.OneOffs = slices.DeleteFunc(f.OneOffs, func(o OneOff) bool { return o.Session == t.Session })
}

func (f *File) setCurrent(session, card string) {
	if f.Current == nil {
		f.Current = map[string]string{}
	}
	if r := f.review(session); r != nil && r.Card == "" {
		r.Card = f.currentCard(session) // It was made before requests kept their card.
	}
	f.Current[session] = card
}

// currentCard is the card a thread's questions belong to: the one it was last
// opened from or linked to, or else the first unfinished one it is on.
func (f *File) currentCard(session string) string {
	first := ""
	for _, c := range f.Cards {
		if !slices.ContainsFunc(c.Threads, func(t Thread) bool { return t.Session == session }) {
			continue
		}
		if f.Current[session] == c.ID && c.Col != "done" {
			return c.ID
		}
		if first == "" && c.Col != "done" {
			first = c.ID
		}
	}
	return first
}

// reviewCard is the card a thread's review request belongs to: the one it was
// made for, whatever the thread is opened from later.
func (f *File) reviewCard(r Review) string {
	for _, c := range f.Cards {
		if c.ID == r.Card && c.Col != "done" && slices.ContainsFunc(c.Threads, func(t Thread) bool { return t.Session == r.Session }) {
			return c.ID
		}
	}
	return f.currentCard(r.Session)
}

// Link puts a thread on a card. current makes it the card the thread works on.
func Link(card string, t Thread, current bool) error {
	if t.Session == "" {
		return errors.New("no session to link")
	}
	return Edit(card, func(f *File, c *Card) error { f.link(c, t, current); return nil })
}

// LinkURL puts a URL on a card.
func LinkURL(card, url string) error {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return fmt.Errorf("%q is not a URL", url)
	}
	return Edit(card, func(_ *File, c *Card) error {
		if !slices.Contains(c.URLs, url) {
			c.URLs = append(c.URLs, url)
		}
		return nil
	})
}

// Unlink takes a thread (by session ID or its beginning) or URL off a card.
func Unlink(card, what string) error {
	return Edit(card, func(f *File, c *Card) error {
		n := len(c.Threads) + len(c.URLs)
		c.URLs = slices.DeleteFunc(c.URLs, func(u string) bool { return u == what })
		c.Threads = slices.DeleteFunc(c.Threads, func(t Thread) bool {
			if what == "" || !strings.HasPrefix(t.Session, what) {
				return false
			}
			if f.Current[t.Session] == c.ID {
				delete(f.Current, t.Session)
			}
			return true
		})
		if len(c.Threads)+len(c.URLs) == n {
			return fmt.Errorf("card %s has no link %q", c.ID, what)
		}
		return nil
	})
}

// Move puts a card in a column. That also clears its marks.
func Move(id, col, waitingOn string) error {
	if err := checkCol(col); err != nil {
		return err
	}
	return Edit(id, func(_ *File, c *Card) error {
		c.Col, c.AckedAt = col, time.Now()
		c.WaitingOn = ""
		if col == "blocked" {
			c.WaitingOn = waitingOn
		}
		return nil
	})
}

// SetNote replaces a card's note.
func SetNote(id, note string) error {
	return Edit(id, func(_ *File, c *Card) error { c.Note = strings.TrimSpace(note); return nil })
}

// AppendNote adds a dated line to a card's note, which leaves what others wrote.
func AppendNote(id, text string) error {
	if text = strings.TrimSpace(text); text == "" {
		return errors.New("empty note")
	}
	return Edit(id, func(_ *File, c *Card) error {
		c.Note = strings.TrimSpace(c.Note + "\n" + time.Now().Format("Jan 2") + ": " + text)
		return nil
	})
}

// Edit changes one card.
func Edit(id string, change func(*File, *Card) error) error {
	return Mutate(func(f *File) error {
		c, err := f.Find(id)
		if err != nil {
			return err
		}
		if err := change(f, c); err != nil {
			return err
		}
		c.UpdatedAt = time.Now()
		return nil
	})
}

func SetPriority(id, p string) error {
	p = strings.ToUpper(p)
	if err := checkPriority(p); err != nil {
		return err
	}
	return Edit(id, func(_ *File, c *Card) error { c.Priority = p; return nil })
}

func SetTitle(id, title string) error {
	if title = strings.TrimSpace(title); title == "" {
		return errors.New("a card needs a title")
	}
	return Edit(id, func(_ *File, c *Card) error { c.Title = title; return nil })
}

// Remove takes a card off the board. Its threads are kept.
func Remove(id string) error {
	return Mutate(func(f *File) error {
		c, err := f.Find(id)
		if err != nil {
			return err
		}
		id = c.ID
		f.Cards = slices.DeleteFunc(f.Cards, func(x Card) bool { return x.ID == id })
		for session, card := range f.Current {
			if card == id {
				delete(f.Current, session)
			}
		}
		return nil
	})
}

func newID() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Age is a short duration such as 5m or 3d.
func Age(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := max(0, time.Since(t))
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}
