package board

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

func byID(b Board) map[string]Item {
	out := map[string]Item{}
	for _, it := range b.Items {
		out[it.ID] = it
	}
	return out
}

func TestCardsStayPutUnlessAThreadAsks(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		col, state string
		acked      time.Time
		want       string
		finished   bool
	}{
		{"active", Working, now.Add(-time.Hour), "active", false},
		{"active", Done, now.Add(-time.Hour), "active", true},
		{"active", Done, now.Add(time.Second), "active", false}, // Dismissed since.
		{"active", Asking, now.Add(-time.Hour), "inbox", false},
		{"active", Failed, now.Add(-time.Hour), "inbox", false},
		{"active", Asking, now.Add(time.Second), "active", false},
		{"blocked", Done, now.Add(-time.Hour), "blocked", true},
		{"blocked", Asking, now.Add(-time.Hour), "inbox", false},
	} {
		f := &File{Cards: []Card{{ID: "c", Col: tc.col, AckedAt: tc.acked, Threads: []Thread{{Session: "s0"}, {Session: "s"}}}}}
		got := Join(f, Live{Pis: []LivePi{pi("b", "s", tc.state, now)}}, noTitle).Items[0]
		if got.Column != tc.want || got.Finished != tc.finished {
			t.Errorf("%s card, %s: in %s, finished %v; want %s, %v", tc.col, tc.state, got.Column, got.Finished, tc.want, tc.finished)
		}
	}
}

