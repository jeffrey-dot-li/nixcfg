package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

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
	ReturnBranch string          `json:"return_branch"`
	UpdatedAt    string          `json:"updated_at"`
	Comments     json.RawMessage `json:"comments"`
}

func run(args ...string) (string, error) {
	cmd := exec.Command(args[0], args[1:]...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func mustRun(args ...string) string {
	out, err := run(args...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error running %s: %s\n", strings.Join(args, " "), out)
		os.Exit(1)
	}
	return out
}

func gitDir() string {
	p, _ := filepath.Abs(mustRun("git", "rev-parse", "--git-dir"))
	return p
}

func statePath() string {
	return filepath.Join(gitDir(), "review-state.json")
}

func loadState() *ReviewState {
	raw, err := os.ReadFile(statePath())
	if err != nil {
		return nil
	}
	var st ReviewState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil
	}
	if len(st.Comments) == 0 {
		st.Comments = json.RawMessage("[]")
	}
	return &st
}

func saveState(st *ReviewState) {
	if len(st.Comments) == 0 {
		st.Comments = json.RawMessage("[]")
	}
	raw, _ := json.MarshalIndent(st, "", "  ")
	p := statePath()
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "error writing state: %v\n", err)
		os.Exit(1)
	}
	_ = os.Rename(tmp, p)
}

func isDirty() bool {
	out, _ := run("git", "status", "--porcelain")
	return out != ""
}

func currentBranch() string {
	if out, err := run("git", "symbolic-ref", "--short", "HEAD"); err == nil && out != "" {
		return out
	}
	return "main"
}

func detectBase() string {
	for _, ref := range []string{"origin/main", "origin/master", "main", "master"} {
		if _, err := run("git", "rev-parse", "--verify", "--quiet", ref); err == nil {
			return ref
		}
	}
	return "HEAD"
}

