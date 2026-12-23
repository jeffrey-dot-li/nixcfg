package board

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// ErrWorking is returned instead of stopping an agent in the middle of a run.
var ErrWorking = errors.New("the agent is working")

// Track puts a running Pi that has no card on the board, in the given column.
func Track(it Item, col string, force bool) (Card, error) {
	return Add(Card{Title: it.Title, Col: col, Repo: it.Repo, Dir: it.Dir, SessionID: it.SessionID}, force)
}

// TrackSession puts a stored session on the board.
func TrackSession(s Session, col string, force bool) (Card, error) {
	return Add(Card{Title: s.Title, Col: col, Repo: s.Repo, Dir: s.Dir, SessionID: s.ID}, force)
}

// MoveItem moves a card, creating it first for a running Pi without one.
func MoveItem(it Item, col, waitingOn string, force bool) error {
	if !it.Untracked {
		return Move(it.ID, col, waitingOn, force)
	}
	c, err := Track(it, col, force)
	if err != nil || waitingOn == "" {
		return err
	}
	return Edit(c.ID, func(_ *File, c *Card) error { c.WaitingOn = waitingOn; return nil })
}

// Dismiss takes items out of the Inbox without replying. A card goes back to its
// column until its agent needs you again; a running Pi without a card is hidden
// from the board until it does something new.
func Dismiss(items ...Item) error {
	for _, it := range items {
		if err := dismiss(it); err != nil {
			return err
		}
	}
	return nil
}

// Stale lists the agents without a card that finished over a day ago.
func Stale(items []Item) []Item {
	var out []Item
	for _, it := range items {
		if it.Untracked && it.State == "done" && time.Since(it.Since) > 24*time.Hour {
			out = append(out, it)
		}
	}
	return out
}

func dismiss(it Item) error {
	if it.Untracked {
		return Mutate(func(f *File) error {
			if f.Dismissed == nil {
				f.Dismissed = map[string]time.Time{}
			}
			f.Dismissed[it.SessionID] = time.Now()
			return nil
		})
	}
	return Edit(it.ID, func(_ *File, c *Card) error {
		c.AckedAt = time.Now()
		if c.Col == "inbox" {
			c.Col = "active"
		}
		return nil
	})
}

// Open shows an item's thread: it focuses the running Pi, or reopens the
// session in a new window. It returns what it did.
func Open(it Item) (string, error) {
	if it.Pi != nil {
		return "Focused " + it.Title, focus(*it.Pi)
	}
	if it.starting != "" {
		return "Focused " + it.Title, focus(LivePi{Block: it.RexBlock, RexSession: it.starting})
	}
	if it.SessionID == "" {
		return "", errors.New("not started yet: choose a directory to start it in")
	}
	args := []string{"--session-id", it.SessionID, "--name", it.Title}
	if path := SessionFile(it.SessionID); path != "" {
		args = []string{"--session", path}
	}
	block, err := spawn(it.Title, it.Dir, args)
	if block != "" && !it.Untracked {
		err = errors.Join(err, Edit(it.ID, func(_ *File, c *Card) error { c.RexBlock = block; return nil }))
	}
	return "Reopened " + it.Title, err
}

// OpenSession shows a stored session. A session that is already open is
// focused: two Pis on one session would both write to its file.
func OpenSession(s Session) (msg, block string, err error) {
	live, err := LoadLive()
	if err != nil {
		return "", "", err
	}
	for _, p := range live.Pis {
		if p.SessionID() == s.ID {
			return "Focused " + s.Title, p.Block, focus(p)
		}
	}
	block, err = spawn(s.Title, s.Dir, []string{"--session", s.Path})
	return "Reopened " + s.Title, block, err
}

// StartOptions says where a card's work happens.
type StartOptions struct {
	Dir      string // The repository or directory to work in.
	Worktree bool   // Make a managed worktree of it instead of using it directly.
	Base     string // What the worktree starts from; default the main branch.
	Force    bool   // Ignore the WIP cap.
}

// Start opens a new Pi for a card and makes the card active.
func Start(id string, o StartOptions) (string, error) {
	f, err := Load()
	if err != nil {
		return "", err
	}
	c, err := f.Find(id)
	if err != nil {
		return "", err
	}
	if c.SessionID != "" {
		return "", fmt.Errorf("[%s] has already been started", c.ID)
	}
	if c.Col != "active" && !o.Force {
		if err := f.checkWIP(c.ID); err != nil {
			return "", err
		}
	}
	dir, branch := o.Dir, c.Branch
	if dir == "" {
		dir = c.Dir
	}
	if dir == "" {
		return "", errors.New("choose a directory to start in")
	}
	if dir, err = filepath.Abs(ExpandHome(dir)); err != nil {
		return "", err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	if o.Worktree {
		if branch == "" {
			branch = "task/" + slug(c.Title)
		}
		if dir, err = createWorktree(dir, branch, o.Base, c.Title); err != nil {
			return "", err
		}
	}
	session := newUUID()
	block, showErr := spawn(c.Title, dir, []string{"--session-id", session, "--name", c.Title})
	if block == "" {
		return "", showErr
	}
	err = Edit(c.ID, func(_ *File, c *Card) error {
		c.Col, c.Dir, c.Repo, c.Branch = "active", dir, RepoName(dir), branch
		c.SessionID, c.RexBlock, c.AckedAt = session, block, time.Now()
		return nil
	})
	return "Started " + c.Title + " in " + ShortDir(dir), errors.Join(err, showErr)
}

func createWorktree(repo, branch, base, goal string) (string, error) {
	args := []string{"create", "--repo", repo, "--goal", goal, "--json"}
	if base != "" {
		args = append(args, "--base", base)
	}
	cmd := exec.Command(sibling("wt"), append(args, branch)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", errors.New(oneLine(msg, 300))
		}
		return "", fmt.Errorf("wt create: %w", err)
	}
	var res struct {
		Path string `json:"worktree_path"`
	}
	if err := json.Unmarshal(out, &res); err != nil || res.Path == "" {
		return "", fmt.Errorf("wt create: unexpected output %q", oneLine(string(out), 100))
	}
	return res.Path, nil
}

