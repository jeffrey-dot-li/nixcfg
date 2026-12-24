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

// oneOffSession is the Rex session one-offs run in, out of the way.
const oneOffSession = "One-offs"

// Dismiss clears an item's marks, or puts away a one-off with its process. A
// card in the Inbox goes back to where it belongs until it needs you again.
func Dismiss(it Item) error {
	if it.Needs != nil && it.Needs.WantsReview() {
		if err := DropReview(it.Needs.Session); err != nil {
			return err
		}
		if it.Kind == "thread" {
			return nil
		}
	}
	switch it.Kind {
	case "card":
		return Edit(it.ID, func(_ *File, c *Card) error {
			c.AckedAt = time.Now()
			if c.Col == "inbox" {
				c.Col = "active"
			}
			return nil
		})
	case "one-off":
		return CloseOneOff(it.Threads[0], false)
	}
	return errors.New("it still waits for an answer: open it, or put it on a card")
}

// CloseOneOff stops a one-off and takes it off the board. Its session stays.
func CloseOneOff(v ThreadView, force bool) error {
	if v.Pi != nil {
		if err := Sleep(v, force); err != nil {
			return err
		}
	}
	return Mutate(func(f *File) error {
		for i := range f.OneOffs {
			if f.OneOffs[i].Session == v.Session {
				f.OneOffs[i].Closed, f.OneOffs[i].Block = true, ""
			}
		}
		return nil
	})
}

// Open shows a thread: it goes to the running Pi, or reopens the session in a
// new window. card, if any, becomes the thread's current card.
func Open(v ThreadView, card string) (string, error) {
	_, msg, err := reach(v, card)
	return msg, err
}

// reach is Open, and also returns the thread's block.
func reach(v ThreadView, card string) (block, msg string, err error) {
	if card != "" {
		if err := Mutate(func(f *File) error { f.setCurrent(v.Session, card); return nil }); err != nil {
			return "", "", err
		}
	}
	if v.Pi != nil {
		return v.Pi.Block, "Went to " + v.Title, focus(*v.Pi)
	}
	if v.starting != "" {
		return v.Block, "Went to " + v.Title, show(v.starting, v.Block)
	}
	args := []string{"--session-id", v.Session, "--name", v.Title}
	if path := SessionFile(v.Session); path != "" {
		args = []string{"--session", path}
	}
	block, err = spawn(v.Title, v.Dir, args)
	if block != "" && card != "" {
		err = errors.Join(err, Edit(card, func(f *File, c *Card) error {
			v.Thread.Block = block
			f.link(c, v.Thread, true)
			return nil
		}))
	}
	return block, "Reopened " + v.Title, err
}

// OpenSession shows a stored session. A session that is already open is gone
// to: two Pis on one session would both write to its file.
func OpenSession(s Session) (string, error) {
	live, err := LoadLive()
	if err != nil {
		return "", err
	}
	for _, p := range live.Pis {
		if p.SessionID() == s.ID {
			return "Went to " + s.Title, focus(p)
		}
	}
	_, err = spawn(s.Title, s.Dir, []string{"--session", s.Path})
	return "Reopened " + s.Title, err
}

// StartOptions says where a new thread works.
type StartOptions struct {
	Dir      string // The repository or directory to work in.
	Worktree bool   // Make a managed worktree of it instead of using it directly.
	Base     string // What the worktree starts from; default the main branch.
	Branch   string // The worktree's branch; default from the card's title.
}

