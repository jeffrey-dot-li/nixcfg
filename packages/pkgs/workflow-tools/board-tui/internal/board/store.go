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

// WIPCap is how many cards may be in the active column.
const WIPCap = 3

var (
	Columns    = []string{"todo", "active", "inbox", "blocked", "done"}
	Priorities = []string{"P0", "P1", "P2", "P3"}
)

// Card is one piece of work. It says nothing about whether Pi is running: that
// is read from Rex each time (see Item).
type Card struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Priority  string `json:"priority"`
	Col       string `json:"col"`
	Repo      string `json:"repo,omitempty"`
	Branch    string `json:"branch,omitempty"`
	Dir       string `json:"dir,omitempty"`
	WaitingOn string `json:"waiting_on,omitempty"`
	// SessionID is the card's Pi session. It is chosen when the card starts, so
	// the thread can be reopened after its process is stopped.
	SessionID string `json:"pi_session_id,omitempty"`
	// RexBlock is the block the board opened for the card. It identifies the
	// card's Pi until Pi reports its session, which it does after the first message.
	RexBlock string `json:"rex_block,omitempty"`
	// AckedAt hides attention older than it: an agent that finished before the
	// card was moved or dismissed no longer pulls the card into the Inbox.
	AckedAt   time.Time `json:"acked_at,omitzero"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type File struct {
	Version int    `json:"version"`
	Cards   []Card `json:"cards"`
	// Dismissed hides running sessions that have no card until their state
	// changes after this time.
	Dismissed map[string]time.Time `json:"dismissed,omitempty"`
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
		return &File{Version: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", boardPath(), err)
	}
	return &f, nil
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

// ErrWIP is returned when a move would exceed the WIP cap.
var ErrWIP = fmt.Errorf("%d cards are already active", WIPCap)

func (f *File) checkWIP(except string) error {
	n := 0
	for _, c := range f.Cards {
		if c.Col == "active" && c.ID != except {
			n++
		}
	}
	if n >= WIPCap {
		return ErrWIP
	}
	return nil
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
func Add(c Card, force bool) (Card, error) {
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
	if c.Dir != "" {
		abs, err := filepath.Abs(c.Dir)
		if err != nil {
			return c, err
		}
		c.Dir = abs
		if c.Repo == "" {
			c.Repo = RepoName(abs)
		}
	}
	now := time.Now()
	c.ID, c.CreatedAt, c.UpdatedAt, c.AckedAt = newID(), now, now, now
	return c, Mutate(func(f *File) error {
		if c.SessionID != "" {
			for _, x := range f.Cards {
				if x.SessionID == c.SessionID {
					return fmt.Errorf("that session is already on the board: [%s] %s", x.ID, x.Title)
				}
			}
		}
		if c.Col == "active" && !force {
			if err := f.checkWIP(""); err != nil {
				return err
			}
		}
		f.Cards = append(f.Cards, c)
		return nil
	})
}

// Move puts a card in a column. Moving a card also acknowledges it.
func Move(id, col, waitingOn string, force bool) error {
	if err := checkCol(col); err != nil {
		return err
	}
	return Edit(id, func(f *File, c *Card) error {
		if col == "active" && c.Col != "active" && !force {
			if err := f.checkWIP(c.ID); err != nil {
				return err
			}
		}
		c.Col, c.AckedAt = col, time.Now()
		c.WaitingOn = ""
		if col == "blocked" {
			c.WaitingOn = waitingOn
		}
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

// Remove takes a card off the board. Its Pi session and files are kept.
func Remove(id string) error {
	return Mutate(func(f *File) error {
		c, err := f.Find(id)
		if err != nil {
			return err
		}
		id = c.ID
		f.Cards = slices.DeleteFunc(f.Cards, func(x Card) bool { return x.ID == id })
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
