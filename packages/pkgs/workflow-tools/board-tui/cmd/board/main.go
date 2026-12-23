// Command board is the command line of the local board: the same cards and
// actions as board-tui, for scripts and for the Board Manager agent.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"board-tui/internal/board"
)

// boardManagerSkill is the path of the Board Manager's skill, set at build time.
var boardManagerSkill string

const usage = `Usage: board <command>

  ls [--all] [--json]              list the board (--all adds todo and done)
  add <title> [-p P1] [--col todo] [--dir DIR] [--branch B] [--waiting WHO] [--session ID]
  start <id> --dir DIR [--worktree [--base REF]]
                                   open a new Pi for a card
  open <id>                        focus its Pi, or reopen its session
  sleep <id> [--force]             stop its Pi; the session is kept
  reply <id> <text>                send its Pi a prompt
  move <id> <column> [--waiting WHO]
                                   todo, active, inbox, blocked or done
  dismiss <id>                     take it out of the inbox
  priority <id> <P0|P1|P2|P3>
  rename <id> <title>
  rm <id>                          remove the card; its session is kept
  sessions [--days 30] [--repo R] [--json]
                                   list past Pi sessions (--days 0 for all)
  tui | manager                    open the board or the Board Manager here

<id> is a card ID or its first letters, or the pi-... ID that ls shows for a
running Pi without a card. --force also ignores the limit on active cards.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2:]); err != nil {
		if errors.Is(err, board.ErrWIP) || errors.Is(err, board.ErrWorking) {
			err = fmt.Errorf("%w (use --force to do it anyway)", err)
		}
		fmt.Fprintln(os.Stderr, "board:", err)
		os.Exit(1)
	}
}

// parse reads flags wherever they are among n positional arguments.
func parse(fs *flag.FlagSet, args []string, names ...string) ([]string, error) {
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			break
		}
		pos, args = append(pos, fs.Arg(0)), fs.Args()[1:]
	}
	if len(pos) != len(names) {
		return nil, fmt.Errorf("usage: board %s <%s>", fs.Name(), strings.Join(names, "> <"))
	}
	return pos, nil
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func run(cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	force := fs.Bool("force", false, "")
	asJSON := fs.Bool("json", false, "")
	switch cmd {
	case "help", "-h", "--help":
		fmt.Print(usage)

	case "ls":
		all := fs.Bool("all", false, "")
		if err := fs.Parse(args); err != nil {
			return err
		}
		items, err := board.Snapshot()
		if items == nil && err != nil {
			return err
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "board: live state unknown:", err)
		}
		shown := []board.Item{}
		for _, it := range items {
			if *all || (it.Column != "todo" && it.Column != "done") {
				shown = append(shown, it)
			}
		}
		if *asJSON {
			return printJSON(shown)
		}
		for _, it := range shown {
			id, state := it.ID, it.State
			if it.Untracked {
				id = id[:min(len(id), 11)]
			}
			if state == "" {
				state = "-"
			}
			fmt.Printf("%-11s %-8s %-2s %-8s %-4s %-12s %s\n", id, it.Column, it.Priority, state, board.Age(it.Since), it.Repo, it.Title)
			for _, ch := range it.Children {
				fmt.Printf("%-11s %-8s    %-8s      └ %s\n", "", "", ch.State, ch.Name)
			}
		}

	case "add":
		var c board.Card
		fs.StringVar(&c.Priority, "p", "P1", "")
		fs.StringVar(&c.Priority, "priority", "P1", "")
		fs.StringVar(&c.Col, "col", "todo", "")
		fs.StringVar(&c.Repo, "repo", "", "")
		fs.StringVar(&c.Branch, "branch", "", "")
		fs.StringVar(&c.Dir, "dir", "", "")
		fs.StringVar(&c.WaitingOn, "waiting", "", "")
		fs.StringVar(&c.SessionID, "session", "", "")
		pos, err := parse(fs, args, "title")
		if err != nil {
			return err
		}
		c.Title = pos[0]
		if c.SessionID != "" && c.Dir == "" {
			s, err := findSession(c.SessionID)
			if err != nil {
				return err
			}
			c.SessionID, c.Dir, c.Repo = s.ID, s.Dir, s.Repo
		}
		c, err = board.Add(c, *force)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(c)
		}
		fmt.Printf("Added [%s] to %s: %s\n", c.ID, c.Col, c.Title)

	case "start":
		o := board.StartOptions{}
		fs.StringVar(&o.Dir, "dir", "", "")
		fs.BoolVar(&o.Worktree, "worktree", false, "")
		fs.StringVar(&o.Base, "base", "", "")
		pos, err := parse(fs, args, "id")
		if err != nil {
			return err
		}
		o.Force = *force
		msg, err := board.Start(pos[0], o)
		if err != nil {
			return err
		}
		fmt.Println(msg)

	case "open", "focus", "wake":
		it, err := item(fs, args)
		if err != nil {
			return err
		}
		msg, err := board.Open(it)
		if err != nil {
			return err
		}
		fmt.Println(msg)

	case "sleep":
		it, err := item(fs, args)
		if err != nil {
			return err
		}
		if err := board.Sleep(it, *force); err != nil {
			return err
		}
		fmt.Printf("Stopped %s; `board open %s` brings it back.\n", it.Title, it.ID)

	case "reply":
		pos, err := parse(fs, args, "id", "text")
		if err != nil {
			return err
		}
		it, err := board.ItemByID(pos[0])
		if err != nil {
			return err
		}
		return board.Reply(it, pos[1])

	case "move":
		waiting := fs.String("waiting", "", "")
		pos, err := parse(fs, args, "id", "column")
		if err != nil {
			return err
		}
		it, err := board.ItemByID(pos[0])
		if err != nil {
			return err
		}
		if err := board.MoveItem(it, pos[1], *waiting, *force); err != nil {
			return err
		}
		fmt.Printf("Moved %s to %s\n", it.Title, pos[1])

	case "dismiss":
		it, err := item(fs, args)
		if err != nil {
			return err
		}
		return board.Dismiss(it)

	case "priority":
		pos, err := parse(fs, args, "id", "priority")
		if err != nil {
			return err
		}
		return board.SetPriority(pos[0], pos[1])

	case "rename":
		pos, err := parse(fs, args, "id", "title")
		if err != nil {
			return err
		}
		return board.SetTitle(pos[0], pos[1])

	case "rm":
		pos, err := parse(fs, args, "id")
		if err != nil {
			return err
		}
		return board.Remove(pos[0])

	case "sessions":
		days := fs.Int("days", 30, "")
		repo := fs.String("repo", "", "")
		if err := fs.Parse(args); err != nil {
			return err
		}
		all, err := board.Sessions(*days)
		if err != nil {
			return err
		}
		shown := []board.Session{}
		for _, s := range all {
			if strings.Contains(strings.ToLower(s.Repo), strings.ToLower(*repo)) {
				shown = append(shown, s)
			}
		}
		if *asJSON {
			return printJSON(shown)
		}
		for _, s := range shown {
			fmt.Printf("%-4s %-16s %s  %s\n", board.Age(s.LastUsed), s.Repo, s.ID, s.Title)
		}

	case "tui":
		return replaceWith(append([]string{"board-tui"}, args...))

	case "manager":
		if err := os.MkdirAll(board.StateDir(), 0o755); err != nil {
			return err
		}
		argv := []string{"pi", "--session", board.ManagerSession(), "--name", "Board Manager"}
		if boardManagerSkill != "" {
			argv = append(argv, "--append-system-prompt", boardManagerSkill)
		}
		// Keeps the rex-window-label extension from renaming the board's window.
		if err := os.Setenv("PI_BOARD_MANAGER", "1"); err != nil {
			return err
		}
		return replaceWith(argv)

	default:
		return fmt.Errorf("unknown command %q; see board help", cmd)
	}
	return nil
}

func item(fs *flag.FlagSet, args []string) (board.Item, error) {
	pos, err := parse(fs, args, "id")
	if err != nil {
		return board.Item{}, err
	}
	return board.ItemByID(pos[0])
}

func findSession(id string) (board.Session, error) {
	all, err := board.Sessions(0)
	if err != nil {
		return board.Session{}, err
	}
	for _, s := range all {
		if strings.HasPrefix(s.ID, id) {
			return s, nil
		}
	}
	return board.Session{}, fmt.Errorf("no session %q", id)
}

func replaceWith(argv []string) error {
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return err
	}
	return syscall.Exec(bin, argv, os.Environ())
}
