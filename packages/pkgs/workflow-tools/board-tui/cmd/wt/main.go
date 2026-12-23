package main

import (
	"crypto/sha256"
	"encoding/binary"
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

type OwnerMeta struct {
	Branch        string `json:"branch"`
	RepoName      string `json:"repo_name"`
	CanonicalRepo string `json:"canonical_repo"`
	WorktreePath  string `json:"worktree_path"`
	OwnerSession  string `json:"owner_session"`
	OwnerPID      int    `json:"owner_pid"`
	RexWindow     string `json:"rex_window"`
	RexBlock      string `json:"rex_block"`
	Port          int    `json:"port"`
	Goal          string `json:"goal"`
	CreatedAt     string `json:"created_at"`
}

type ManagedEntry struct {
	Repo          string `json:"repo"`
	Branch        string `json:"branch"`
	Path          string `json:"path"`
	CanonicalRepo string `json:"canonical_repo"`
	OwnerPID      int    `json:"owner_pid"`
	OwnerAlive    bool   `json:"owner_alive"`
	OwnerSession  string `json:"owner_session"`
	Port          int    `json:"port"`
	Dirty         bool   `json:"dirty"`
	Merged        bool   `json:"merged"`
	Goal          string `json:"goal"`
}

var nonSlug = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func wtRoot() string {
	if v := os.Getenv("WT_ROOT"); v != "" {
		p, _ := filepath.Abs(v)
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "worktrees")
}

func runIn(dir string, args ...string) (string, error) {
	cmd := exec.Command(args[0], args[1:]...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func mustRunIn(dir string, args ...string) string {
	out, err := runIn(dir, args...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error running %s: %s\n", strings.Join(args, " "), out)
		os.Exit(1)
	}
	return out
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func slugify(branch string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.TrimSpace(branch), "-"), "-")
	if len(s) > 64 {
		s = s[:64]
	}
	if s == "" {
		return "wt"
	}
	return s
}

func allocPort(repo, slug string) int {
	sum := sha256.Sum256([]byte(repo + "/" + slug))
	return 5100 + int(binary.BigEndian.Uint32(sum[:4])%900)
}

func repoTop(path string) string {
	cwd := path
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	p, _ := filepath.Abs(mustRunIn(cwd, "git", "rev-parse", "--show-toplevel"))
	return p
}

func gitDirOf(path string) string {
	gd := mustRunIn(path, "git", "rev-parse", "--git-dir")
	if filepath.IsAbs(gd) {
		return gd
	}
	p, _ := filepath.Abs(filepath.Join(path, gd))
	return p
}

func loadOwner(wtPath string) *OwnerMeta {
	raw, err := os.ReadFile(filepath.Join(gitDirOf(wtPath), "wt-owner.json"))
	if err != nil {
		return nil
	}
	var m OwnerMeta
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return &m
}

func saveOwner(wtPath string, m *OwnerMeta) {
	p := filepath.Join(gitDirOf(wtPath), "wt-owner.json")
	raw, _ := json.MarshalIndent(m, "", "  ")
	tmp := p + ".tmp"
	_ = os.WriteFile(tmp, append(raw, '\n'), 0o644)
	_ = os.Rename(tmp, p)
}

func detectBase(repo string) string {
	for _, ref := range []string{"origin/main", "origin/master", "main", "master"} {
		if _, err := runIn(repo, "git", "rev-parse", "--verify", "--quiet", ref); err == nil {
			return ref
		}
	}
	return "HEAD"
}

func ensureContextExcluded(wtPath string) {
	_ = os.MkdirAll(filepath.Join(wtPath, ".context"), 0o755)
	common := mustRunIn(wtPath, "git", "rev-parse", "--git-common-dir")
	if !filepath.IsAbs(common) {
		common = filepath.Join(wtPath, common)
	}
	excl := filepath.Join(common, "info", "exclude")
	_ = os.MkdirAll(filepath.Dir(excl), 0o755)
	existing, _ := os.ReadFile(excl)
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == ".context/" {
			return
		}
	}
	f, err := os.OpenFile(excl, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		if len(existing) > 0 && existing[len(existing)-1] != '\n' {
			_, _ = f.WriteString("\n")
		}
		_, _ = f.WriteString(".context/\n")
		_ = f.Close()
	}
}

func iterManaged() []ManagedEntry {
	root := wtRoot()
	repos, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []ManagedEntry
	for _, rd := range repos {
		if !rd.IsDir() {
			continue
		}
		rpath := filepath.Join(root, rd.Name())
		wts, _ := os.ReadDir(rpath)
		for _, wd := range wts {
			if !wd.IsDir() {
				continue
			}
			wpath := filepath.Join(rpath, wd.Name())
			if _, err := os.Stat(filepath.Join(wpath, ".git")); err != nil {
				continue
			}
			own := loadOwner(wpath)
			if own == nil {
				own = &OwnerMeta{}
			}
			st, _ := runIn(wpath, "git", "status", "--porcelain")
			br, _ := runIn(wpath, "git", "branch", "--show-current")
			if br == "" {
				br = own.Branch
			}
			base := detectBase(wpath)
			merged := false
			if base != "HEAD" {
				_, err := runIn(wpath, "git", "merge-base", "--is-ancestor", "HEAD", base)
				merged = err == nil
			}
			out = append(out, ManagedEntry{
				Repo:          rd.Name(),
				Branch:        br,
				Path:          wpath,
				CanonicalRepo: own.CanonicalRepo,
				OwnerPID:      own.OwnerPID,
				OwnerAlive:    pidAlive(own.OwnerPID),
				OwnerSession:  own.OwnerSession,
				Port:          own.Port,
				Dirty:         st != "",
				Merged:        merged,
				Goal:          own.Goal,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Repo != out[j].Repo {
			return out[i].Repo < out[j].Repo
		}
		return out[i].Branch < out[j].Branch
	})
	return out
}

func splitPositional(args []string) (string, []string) {
	var pos string
	var flags []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") && pos == "" {
			pos = args[i]
		} else {
			flags = append(flags, args[i])
		}
	}
	return pos, flags
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: wt <create|ls|claim|gc|check-canonical> [args]")
		os.Exit(2)
	}
	sub := os.Args[1]
	rest := os.Args[2:]

	switch sub {
	case "create":
		branch, fargs := splitPositional(rest)
		fs := flag.NewFlagSet("wt create", flag.ExitOnError)
		repoFlag := fs.String("repo", "", "")
		baseFlag := fs.String("base", "", "")
		sessFlag := fs.String("session", "", "")
		pidFlag := fs.Int("pid", 0, "")
		goalFlag := fs.String("goal", "", "")
		asJSON := fs.Bool("json", false, "")
		_ = fs.Parse(fargs)
		if branch == "" {
			fmt.Fprintln(os.Stderr, "usage: wt create <branch> [flags]")
			os.Exit(2)
		}
		repo := repoTop(*repoFlag)
		repoName := filepath.Base(repo)
		slug := slugify(branch)
		dest := filepath.Join(wtRoot(), repoName, slug)
		_ = os.MkdirAll(filepath.Dir(dest), 0o755)
		if _, err := os.Stat(dest); err == nil {
			own := loadOwner(dest)
			if own != nil && pidAlive(own.OwnerPID) && own.OwnerSession != *sessFlag {
				fmt.Fprintf(os.Stderr, "Worktree %s is actively owned by PID %d (session %s). Refusing to collide.\n", dest, own.OwnerPID, own.OwnerSession)
				os.Exit(2)
			}
		} else {
			base := *baseFlag
			if base == "" {
				base = detectBase(repo)
			}
			if _, err := runIn(repo, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
				mustRunIn(repo, "git", "worktree", "add", dest, branch)
			} else {
				mustRunIn(repo, "git", "worktree", "add", "-b", branch, dest, base)
			}
		}
		ensureContextExcluded(dest)
		pid := *pidFlag
		if pid == 0 {
			pid = os.Getppid()
		}
		sess := *sessFlag
		if sess == "" {
			sess = os.Getenv("PI_SESSION_ID")
		}
		meta := &OwnerMeta{
			Branch:        branch,
			RepoName:      repoName,
			CanonicalRepo: repo,
			WorktreePath:  dest,
			OwnerSession:  sess,
			OwnerPID:      pid,
			RexWindow:     os.Getenv("REX_WINDOW"),
			RexBlock:      os.Getenv("REX_BLOCK"),
			Port:          allocPort(repoName, slug),
			Goal:          *goalFlag,
			CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		}
		saveOwner(dest, meta)
		if *asJSON {
			b, _ := json.MarshalIndent(meta, "", "  ")
			fmt.Println(string(b))
		} else {
			fmt.Println(dest)
		}

	case "ls":
		fs := flag.NewFlagSet("wt ls", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "")
		_ = fs.Parse(rest)
		items := iterManaged()
		if *asJSON {
			if items == nil {
				items = []ManagedEntry{}
			}
			b, _ := json.MarshalIndent(items, "", "  ")
			fmt.Println(string(b))
			return
		}
		if len(items) == 0 {
			fmt.Printf("No managed worktrees in %s\n", wtRoot())
			return
		}
		for _, it := range items {
			st := "DEAD"
			if it.OwnerAlive {
				st = "LIVE"
			}
			dirty := "clean"
			if it.Dirty {
				dirty = "dirty"
			}
			merged := "unmerged"
			if it.Merged {
				merged = "merged"
			}
			fmt.Printf("%-14s %-30s %-5s %-6s %-9s port=%-5d %s\n", it.Repo, it.Branch, st, dirty, merged, it.Port, it.Path)
		}

	case "claim":
		target, fargs := splitPositional(rest)
		fs := flag.NewFlagSet("wt claim", flag.ExitOnError)
		sessFlag := fs.String("session", "", "")
		pidFlag := fs.Int("pid", 0, "")
		force := fs.Bool("force", false, "")
		_ = fs.Parse(fargs)
		if _, err := os.Stat(target); err != nil {
			found := ""
			for _, it := range iterManaged() {
				if it.Branch == target {
					found = it.Path
					break
				}
			}
			if found == "" {
				fmt.Fprintf(os.Stderr, "Worktree not found: %s\n", target)
				os.Exit(1)
			}
			target = found
		}
		own := loadOwner(target)
		if own == nil {
			own = &OwnerMeta{}
		}
		mySess := *sessFlag
		if mySess == "" {
			mySess = os.Getenv("PI_SESSION_ID")
		}
		if pidAlive(own.OwnerPID) && own.OwnerSession != "" && own.OwnerSession != mySess && !*force {
			fmt.Fprintf(os.Stderr, "Refusing to claim %s: live owner PID %d (session %s).\n", target, own.OwnerPID, own.OwnerSession)
			os.Exit(2)
		}
		own.OwnerSession = mySess
		if *pidFlag != 0 {
			own.OwnerPID = *pidFlag
		} else {
			own.OwnerPID = os.Getppid()
		}
		if b := os.Getenv("REX_BLOCK"); b != "" {
			own.RexBlock = b
		}
		saveOwner(target, own)
		fmt.Printf("Claimed %s\n", target)

	case "gc":
		fs := flag.NewFlagSet("wt gc", flag.ExitOnError)
		dry := fs.Bool("dry-run", false, "")
		unmerged := fs.Bool("include-unmerged", false, "")
		_ = fs.Parse(rest)
		removed, flagged := 0, 0
		for _, it := range iterManaged() {
			if it.OwnerAlive {
				continue
			}
			if it.Dirty {
				flagged++
				fmt.Printf("[SKIP dirty]    %s/%s  (%s)\n", it.Repo, it.Branch, it.Path)
				continue
			}
			if !it.Merged && !*unmerged {
				flagged++
				fmt.Printf("[SKIP unmerged] %s/%s  (%s)\n", it.Repo, it.Branch, it.Path)
				continue
			}
			if *dry {
				fmt.Printf("[WOULD REMOVE]  %s/%s  (%s)\n", it.Repo, it.Branch, it.Path)
				removed++
				continue
			}
			if it.CanonicalRepo != "" {
				_, _ = runIn(it.CanonicalRepo, "git", "worktree", "remove", it.Path)
				_, _ = runIn(it.CanonicalRepo, "git", "worktree", "prune")
			}
			_ = os.RemoveAll(it.Path)
			fmt.Printf("[REMOVED]       %s/%s\n", it.Repo, it.Branch)
			removed++
		}
		fmt.Printf("wt gc: %d removed, %d flagged.\n", removed, flagged)

	case "check-canonical":
		p := ""
		if len(rest) > 0 {
			p = rest[0]
		}
		top := repoTop(p)
		isManaged := strings.HasPrefix(top, wtRoot()+string(os.PathSeparator))
		fi, err := os.Stat(filepath.Join(top, ".git"))
		_, marked := os.Stat(filepath.Join(top, ".git", "wt-canonical"))
		if marked == nil || (!isManaged && err == nil && fi.IsDir()) {
			fmt.Printf("canonical: %s\n", top)
			os.Exit(1)
		}
		fmt.Printf("worktree: %s\n", top)

	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand: %s\n", sub)
		os.Exit(2)
	}
}
