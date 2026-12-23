package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The tests run this test binary as `review` in scratch repos with a local
// bare origin and a stub `gh`.
func TestMain(m *testing.M) {
	if os.Getenv("REVIEW_TEST_AS_CLI") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type repo struct {
	t        *testing.T
	dir, bin string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	top := t.TempDir()
	r := &repo{t, filepath.Join(top, "repo"), filepath.Join(top, "bin")}
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": filepath.Join(top, "gitconfig"), "GIT_CONFIG_SYSTEM": "/dev/null",
		"PATH": r.bin + ":" + os.Getenv("PATH"), "NVIM": "",
	} {
		t.Setenv(k, v)
	}
	os.MkdirAll(r.dir, 0o755)
	os.MkdirAll(r.bin, 0o755)
	os.WriteFile(filepath.Join(top, "gitconfig"), []byte("[user]\nname=t\nemail=t@t\n[init]\ndefaultbranch=main\n"), 0o644)
	// The warning on stderr must not break the JSON.
	os.WriteFile(filepath.Join(r.bin, "gh"), []byte("#!/bin/sh\necho warning >&2\necho '{\"baseRefName\":\"main\",\"title\":\"A title\"}'\n"), 0o755)

	r.git("init", "-q", "--bare", "../origin.git")
	r.git("init", "-q")
	r.git("remote", "add", "origin", "../origin.git")
	r.write("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\n9\n")
	r.write("del.txt", "gone\n")
	r.write("old.txt", "some\ncontent\nto\nrename\n")
	r.write("sub/s.txt", "s\n")
	r.write(".gitignore", "*.env\n")
	r.commit("base")
	r.git("push", "-q", "origin", "main")

	r.git("switch", "-q", "-c", "feat")
	r.write("a.txt", "1\nTWO\n3\n4\n5\n6\n7\n8\n9\n")
	r.git("rm", "-q", "del.txt")
	r.git("mv", "old.txt", "new name.txt")
	r.write("feat/new.txt", "new\n")
	r.commit("feat")
	r.git("push", "-q", "origin", "feat", "feat:refs/pull/7/head")

	r.git("switch", "-q", "main")
	r.write("a.txt", "1\ntwo on main\n3\n4\n5\n6\n7\n8\n9\n") // conflicts with feat
	r.write("mainonly.txt", "m\n")
	r.commit("main advances")
	r.git("push", "-q", "origin", "main")
	r.git("switch", "-q", "-c", "work")
	r.write("w.txt", "w\n")
	r.commit("work")
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimRight(string(out), "\n")
}

func (r *repo) commit(msg string) string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

