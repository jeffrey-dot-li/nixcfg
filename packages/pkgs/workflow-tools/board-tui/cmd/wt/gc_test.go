package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets the tests run this program itself: it exits on errors.
func TestMain(m *testing.M) {
	if os.Getenv("WT_TEST_RUN") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestGCKeepsWorktreesThatAreNotFinished(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	if _, err := processDirs(); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	t.Setenv("WT_ROOT", filepath.Join(dir, "root"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "t")
		t.Setenv("GIT_"+who+"_EMAIL", "t@t")
	}
	repo := filepath.Join(dir, "repo")
	run := func(cwd string, args ...string) string {
		t.Helper()
		out, err := runIn(cwd, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	wt := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(os.Args[0], args...)
		cmd.Dir, cmd.Env = repo, append(os.Environ(), "WT_TEST_RUN=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("wt %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("", "git", "init", "-q", "-b", "main", repo)
	run(repo, "git", "commit", "-q", "--allow-empty", "-m", "init")

	paths := map[string]string{}
	for _, name := range []string{"new", "dirty", "unmerged", "merged", "used"} {
		// The flags come first here and last in other calls; both must work.
		paths[name] = wt("create", "--goal", "x", name)
		if name != "new" {
			run(paths[name], "git", "commit", "-q", "--allow-empty", "-m", name)
		}
		if name != "new" && name != "unmerged" {
			run(repo, "git", "merge", "-q", "--no-ff", "-m", "merge", name)
		}
	}
	if err := os.WriteFile(filepath.Join(paths["dirty"], "f"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	user := exec.Command("sleep", "60")
	user.Dir = paths["used"]
	if err := user.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = user.Process.Kill(); _ = user.Wait() }()

	out := wt("gc")
	for name, path := range paths {
		_, err := os.Stat(path)
		if gone := os.IsNotExist(err); gone != (name == "merged") {
			t.Errorf("%s: removed = %v\n%s", name, gone, out)
		}
	}
}