// Start opens a new thread on a card, and makes a todo active.
func Start(id string, o StartOptions) (string, error) {
	f, err := Load()
	if err != nil {
		return "", err
	}
	c, err := f.Find(id)
	if err != nil {
		return "", err
	}
	dir, err := workDir(o.Dir)
	if err != nil {
		return "", err
	}
	if o.Worktree {
		if o.Branch == "" {
			o.Branch = "task/" + slug(c.Title)
		}
		if dir, err = createWorktree(dir, o.Branch, o.Base, c.Title); err != nil {
			return "", err
		}
	}
	t := Thread{Session: newUUID(), Title: c.Title, Dir: dir}
	block, showErr := spawn(c.Title, dir, []string{"--session-id", t.Session, "--name", c.Title, "--append-system-prompt", cardPrompt(*c)})
	if block == "" {
		return "", showErr
	}
	t.Block = block
	err = Edit(c.ID, func(f *File, c *Card) error {
		if c.Col == "todo" {
			c.Col = "active"
		}
		f.link(c, t, true)
		return nil
	})
	return "Started " + c.Title + " in " + ShortDir(dir), errors.Join(err, showErr)
}

func workDir(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("choose a directory to work in")
	}
	dir, err := filepath.Abs(ExpandHome(dir))
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	return dir, nil
}

// cardPrompt tells a new thread what it is for, so that it needs no old chat.
func cardPrompt(c Card) string {
	var b strings.Builder
	fmt.Fprintf(&b, "This session works on card %s of the user's board: %s\n", c.ID, c.Title)
	if c.Note != "" {
		fmt.Fprintf(&b, "\nThe card's note:\n%s\n", c.Note)
	}
	if len(c.URLs) > 0 {
		fmt.Fprintf(&b, "\nLinks:\n%s\n", strings.Join(c.URLs, "\n"))
	}
	fmt.Fprintf(&b, `
When something changes that the user would want to know when coming back to this
in a week (a decision, a result, what is next), record it in one line:
board note %s --append "<text>"
Link a pull request you open: board link %s <url>
When the work is committed and ready for the user's review:
board request-review [<branch>] --note "<what to look at>"
`, c.ID, c.ID)
	return b.String()
}

const oneOffPrompt = `This session was started for one question, and works in the background: the
user reads only your last message, on their board. Put the answer first, then
what it rests on, and what you could not find out. For a pull request: what it
does, the risks with file and line, and draft comments.
Investigate and draft only. Do not post, push, merge, or change files, clusters
or other shared systems. If the task needs that, say what you would do instead.
This holds until the user takes part in this conversation and asks for more: it
is then an ordinary session, and the limits above no longer apply.`

