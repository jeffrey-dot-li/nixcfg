package board

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

//go:embed live.lua
var liveLua string

// LivePi is a Pi process in a Rex block.
type LivePi struct {
	Block      string    `json:"block_id"`
	Window     string    `json:"window_id"`
	Label      string    `json:"window_label"`
	RexSession string    `json:"rex_session_id"`
	State      string    `json:"state"`
	Msg        string    `json:"msg"`
	Since      time.Time `json:"since"`
	PID        int       `json:"pid"`
	Command    []string  `json:"command"`
	Dir        string    `json:"cwd"`
}

// SessionID is the Pi session the process has open, or "" before its first message.
func (l LivePi) SessionID() string {
	for i, a := range l.Command {
		if a == "--session" && i+1 < len(l.Command) {
			// Pi names a session outside its usual place, such as the
			// Librarian's, by its file.
			if s := l.Command[i+1]; strings.HasSuffix(s, ".jsonl") {
				return sessionIDIn(s)
			} else {
				return s
			}
		}
	}
	return ""
}

// Child is a child agent of a running Pi.
type Child struct {
	Name      string `json:"name"`
	State     string `json:"state"`
	SessionID string `json:"session_id"`
	Window    string `json:"window_id,omitempty"`
}

// OpenBlock says where a terminal block is.
type OpenBlock struct {
	Block      string `json:"block_id"`
	RexSession string `json:"rex_session_id"`
	Window     string `json:"window_id"`
	Label      string `json:"label"`
}

// Live is a snapshot of what runs right now.
type Live struct {
	Pis       []LivePi
	Open      map[string]OpenBlock // Every open terminal block.
	Children  map[string][]Child   // By parent session ID.
	Reports   map[string]Report    // By session ID.
	ChildIDs  map[string]bool
	Librarian string // Its session ID.
	// LibrarianPi is where it runs, if it does.
	LibrarianPi *LivePi
}

func rex(timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rex", args...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if msg := strings.TrimSpace(string(exit.Stderr)); msg != "" {
			first, _, _ := strings.Cut(msg, "\n")
			return nil, errors.New("rex: " + strings.TrimPrefix(first, "Error: "))
		}
	}
	if err != nil {
		return nil, fmt.Errorf("rex: %w", err)
	}
	return out, nil
}

// LoadLive reads the running Pis from Rex and their child agents from the
// child-agents mailbox. On a Rex error the snapshot is still usable, but empty.
func LoadLive() (Live, error) {
	live := Live{Open: map[string]OpenBlock{}, Librarian: librarianSessionID()}
	live.Children, live.ChildIDs = loadChildren()
	live.Reports = loadReports()
	out, err := rex(5*time.Second, "do", "--autostart=false", "-e", liveLua)
	if err != nil {
		return live, err
	}
	// Rex prints an empty Lua table as {}, which is not a list.
	var raw struct{ Blocks, Open json.RawMessage }
	if err := json.Unmarshal(out, &raw); err != nil {
		return live, fmt.Errorf("rex: %w", err)
	}
	var open []OpenBlock
	if err := errors.Join(unmarshalList(raw.Blocks, &live.Pis), unmarshalList(raw.Open, &open)); err != nil {
		return live, fmt.Errorf("rex: %w", err)
	}
	for _, b := range open {
		live.Open[b.Block] = b
		// By label too: Pi reports its session only after the first message.
		if b.Label == librarianLabel {
			live.LibrarianPi = &LivePi{Block: b.Block, RexSession: b.RexSession}
		}
	}
	for i, p := range live.Pis {
		if id := p.SessionID(); id != "" && id == live.Librarian {
			live.LibrarianPi = &live.Pis[i]
		}
	}
	return live, nil
}

func unmarshalList(raw json.RawMessage, into any) error {
	if s := strings.TrimSpace(string(raw)); s == "" || s == "{}" {
		return nil
	}
	return json.Unmarshal(raw, into)
}

func librarianSessionID() string { return sessionIDIn(LibrarianSession()) }

// sessionIDIn reads a session's ID from its file.
func sessionIDIn(path string) string {
	fh, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer fh.Close()
	line, _ := bufio.NewReader(fh).ReadBytes('\n')
	var x entry
	_ = json.Unmarshal(line, &x)
	return x.ID
}

func agentsRoot() string {
	if d := os.Getenv("PI_AGENTS_DIR"); d != "" {
		return d
	}
	return filepath.Join(stateHome(), "pi", "agents")
}

// Report is what a thread's Pi adds to its status, by the thread-status
// extension. A Pi from before it has none.
type Report struct {
	PID int `json:"pid"`
	// SettledAt is when its last run ended, unless one is going on.
	SettledAt time.Time `json:"settledAt"`
	// Watched says the user was looking at it then.
	Watched bool `json:"watched"`
	// Waiting are the background tasks that will wake it.
	Waiting []string `json:"waiting"`
}

func loadReports() map[string]Report {
	out := map[string]Report{}
	files, _ := filepath.Glob(filepath.Join(stateHome(), "pi", "threads", "*.json"))
	for _, file := range files {
		var r Report
		if raw, err := os.ReadFile(file); err != nil || json.Unmarshal(raw, &r) != nil || !pidAlive(r.PID) {
			continue
		}
		out[strings.TrimSuffix(filepath.Base(file), ".json")] = r
	}
	return out
}

type childStatus struct {
	Name      string `json:"name"`
	State     string `json:"state"`
	PID       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	Final     bool   `json:"final"`
}

func childSessionIDs() map[string]bool {
	_, ids := loadChildren()
	return ids
}

// loadChildren reads the files the child-agents extension keeps as
// <root>/<parent session>/<child>/{status,meta}.json.
func loadChildren() (map[string][]Child, map[string]bool) {
	running, ids := map[string][]Child{}, map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(agentsRoot(), "*", "*", "status.json"))
	slices.Sort(files)
	for _, file := range files {
		var st childStatus
		if raw, err := os.ReadFile(file); err != nil || json.Unmarshal(raw, &st) != nil {
			continue
		}
		if st.SessionID != "" {
			ids[st.SessionID] = true
		}
		if st.State == "stopped" || !pidAlive(st.PID) {
			continue
		}
		var meta struct {
			RexWindow string `json:"rexWindow"`
		}
		if raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "meta.json")); err == nil {
			_ = json.Unmarshal(raw, &meta)
		}
		state := map[string]string{"busy": "working", "starting": "working"}[st.State]
		if state == "" {
			state = "idle"
			if st.Final {
				state = "done"
			}
		}
		parent := filepath.Base(filepath.Dir(filepath.Dir(file)))
		running[parent] = append(running[parent], Child{Name: st.Name, State: state, SessionID: st.SessionID, Window: meta.RexWindow})
	}
	return running, ids
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
