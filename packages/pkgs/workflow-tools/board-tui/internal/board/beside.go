package board

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Neovim and Pi work together when they are in the same Rex window.

// NvimSocket is where the Neovim in a block listens; beside.lua uses the same
// path. It is short because socket paths are limited to about 100 bytes.
func NvimSocket(block string) string {
	return filepath.Join("/tmp", fmt.Sprintf("rex-nvim-%d", os.Getuid()), strings.TrimPrefix(block, "block:")+".sock")
}

func listening(socket string) bool {
	c, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// NvimBeside finds a Neovim in the same window as a block.
func (l Live) NvimBeside(block string) string {
	at, ok := l.Open[block]
	if !ok {
		return ""
	}
	var found []string
	for id, b := range l.Open {
		if id != block && b.Window == at.Window && listening(NvimSocket(id)) {
			found = append(found, id)
		}
	}
	// A review is where a path from the agent most likely belongs.
	slices.SortFunc(found, func(a, b string) int {
		rank := func(id string) string {
			if l.Open[id].Label == reviewLabel {
				return "0" + id
			}
			return "1" + id
		}
		return strings.Compare(rank(a), rank(b))
	})
	if len(found) == 0 {
		return ""
	}
	return found[0]
}

// PiBeside finds the Pi in the same window as a block. If prefer names a block
// that runs Pi, that is the one.
func (l Live) PiBeside(block, prefer string) (LivePi, bool) {
	var beside []LivePi
	for _, p := range l.Pis {
		if p.Block == prefer {
			return p, true
		}
		if p.Window != "" && p.Window == l.Open[block].Window && p.Block != block {
			beside = append(beside, p)
		}
	}
	if len(beside) == 0 {
		return LivePi{}, false
	}
	return beside[0], true
}

// OpenBeside shows a file in the Neovim beside a block, or opens one there.
func OpenBeside(block, path string, line int) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	live, err := LoadLive()
	if err != nil {
		return err
	}
	at, ok := live.Open[block]
	if !ok {
		return errors.New("not in a Rex pane")
	}
	line = max(line, 1)
	if nvim := live.NvimBeside(block); nvim != "" {
		expr := fmt.Sprintf("v:lua.Beside.open('%s', %d)", strings.ReplaceAll(path, "'", "''"), line)
		if out, err := exec.Command("nvim", "--server", NvimSocket(nvim), "--remote-expr", expr).CombinedOutput(); err != nil {
			return fmt.Errorf("nvim: %s", oneLine(string(out), 200))
		}
		_, err = rex(5*time.Second, "block", "focus", "-s", at.RexSession, nvim)
		return err
	}
	bin, err := exec.LookPath("nvim")
	if err != nil {
		return err
	}
	_, err = rex(5*time.Second, "split", "-s", at.RexSession, "-b", block, "--ratio", "55", "--cwd", filepath.Dir(path), "--",
		bin, "--cmd", "let g:auto_session_enabled = v:false", fmt.Sprintf("+%d", line), path)
	return err
}

// Paste puts text into a Pi's prompt without submitting it, and goes there.
func Paste(p LivePi, text string) error {
	text = "\x1b[200~" + strings.ReplaceAll(text, "\x1b", "") + "\x1b[201~"
	if _, err := rex(5*time.Second, "send", "-s", p.RexSession, "-b", p.Block, "--", text); err != nil {
		return err
	}
	_, err := rex(5*time.Second, "block", "focus", "-s", p.RexSession, p.Block)
	return err
}

func samePath(a, b string) bool {
	x, err1 := filepath.EvalSymlinks(a)
	y, err2 := filepath.EvalSymlinks(b)
	return a == b || (err1 == nil && err2 == nil && x == y)
}
