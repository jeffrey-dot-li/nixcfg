// Command board is the command line of the local board: the same cards and
// actions as board-tui, for scripts and for the Librarian agent.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"

	"board-tui/internal/board"
)

// librarianSkill is the path of the Librarian's skill, set at build time.
var librarianSkill string

const usage = `Usage: board <command>

Cards:
  ls [--all] [--json]              list the board (--all adds todo and done)
  show <card> [--json]             a card with its note, threads and links
  add <title> [-p P1] [--col todo] [--note TEXT] [--link URL|SESSION]... [--dir DIR]
                                   (a thread's questions and reviews stay on the
                                   card it works on; --current makes it this one)
  note <card> [<text>] [--append TEXT]
                                   replace the note, or add a dated line to it
  link <card> <url|thread> [--current]
                                   put a URL or thread on a card
  unlink <card> <url|thread>
  move <card> <column> [--waiting WHO]
                                   todo, active, inbox, blocked or done
  dismiss <card>                   clear its marks, or put away a one-off
  priority <card> <P0|P1|P2|P3>
  rename <card> <title>
  rm <card>                        remove the card; its threads are kept
  start <card> --dir DIR [--worktree [--base REF] [--branch NAME]]
                                   start a new thread on a card

Threads (Pi sessions):
  ask <prompt> [--dir DIR]         start a one-off in the background; its answer
                                   comes to the inbox
  threads [--json]                 running threads that are on no card, or
          [--session ID]           this one
  open <card|thread>               go to it, or reopen it
  request-review [<branch>] [--base REF] [--pr N] [--note TEXT] [--dir DIR] [--thread T]
                                   ask the user to review a thread's commits
                                   (default: this Pi's, on its current branch)
  open-review [<card|thread>]      open the review it asked for beside its Pi
  sleep <thread> [--force]         stop its Pi; the thread is kept
  reply <thread> <text>            send its Pi a prompt
  sessions [--days 30] [--repo R] [--json]
                                   past threads (--days 0 for all)

  tui | librarian                  open the board or the Librarian here

A card is given by its ID, a thread by its session ID; the beginning is enough.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2:]); err != nil {
		if errors.Is(err, board.ErrWorking) {
			err = fmt.Errorf("%w (use --force to do it anyway)", err)
		}
		fmt.Fprintln(os.Stderr, "board:", err)
		os.Exit(1)
	}
}

// parse reads flags wherever they are among n positional arguments.
func parse(fs *flag.FlagSet, args []string, names ...string) ([]string, error) {
	pos, err := parseAny(fs, args)
	if err == nil && len(pos) != len(names) {
		err = fmt.Errorf("board %s needs: %s (see board help)", fs.Name(), strings.Join(names, ", "))
	}
	return pos, err
}

func parseAny(fs *flag.FlagSet, args []string) ([]string, error) {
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
	return pos, nil
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// load reads the board; without the live state it warns and goes on.
func load() (board.Board, error) {
	b, err := board.Snapshot()
	if err != nil && board.OnlyLive(err) {
		fmt.Fprintln(os.Stderr, "board: cannot see running threads:", err)
		err = nil
	}
	return b, err
}

// thread finds what to link: a thread on the board, or any stored session.
func thread(b board.Board, id, dir string) (board.Thread, error) {
	if v, err := b.FindThread(id); err == nil {
		return v.Thread, nil
	}
	if s, err := findSession(id); err == nil {
		return board.Thread{Session: s.ID, Title: s.Title, Dir: s.Dir}, nil
	}
	if dir != "" { // A session that has no messages yet.
		return board.Thread{Session: id, Title: "New thread", Dir: dir, Block: os.Getenv("REX_BLOCK")}, nil
	}
	return board.Thread{}, fmt.Errorf("no thread or session %q", id)
}

func isURL(s string) bool { return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") }

type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(s string) error { *l = append(*l, s); return nil }

func run(cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	force := fs.Bool("force", false, "")
	asJSON := fs.Bool("json", false, "")
	switch cmd {
	case "help", "-h", "--help":
		fmt.Print(usage)

	case "ls":
		all := fs.Bool("all", false, "")
		if _, err := parse(fs, args); err != nil {
			return err
		}
		b, err := load()
		if err != nil {
			return err
		}
		shown := []board.Item{}
		for _, it := range b.Items {
			if *all || (it.Column != "todo" && it.Column != "done") {
				shown = append(shown, it)
			}
		}
		if *asJSON {
			return printJSON(shown)
		}
		for _, it := range shown {
			fmt.Printf("%-11.11s %-8s %-2s %-12s %s\n", it.ID, it.Column, it.Priority, it.Repo, it.Title)
			printThreads(it.Threads)
		}
		if n := len(b.Loose); n > 0 {
			fmt.Printf("%d running threads are on no card; see board threads\n", n)
		}

	case "threads":
		session := fs.String("session", "", "")
		if _, err := parse(fs, args); err != nil {
			return err
		}
		b, err := load()
		if err != nil {
			return err
		}
		if *session != "" { // One thread, wherever it is.
			v, err := b.FindThread(*session)
			if err != nil {
				return err
			}
			if *asJSON {
				return printJSON(v)
			}
			printThreads([]board.ThreadView{v})
			return nil
		}
		if *asJSON {
			return printJSON(append([]board.ThreadView{}, b.Loose...))
		}
		printThreads(b.Loose)

	case "show":
		it, err := item(fs, args)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(it)
		}
		fmt.Printf("%s  %s\n%s  %s\n", it.ID, it.Title, it.Column, it.Priority)
		if it.WaitingOn != "" {
			fmt.Println("waiting on", it.WaitingOn)
		}
		if it.Note != "" {
			fmt.Printf("\n%s\n", it.Note)
		}
		fmt.Println()
		for _, u := range it.URLs {
			fmt.Println(u)
		}
		printThreads(it.Threads)

	case "add":
		var c board.Card
		var links list
		fs.StringVar(&c.Priority, "p", "P1", "")
		fs.StringVar(&c.Priority, "priority", "P1", "")
		fs.StringVar(&c.Col, "col", "todo", "")
		fs.StringVar(&c.Repo, "repo", "", "")
		fs.StringVar(&c.Note, "note", "", "")
		fs.StringVar(&c.WaitingOn, "waiting", "", "")
		fs.Var(&links, "link", "")
		dir := fs.String("dir", "", "")
		current := fs.Bool("current", false, "")
		pos, err := parse(fs, args, "title")
		if err != nil {
			return err
		}
		c.Title = pos[0]
		if len(links) > 0 {
			b, err := load()
			if err != nil {
				return err
			}
			for _, l := range links {
				if isURL(l) {
					c.URLs = append(c.URLs, l)
					continue
				}
				t, err := thread(b, l, *dir)
				if err != nil {
					return err
				}
				c.Threads = append(c.Threads, t)
			}
		}
		c, err = board.Add(c)
		if err != nil {
			return err
		}
		for _, t := range c.Threads {
			if *current {
				if err := board.Link(c.ID, t, true); err != nil {
					return err
				}
			}
		}
		if *asJSON {
			return printJSON(c)
		}
		fmt.Printf("Added [%s] to %s: %s\n", c.ID, c.Col, c.Title)

	case "note":
		add := fs.String("append", "", "")
		names := []string{"card", "text"}
		if slices.ContainsFunc(args, func(a string) bool {
			return strings.TrimLeft(strings.SplitN(a, "=", 2)[0], "-") == "append" && strings.HasPrefix(a, "-")
		}) {
			names = names[:1]
		}
		pos, err := parse(fs, args, names...)
		if err != nil {
			return err
		}
		if len(pos) == 1 {
			return board.AppendNote(pos[0], *add)
		}
		return board.SetNote(pos[0], pos[1])

	case "link":
		dir := fs.String("dir", "", "")
		current := fs.Bool("current", false, "")
		pos, err := parse(fs, args, "card", "url|thread")
		if err != nil {
			return err
		}
		if isURL(pos[1]) {
			return board.LinkURL(pos[0], pos[1])
		}
		b, err := load()
		if err != nil {
			return err
		}
		t, err := thread(b, pos[1], *dir)
		if err != nil {
			return err
		}
		return board.Link(pos[0], t, *current)

	case "unlink":
		pos, err := parse(fs, args, "card", "url|thread")
		if err != nil {
			return err
		}
		return board.Unlink(pos[0], pos[1])

	case "start":
		o := board.StartOptions{}
		fs.StringVar(&o.Dir, "dir", "", "")
		fs.BoolVar(&o.Worktree, "worktree", false, "")
		fs.StringVar(&o.Base, "base", "", "")
		fs.StringVar(&o.Branch, "branch", "", "")
		pos, err := parse(fs, args, "card")
		if err != nil {
			return err
		}
		msg, err := board.Start(pos[0], o)
		if msg != "" {
			fmt.Println(msg)
		}
		return err

	case "ask":
		dir := fs.String("dir", ".", "")
		pos, err := parse(fs, args, "prompt")
		if err != nil {
			return err
		}
		o, err := board.Ask(pos[0], *dir)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(o)
		}
		fmt.Printf("Asked in the background (%s). The answer comes to the inbox.\n", o.Session[:8])

	case "open":
		pos, err := parse(fs, args, "card|thread")
		if err != nil {
			return err
		}
		b, err := load()
		if err != nil {
			return err
		}
		v, card, err := target(b, pos[0])
		if err != nil {
			return err
		}
		msg, err := board.Open(v, card)
		if err != nil {
			return err
		}
		fmt.Println(msg)

	case "request-review":
		r := board.Review{Session: os.Getenv("PI_SESSION_ID")}
		fs.StringVar(&r.Session, "thread", r.Session, "")
		fs.StringVar(&r.Base, "base", "", "")
		fs.IntVar(&r.PR, "pr", 0, "")
		fs.StringVar(&r.Note, "note", "", "")
		dir := fs.String("dir", ".", "")
		pos, err := parseAny(fs, args)
		if err != nil {
			return err
		}
		if len(pos) > 1 || (len(pos) == 1 && r.PR > 0) {
			return errors.New("name one branch, or pass --pr N")
		}
		if len(pos) == 1 {
			r.Target = pos[0]
		}
		if r, err = board.RequestReview(r, *dir); err != nil {
			return err
		}
		fmt.Printf("Asked for a review of %s. It is in the user's Inbox; their comments come to this session,\nand commits you add to it while they read show up in their review.\n", r.Name())

	case "open-review":
		pos, err := parseAny(fs, args)
		if err != nil {
			return err
		}
		id := os.Getenv("PI_SESSION_ID")
		if len(pos) > 0 {
			id = pos[0]
		}
		b, err := load()
		if err != nil {
			return err
		}
		v, card, err := target(b, id)
		if err != nil {
			return err
		}
		msg, err := board.OpenReview(v, card)
		if err != nil {
			return err
		}
		fmt.Println(msg)

	case "sleep", "reply":
		names := []string{"thread"}
		if cmd == "reply" {
			names = append(names, "text")
		}
		pos, err := parse(fs, args, names...)
		if err != nil {
			return err
		}
		b, err := load()
		if err != nil {
			return err
		}
		v, _, err := target(b, pos[0])
		if err != nil {
			return err
		}
		if cmd == "reply" {
			return board.Reply(v, pos[1])
		}
		return board.Sleep(v, *force)

	case "move":
		waiting := fs.String("waiting", "", "")
		pos, err := parse(fs, args, "card", "column")
		if err != nil {
			return err
		}
		return board.Move(pos[0], pos[1], *waiting)

	case "dismiss":
		it, err := item(fs, args)
		if err != nil {
			return err
		}
		return board.Dismiss(it)

	case "priority":
		pos, err := parse(fs, args, "card", "priority")
		if err != nil {
			return err
		}
		return board.SetPriority(pos[0], pos[1])

	case "rename":
		pos, err := parse(fs, args, "card", "title")
		if err != nil {
			return err
		}
		return board.SetTitle(pos[0], pos[1])

	case "rm":
		pos, err := parse(fs, args, "card")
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

	case "librarian":
		// Without Rex there is nothing to find, so an error only means "start it".
		if found, err := board.GoToLibrarian(); found {
			return err
		}
		if err := os.MkdirAll(board.StateDir(), 0o755); err != nil {
			return err
		}
		argv := []string{"pi", "--session", board.LibrarianSession(), "--name", "Librarian"}
		if librarianSkill != "" {
			argv = append(argv, "--append-system-prompt", librarianSkill)
		}
		// Keeps the rex-window-label extension from renaming the board's window.
		if err := os.Setenv("PI_LIBRARIAN", "1"); err != nil {
			return err
		}
		return replaceWith(argv)

	default:
		return fmt.Errorf("unknown command %q; see board help", cmd)
	}
	return nil
}

func printThreads(threads []board.ThreadView) {
	for _, v := range threads {
		fmt.Printf("  %-9.9s %-8s %-4s %s\n", v.Session, v.State, board.Age(v.Since), v.Title)
		if v.Review != nil {
			fmt.Printf("            asks for a review of %s: %s\n", v.Review.Name(), v.Review.Note)
		}
		for _, ch := range v.Children {
			fmt.Printf("            └ %s %s\n", ch.State, ch.Name)
		}
	}
}

// target finds a thread by its own ID or, if a card has just one, by the card's.
func target(b board.Board, id string) (v board.ThreadView, card string, err error) {
	if v, err = b.FindThread(id); err == nil {
		return v, "", nil
	}
	it, err := b.FindItem(id)
	if err != nil {
		return v, "", fmt.Errorf("no card or thread %q", id)
	}
	switch {
	case it.Needs != nil:
		v = *it.Needs
	case len(it.Threads) == 1:
		v = it.Threads[0]
	case len(it.Threads) == 0:
		return v, "", fmt.Errorf("%s has no thread yet; see board start", it.ID)
	default:
		return v, "", fmt.Errorf("%s has %d threads; name one (see board show %s)", it.ID, len(it.Threads), it.ID)
	}
	if it.Kind == "card" {
		card = it.ID
	}
	return v, card, nil
}

func item(fs *flag.FlagSet, args []string) (board.Item, error) {
	pos, err := parse(fs, args, "card")
	if err != nil {
		return board.Item{}, err
	}
	b, err := load()
	if err != nil {
		return board.Item{}, err
	}
	return b.FindItem(pos[0])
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
