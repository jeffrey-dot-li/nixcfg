package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

const wipCap = 3

// Overridden at build time via -ldflags "-X main.boardManagerSkill=..."
var boardManagerSkill = ""

type Card struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Priority    string `json:"priority"`
	Col         string `json:"col"`
	Repo        string `json:"repo"`
	Branch      string `json:"branch"`
	Worktree    string `json:"worktree"`
	Skill       string `json:"skill"`
	WaitingOn   string `json:"waiting_on"`
	PiSessionID string `json:"pi_session_id"`
	RexWindow   string `json:"rex_window"`
	RexBlock    string `json:"rex_block"`
	Sleeping    bool   `json:"sleeping"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type BoardFile struct {
	Version int    `json:"version"`
	Cards   []Card `json:"cards"`
}

type SessionItem struct {
	ID      string `json:"id"`
	Repo    string `json:"repo"`
	Title   string `json:"title"`
	MinsAgo int    `json:"mins_ago"`
	Bucket  string `json:"bucket"`
	Path    string `json:"path"`
}

var nonSlug = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
var wsRe = regexp.MustCompile(`\s+`)

func boardDir() string {
	if d := os.Getenv("BOARD_STATE_DIR"); d != "" {
		_ = os.MkdirAll(d, 0o755)
		return d
	}
	home, _ := os.UserHomeDir()
	d := filepath.Join(home, ".local", "state", "board")
	_ = os.MkdirAll(d, 0o755)
	return d
}

func boardPath() string { return filepath.Join(boardDir(), "board.json") }

func loadBoard() *BoardFile {
	raw, err := os.ReadFile(boardPath())
	if err != nil {
		return &BoardFile{Version: 1, Cards: []Card{}}
	}
	var bf BoardFile
	if json.Unmarshal(raw, &bf) != nil {
		return &BoardFile{Version: 1, Cards: []Card{}}
	}
	if bf.Cards == nil {
		bf.Cards = []Card{}
	}
	return &bf
}

func saveBoard(bf *BoardFile) {
	p := boardPath()
	raw, _ := json.MarshalIndent(bf, "", "  ")
	tmp := p + ".tmp"
	_ = os.WriteFile(tmp, append(raw, '\n'), 0o644)
	_ = os.Rename(tmp, p)
}

func nowISO() string { return time.Now().UTC().Format(time.RFC3339) }

func newID() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func findCard(bf *BoardFile, id string) *Card {
	for i := range bf.Cards {
		if bf.Cards[i].ID == id || strings.HasPrefix(bf.Cards[i].ID, id) {
			return &bf.Cards[i]
		}
	}
	fmt.Fprintf(os.Stderr, "Card not found: %s\n", id)
	os.Exit(1)
	return nil
}

func colRank(c string) int {
	for i, v := range []string{"todo", "active", "inbox", "blocked", "done"} {
		if c == v {
			return i
		}
	}
	return 9
}

func prioRank(p string) int {
	for i, v := range []string{"P0", "P1", "P2", "P3"} {
		if p == v {
			return i
		}
	}
	return 9
}

func ageStr(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return "—"
	}
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func slugify(s string) string {
	out := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-"), "-")
	if len(out) > 28 {
		out = out[:28]
	}
	if out == "" {
		return "task"
	}
	return out
}

func splitPos(args []string, count int) ([]string, []string) {
	var pos, flags []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") && len(pos) < count {
			pos = append(pos, args[i])
		} else {
			flags = append(flags, args[i])
		}
	}
	return pos, flags
}

func scanSessions(days int, repoFilter string) []SessionItem {
	root := os.Getenv("PI_SESSIONS_DIR")
	if root == "" {
		home, _ := os.UserHomeDir()
		root = filepath.Join(home, ".pi", "agent", "sessions")
	}
	dirs, err := os.ReadDir(root)
	if err != nil {
		return []SessionItem{}
	}
	var cutoff time.Time
	if days > 0 {
		cutoff = time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	}
	out := []SessionItem{}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		raw := strings.Trim(d.Name(), "-")
		parts := strings.Split(raw, "-")
		repo := parts[len(parts)-1]
		if repoFilter != "" && !strings.Contains(strings.ToLower(repo), strings.ToLower(repoFilter)) {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(root, d.Name()))
		for _, f := range files {
			if !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			full := filepath.Join(root, d.Name(), f.Name())
			fi, err := f.Info()
			if err != nil {
				continue
			}
			if !cutoff.IsZero() && fi.ModTime().Before(cutoff) {
				continue // Fast mtime skip — never opens files >30d!
			}
			mins := int(time.Since(fi.ModTime()).Minutes())
			if mins < 0 {
				mins = 0
			}
			id := strings.TrimSuffix(f.Name(), ".jsonl")
			title := id
			if fh, err := os.Open(full); err == nil {
				sc := bufio.NewScanner(fh)
				sc.Buffer(make([]byte, 64*1024), 512*1024)
				for n := 0; n < 25 && sc.Scan(); n++ {
					line := sc.Text()
					if !strings.Contains(line, `"user"`) {
						continue
					}
					var obj map[string]any
					if json.Unmarshal([]byte(line), &obj) != nil {
						continue
					}
					msg, _ := obj["message"].(map[string]any)
					if msg == nil {
						msg = obj
					}
					if msg["role"] != "user" {
						continue
					}
					var txt string
					switch c := msg["content"].(type) {
					case string:
						txt = c
					case []any:
						var sb strings.Builder
						for _, it := range c {
							if m, ok := it.(map[string]any); ok {
								if t, ok := m["text"].(string); ok {
									sb.WriteString(t)
									sb.WriteByte(' ')
								}
							}
						}
						txt = sb.String()
					}
					txt = strings.TrimSpace(wsRe.ReplaceAllString(txt, " "))
					if txt != "" && !strings.HasPrefix(txt, "/") {
						if len(txt) > 64 {
							txt = txt[:64]
						}
						title = txt
						break
					}
				}
				_ = fh.Close()
			}
			bucket := "1m+"
			switch {
			case mins < 1440:
				bucket = "today"
			case mins <= 4320:
				bucket = "1-3d"
			case mins <= 10080:
				bucket = "4-7d"
			case mins <= 43200:
				bucket = "8-30d"
			}
			out = append(out, SessionItem{ID: id, Repo: repo, Title: title, MinsAgo: mins, Bucket: bucket, Path: full})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Repo != out[j].Repo {
			return out[i].Repo < out[j].Repo
		}
		return out[i].MinsAgo < out[j].MinsAgo
	})
	return out
}

func wakeCard(bf *BoardFile, card *Card) {
	cwd := card.Worktree
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	lbl := card.Branch
	if lbl == "" {
		lbl = card.Title
		if len(lbl) > 28 {
			lbl = lbl[:28]
		}
	}
	args := []string{"window", "new", fmt.Sprintf("[%s] %s", card.Priority, lbl), "--cwd", cwd, "--json", "--", "pi"}
	if card.PiSessionID != "" {
		args = append(args, "--session", card.PiSessionID)
	}
	if out, err := exec.Command("rex", args...).Output(); err == nil {
		var resp struct {
			WindowID string `json:"window_id"`
			Window   struct {
				WindowID string `json:"window_id"`
			} `json:"window"`
		}
		if json.Unmarshal(out, &resp) == nil {
			if resp.WindowID != "" {
				card.RexWindow = resp.WindowID
			} else if resp.Window.WindowID != "" {
				card.RexWindow = resp.Window.WindowID
			}
		}
	}
	card.Sleeping = false
	card.UpdatedAt = nowISO()
	saveBoard(bf)
	fmt.Printf("Woke [%s] in %s\n", card.ID, cwd)
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: board <add|ls|move|priority|rm|start|sleep|wake|focus|sessions|tui|manager>")
		os.Exit(2)
	}
	sub := os.Args[1]
	rest := os.Args[2:]

	switch sub {
	case "add":
		pos, fargs := splitPos(rest, 1)
		fs := flag.NewFlagSet("board add", flag.ExitOnError)
		prio := fs.String("p", "P1", "")
		prioLong := fs.String("priority", "", "")
		col := fs.String("col", "todo", "")
		repo := fs.String("repo", "ARRIS", "")
		branch := fs.String("branch", "", "")
		wt := fs.String("worktree", "", "")
		skill := fs.String("skill", "", "")
		waiting := fs.String("waiting", "", "")
		sess := fs.String("session", "", "")
		asJSON := fs.Bool("json", false, "")
		_ = fs.Parse(fargs)
		if len(pos) < 1 {
			fmt.Fprintln(os.Stderr, "usage: board add <title> [flags]")
			os.Exit(2)
		}
		p := *prio
		if *prioLong != "" {
			p = *prioLong
		}
		bf := loadBoard()
		c := Card{
			ID: newID(), Title: pos[0], Priority: p, Col: *col, Repo: *repo,
			Branch: *branch, Worktree: *wt, Skill: *skill, WaitingOn: *waiting,
			PiSessionID: *sess, CreatedAt: nowISO(), UpdatedAt: nowISO(),
		}
		bf.Cards = append(bf.Cards, c)
		saveBoard(bf)
		if *asJSON {
			b, _ := json.MarshalIndent(c, "", "  ")
			fmt.Println(string(b))
		} else {
			fmt.Printf("Added [%s] (%s · %s) %s\n", c.ID, c.Priority, c.Col, c.Title)
		}

	case "ls":
		fs := flag.NewFlagSet("board ls", flag.ExitOnError)
		all := fs.Bool("all", false, "")
		asJSON := fs.Bool("json", false, "")
		_ = fs.Parse(rest)
		bf := loadBoard()
		out := []Card{}
		for _, c := range bf.Cards {
			if *all || c.Col == "active" || c.Col == "inbox" || c.Col == "blocked" {
				out = append(out, c)
			}
		}
		sort.SliceStable(out, func(i, j int) bool {
			if colRank(out[i].Col) != colRank(out[j].Col) {
				return colRank(out[i].Col) < colRank(out[j].Col)
			}
			return prioRank(out[i].Priority) < prioRank(out[j].Priority)
		})
		if *asJSON {
			b, _ := json.MarshalIndent(out, "", "  ")
			fmt.Println(string(b))
			return
		}
		if len(out) == 0 {
			fmt.Println("Board empty (pass --all to include todo/done).")
			return
		}
		for _, c := range out {
			sl := "● "
			if c.Sleeping {
				sl = "💤"
			}
			br := c.Branch
			if br == "" {
				br = "—"
			}
			fmt.Printf("%s  %-8s %s  %s %-4s %-10s %-26s %s\n", c.ID, c.Col, c.Priority, sl, ageStr(c.UpdatedAt), c.Repo, br, c.Title)
		}

	case "move":
		pos, fargs := splitPos(rest, 2)
		fs := flag.NewFlagSet("board move", flag.ExitOnError)
		waiting := fs.String("waiting", "", "")
		force := fs.Bool("force", false, "")
		_ = fs.Parse(fargs)
		if len(pos) < 2 {
			fmt.Fprintln(os.Stderr, "usage: board move <id> <col>")
			os.Exit(2)
		}
		bf := loadBoard()
		c := findCard(bf, pos[0])
		if pos[1] == "active" && c.Col != "active" && !*force {
			n := 0
			for _, x := range bf.Cards {
				if x.Col == "active" {
					n++
				}
			}
			if n >= wipCap {
				fmt.Fprintf(os.Stderr, "WIP cap (%d/%d) reached! Pass --force to override.\n", n, wipCap)
				os.Exit(1)
			}
		}
		c.Col = pos[1]
		if *waiting != "" {
			c.WaitingOn = *waiting
		}
		c.UpdatedAt = nowISO()
		saveBoard(bf)
		fmt.Printf("Moved [%s] -> %s\n", c.ID, c.Col)

	case "priority":
		if len(rest) < 2 {
			fmt.Fprintln(os.Stderr, "usage: board priority <id> <P0|P1|P2|P3>")
			os.Exit(2)
		}
		bf := loadBoard()
		c := findCard(bf, rest[0])
		c.Priority = rest[1]
		c.UpdatedAt = nowISO()
		saveBoard(bf)
		fmt.Printf("Updated [%s] priority -> %s\n", c.ID, c.Priority)

	case "rm":
		if len(rest) < 1 {
			os.Exit(2)
		}
		bf := loadBoard()
		c := findCard(bf, rest[0])
		id, title := c.ID, c.Title
		kept := []Card{}
		for _, x := range bf.Cards {
			if x.ID != id {
				kept = append(kept, x)
			}
		}
		bf.Cards = kept
		saveBoard(bf)
		fmt.Printf("Removed [%s] %s\n", id, title)

	case "start":
		pos, fargs := splitPos(rest, 1)
		fs := flag.NewFlagSet("board start", flag.ExitOnError)
		repoPath := fs.String("repo-path", "", "")
		base := fs.String("base", "", "")
		force := fs.Bool("force", false, "")
		_ = fs.Parse(fargs)
		if len(pos) < 1 {
			os.Exit(2)
		}
		bf := loadBoard()
		c := findCard(bf, pos[0])
		n := 0
		for _, x := range bf.Cards {
			if x.Col == "active" && x.ID != c.ID {
				n++
			}
		}
		if n >= wipCap && !*force {
			fmt.Fprintf(os.Stderr, "WIP cap (%d/%d) reached!\n", n, wipCap)
			os.Exit(1)
		}
		if c.Branch == "" {
			c.Branch = "task/" + slugify(c.Title)
		}
		if c.Worktree == "" && *repoPath != "" {
			wtArgs := []string{"create", c.Branch, "--repo", *repoPath, "--goal", c.Title}
			if *base != "" {
				wtArgs = append(wtArgs, "--base", *base)
			}
			out, err := exec.Command("wt", wtArgs...).Output()
			if err != nil {
				fmt.Fprintf(os.Stderr, "wt create failed: %v\n", err)
				os.Exit(1)
			}
			c.Worktree = strings.TrimSpace(string(out))
		}
		c.Col = "active"
		wakeCard(bf, c)

	case "sleep":
		if len(rest) < 1 {
			os.Exit(2)
		}
		bf := loadBoard()
		c := findCard(bf, rest[0])
		if c.RexWindow != "" {
			_ = exec.Command("rex", "window", "close", c.RexWindow).Run()
		}
		c.RexWindow = ""
		c.Sleeping = true
		c.UpdatedAt = nowISO()
		saveBoard(bf)
		fmt.Printf("Slept [%s] (0 RAM — card stays in '%s').\n", c.ID, c.Col)

	case "wake":
		if len(rest) < 1 {
			os.Exit(2)
		}
		bf := loadBoard()
		c := findCard(bf, rest[0])
		wakeCard(bf, c)

	case "focus":
		if len(rest) < 1 {
			os.Exit(2)
		}
		bf := loadBoard()
		c := findCard(bf, rest[0])
		if c.RexWindow != "" && !c.Sleeping {
			if exec.Command("rex", "window", "focus", c.RexWindow).Run() == nil {
				return
			}
		}
		wakeCard(bf, c)

	case "sessions":
		fs := flag.NewFlagSet("board sessions", flag.ExitOnError)
		days := fs.Int("days", 30, "")
		repo := fs.String("repo", "", "")
		asJSON := fs.Bool("json", false, "")
		_ = fs.Parse(rest)
		items := scanSessions(*days, *repo)
		if *asJSON {
			b, _ := json.MarshalIndent(items, "", "  ")
			fmt.Println(string(b))
			return
		}
		if len(items) == 0 {
			fmt.Printf("No Pi sessions active in last %d days.\n", *days)
			return
		}
		cur := ""
		for _, it := range items {
			if it.Repo != cur {
				cur = it.Repo
				fmt.Printf("\n=== %s ===\n", cur)
			}
			idShort := it.ID
			if len(idShort) > 12 {
				idShort = idShort[:12]
			}
			fmt.Printf("  [%-5s] %s  %s\n", it.Bucket, idShort, it.Title)
		}

	case "tui":
		bin, err := exec.LookPath("board-tui")
		if err != nil {
			fmt.Fprintln(os.Stderr, "board-tui not found on PATH")
			os.Exit(1)
		}
		_ = syscall.Exec(bin, append([]string{"board-tui"}, rest...), os.Environ())

	case "manager":
		bin, err := exec.LookPath("pi")
		if err != nil {
			fmt.Fprintln(os.Stderr, "pi not found on PATH")
			os.Exit(1)
		}
		sessFile := filepath.Join(boardDir(), "manager-session.jsonl")
		argv := []string{"pi", "--session", sessFile, "--name", "Board Manager"}
		if boardManagerSkill != "" {
			if _, err := os.Stat(boardManagerSkill); err == nil {
				argv = append(argv, "--append-system-prompt", boardManagerSkill)
			}
		}
		_ = syscall.Exec(bin, argv, os.Environ())

	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand: %s\n", sub)
		os.Exit(2)
	}
}
