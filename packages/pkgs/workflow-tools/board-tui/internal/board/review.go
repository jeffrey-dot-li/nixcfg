package board

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Review is a thread's request that the user reviews its work.
type Review struct {
	Session string `json:"session"`
	// Card is the one the thread was working on when it asked.
	Card string `json:"card,omitempty"`
	// Dir is the repository's main checkout: that is where reviews happen, so a
	// thread can go on working in its own worktree.
	Dir    string    `json:"dir"`
	Target string    `json:"target"` // A branch or commit, or
	PR     int       `json:"pr,omitempty"`
	Base   string    `json:"base,omitempty"` // Default: the main branch.
	Note   string    `json:"note,omitempty"`
	At     time.Time `json:"at"`
}

// Name says what is to be reviewed.
func (r Review) Name() string {
	if r.PR > 0 {
		return fmt.Sprintf("PR #%d", r.PR)
	}
	return r.Target
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %s", args[0], oneLine(stderr.String()+" "+err.Error(), 200))
	}
	return strings.TrimSpace(string(out)), nil
}

// RequestReview records a thread's request, replacing an earlier one. dir is
// where the thread works.
func RequestReview(r Review, dir string) (Review, error) {
	if r.Session == "" {
		return r, errors.New("which thread? Run this from Pi, or pass --thread")
	}
	dir, err := workDir(dir)
	if err != nil {
		return r, err
	}
	if r.Dir = mainCheckout(dir); r.Dir == "" {
		return r, fmt.Errorf("%s is not in a git repository", ShortDir(dir))
	}
	if r.PR == 0 {
		current, _ := git(dir, "branch", "--show-current")
		if r.Target == "" {
			r.Target = current
		}
		if r.Target == "" {
			return r, errors.New("no branch is checked out; name what to review")
		}
		if _, err := git(dir, "rev-parse", "--verify", "--quiet", r.Target+"^{commit}"); err != nil {
			return r, fmt.Errorf("no branch or commit %q", r.Target)
		}
		if r.Base == "" && (r.Target == "main" || r.Target == "master") {
			return r, fmt.Errorf("say what to compare %s with: --base <commit before your changes>", r.Target)
		}
		// Only commits are reviewed, so uncommitted work would be missed silently.
		if r.Target == current {
			if changed, _ := git(dir, "status", "--porcelain", "--untracked-files=no"); changed != "" {
				return r, errors.New("commit your changes first; only commits are reviewed")
			}
		}
	}
	r.At = time.Now()
	return r, Mutate(func(f *File) error {
		f.Reviews = slices.DeleteFunc(f.Reviews, func(x Review) bool { return x.Session == r.Session })
		r.Card = f.currentCard(r.Session)
		f.Reviews = append(f.Reviews, r)
		return nil
	})
}

func (f *File) review(session string) *Review {
	for i := range f.Reviews {
		if f.Reviews[i].Session == session {
			return &f.Reviews[i]
		}
	}
	return nil
}

// DropReview withdraws a thread's request.
func DropReview(session string) error {
	return Mutate(func(f *File) error {
		f.Reviews = slices.DeleteFunc(f.Reviews, func(r Review) bool { return r.Session == session })
		return nil
	})
}

// ReviewDone drops the requests that a finished review in this checkout answers.
func ReviewDone(dir, target string, pr int) error {
	f, err := Load()
	if err != nil {
		return err
	}
	answered := func(r Review) bool {
		return samePath(r.Dir, dir) && r.PR == pr && (pr > 0 || r.Target == target)
	}
	if !slices.ContainsFunc(f.Reviews, answered) {
		return nil // Don't create a board just for this.
	}
	return Mutate(func(f *File) error {
		f.Reviews = slices.DeleteFunc(f.Reviews, answered)
		return nil
	})
}

const reviewLabel = "Review"

// OpenReview opens the review a thread asked for, in Neovim beside its Pi.
func OpenReview(v ThreadView, card string) (string, error) {
	if v.Review == nil {
		return "", errors.New("it has not asked for a review")
	}
	r := *v.Review
	// Set the checkout up first: if that fails, nothing on screen has moved.
	args := []string{"--no-nvim", "--untracked", "--no-switch", "--continue"}
	if r.Base != "" {
		args = append(args, "--base", r.Base)
	}
	if r.PR > 0 {
		args = append(args, "pr", fmt.Sprint(r.PR))
	} else {
		args = append(args, r.Target)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, sibling("review"), args...)
	cmd.Dir = r.Dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", errors.New(oneLine(strings.TrimPrefix(string(out), "review: "), 400))
	}

	block, _, err := reach(v, card)
	if err != nil {
		return "", err
	}
	live, err := LoadLive()
	if err != nil {
		return "", err
	}
	at, ok := live.Open[block]
	if !ok {
		return "", errors.New("the thread's pane is gone")
	}
	for id, b := range live.Open {
		if b.Window == at.Window && b.Label == reviewLabel {
			return "Went to the review of " + r.Name(), show(b.RexSession, id)
		}
	}
	_, err = rex(5*time.Second, "split", "-s", at.RexSession, "-b", block, "--ratio", "60",
		"--cwd", r.Dir, "--label", reviewLabel, "--", sibling("review"), "ui")
	return "Reviewing " + r.Name(), err
}