func (r *repo) write(p, s string) {
	r.t.Helper()
	p = filepath.Join(r.dir, p)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) read(p string) string {
	b, err := os.ReadFile(filepath.Join(r.dir, p))
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

func (r *repo) try(sub string, args ...string) (string, bool) {
	r.t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Dir = filepath.Join(r.dir, sub)
	cmd.Env = append(os.Environ(), "REVIEW_TEST_AS_CLI=1")
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

func (r *repo) review(args ...string) string {
	r.t.Helper()
	out, ok := r.try("", args...)
	if !ok {
		r.t.Fatalf("review %v failed:\n%s", args, out)
	}
	return out
}

func (r *repo) refused(want string, args ...string) {
	r.t.Helper()
	out, ok := r.try("", args...)
	if ok || !strings.Contains(out, want) {
		r.t.Fatalf("review %v: want a failure containing %q, got ok=%v:\n%s", args, want, ok, out)
	}
}

func (r *repo) eq(what, got, want string) {
	r.t.Helper()
	if got != want {
		r.t.Fatalf("%s:\n got: %q\nwant: %q", what, got, want)
	}
}

// clean asserts that nothing of a review is left.
func (r *repo) clean(branch string) {
	r.t.Helper()
	r.eq("status", r.git("status", "--porcelain"), "")
	r.eq("branch", r.git("branch", "--show-current"), branch)
	r.eq("review refs", r.git("for-each-ref", "refs/review"), "")
	for _, pat := range []string{"review-*", "SQUASH_MSG", "MERGE_*"} {
		if left, _ := filepath.Glob(filepath.Join(r.dir, ".git", pat)); len(left) > 0 {
			if len(left) == 1 && filepath.Base(left[0]) == "review-history.json" {
				continue // Kept on purpose, for the next round.
			}
			r.t.Fatalf("left over: %v", left)
		}
	}
}

func (r *repo) editState(f func(*ReviewState)) {
	r.t.Helper()
	p := filepath.Join(r.dir, ".git", "review-state.json")
	var st ReviewState
	if raw, err := os.ReadFile(p); err == nil {
		if err := json.Unmarshal(raw, &st); err != nil {
			r.t.Fatal(err)
		}
	}
	f(&st)
	raw, _ := json.Marshal(st)
	os.WriteFile(p, raw, 0o644)
}

const oneComment = `[{"file":"a.txt","start_line":2,"end_line":2,"type":"nit","text":"x"}]`

func TestFullReviewShowsExactlyTheBranch(t *testing.T) {
	r := newRepo(t)
	out := r.review("feat", "--no-nvim")
	r.eq("tree vs feat", r.git("diff", "feat", "--"), "")
	r.eq("changes", r.git("diff", "-M", "--name-status"),
		"M\ta.txt\nD\tdel.txt\nA\tfeat/new.txt\nR100\told.txt\tnew name.txt")
	r.eq("HEAD", r.git("rev-parse", "HEAD"), r.git("merge-base", "main", "feat"))
	if !strings.Contains(out, "4 files changed") {
		t.Fatalf("new and renamed files are not counted: %s", out)
	}
	r.review("done")
	r.clean("work")
}

func TestSubdirectoryAndFlagOrder(t *testing.T) {
	r := newRepo(t)
	if out, ok := r.try("sub", "--base", "main", "feat", "--no-nvim"); !ok {
		t.Fatal(out)
	}
	r.eq("tree", r.git("diff", "feat", "--"), "")
	if out, ok := r.try("sub", "done"); !ok {
		t.Fatal(out)
	}
	r.clean("work")
}

func TestRemoteOnlyBranch(t *testing.T) {
	r := newRepo(t)
	r.git("branch", "-D", "feat")
	r.git("update-ref", "-d", "refs/remotes/origin/feat")
	r.review("feat", "--no-nvim")
	r.eq("new file", r.read("feat/new.txt"), "new\n")
	r.review("done")
	r.clean("work")
	r.refused("no branch", "nope", "--no-nvim")
	r.clean("work")
}

func TestDetachedStart(t *testing.T) {
	r := newRepo(t)
	r.git("switch", "-q", "--detach", "HEAD~1")
	sha := r.git("rev-parse", "HEAD")
	r.review("feat", "--no-nvim")
	r.review("done")
	r.clean("")
	r.eq("HEAD", r.git("rev-parse", "HEAD"), sha)
}

func TestDirtyTreeIsRefusedAndKept(t *testing.T) {
	r := newRepo(t)
	r.write("w.txt", "precious\n")
	r.refused("uncommitted", "feat", "--no-nvim")
	r.refused("uncommitted", "feat", "--no-nvim", "--untracked")
	r.refused("no active review", "done", "--force")
	r.eq("edit", r.read("w.txt"), "precious\n")
	r.eq("branch", r.git("branch", "--show-current"), "work")
}

func TestUntrackedFilesAreLeftAlone(t *testing.T) {
	r := newRepo(t)
	r.write("notes.md", "mine\n")
	r.refused("untracked", "feat", "--no-nvim")
	r.review("feat", "--no-nvim", "--untracked")
	r.review("done")
	r.eq("notes", r.read("notes.md"), "mine\n")
	r.eq("stash", r.git("stash", "list"), "")

	r.write("feat/new.txt", "mine too\n")
	r.refused("overwritten", "feat", "--no-nvim", "--untracked")
	r.eq("clashing file", r.read("feat/new.txt"), "mine too\n")
	r.eq("branch", r.git("branch", "--show-current"), "work")
}

func TestIgnoredFilesSurvive(t *testing.T) {
	r := newRepo(t)
	r.git("switch", "-q", "feat")
	r.write(".gitignore", "\n") // un-ignores the user's local.env
	r.write("tracked.env", "from the branch\n")
	r.commit("env")
	r.git("switch", "-q", "work")
	r.write("tracked.env", "my secret\n")
	r.refused("tracked.env", "feat", "--no-nvim")
	r.eq("ignored file", r.read("tracked.env"), "my secret\n")
	os.Remove(filepath.Join(r.dir, "tracked.env"))

	r.write("local.env", "my secret\n")
	r.review("feat", "--no-nvim")
	r.review("done")
	r.eq("un-ignored file", r.read("local.env"), "my secret\n")
	r.clean("work")
}

func TestEditsDuringReviewGoToAStash(t *testing.T) {
	r := newRepo(t)
	r.review("feat", "--no-nvim")
	r.write("a.txt", "1\nTWO\n3\n4\n5\n6\n7\n8\nmy edit\n")
	r.write("feat/new.txt", "new\nmine\n")
	r.write("dir/my [x]*.txt", "mine\n")
	r.write("a b.txt", "mine\n")
	os.Remove(filepath.Join(r.dir, "sub/s.txt"))
	r.git("add", "a.txt")
	if out := r.review("done"); !strings.Contains(out, "stash@{0}") {
		t.Fatalf("the stash is not mentioned: %s", out)
	}
	r.clean("work")
	r.git("switch", "-q", "feat")
	r.git("stash", "pop")
	r.eq("only my edits come back", r.git("status", "--porcelain"),
		" M a.txt\n M feat/new.txt\n D sub/s.txt\n?? \"a b.txt\"\n?? dir/")
	r.eq("new file", r.read("dir/my [x]*.txt"), "mine\n")
}

func TestReviewWhileAnotherIsActive(t *testing.T) {
	r := newRepo(t)
	r.git("switch", "-q", "-c", "other", "main")
	r.write("other.txt", "o\n")
	r.commit("other")
	r.git("switch", "-q", "work")

	r.review("feat", "--no-nvim")
	r.editState(func(st *ReviewState) { st.Comments = json.RawMessage(oneComment) })
	r.refused("unsent", "other", "--no-nvim")
	r.refused("unsent", "done")
	r.refused("no branch", "typo", "--no-nvim")
	r.eq("still on feat", r.git("diff", "feat", "--"), "")

	// Starting the same review again keeps the edits and comments.
	r.write("a.txt", "edited\n")
	r.review("feat", "--no-nvim")
	r.eq("edit", r.read("a.txt"), "edited\n")
	if out := r.review("status"); !strings.Contains(out, "1 pending") {
		t.Fatalf("comment lost: %s", out)
	}

	r.review("other", "--no-nvim", "--discard-comments")
	r.eq("changes", r.git("diff", "--name-status"), "A\tother.txt")
	r.review("done")
	r.clean("work")
	r.eq("stashes", r.git("stash", "list", "--format=%s"), "On (no branch): review edits on feat ("+r.git("rev-parse", "feat")[:10]+")")
}

func TestHeadMovedDuringReview(t *testing.T) {
	r := newRepo(t)
	r.review("feat", "--no-nvim")
	r.git("commit", "-q", "-a", "-m", "oops")
	sha := r.git("rev-parse", "HEAD")
	r.refused("HEAD was moved", "done")
	r.refused("HEAD was moved", "main", "--no-nvim")
	r.eq("HEAD", r.git("rev-parse", "HEAD"), sha)
	r.git("switch", "-q", "work")
	r.write("w.txt", "precious\n")
	r.review("done", "--force")
	r.eq("edit", r.read("w.txt"), "precious\n")
	r.eq("state", r.review("status"), "No active review.\n")
}

func TestReturnBranchGone(t *testing.T) {
	r := newRepo(t)
	sha := r.git("rev-parse", "HEAD")
	r.review("feat", "--no-nvim")
	r.git("branch", "-D", "work")
	r.review("done")
	r.clean("")
	r.eq("HEAD", r.git("rev-parse", "HEAD"), sha)
}

// nvim writes a state without head_sha for comments outside a review.
func TestAdHocCommentsNeverTouchTheCheckout(t *testing.T) {
	r := newRepo(t)
	r.write("w.txt", "precious\n")
	r.editState(func(st *ReviewState) { st.Target = "work"; st.Comments = json.RawMessage(oneComment) })
	r.refused("uncommitted", "feat", "--no-nvim")
	r.refused("unsent", "done")
	r.review("done", "--discard-comments")
	r.eq("edit", r.read("w.txt"), "precious\n")
	r.eq("state", r.review("status"), "No active review.\n")
}

func TestDelta(t *testing.T) {
	r := newRepo(t)
	r.refused("no finished round", "feat", "--delta", "--no-nvim")
	r.review("feat", "--no-nvim")
	r.refused("no finished round", "feat", "--delta", "--no-nvim")
	r.editState(func(st *ReviewState) { st.PrevHeadSHA, st.Round = st.HeadSHA, 2 }) // what Space R s does
	first := r.git("rev-parse", "feat")

	push := func(file, text string) { // the agent works in its own worktree
		t.Helper()
		wt := &repo{t, filepath.Join(r.dir, "..", "agent"), r.bin}
		r.git("worktree", "add", "-q", wt.dir, "feat")
		wt.write(file, text)
		wt.commit("fix")
		r.git("worktree", "remove", "--force", wt.dir)
	}
	push("fix.txt", "fix\n")
	if out := r.review("feat", "--delta", "--no-nvim"); !strings.Contains(out, "round 2, since-last") {
		t.Fatal(out)
	}
	r.eq("delta", r.git("diff", "--name-status"), "A\tfix.txt")
	r.review("done")
	r.clean("work")

	// A finished review is remembered: --continue shows only what is new since.
	push("again.txt", "again\n")
	if out := r.review("feat", "--continue", "--no-nvim"); !strings.Contains(out, "round 3, since-last") {
		t.Fatal(out)
	}
	r.eq("since the finished review", r.git("diff", "--name-status"), "A\tagain.txt")
	r.review("feat", "--continue", "--no-nvim") // Opening it again keeps that.
	r.eq("reopened", r.git("diff", "--name-status"), "A\tagain.txt")
	r.refused("finish that first", "other", "--continue", "--no-switch", "--no-nvim")
	r.review("done")
	push("unread.txt", "unread\n")
	r.review("feat", "--continue", "--no-nvim")
	r.git("branch", "-q", "other", "main")
	r.review("other", "--no-nvim") // Moving on is not finishing.
	r.review("done")
	r.review("feat", "--continue", "--no-nvim")
	r.git("branch", "-qD", "other")
	r.eq("not read yet", r.git("diff", "--name-status"), "A\tunread.txt")
	r.review("done")
	r.git("branch", "-q", "again", "feat")
	r.review("again", "--continue", "--no-nvim") // Never reviewed: everything.
	r.eq("first review", r.git("diff", "again", "--"), "")
	r.review("done")
	r.git("branch", "-qD", "again")
	r.clean("work")

	// The branch merges main (a conflict in a.txt, resolved to its own side):
	// the delta does not show main's files.
	r.git("switch", "-q", "feat")
	r.git("merge", "-q", "-X", "ours", "-m", "merge", "main")
	r.git("switch", "-q", "work")
	r.review("feat", "--since", first, "--no-nvim")
	r.eq("tree", r.git("diff", "feat", "--"), "")
	r.review("done")
	r.clean("work")
}

func TestUpdateKeepsTheReviewersWork(t *testing.T) {
	r := newRepo(t)
	agent := &repo{t, filepath.Join(r.dir, "..", "agent"), r.bin}
	r.git("worktree", "add", "-q", agent.dir, "feat")
	agent.write("notes.txt", "1\n2\n3\n4\n5\n")
	agent.write("mine.txt", "a\n")
	agent.commit("files to review")
	r.review("feat", "--no-nvim")
	if out := r.review("update"); !strings.Contains(out, "Nothing new") {
		t.Error(out)
	}
	first := r.git("rev-parse", "feat")
	r.write("mine.txt", "a\nmy edit\n")
	r.write("scratch.txt", "mine\n")
	r.editState(func(st *ReviewState) {
		st.Comments = json.RawMessage(`[{"id":"1","file":"notes.txt","start_line":4,"end_line":5,"text":"x"},{"id":"2","file":"notes.txt","start_line":1,"end_line":1,"text":"y"}]`)
	})

	// Two lines more above line 4.
	agent.write("notes.txt", "1\n2\nnew\nnew\n3\n4\n5\n")
	agent.write("later.txt", "later\n")
	agent.commit("fix")
	r.review("update")
	r.eq("update", r.read("notes.txt"), "1\n2\nnew\nnew\n3\n4\n5\n")
	r.eq("a new file", r.read("later.txt"), "later\n")
	r.eq("my edit", r.read("mine.txt"), "a\nmy edit\n")
	r.eq("my file", r.read("scratch.txt"), "mine\n")
	r.eq("tree besides that", r.git("diff", "--name-only", "feat", "--"), "mine.txt")
	r.editState(func(st *ReviewState) {
		var got []struct {
			Start int `json:"start_line"`
			End   int `json:"end_line"`
		}
		if err := json.Unmarshal(st.Comments, &got); err != nil || got[0].Start != 6 || got[0].End != 7 || got[1].Start != 1 {
			t.Errorf("comments are at %+v (%v), want 6-7 and 1", got, err)
		}
		if st.SeenSHA != first {
			t.Errorf("seen is %s, want the first version %s", st.SeenSHA, first)
		}
	})

	// An update of the file I edited is refused, and leaves everything alone.
	agent.write("mine.txt", "theirs\n")
	agent.commit("same file")
	before := r.git("status", "--porcelain")
	r.refused("not updated", "update")
	r.eq("status", r.git("status", "--porcelain"), before)
	r.eq("my edit", r.read("mine.txt"), "a\nmy edit\n")
	r.review("done", "--discard-comments")
	if out := r.git("stash", "show", "--include-untracked", "--name-only", "stash@{0}"); !strings.Contains(out, "mine.txt") || !strings.Contains(out, "scratch.txt") {
		t.Errorf("stash has %s", out)
	}
	r.git("stash", "drop", "-q")
	r.clean("work")

	// Opening it again from the board updates it too, with unsent comments.
	r.review("feat", "--no-nvim")
	r.editState(func(st *ReviewState) {
		st.Comments = json.RawMessage(`[{"id":"1","file":"notes.txt","start_line":1,"end_line":1,"text":"x"}]`)
	})
	agent.write("later.txt", "later still\n")
	agent.commit("more")
	r.review("feat", "--continue", "--no-switch", "--no-nvim")
	r.eq("reopened", r.read("later.txt"), "later still\n")
	r.review("done", "--discard-comments")
	r.git("worktree", "remove", "--force", agent.dir)
	r.clean("work")
}

func TestDeltaAfterRebaseShowsOnlyTheAuthorsChanges(t *testing.T) {
	r := newRepo(t)
	r.git("switch", "-q", "-c", "clean", "main~1")
	r.write("c.txt", "v1\n")
	first := r.commit("c")
	r.git("rebase", "-q", "main")
	r.write("c.txt", "v2\n")
	r.git("commit", "-q", "-a", "--amend", "-m", "c2")
	r.git("switch", "-q", "work")
	r.review("clean", "--since", first, "--no-nvim")
	r.eq("delta", r.git("diff", "--name-status"), "M\tc.txt")
	r.review("done")
	r.clean("work")
}

func TestPR(t *testing.T) {
	r := newRepo(t)
	if out := r.review("pr", "7", "--no-nvim"); !strings.Contains(out, "[pr] A title") {
		t.Fatal(out)
	}
	r.eq("tree", r.git("diff", "feat", "--"), "")
	r.editState(func(st *ReviewState) { st.PrevHeadSHA, st.Round = st.HeadSHA, 2 })

	// Force-push while the review is active.
	r.git("branch", "-f", "feat2", "feat")
	r.git("worktree", "add", "-q", "../wt", "feat2")
	wt := &repo{t, filepath.Join(r.dir, "..", "wt"), r.bin}
	wt.write("feat/new.txt", "newer\n")
	wt.git("commit", "-q", "-a", "--amend", "-m", "v2")
	wt.git("push", "-q", "-f", "origin", "HEAD:refs/pull/7/head")
	r.review("pr", "7", "--delta", "--no-nvim")
	r.eq("delta", r.git("diff", "--name-status"), "M\tfeat/new.txt")
	r.review("done")
	r.clean("work")
}
