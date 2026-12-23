// Command beside connects the Neovim and the Pi in one Rex window: paths in
// Pi's answers open in Neovim, and Neovim puts references into Pi's prompt.
package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"board-tui/internal/board"
)

const usage = `Usage:
  beside open <path[:line] | nvim-beside:///path#Lline>
                          show a file in the Neovim beside this pane
  beside pi [BLOCK]       print the block of the Pi beside this pane; BLOCK is
                          preferred if it runs Pi
  beside paste [BLOCK]    put stdin into that Pi's prompt, and go there
  beside ask              send stdin to that Pi as a message, and stay here
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "beside:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	self := os.Getenv("REX_BLOCK")
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if self == "" {
		return errors.New("not in a Rex pane")
	}
	switch {
	case args[0] == "open" && len(args) == 2:
		path, line, err := location(args[1])
		if err != nil {
			return err
		}
		return board.OpenBeside(self, path, line)
	case (args[0] == "pi" || args[0] == "paste" || args[0] == "ask") && len(args) <= 2:
		prefer := ""
		if len(args) == 2 {
			prefer = args[1]
		}
		live, err := board.LoadLive()
		if err != nil {
			return err
		}
		p, ok := live.PiBeside(self, prefer)
		if !ok {
			return errors.New("no Pi in this window")
		}
		if args[0] == "pi" {
			fmt.Println(p.Block)
			return nil
		}
		text, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		if args[0] == "ask" {
			return board.Reply(board.ThreadView{Pi: &p, State: p.State}, string(text))
		}
		return board.Paste(p, string(text))
	}
	fmt.Fprint(os.Stderr, usage)
	os.Exit(2)
	return nil
}

var lineSuffix = regexp.MustCompile(`^(.+?):(\d+)(?:[-:]\d+)*$`)

func location(s string) (path string, line int, err error) {
	if strings.HasPrefix(s, "nvim-beside:") {
		u, err := url.Parse(s)
		if err != nil {
			return "", 0, err
		}
		line, _ = strconv.Atoi(strings.TrimPrefix(u.Fragment, "L"))
		path = u.Path
	} else if path = s; true {
		if _, err := os.Stat(path); err != nil {
			if m := lineSuffix.FindStringSubmatch(s); m != nil {
				path = m[1]
				line, _ = strconv.Atoi(m[2])
			}
		}
	}
	path, err = filepath.Abs(board.ExpandHome(path))
	return path, line, err
}