// sibling finds a program installed next to this one, falling back to PATH.
func sibling(name string) string {
	if self, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(self), name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return name
}

// Sleep stops an item's Pi to free its memory. The session stays, so Open
// brings the thread back.
func Sleep(it Item, force bool) error {
	if it.Pi == nil {
		return errors.New("nothing is running")
	}
	busy := it.Pi.State == "working"
	for _, ch := range it.Children {
		busy = busy || ch.State == "working"
	}
	if busy && !force {
		return ErrWorking
	}
	// Pi saves and exits on SIGTERM. A block that ran only Pi then closes; a
	// shell or an editor split next to it stays.
	if err := syscall.Kill(it.Pi.PID, syscall.SIGTERM); err != nil {
		return fmt.Errorf("stop pi (pid %d): %w", it.Pi.PID, err)
	}
	for range 50 {
		if !pidAlive(it.Pi.PID) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("pi (pid %d) did not exit", it.Pi.PID)
}

// Reply submits a prompt to an item's running Pi.
func Reply(it Item, text string) error {
	switch {
	case strings.TrimSpace(text) == "":
		return errors.New("empty reply")
	case it.Pi == nil:
		return errors.New("not running: open it first")
	case it.State == "blocked":
		// Its dialog has the keyboard, so typed text would answer that instead.
		return errors.New("it is asking a question: open it to answer")
	}
	_, err := rex(5*time.Second, "send", "--submit", "-s", it.Pi.RexSession, "-b", it.Pi.Block, "--", text)
	return err
}

func focus(p LivePi) error { return show(p.RexSession, p.Block) }

type blockInfo struct {
	RexSession string `json:"session_id"`
	Block      struct {
		Window string `json:"window_id"`
		Owner  string `json:"owner"`
	} `json:"block"`
}

func inspect(rexSession, block string) (blockInfo, error) {
	args := []string{"block", "inspect", "--json", block}
	if rexSession != "" {
		args = append(args, "-s", rexSession)
	}
	var info blockInfo
	out, err := rex(5*time.Second, args...)
	if err == nil {
		err = json.Unmarshal(out, &info)
	}
	return info, err
}

// show brings a block onto the user's screen. Focusing it only changes which
// window the server considers active; the app keeps showing what it showed. So
// also ask the app to go there: the one that owns the pane we run in, which is
// where the user pressed the key.
func show(rexSession, block string) error {
	target, err := inspect(rexSession, block)
	if err != nil {
		return err
	}
	if _, err := rex(5*time.Second, "block", "focus", "-s", target.RexSession, block); err != nil {
		return err
	}
	args := []string{"do", "session.select", "session_id=" + target.RexSession, "window_id=" + target.Block.Window}
	if self := os.Getenv("REX_BLOCK"); self != "" {
		if here, err := inspect("", self); err == nil && here.Block.Owner != "" {
			args = append([]string{"-C", here.Block.Owner}, args...)
		}
	}
	if _, err := rex(5*time.Second, args...); err != nil {
		return fmt.Errorf("could not switch to it (Rex needs Settings > Remote Control): %w", err)
	}
	return nil
}

// spawn opens Pi in a new window. It returns the block even when the window
// opened but could not be shown.
func spawn(label, dir string, piArgs []string) (block string, err error) {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("its directory is gone: %s", ShortDir(dir))
	}
	// The Rex server's PATH may not have pi, so pass its full path.
	pi, err := exec.LookPath("pi")
	if err != nil {
		return "", err
	}
	args := append([]string{"window", "new", oneLine(label, 40), "--cwd", dir, "--json", "--", pi}, piArgs...)
	out, err := rex(10*time.Second, args...)
	if err != nil {
		return "", err
	}
	var res struct {
		Blocks []string `json:"block_ids"`
	}
	if err := json.Unmarshal(out, &res); err != nil || len(res.Blocks) == 0 {
		return "", fmt.Errorf("rex: unexpected output %q", oneLine(string(out), 100))
	}
	return res.Blocks[0], show("", res.Blocks[0])
}

// Places lists directories to start work in: the main checkouts and other
// directories of recent sessions, most recently used first.
func Places(sessions []Session) []string {
	var out []string
	for _, s := range sessions {
		dir := s.Dir
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		if s.Repo == "tmp" {
			continue
		}
		if top := mainCheckout(dir); top != "" {
			dir = top
		}
		if !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}
	return out
}

func mainCheckout(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if common := strings.TrimSpace(string(out)); err == nil && filepath.Base(common) == ".git" {
		return filepath.Dir(common)
	}
	return ""
}

// IsRepo says whether a worktree can be made of a directory.
func IsRepo(dir string) bool { return mainCheckout(dir) != "" }

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	s = strings.Trim(notSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 40 {
		s = s[:40]
		if i := strings.LastIndexByte(s, '-'); i > 15 {
			s = s[:i]
		}
	}
	if s = strings.Trim(s, "-"); s == "" {
		return "task-" + newID()
	}
	return s
}

// ShortDir abbreviates the home directory as ~.
func ShortDir(dir string) string {
	if h := home(); dir == h || strings.HasPrefix(dir, h+"/") {
		return "~" + dir[len(h):]
	}
	return dir
}

// ExpandHome is the reverse of ShortDir.
func ExpandHome(dir string) string {
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		return home() + dir[1:]
	}
	return dir
}
