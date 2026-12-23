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
	"slices"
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
	// BaseCommit is where the branch started. While HEAD is still there the
	// worktree has no work yet, which is not the same as merged.
	BaseCommit string `json:"base_commit"`
	CreatedAt  string `json:"created_at"`
}

type ManagedEntry struct {
	Repo          string `json:"repo"`
	Branch        string `json:"branch"`
	Path          string `json:"path"`
	CanonicalRepo string `json:"canonical_repo"`
	OwnerPID      int    `json:"owner_pid"`
	InUse         bool   `json:"in_use"`
	OwnerSession  string `json:"owner_session"`
	Port          int    `json:"port"`
	Dirty         bool   `json:"dirty"`
	Merged        bool   `json:"merged"`
	Empty         bool   `json:"empty"`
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

// processDirs returns the working directory of every process of this user. A
// recorded owner PID says little: the shell that ran `wt create` is soon gone,
// while Pi, an editor or a build may still be in the worktree.
func processDirs() ([]string, error) {
	var dirs []string
	if links, _ := filepath.Glob("/proc/[0-9]*/cwd"); len(links) > 0 {
		for _, l := range links {
			if d, err := os.Readlink(l); err == nil {
				dirs = append(dirs, d)
			}
		}
		return dirs, nil
	}
	// lsof exits 1 when it could not read some process, so go by its output.
	out, err := exec.Command("lsof", "-w", "-a", "-d", "cwd", "-u", fmt.Sprint(os.Getuid()), "-Fn").Output()
	for _, line := range strings.Split(string(out), "\n") {
		if d, ok := strings.CutPrefix(line, "n"); ok {
			dirs = append(dirs, d)
		}
	}
	if len(dirs) == 0 {
		return nil, fmt.Errorf("cannot list processes with lsof: %v", err)
	}
	return dirs, nil
}

func inUse(path string, dirs []string) bool {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	for _, d := range dirs {
		if d == path || strings.HasPrefix(d, path+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

// mergedPR reports whether a merged pull request had exactly this commit as its
// head. Squash merges leave the branch's own commits out of the main branch, so
// git alone cannot tell.
func mergedPR(path, branch string) bool {
	head, err := runIn(path, "git", "rev-parse", "HEAD")
	if err != nil || branch == "" {
		return false
	}
	cmd := exec.Command("gh", "pr", "list", "--head", branch, "--state", "merged", "--json", "headRefOid", "--jq", ".[].headRefOid")
	cmd.Dir = path
	out, err := cmd.Output()
	return err == nil && slices.Contains(strings.Fields(string(out)), head)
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
	dirs, err := processDirs()
	if err != nil {
		fmt.Fprintln(os.Stderr, "wt:", err)
		os.Exit(1)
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
			st, stErr := runIn(wpath, "git", "status", "--porcelain")
			head, _ := runIn(wpath, "git", "rev-parse", "HEAD")
			br, _ := runIn(wpath, "git", "branch", "--show-current")
			if br == "" {
				br = own.Branch
			}
			base := detectBase(wpath)
			merged := false
			if base != "HEAD" {
				_, err := runIn(wpath, "git", "merge-base", "--is-ancestor", "HEAD", base)
				merged = err == nil && head != own.BaseCommit
			}
			out = append(out, ManagedEntry{
				Repo:          rd.Name(),
				Branch:        br,
				Path:          wpath,
				CanonicalRepo: own.CanonicalRepo,
				OwnerPID:      own.OwnerPID,
				InUse:         inUse(wpath, dirs) || pidAlive(own.OwnerPID),
				OwnerSession:  own.OwnerSession,
				Port:          own.Port,
				Dirty:         stErr != nil || st != "",
				Empty:         head != "" && head == own.BaseCommit,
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

// parseOne reads flags before and after one positional argument.
func parseOne(fs *flag.FlagSet, args []string) string {
	_ = fs.Parse(args)
	pos := fs.Arg(0)
	if fs.NArg() > 1 {
		_ = fs.Parse(fs.Args()[1:])
		if fs.NArg() > 0 {
			fmt.Fprintf(os.Stderr, "%s: unexpected argument %q\n", fs.Name(), fs.Arg(0))
			os.Exit(2)
		}
	}
	return pos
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
		fs := flag.NewFlagSet("wt create", flag.ExitOnError)
		repoFlag := fs.String("repo", "", "")
		baseFlag := fs.String("base", "", "")
		sessFlag := fs.String("session", "", "")
		pidFlag := fs.Int("pid", 0, "")
		goalFlag := fs.String("goal", "", "")
		asJSON := fs.Bool("json", false, "")
		branch := parseOne(fs, rest)
		if branch == "" {
			fmt.Fprintln(os.Stderr, "usage: wt create <branch> [flags]")
			os.Exit(2)
		}
		repo := repoTop(*repoFlag)
		repoName := filepath.Base(repo)
		slug := slugify(branch)
		dest := filepath.Join(wtRoot(), repoName, slug)
		_ = os.MkdirAll(filepath.Dir(dest), 0o755)
		baseCommit := ""
		if _, err := os.Stat(dest); err == nil {
			// Two branch names can have the same directory name (feat/x and feat-x).
			if cur, _ := runIn(dest, "git", "branch", "--show-current"); cur != branch {
				fmt.Fprintf(os.Stderr, "wt: %s already has branch %q checked out\n", dest, cur)
				os.Exit(2)
			}
			dirs, err := processDirs()
			own := loadOwner(dest)
			if err != nil || inUse(dest, dirs) || (own != nil && pidAlive(own.OwnerPID)) {
				fmt.Fprintf(os.Stderr, "wt: %s is in use by another process\n", dest)
				os.Exit(2)
			}
			if own != nil {
				baseCommit = own.BaseCommit
			}
		} else {
			base := *baseFlag
			if base == "" {
				base = detectBase(repo)
			}
			if _, err := runIn(repo, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
				mustRunIn(repo, "git", "worktree", "add", dest, branch)
			} else {
				mustRunIn(repo, "git", "worktree", "add", "--no-track", "-b", branch, dest, base)
				baseCommit = mustRunIn(dest, "git", "rev-parse", "HEAD")
			}
		}
		ensureContextExcluded(dest)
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
			OwnerPID:      *pidFlag,
			RexWindow:     os.Getenv("REX_WINDOW"),
			RexBlock:      os.Getenv("REX_BLOCK"),
			Port:          allocPort(repoName, slug),
			Goal:          *goalFlag,
			BaseCommit:    baseCommit,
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
			st := "idle"
			if it.InUse {
				st = "used"
			}
			dirty := "clean"
			if it.Dirty {
				dirty = "dirty"
			}
			merged := "unmerged"
			if it.Merged {
				merged = "merged"
			} else if it.Empty {
				merged = "empty"
			}
			fmt.Printf("%-14s %-30s %-5s %-6s %-9s port=%-5d %s\n", it.Repo, it.Branch, st, dirty, merged, it.Port, it.Path)
		}

	case "claim":
		fs := flag.NewFlagSet("wt claim", flag.ExitOnError)
		sessFlag := fs.String("session", "", "")
		pidFlag := fs.Int("pid", 0, "")
		force := fs.Bool("force", false, "")
		target := parseOne(fs, rest)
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
		own.OwnerPID = *pidFlag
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
			if it.InUse {
				continue
			}
			if it.Dirty {
				flagged++
				fmt.Printf("[SKIP dirty]    %s/%s  (%s)\n", it.Repo, it.Branch, it.Path)
				continue
			}
			if it.Empty && !*unmerged {
				flagged++
				fmt.Printf("[SKIP no work]  %s/%s  (%s)\n", it.Repo, it.Branch, it.Path)
				continue
			}
			if !it.Merged && !*unmerged && !mergedPR(it.Path, it.Branch) {
				flagged++
				fmt.Printf("[SKIP unmerged] %s/%s  (%s)\n", it.Repo, it.Branch, it.Path)
				continue
			}
			if *dry {
				fmt.Printf("[WOULD REMOVE]  %s/%s  (%s)\n", it.Repo, it.Branch, it.Path)
				removed++
				continue
			}
			// git refuses when something changed since the check, so its answer
			// is final: never delete the directory behind its back.
			if out, err := runIn(it.Path, "git", "worktree", "remove", it.Path); err != nil {
				flagged++
				fmt.Printf("[SKIP failed]   %s/%s: %s\n", it.Repo, it.Branch, out)
				continue
			}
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