func applySquash(baseRef, targetRef string, useMergeBase bool) (string, string) {
	targetSHA := mustRun("git", "rev-parse", targetRef)
	var baseSHA string
	if useMergeBase {
		baseSHA = mustRun("git", "merge-base", baseRef, targetSHA)
	} else {
		baseSHA = mustRun("git", "rev-parse", baseRef)
	}
	mustRun("git", "switch", "--detach", baseSHA)
	mustRun("git", "merge", "--squash", targetSHA)
	mustRun("git", "reset")
	return baseSHA, targetSHA
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Print("Usage:\n" +
			"  review <branch> [--base REF] [--since SHA | --delta] [--agent-block ID] [--no-nvim]\n" +
			"  review pr <number> [--base REF] [--since SHA | --delta] [--no-nvim]\n" +
			"  review status\n" +
			"  review done [--force]\n")
		return
	}

	switch args[0] {
	case "status":
		st := loadState()
		if st == nil {
			fmt.Println("No active review.")
			return
		}
		var cms []any
		_ = json.Unmarshal(st.Comments, &cms)
		fmt.Printf("Target:   %s (%s)\n", st.Title, st.Kind)
		fmt.Printf("Round:    %d (%s)\n", st.Round, st.Scope)
		fmt.Printf("Base SHA: %.10s (%s)\n", st.BaseSHA, st.BaseRef)
		fmt.Printf("Head SHA: %.10s\n", st.HeadSHA)
		if st.PrevHeadSHA != "" {
			fmt.Printf("Prev SHA: %.10s\n", st.PrevHeadSHA)
		}
		if st.AgentBlock != "" {
			fmt.Printf("Agent:    rex block %s\n", st.AgentBlock)
		}
		fmt.Printf("Comments: %d pending\n", len(cms))
		return

	case "done":
		fs := flag.NewFlagSet("review done", flag.ExitOnError)
		force := fs.Bool("force", false, "reset even without review-state.json")
		_ = fs.Parse(args[1:])
		st := loadState()
		if st == nil && !*force {
			fmt.Fprintln(os.Stderr, "No active review-state.json found (pass --force to reset anyway).")
			os.Exit(1)
		}
		ret := "main"
		if st != nil && st.ReturnBranch != "" {
			ret = st.ReturnBranch
		}
		mustRun("git", "reset", "--hard")
		mustRun("git", "clean", "-fd")
		_ = os.Remove(statePath())
		mustRun("git", "switch", ret)
		fmt.Printf("Review finished — returned to %s.\n", ret)
		return
	}

	isPR := false
	if args[0] == "pr" {
		isPR = true
		args = args[1:]
	}
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "missing target branch or PR number")
		os.Exit(2)
	}
	// Allow target either before or after flags
	var target string
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") && target == "" {
			target = args[i]
		} else {
			flagArgs = append(flagArgs, args[i])
		}
	}
	fs := flag.NewFlagSet("review", flag.ExitOnError)
	baseRef := fs.String("base", "", "base ref")
	sinceSHA := fs.String("since", "", "diff since SHA")
	delta := fs.Bool("delta", false, "diff since last reviewed SHA")
	agentBlock := fs.String("agent-block", "", "owning Rex block ID")
	noNvim := fs.Bool("no-nvim", false, "do not launch nvim")
	force := fs.Bool("force", false, "overwrite dirty tree")
	_ = fs.Parse(flagArgs)

	prev := loadState()
	if prev != nil {
		mustRun("git", "reset", "--hard")
		mustRun("git", "clean", "-fd")
	} else if isDirty() && !*force {
		fmt.Fprintln(os.Stderr, "Working tree has uncommitted changes (commit/stash first or pass --force).")
		os.Exit(1)
	}

	returnBranch := currentBranch()
	if prev != nil && prev.ReturnBranch != "" {
		returnBranch = prev.ReturnBranch
	}

	kind := "agent"
	var prNum *int
	title := target
	targetRef := target
	base := *baseRef

	if isPR {
		kind = "pr"
		n, err := strconv.Atoi(target)
		if err != nil {
			fmt.Fprintf(os.Stderr, "invalid PR number: %s\n", target)
			os.Exit(2)
		}
		prNum = &n
		localRef := fmt.Sprintf("refs/review/pr-%d", n)
		fmt.Printf("Fetching PR #%d...\n", n)
		mustRun("git", "fetch", "origin", fmt.Sprintf("pull/%d/head:%s", n, localRef))
		targetRef = localRef
		if out, err := run("gh", "pr", "view", target, "--json", "baseRefName,title"); err == nil && out != "" {
			var meta struct {
				BaseRefName string `json:"baseRefName"`
				Title       string `json:"title"`
			}
			if json.Unmarshal([]byte(out), &meta) == nil {
				if base == "" && meta.BaseRefName != "" {
					base = "origin/" + meta.BaseRefName
				}
				if meta.Title != "" {
					title = meta.Title
				}
			}
		}
	}
	if base == "" {
		base = detectBase()
	}

	round := 1
	since := *sinceSHA
	var prevHead string
	var keptComments json.RawMessage = json.RawMessage("[]")
	ab := *agentBlock
	if prev != nil && prev.Target == target {
		round = prev.Round
		prevHead = prev.PrevHeadSHA
		keptComments = prev.Comments
		if *delta && prev.PrevHeadSHA != "" {
			since = prev.PrevHeadSHA
		}
		if ab == "" {
			ab = prev.AgentBlock
		}
	}

	var baseSHA, headSHA, scope string
	if since != "" {
		baseSHA, headSHA = applySquash(since, targetRef, false)
		scope = "since-last"
	} else {
		baseSHA, headSHA = applySquash(base, targetRef, true)
		scope = "full"
	}

	saveState(&ReviewState{
		Kind:         kind,
		Target:       target,
		Title:        title,
		PRNumber:     prNum,
		BaseRef:      base,
		BaseSHA:      baseSHA,
		HeadSHA:      headSHA,
		PrevHeadSHA:  prevHead,
		Round:        round,
		Scope:        scope,
		AgentBlock:   ab,
		ReturnBranch: returnBranch,
		UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
		Comments:     keptComments,
	})

	stat, _ := run("git", "diff", "--shortstat")
	if stat == "" {
		stat = "no changes"
	}
	fmt.Printf("Review ready [%s] %s (round %d, %s): %s\n", kind, title, round, scope, stat)
	if !*noNvim && os.Getenv("NVIM") == "" {
		if bin, err := exec.LookPath("nvim"); err == nil {
			_ = syscall.Exec(bin, []string{"nvim"}, os.Environ())
		}
	}
}