func TestAQuestionShowsOnTheCurrentCardOnly(t *testing.T) {
	setup(t)
	th := Thread{Session: "s"}
	first, _ := Add(Card{Title: "first", Col: "active", Threads: []Thread{th}})
	second, _ := Add(Card{Title: "second", Col: "active", Threads: []Thread{th}})
	live := Live{Pis: []LivePi{pi("b", "s", Asking, time.Now().Add(time.Hour))}}
	columns := func() (string, string) {
		f, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		got := byID(Join(f, live, noTitle))
		return got[first.ID].Column, got[second.ID].Column
	}
	if a, b := columns(); a != "inbox" || b != "active" {
		t.Errorf("a card made on the side took over: %s, %s", a, b)
	}
	if err := Link(second.ID, th, true); err != nil {
		t.Fatal(err)
	}
	if a, b := columns(); a != "active" || b != "inbox" {
		t.Errorf("switched to second: %s, %s", a, b)
	}
	if err := Link(first.ID, th, false); err != nil {
		t.Fatal(err)
	}
	if a, b := columns(); a != "active" || b != "inbox" {
		t.Errorf("linking again switched the card: %s, %s", a, b)
	}
	if err := Link(first.ID, th, true); err != nil {
		t.Fatal(err)
	}
	if err := Move(first.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	if a, b := columns(); a != "done" || b != "inbox" {
		t.Errorf("first is done: %s, %s", a, b)
	}
}

func TestThreadsWithoutACard(t *testing.T) {
	now := time.Now()
	f := &File{
		Cards:   []Card{{ID: "c", Col: "active", Threads: []Thread{{Session: "s1"}, {Session: "s2", Block: "b2"}, {Session: "s3", Block: "b3"}}}},
		OneOffs: []OneOff{{Thread: Thread{Session: "busy"}}, {Thread: Thread{Session: "answered"}}, {Thread: Thread{Session: "gone"}}, {Thread: Thread{Session: "old"}, Closed: true}},
	}
	live := Live{
		Pis: []LivePi{
			pi("b3", "", Idle, now), // No message yet, so it has no session to report.
			pi("b4", "lib", Done, now), pi("b5", "kid", Asking, now),
			pi("b6", "loose", Done, now), pi("b7", "asks", Asking, now),
			pi("b8", "busy", Working, now), pi("b9", "answered", Done, now),
		},
		Open: map[string]OpenBlock{"b2": {RexSession: "r"}}, Librarian: "lib", ChildIDs: map[string]bool{"kid": true},
		Children: map[string][]Child{"loose": {{Name: "helper"}}},
	}
	b := Join(f, live, noTitle)
	got := byID(b)
	var states []string
	for _, v := range got["c"].Threads {
		states = append(states, v.State)
	}
	if want := []string{Asleep, Idle, Idle}; !slices.Equal(states, want) {
		t.Errorf("thread states %v, want %v", states, want)
	}
	for id, kind := range map[string]string{"pi-asks": "thread", "pi-answered": "one-off", "pi-gone": "one-off"} {
		if got[id].Kind != kind || got[id].Column != "inbox" {
			t.Errorf("%s: %+v", id, got[id])
		}
	}
	if len(got) != 4 {
		t.Errorf("%d items, want the card and three in the inbox", len(got))
	}
	var loose []string
	for _, v := range b.Loose {
		loose = append(loose, v.Session)
	}
	if want := []string{"loose", "busy"}; !slices.Equal(loose, want) && !slices.Equal(loose, []string{"busy", "loose"}) {
		t.Errorf("loose threads %v, want %v", loose, want)
	}
}

func TestReviewRequests(t *testing.T) {
	dir := setup(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	repo := filepath.Join(dir, "repo")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", repo, "switch", "-qc", "feat"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	c, _ := Add(Card{Title: "x", Col: "active", Threads: []Thread{{Session: "s"}}})
	r, err := RequestReview(Review{Session: "s"}, repo)
	if err != nil || r.Target != "feat" || !samePath(r.Dir, repo) {
		t.Fatalf("request: %+v, %v", r, err)
	}
	for _, bad := range []string{"main", "nope"} {
		if _, err := RequestReview(Review{Session: "s", Target: bad}, repo); err == nil {
			t.Errorf("a request for %s was accepted", bad)
		}
	}
	show := func() map[string]Item {
		t.Helper()
		f, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		return byID(Join(f, Live{Pis: []LivePi{pi("b", "s", Idle, time.Now()), pi("b2", "other", Idle, time.Now())}}, noTitle))
	}
	if it := show()[c.ID]; it.Column != "inbox" || it.Needs == nil || !it.Needs.WantsReview() {
		t.Errorf("after the request: %+v", it)
	}
	// Working on another card later leaves the request where it was made, and a
	// question then shows on the other card only.
	side, _ := Add(Card{Title: "side", Col: "blocked", Threads: []Thread{{Session: "s"}}})
	for _, current := range []bool{false, true} {
		if err := Link(side.ID, Thread{Session: "s"}, current); err != nil {
			t.Fatal(err)
		}
		all := show()
		if it := all[side.ID]; it.Column != "blocked" || it.Threads[0].Review != nil {
			t.Errorf("current=%v: the request shows on the side card: %+v", current, it)
		}
		if it := all[c.ID]; it.Column != "inbox" || it.Needs == nil || !it.Needs.WantsReview() {
			t.Errorf("current=%v: the request left its card: %+v", current, it)
		}
	}
	f, _ := Load()
	b := Join(f, Live{Pis: []LivePi{pi("b", "s", Asking, time.Now().Add(time.Hour))}}, noTitle)
	if all := byID(b); all[side.ID].Column != "inbox" || all[side.ID].Needs.WantsReview() || !all[c.ID].Needs.WantsReview() {
		t.Errorf("a question on one card and a request on the other: %+v", all)
	}
	if v, err := b.FindThread("s"); err != nil || v.Review == nil {
		t.Errorf("the thread by its ID has no request: %+v, %v", v, err)
	}
	if err := Remove(side.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := RequestReview(Review{Session: "other"}, repo); err != nil {
		t.Fatal(err)
	}
	if show()["pi-other"].Column != "inbox" {
		t.Error("a request by a thread without a card is not shown")
	}
	if err := ReviewDone(repo, "feat", 0); err != nil {
		t.Fatal(err)
	}
	if all := show(); all[c.ID].Column != "active" || len(all) != 1 {
		t.Errorf("after the review: %+v", all)
	}
	if _, err := RequestReview(Review{Session: "s"}, repo); err != nil {
		t.Fatal(err)
	}
	if err := Dismiss(show()[c.ID]); err != nil {
		t.Fatal(err)
	}
	if show()[c.ID].Column != "active" {
		t.Error("dismissing did not withdraw the request")
	}
}

func TestPiBeside(t *testing.T) {
	l := Live{
		Open: map[string]OpenBlock{"nvim": {Window: "w"}, "pi": {Window: "w"}, "far": {Window: "v"}},
		Pis:  []LivePi{{Block: "far", Window: "v"}, {Block: "pi", Window: "w"}},
	}
	for prefer, want := range map[string]string{"": "pi", "far": "far", "gone": "pi"} {
		if p, ok := l.PiBeside("nvim", prefer); !ok || p.Block != want {
			t.Errorf("PiBeside(prefer %q) = %q, want %q", prefer, p.Block, want)
		}
	}
	if _, ok := l.PiBeside("unknown", ""); ok {
		t.Error("found a Pi beside a block that is not open")
	}
}

func TestASessionGivenByItsFile(t *testing.T) {
	setup(t)
	path := writeSession(t, "abc", "/w", 0)
	if got := pi("b", path, Done, time.Now()).SessionID(); got != "abc" {
		t.Errorf("SessionID = %q, want the one in the file", got)
	}
}

func TestLinkingAOneOffKeepsIt(t *testing.T) {
	setup(t)
	if err := Mutate(func(f *File) error { f.OneOffs = []OneOff{{Thread: Thread{Session: "s"}}}; return nil }); err != nil {
		t.Fatal(err)
	}
	c, _ := Add(Card{Title: "x"})
	if err := Link(c.ID, Thread{Session: "s"}, false); err != nil {
		t.Fatal(err)
	}
	if f, _ := Load(); len(f.OneOffs) != 0 || len(f.Cards[0].Threads) != 1 {
		t.Errorf("after linking: %+v", f)
	}
	if err := Unlink(c.ID, "s"); err != nil {
		t.Fatal(err)
	}
	if f, _ := Load(); len(f.Cards[0].Threads) != 0 || len(f.Current) != 0 {
		t.Errorf("after unlinking: %+v", f)
	}
}

func TestNotes(t *testing.T) {
	setup(t)
	c, _ := Add(Card{Title: "x", Note: "mine"})
	if err := AppendNote(c.ID, "theirs"); err != nil {
		t.Fatal(err)
	}
	if f, _ := Load(); f.Cards[0].Note != "mine\n"+time.Now().Format("Jan 2")+": theirs" {
		t.Errorf("note is %q", f.Cards[0].Note)
	}
}

func TestVersion1BoardsAreKept(t *testing.T) {
	setup(t)
	old := `{"version":1,"cards":[{"id":"a","title":"T","priority":"P0","col":"active","dir":"/w","pi_session_id":"s","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}]}`
	if err := os.MkdirAll(StateDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boardPath(), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Cards[0].Threads; len(got) != 1 || got[0].Session != "s" || got[0].Dir != "/w" || got[0].Title != "T" {
		t.Errorf("threads after the upgrade: %+v", got)
	}
}

func TestInputIsChecked(t *testing.T) {
	setup(t)
	c, err := Add(Card{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if Move(c.ID, "actve", "") == nil {
		t.Error("moved to a column that does not exist")
	}
	if SetPriority(c.ID, "P9") == nil {
		t.Error("set a priority that does not exist")
	}
	if _, err := Add(Card{Title: "  "}); err == nil {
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
			if _, err := Add(Card{Title: "x"}); err != nil {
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
	if _, err := Add(Card{Title: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boardPath(), []byte(`{"cards":[`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(Card{Title: "y"}); err == nil {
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

func TestFullScreen(t *testing.T) {
	view := func(zoomed string) []byte {
		return []byte(`{"windows":[
			{"tiled_zoomed_block_id":"x","layers":[{"blocks":[{"block_id":"x"}]}]},
			{` + zoomed + `"layers":[{"blocks":[{"block_id":"a"},{"block_id":"b"}]}]}]}`)
	}
	if fullScreen(view(""), "a") {
		t.Error("another window's full screen counts")
	}
	if !fullScreen(view(`"tiled_zoomed_block_id":"b",`), "a") {
		t.Error("the pane beside it is in full screen")
	}
	if fullScreen([]byte("?"), "a") {
		t.Error("no answer counts as full screen")
	}
}

func TestWaitingAndFinished(t *testing.T) {
	now := time.Now()
	report := func(watched bool, waiting ...string) map[string]Report {
		return map[string]Report{"s": {SettledAt: now, Watched: watched, Waiting: waiting}}
	}
	busy := map[string][]Child{"s": {{Name: "helper", State: Working}}}
	idle := map[string][]Child{"s": {{Name: "helper", State: Idle}}}
	for name, tc := range map[string]struct {
		state    string
		reports  map[string]Report
		children map[string][]Child
		acked    time.Time
		col      string
		shows    string
		finished bool
	}{
		"finished unseen":        {Done, report(false), nil, time.Time{}, "inbox", Done, true},
		"finished, idle helper":  {Done, report(false), idle, time.Time{}, "inbox", Done, true},
		"replied while watched":  {Done, report(true), nil, time.Time{}, "active", Done, true},
		"waits for a task":       {Done, report(false, "build"), nil, time.Time{}, "active", Waiting, false},
		"waits for an agent":     {Done, report(false), busy, time.Time{}, "active", Waiting, false},
		"dismissed":              {Done, report(false), nil, now.Add(time.Second), "active", Done, false},
		"an older Pi":            {Done, nil, nil, time.Time{}, "active", Done, true},
		"working beside a task":  {Working, report(false, "build"), nil, time.Time{}, "active", Working, false},
		"asks while a task runs": {Asking, report(false, "build"), nil, time.Time{}, "inbox", Asking, false},
	} {
		f := &File{Cards: []Card{{ID: "c", Col: "active", AckedAt: tc.acked, Threads: []Thread{{Session: "s"}}}}}
		it := Join(f, Live{Pis: []LivePi{pi("b", "s", tc.state, now)}, Reports: tc.reports, Children: tc.children}, noTitle).Items[0]
		if it.Column != tc.col || it.Threads[0].State != tc.shows || it.Finished != tc.finished {
			t.Errorf("%s: in %s as %s, finished %v", name, it.Column, it.Threads[0].State, it.Finished)
		}
	}

	// Of several threads, a question comes before a review, and that before a result.
	f := &File{
		Cards:   []Card{{ID: "c", Col: "active", Threads: []Thread{{Session: "s"}, {Session: "r"}, {Session: "q"}}}},
		Reviews: []Review{{Session: "r", Target: "feat"}},
	}
	live := Live{Pis: []LivePi{pi("b", "s", Done, now), pi("b2", "r", Idle, now), pi("b3", "q", Idle, now)}, Reports: report(false)}
	if got := Join(f, live, noTitle).Items[0].Needs; got == nil || got.Session != "r" {
		t.Errorf("a review and a result: %+v", got)
	}
	live.Pis[2].State = Asking
	if got := Join(f, live, noTitle).Items[0].Needs; got == nil || got.Session != "q" {
		t.Errorf("a question too: %+v", got)
	}
}
