package board

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func setup(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("WT_ROOT", "")
	t.Setenv("PI_AGENTS_DIR", "")
	t.Setenv("PI_CODING_AGENT_DIR", "")
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", filepath.Join(dir, "sessions"))
	t.Setenv("BOARD_STATE_DIR", filepath.Join(dir, "board"))
	return dir
}

func writeSession(t *testing.T, id, cwd string, age time.Duration, lines ...string) string {
	t.Helper()
	path := filepath.Join(sessionsRoot(), "--x--", "2026-01-01T00-00-00-000Z_"+id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	all := append([]string{fmt.Sprintf(`{"type":"session","version":3,"id":%q,"cwd":%q}`, id, cwd)}, lines...)
	if err := os.WriteFile(path, []byte(strings.Join(all, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
	return path
}

func user(text string) string {
	return fmt.Sprintf(`{"type":"message","id":"1","message":{"role":"user","content":[{"type":"text","text":%q}]}}`, text)
}

func assistant(text string) string {
	return fmt.Sprintf(`{"type":"message","id":"2","message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`, text)
}

func pi(block, session, state string, since time.Time) LivePi {
	p := LivePi{Block: block, State: state, Since: since, Dir: "/x/repo"}
	if session != "" {
		p.Command = []string{"pi", "--session", session}
	}
	return p
}

func noTitle(LivePi) string { return "untitled" }

func TestSessions(t *testing.T) {
	setup(t)
	day := 24 * time.Hour
	writeSession(t, "named", "/w/kueue-jobs-cli", time.Hour, user("first"), `{"type":"session_info","name":"Old"}`, `{"type":"session_info","name":"New name"}`)
	writeSession(t, "prompt", "/w/app", 2*day, user("fix\n the bug"))
	writeSession(t, "empty", "/w/app", time.Hour)
	writeSession(t, "child", "/w/app", time.Hour, user("task"), `{"type":"message","message":{"role":"assistant","content":[{"type":"toolCall","name":"reply_to_parent"}]}}`)
	writeSession(t, "old", "/w/app", 40*day, user("ancient"))

	got, err := Sessions(30)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d sessions, want the named and the prompted one: %+v", len(got), got)
	}
	if got[0].Title != "New name" || got[0].Repo != "kueue-jobs-cli" {
		t.Errorf("named session: %+v", got[0])
	}
	if got[1].Title != "fix the bug" {
		t.Errorf("prompted session: %+v", got[1])
	}
	if all, _ := Sessions(0); len(all) != 3 {
		t.Errorf("days=0 gave %d sessions, want 3", len(all))
	}
}

func TestSessionsReadsOnlyWhatWasAdded(t *testing.T) {
	setup(t)
	path := writeSession(t, "grows", "/w/app", time.Hour, user("first"))
	if _, err := Sessions(30); err != nil {
		t.Fatal(err)
	}
	fh, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	// The second line has no newline yet: Pi is still writing it.
	fmt.Fprint(fh, `{"type":"session_info","name":"Renamed"}`+"\n"+`{"type":"session_info","na`)
	fh.Close()
	if got, _ := Sessions(30); len(got) != 1 || got[0].Title != "Renamed" {
		t.Fatalf("after growing: %+v", got)
	}
	fh, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	fmt.Fprint(fh, `me":"Again"}`+"\n")
	fh.Close()
	if got, _ := Sessions(30); len(got) != 1 || got[0].Title != "Again" {
		t.Fatalf("after the line was finished: %+v", got)
	}
}

func TestTail(t *testing.T) {
	setup(t)
	path := writeSession(t, "tail", "/w", 0, user("one"), assistant("first reply"), user("two"),
		`{"type":"message","message":{"role":"toolResult","content":"`+strings.Repeat("x", 600*1024)+`"}}`,
		assistant("second reply"))
	if prompt, reply := Tail(path); prompt != "two" || reply != "second reply" {
		t.Errorf("Tail = %q, %q", prompt, reply)
	}
}

func TestRepoName(t *testing.T) {
	dir := setup(t)
	main := filepath.Join(dir, "code", "ARRIS")
	linked := filepath.Join(dir, "code", "ARRIS-4705")
	for _, d := range []string{filepath.Join(main, ".git"), filepath.Join(main, "deep"), linked} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(linked, ".git"), []byte("gitdir: "+main+"/.git/worktrees/ARRIS-4705\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		filepath.Join(main, "deep"): "ARRIS",
		linked:                      "ARRIS",
		filepath.Join(dir, ".local/state/worktrees/ARRIS/feat-x"): "ARRIS", // Already removed.
		dir:                "~",
		"/private/tmp/x/y": "tmp",
		"/gone/kueue-jobs": "kueue-jobs",
	} {
		// The test's own home is in a temporary directory.
		if got := RepoName(in); got != want {
			t.Errorf("RepoName(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestItemsAttention(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		col, state string
		acked      time.Time
		want       string
	}{
		{"active", "working", now.Add(-time.Hour), "active"},
		{"active", "idle", now.Add(-time.Hour), "active"},
		{"active", "done", now.Add(-time.Hour), "inbox"},
		{"active", "blocked", now.Add(-time.Hour), "inbox"},
		{"active", "error", now.Add(-time.Hour), "inbox"},
		{"active", "done", now.Add(time.Second), "active"},   // Dismissed since.
		{"blocked", "done", now.Add(time.Second), "blocked"}, // Finished, then moved.
		{"blocked", "done", now.Add(-time.Hour), "inbox"},    // Finished again after that.
	} {
		f := &File{Cards: []Card{{ID: "c", Col: tc.col, SessionID: "s", AckedAt: tc.acked}}}
		got := Items(f, Live{Pis: []LivePi{pi("b", "s", tc.state, now)}}, noTitle)
		if len(got) != 1 || got[0].Column != tc.want {
			t.Errorf("%s card, %s: %+v, want column %s", tc.col, tc.state, got, tc.want)
		}
	}
}

func TestItemsStates(t *testing.T) {
	now := time.Now()
	f := &File{
		Cards: []Card{
			{ID: "new", Col: "todo"},
			{ID: "asleep", Col: "active", SessionID: "s1"},
			{ID: "starting", Col: "active", SessionID: "s2", RexBlock: "b2"},
			{ID: "fresh", Col: "active", SessionID: "s3", RexBlock: "b3"},
		},
		Dismissed: map[string]time.Time{"seen": now.Add(time.Second)},
	}
	live := Live{
		Pis: []LivePi{
			pi("b3", "", "idle", now), // No message yet, so it has no session to report.
			pi("b4", "mgr", "done", now),
			pi("b5", "kid", "done", now),
			pi("b6", "loose", "done", now),
			pi("b7", "seen", "done", now),
		},
		Open: map[string]string{"b2": "r"}, Librarian: "mgr", ChildIDs: map[string]bool{"kid": true},
		Children: map[string][]Child{"loose": {{Name: "helper"}}},
	}
	got := map[string]Item{}
	for _, it := range Items(f, live, noTitle) {
		got[it.ID] = it
	}
	if len(got) != 5 {
		t.Errorf("got %d items; the Librarian, child agents and dismissed Pis must not be listed", len(got))
	}
	for id, state := range map[string]string{"new": "", "asleep": "asleep", "starting": "idle", "fresh": "idle", "pi-loose": "done"} {
		if got[id].State != state {
			t.Errorf("%s is %q, want %q", id, got[id].State, state)
		}
	}
	if it := got["pi-loose"]; !it.Untracked || it.Column != "inbox" || len(it.Children) != 1 {
		t.Errorf("running Pi without a card: %+v", it)
	}
	live.Pis[4].Since = now.Add(time.Minute)
	if again := Items(f, live, noTitle); len(again) != 6 {
		t.Error("a dismissed Pi did not come back when it finished again")
	}
}

func TestWIPCap(t *testing.T) {
	setup(t)
	var last Card
	for range WIPCap {
		if _, err := Add(Card{Title: "x", Col: "active"}, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Add(Card{Title: "x", Col: "active"}, false); !errors.Is(err, ErrWIP) {
		t.Errorf("adding over the cap: %v", err)
	}
	last, _ = Add(Card{Title: "x"}, false)
	if err := Move(last.ID, "active", "", false); !errors.Is(err, ErrWIP) {
		t.Errorf("moving over the cap: %v", err)
	}
	if err := Move(last.ID, "active", "", true); err != nil {
		t.Errorf("forced: %v", err)
	}
}

func TestInputIsChecked(t *testing.T) {
	setup(t)
	c, err := Add(Card{Title: "x"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if Move(c.ID, "actve", "", false) == nil {
		t.Error("moved to a column that does not exist")
	}
	if SetPriority(c.ID, "P9") == nil {
		t.Error("set a priority that does not exist")
	}
	if _, err := Add(Card{Title: "  "}, false); err == nil {
		t.Error("added a card without a title")
	}
}

func TestConcurrentWritesAreKept(t *testing.T) {
	setup(t)
	var wg sync.WaitGroup
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Add(Card{Title: "x"}, false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if f, _ := Load(); len(f.Cards) != 40 {
		t.Errorf("%d of 40 cards were kept", len(f.Cards))
	}
}

func TestDamagedBoardIsNotOverwritten(t *testing.T) {
	setup(t)
	if _, err := Add(Card{Title: "x"}, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boardPath(), []byte(`{"cards":[`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(Card{Title: "y"}, false); err == nil {
		t.Error("wrote over a board that could not be read")
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Bound the arm64 replay buffer": "bound-the-arm64-replay-buffer",
		"Fix: a/b & c!":                 "fix-a-b-c",
		"a very long title that has to be cut at a word boundary": "a-very-long-title-that-has-to-be-cut-at",
	} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
	if got := slug("日本"); !strings.HasPrefix(got, "task-") {
		t.Errorf("slug without ASCII letters = %q", got)
	}
}
