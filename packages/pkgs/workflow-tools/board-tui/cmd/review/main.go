// Command review puts a branch or PR into this checkout as uncommitted
// changes: HEAD and the index sit on the review base, the working tree is the
// reviewed commit. `review done` puts everything back.
//
// It never runs a merge, `git reset --hard` or `git clean`, so it cannot hit a
// merge conflict and does not delete work. Edits made while reviewing are
// moved to a stash when the review ends.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const usage = `Usage:
  review <branch>    [--base REF] [--since SHA | --delta] [--agent-block ID] [--no-nvim]
  review pr <number> [--base REF] [--since SHA | --delta] [--no-nvim]
  review status
  review done

Start:
  --base REF          diff against the merge base with REF (default: the PR's base, or origin's default branch)
  --delta             only what changed since the round you last flushed (Space R s in nvim)
  --since SHA         only what changed since SHA
  --agent-block ID    Rex block that receives the comments
  --untracked         start although there are untracked files (they are left alone)
  --discard-comments  drop unsent comments
Done:
  --discard-comments  drop unsent comments
  --force             HEAD was moved during the review: forget the review, leave the checkout as it is
`

// ReviewState is shared with review_mode.lua. A state without HeadSHA was
// created by nvim for comments outside a review; the checkout is then the
// user's own and must not be touched.
type ReviewState struct {
	Kind         string          `json:"kind"`
	Target       string          `json:"target"`
	Title        string          `json:"title"`
	PRNumber     *int            `json:"pr_number"`
	BaseRef      string          `json:"base_ref"`
	BaseSHA      string          `json:"base_sha"`
	HeadSHA      string          `json:"head_sha"`
	PrevHeadSHA  string          `json:"prev_head_sha,omitempty"`
	Round        int             `json:"round"`
	Scope        string          `json:"scope"`
	AgentBlock   string          `json:"agent_block"`
	ReturnBranch string          `json:"return_branch"` // empty: HEAD was detached
	ReturnSHA    string          `json:"return_sha"`
	Untracked    []string        `json:"untracked"` // untracked before the reviewer did anything
	UpdatedAt    string          `json:"updated_at"`
	Comments     json.RawMessage `json:"comments"`
}

func (st *ReviewState) pending() int {
	var cms []any
	_ = json.Unmarshal(st.Comments, &cms)
	return len(cms)
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "review: "+format+"\n", a...)
	os.Exit(1)
}

func notef(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "note: "+format+"\n", a...)
}

// run returns stdout only; stderr goes into the error, so a warning can never
// end up in a SHA or in JSON.
func run(args ...string) (string, error) {
	cmd := exec.Command(args[0], args[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return strings.TrimSpace(stdout.String()), errors.New(strings.Join(args, " ") + ": " + msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func git(args ...string) (string, error) {
	return run(append([]string{"git"}, args...)...)
}

func mustGit(args ...string) string {
	out, err := git(args...)
	if err != nil {
		fatalf("%v", err)
	}
	return out
}

func commit(ref string) (string, error) {
	return git("rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
}

func gitPath(name string) string {
	return filepath.Join(mustGit("rev-parse", "--absolute-git-dir"), name)
}

func statePath() string { return gitPath("review-state.json") }

func loadState() *ReviewState {
	raw, err := os.ReadFile(statePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var st ReviewState
	if err == nil {
		err = json.Unmarshal(raw, &st)
	}
	if err != nil {
		fatalf("cannot read %s: %v", statePath(), err)
	}
	return &st
}

func saveState(st *ReviewState) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := statePath() + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, statePath())
}

// changedPaths lists changes against HEAD, split into tracked and untracked.
func changedPaths() (tracked, untracked []string) {
	cmd := exec.Command("git", "status", "--porcelain", "-z", "--no-renames", "--untracked-files=normal")
	out, err := cmd.Output()
	if err != nil {
		fatalf("git status: %v", err)
	}
	for _, e := range strings.Split(string(out), "\x00") {
		if len(e) < 4 {
			continue
		}
		if e[:2] == "??" {
			untracked = append(untracked, e[3:])
		} else {
			tracked = append(tracked, e[3:])
		}
	}
	return tracked, untracked
}

func detectBase() string {
	if ref, err := git("symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if _, err := commit(ref); err == nil {
			return ref
		}
	}
	for _, ref := range []string{"origin/main", "origin/master", "main", "master"} {
		if _, err := commit(ref); err == nil {
			return ref
		}
	}
	fatalf("cannot tell which branch to compare against; pass --base REF")
	return ""
}

// fetchBranch updates refs/remotes/origin/<name>.
func fetchBranch(name string) error {
	_, err := git("fetch", "--quiet", "origin", "+refs/heads/"+name+":refs/remotes/origin/"+name)
	return err
}

func fetchBase(ref string) {
	if name, ok := strings.CutPrefix(ref, "origin/"); ok {
		if err := fetchBranch(name); err != nil {
			notef("could not update %s, using the local copy (%v)", ref, err)
		}
	}
}

// resolveBranch finds the commit to review. A local branch wins (agents commit
// in worktrees of this repo and may not have pushed); otherwise origin's.
func resolveBranch(target string) string {
	if name, ok := strings.CutPrefix(target, "origin/"); ok {
		fetchBase(target)
		target = "refs/remotes/origin/" + name
	} else if _, err := commit("refs/heads/" + target); err == nil {
		local := mustGit("rev-parse", "refs/heads/"+target)
		_ = fetchBranch(target)
		if remote, err := commit("refs/remotes/origin/" + target); err == nil && remote != local {
			if n, _ := git("rev-list", "--count", local+".."+remote); n != "0" {
				notef("origin/%s has %s commit(s) that your local %s lacks; use `review origin/%s` to review those", target, n, target, target)
			}
		}
		return local
	} else if sha, err := commit(target); err == nil {
		return sha // a tag or SHA
	} else {
		fetchErr := fetchBranch(target)
		if _, err := commit("refs/remotes/origin/" + target); err != nil {
			fatalf("no branch %q locally or on origin (%v)", target, fetchErr)
		}
		target = "refs/remotes/origin/" + target
	}
	sha, err := commit(target)
	if err != nil {
		fatalf("no such branch: %s", target)
	}
	return sha
}

// deltaBase is the commit to diff head against to see only what the author did
// after since. If the branch was rebased or merged its base in the meantime,
// diffing against since directly would also show everybody else's changes, so
// apply those to since first.
func deltaBase(since, mergeBase, head string) string {
	if _, err := git("merge-base", "--is-ancestor", mergeBase, since); err == nil {
		return since
	}
	tree, err := git("merge-tree", "--write-tree", since, mergeBase)
	if err == nil {
		var sha string
		sha, err = git("-c", "user.name=review", "-c", "user.email=review@localhost", "commit-tree", tree,
			"-p", since, "-p", mergeBase, "-m", "review: last reviewed version on the current base")
		if err == nil {
			return sha
		}
	}
	notef("the last reviewed version does not merge cleanly with the current base, so this diff also contains changes from the base branch")
	return since
}

// enter shows head as uncommitted changes on top of base.
func enter(base, head string) error {
	// --no-overwrite-ignore: an ignored local file (.env) that the branch
	// tracks must stop the review, not be replaced.
	if _, err := git("switch", "--quiet", "--detach", "--no-overwrite-ignore", head); err != nil {
		return err
	}
	// -N keeps new files visible to `git diff`, gitsigns and diff viewers.
	_, err := git("reset", "--quiet", "--mixed", "-N", base)
	return err
}

// leave returns to the checkout the review started from.
func leave(st *ReviewState) {
	if _, err := git("symbolic-ref", "--quiet", "HEAD"); err == nil || mustGit("rev-parse", "HEAD") != st.BaseSHA {
		fatalf("HEAD was moved during the review of %s (switched branch or committed), so I am not touching this checkout.\n"+
			"Keep any commit you made (git branch NAME), go back to your branch, then run: review done --force", st.Target)
	}
	// On top of the reviewed commit, only the reviewer's own edits are left.
	mustGit("reset", "--quiet", "--mixed", st.HeadSHA)
	edits, untracked := changedPaths()
	for _, p := range untracked {
		if !slices.Contains(st.Untracked, p) {
			edits = append(edits, p)
		}
	}
	if len(edits) > 0 {
		args := []string{"--literal-pathspecs", "stash", "push", "--quiet", "--include-untracked",
			"-m", fmt.Sprintf("review edits on %s (%.10s)", st.Target, st.HeadSHA), "--"}
		if _, err := git(append(args, edits...)...); err != nil {
			_, _ = git("reset", "--quiet", "--mixed", "-N", st.BaseSHA)
			fatalf("could not stash the edits you made during the review, so nothing was changed: %v", err)
		}
		fmt.Printf("You edited %d path(s) during the review; saved as stash@{0}: %s\n", len(edits), strings.Join(edits, " "))
		if left, _ := changedPaths(); len(left) > 0 {
			_, _ = git("reset", "--quiet", "--mixed", "-N", st.BaseSHA)
			fatalf("git stash cannot save the changes inside these (submodules?); commit or undo them there and try again: %s", strings.Join(left, " "))
		}
	}

	var err error
	if st.ReturnBranch != "" {
		if _, err = git("switch", "--quiet", "--no-overwrite-ignore", st.ReturnBranch); err != nil && st.ReturnSHA != "" {
			notef("cannot return to %s (%v); leaving HEAD detached at its commit", st.ReturnBranch, err)
		}
	}
	if (st.ReturnBranch == "" || err != nil) && st.ReturnSHA != "" {
		_, err = git("switch", "--quiet", "--detach", "--no-overwrite-ignore", st.ReturnSHA)
	}
	if err != nil {
		_, _ = git("reset", "--quiet", "--mixed", "-N", st.BaseSHA)
		fatalf("%v", err)
	}
	forget(st)
}

func forget(st *ReviewState) {
	if err := os.Remove(statePath()); err != nil {
		fatalf("%v", err)
	}
	_ = os.Remove(gitPath("review-last-batch.md")) // written by review_mode.lua
	if st.PRNumber != nil {
		_, _ = git("update-ref", "-d", prRef(*st.PRNumber))
	}
}

func prRef(n int) string { return fmt.Sprintf("refs/review/pr-%d", n) }

func refuseUnsent(st *ReviewState, why string) {
	if n := st.pending(); n > 0 {
		fatalf("%d unsent comment(s) on %s %s. Send them first (Space R s in nvim), or pass --discard-comments.", n, st.Target, why)
	}
}

func status() {
	st := loadState()
	if st == nil {
		fmt.Println("No active review.")
		return
	}
	if st.HeadSHA == "" {
		fmt.Printf("No active review; %d unsent comment(s) on this checkout (%s).\n", st.pending(), st.Target)
		return
	}
	title := st.Target
	if st.Title != "" && st.Title != st.Target {
		title += ": " + st.Title
	}
	fmt.Printf("Target:   %s (%s)\n", title, st.Kind)
	fmt.Printf("Round:    %d (%s)\n", st.Round, st.Scope)
	fmt.Printf("Base SHA: %.10s (%s)\n", st.BaseSHA, st.BaseRef)
	fmt.Printf("Head SHA: %.10s\n", st.HeadSHA)
	if st.PrevHeadSHA != "" {
		fmt.Printf("Prev SHA: %.10s\n", st.PrevHeadSHA)
	}
	if st.AgentBlock != "" {
		fmt.Printf("Agent:    rex block %s\n", st.AgentBlock)
	}
	fmt.Printf("Comments: %d pending\n", st.pending())
}

func done(args []string) {
	fs := newFlags("review done")
	force := fs.Bool("force", false, "")
	discard := fs.Bool("discard-comments", false, "")
	if len(parse(fs, args)) > 0 {
		fatalf("`review done` takes no argument")
	}
	st := loadState()
	if st == nil {
		fatalf("no active review")
	}
	if !*discard {
		refuseUnsent(st, "would be lost")
	}
	if st.HeadSHA == "" || *force {
		forget(st)
		fmt.Println("Review forgotten; the checkout was left as it is.")
		return
	}
	leave(st)
	ret := st.ReturnBranch
	if ret == "" {
		ret = fmt.Sprintf("%.10s (detached)", st.ReturnSHA)
	}
	fmt.Printf("Review finished, returned to %s.\n", ret)
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	return fs
}

// parse accepts flags before and after positional arguments.
func parse(fs *flag.FlagSet, args []string) (pos []string) {
	for {
		_ = fs.Parse(args)
		if fs.NArg() == 0 {
			return pos
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func start(args []string) {
	fs := newFlags("review")
	baseFlag := fs.String("base", "", "")
	since := fs.String("since", "", "")
	delta := fs.Bool("delta", false, "")
	agentBlock := fs.String("agent-block", "", "")
	noNvim := fs.Bool("no-nvim", false, "")
	allowUntracked := fs.Bool("untracked", false, "")
	discard := fs.Bool("discard-comments", false, "")
	pos := parse(fs, args)

	st := &ReviewState{Kind: "agent", Round: 1, Scope: "full", Comments: json.RawMessage("[]")}
	if len(pos) == 2 && pos[0] == "pr" {
		n, err := strconv.Atoi(pos[1])
		if err != nil || n <= 0 {
			fatalf("invalid PR number: %s", pos[1])
		}
		st.Kind, st.PRNumber, pos = "pr", &n, pos[1:]
	}
	if len(pos) != 1 || (pos[0] == "pr" && st.Kind != "pr") {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if *delta && *since != "" {
		fatalf("--delta and --since exclude each other")
	}
	st.Target, st.Title = pos[0], pos[0]

	prev := loadState()
	active := prev != nil && prev.HeadSHA != ""
	same := active && prev.Kind == st.Kind && prev.Target == st.Target
	if same {
		st.Round, st.PrevHeadSHA, st.AgentBlock = prev.Round, prev.PrevHeadSHA, prev.AgentBlock
	}
	if *agentBlock != "" {
		st.AgentBlock = *agentBlock
	}
	if !active {
		tracked, untracked := changedPaths()
		if len(tracked) > 0 {
			fatalf("uncommitted changes in this checkout; commit or stash them first:\n  %s", strings.Join(tracked, "\n  "))
		}
		if len(untracked) > 0 && !*allowUntracked {
			fatalf("untracked files would show up in the review; move them, or pass --untracked to start anyway:\n  %s", strings.Join(untracked, "\n  "))
		}
		if b, err := git("symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
			st.ReturnBranch = b
		}
		sha, err := commit("HEAD")
		if err != nil {
			fatalf("this repository has no commits yet")
		}
		st.ReturnSHA = sha
	} else {
		st.ReturnBranch, st.ReturnSHA = prev.ReturnBranch, prev.ReturnSHA
	}

	// Work out base and head before touching the checkout.
	st.BaseRef = *baseFlag
	if st.BaseRef == "" && same && st.Kind != "pr" {
		st.BaseRef = prev.BaseRef
	}
	if st.Kind == "pr" {
		n := *st.PRNumber
		fmt.Printf("Fetching PR #%d...\n", n)
		mustGit("fetch", "--quiet", "origin", fmt.Sprintf("+refs/pull/%d/head:%s", n, prRef(n)))
		st.HeadSHA = mustGit("rev-parse", prRef(n))
		var meta struct {
			BaseRefName string `json:"baseRefName"`
			Title       string `json:"title"`
		}
		out, err := run("gh", "pr", "view", strconv.Itoa(n), "--json", "baseRefName,title")
		if err == nil {
			err = json.Unmarshal([]byte(out), &meta)
		}
		if err != nil {
			notef("could not read the PR's base branch and title (%v)", err)
		}
		if meta.Title != "" {
			st.Title = meta.Title
		}
		if st.BaseRef == "" && meta.BaseRefName != "" {
			st.BaseRef = "origin/" + meta.BaseRefName
		}
	} else {
		st.HeadSHA = resolveBranch(st.Target)
	}
	if st.BaseRef == "" {
		st.BaseRef = detectBase()
	}
	fetchBase(st.BaseRef)
	baseTip, err := commit(st.BaseRef)
	if err != nil {
		fatalf("no such base: %s", st.BaseRef)
	}
	mergeBase, err := git("merge-base", baseTip, st.HeadSHA)
	if err != nil {
		fatalf("%s and %s have no common history; pass --base REF", st.BaseRef, st.Target)
	}
	st.BaseSHA = mergeBase
	if *delta {
		if st.PrevHeadSHA == "" {
			hint := "pass --since SHA"
			if same {
				hint = fmt.Sprintf("the version now checked out is %.10s: pass --since %.10s", prev.HeadSHA, prev.HeadSHA)
			}
			fatalf("no finished round of %s on record (a round ends when you send the comments, and `review done` forgets it); %s", st.Target, hint)
		}
		*since = st.PrevHeadSHA
	}
	if *since != "" {
		sha, err := commit(*since)
		if err != nil {
			fatalf("no such commit: %s", *since)
		}
		st.BaseSHA, st.Scope = deltaBase(sha, mergeBase, st.HeadSHA), "since-last"
	}

	if same && prev.HeadSHA == st.HeadSHA {
		st.Comments = prev.Comments
		if *discard {
			st.Comments = json.RawMessage("[]")
		}
	} else if prev != nil && !*discard {
		refuseUnsent(prev, "would be lost or end up on the wrong lines")
	}

	resumed := same && prev.HeadSHA == st.HeadSHA && prev.BaseSHA == st.BaseSHA
	if resumed {
		// Leave the tree, and any edits in it, alone.
		st.Untracked = prev.Untracked
	} else {
		if active {
			leave(prev)
			if st.PRNumber != nil { // leave dropped the ref of the same PR
				mustGit("update-ref", prRef(*st.PRNumber), st.HeadSHA)
			}
		}
		if err := enter(st.BaseSHA, st.HeadSHA); err != nil {
			fatalf("%v", err)
		}
		_, st.Untracked = changedPaths()
	}
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := saveState(st); err != nil {
		fatalf("%v", err)
	}

	stat, _ := git("diff", "--shortstat", "HEAD")
	if stat == "" {
		stat = "no changes"
	}
	fmt.Printf("Review ready [%s] %s (round %d, %s): %s\n", st.Kind, st.Title, st.Round, st.Scope, stat)
	if !*noNvim {
		openNvim()
	}
}

// openNvim replaces this process with nvim showing the changed files. The
// saved per-folder session belongs to normal work, so it is neither restored
// nor overwritten.
func openNvim() {
	if fi, err := os.Stdout.Stat(); os.Getenv("NVIM") != "" || err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return
	}
	bin, err := exec.LookPath("nvim")
	if err != nil {
		return
	}
	err = syscall.Exec(bin, []string{"nvim", "--cmd", "let g:auto_session_enabled = v:false", "+silent! ReviewStart"}, os.Environ())
	fatalf("nvim: %v", err)
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Print(usage)
		return
	}
	// Paths from git are relative to the top, and the directory we were
	// started from may not exist in the reviewed commit.
	if err := os.Chdir(mustGit("rev-parse", "--show-toplevel")); err != nil {
		fatalf("%v", err)
	}
	switch args[0] {
	case "status":
		status()
	case "done":
		done(args[1:])
	default:
		start(args)
	}
}