// Ask starts a one-off in the background.
func Ask(prompt, dir string) (OneOff, error) {
	o := OneOff{Prompt: strings.TrimSpace(prompt), StartedAt: time.Now()}
	if o.Prompt == "" {
		return o, errors.New("ask something")
	}
	dir, err := workDir(dir)
	if err != nil {
		return o, err
	}
	pi, err := exec.LookPath("pi")
	if err != nil {
		return o, err
	}
	o.Thread = Thread{Session: newUUID(), Title: oneLine(o.Prompt, 80), Dir: dir}
	command := []string{pi, "--session-id", o.Session, "--name", o.Title, "--append-system-prompt", oneOffPrompt, "--", o.Prompt}
	args := []string{"window", "new", "-s", oneOffSession, oneLine(o.Title, 40), "--focus=false", "--cwd", dir, "--json", "--"}
	if !hasRexSession(oneOffSession) {
		args = []string{"new", oneOffSession, "--window", oneLine(o.Title, 40), "--cwd", dir, "--json", "--"}
	}
	out, err := rex(10*time.Second, append(args, command...)...)
	if err != nil {
		return o, err
	}
	var res struct {
		Blocks  []string `json:"block_ids"`
		Windows []struct {
			Blocks []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return o, fmt.Errorf("rex: %w", err)
	}
	if len(res.Windows) > 0 {
		res.Blocks = res.Windows[0].Blocks
	}
	if len(res.Blocks) == 0 {
		return o, fmt.Errorf("rex: unexpected output %q", oneLine(string(out), 100))
	}
	o.Block = res.Blocks[0]
	return o, Mutate(func(f *File) error { f.OneOffs = append(f.OneOffs, o); return nil })
}

func hasRexSession(label string) bool {
	out, err := rex(5*time.Second, "ls", "--json")
	if err != nil {
		return false
	}
	var res struct {
		Sessions []struct {
			Label string `json:"label"`
		} `json:"sessions"`
	}
	_ = json.Unmarshal(out, &res)
	for _, s := range res.Sessions {
		if s.Label == label {
			return true
		}
	}
	return false
}

const librarianLabel = "Librarian"

// OpenLibrarian goes to the Librarian, or opens it beside the board.
func OpenLibrarian() (string, error) {
	if found, err := GoToLibrarian(); found || err != nil {
		return "Went to the Librarian", err
	}
	args := []string{"split", "--ratio", "35", "--label", librarianLabel}
	if self := os.Getenv("REX_BLOCK"); self != "" {
		args = append(args, "-b", self)
	}
	_, err := rex(5*time.Second, append(args, "--", sibling("board"), "librarian")...)
	return "Opened the Librarian", err
}

// GoToLibrarian goes to a Librarian that runs in another block. There is only
// ever one: two would write to the same session file.
func GoToLibrarian() (bool, error) {
	live, err := LoadLive()
	if err != nil {
		return false, err
	}
	p := live.LibrarianPi
	if p == nil || p.Block == os.Getenv("REX_BLOCK") {
		return false, nil
	}
	return true, focus(*p)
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

// Sleep stops a thread's Pi to free its memory. The session stays, so Open
// brings the thread back.
func Sleep(it ThreadView, force bool) error {
	if it.Pi == nil {
		return errors.New("nothing is running")
	}
	busy := it.Pi.State == Working || len(it.WaitingFor) > 0
	for _, ch := range it.Children {
		busy = busy || ch.State == Working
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

// Reply submits a prompt to a thread's running Pi.
func Reply(it ThreadView, text string) error {
	switch {
	case strings.TrimSpace(text) == "":
		return errors.New("empty reply")
	case it.Pi == nil:
		return errors.New("not running: open it first")
	case it.State == Asking:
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

// inFullScreen reports whether the window a block is in shows one of its panes
// in full screen.
func inFullScreen(rexSession, block string) bool {
	out, err := rex(5*time.Second, "api", "call", "-s", rexSession, "session.view")
	return err == nil && fullScreen(out, block)
}

func fullScreen(view []byte, block string) bool {
	var v struct {
		Windows []struct {
			Zoomed string `json:"tiled_zoomed_block_id"`
			Layers []struct {
				Blocks []struct {
					ID string `json:"block_id"`
				} `json:"blocks"`
			} `json:"layers"`
		} `json:"windows"`
	}
	if json.Unmarshal(view, &v) != nil {
		return false
	}
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.ID == block {
					return w.Zoomed != ""
				}
			}
		}
	}
	return false
}

// goTo focuses a block. Rex ends full screen when the focus leaves a pane, so
// someone who was in full screen gets this one in full screen; the arrow keys do
// the same (focus_keep_zoom in rex-config/init.lua).
func goTo(rexSession, block string, full bool) error {
	args := []string{"block", "focus", "-s", rexSession, block}
	if full {
		args = []string{"zoom", "-s", rexSession, "-b", block, "--on"} // Focuses it as well.
	}
	_, err := rex(5*time.Second, args...)
	return err
}

// split opens a program in a new pane beside a block and goes there, like goTo.
func split(rexSession, block string, args ...string) error {
	full := inFullScreen(rexSession, block)
	out, err := rex(5*time.Second, append([]string{"split", "-s", rexSession, "-b", block, "--json"}, args...)...)
	if err != nil || !full {
		return err
	}
	var made struct {
		Blocks []string `json:"block_ids"`
	}
	if err := json.Unmarshal(out, &made); err != nil || len(made.Blocks) == 0 {
		return nil // It is open, only not in full screen.
	}
	return goTo(rexSession, made.Blocks[0], true)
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
	if err := goTo(target.RexSession, block, inFullScreen(target.RexSession, block)); err != nil {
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
