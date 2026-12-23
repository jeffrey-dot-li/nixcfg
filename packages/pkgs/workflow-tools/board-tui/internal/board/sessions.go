package board

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Session is a stored Pi session.
type Session struct {
	ID       string    `json:"id"`
	Path     string    `json:"path"`
	Dir      string    `json:"cwd"`
	Repo     string    `json:"repo"`
	Title    string    `json:"title"`
	LastUsed time.Time `json:"last_used"`
}

// indexEntry is what the index remembers about one session file. Session files
// only grow, so an update reads just the part after Offset.
type indexEntry struct {
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mtime"`
	Offset  int64     `json:"offset"`
	ID      string    `json:"id,omitempty"`
	Dir     string    `json:"cwd,omitempty"`
	Name    string    `json:"name,omitempty"`
	Prompt  string    `json:"prompt,omitempty"`
	Child   bool      `json:"child,omitempty"`
}

func sessionsRoot() string {
	if d := os.Getenv("PI_CODING_AGENT_SESSION_DIR"); d != "" {
		return d
	}
	agent := os.Getenv("PI_CODING_AGENT_DIR")
	if agent == "" {
		agent = filepath.Join(home(), ".pi", "agent")
	}
	return filepath.Join(agent, "sessions")
}

func indexPath() string { return filepath.Join(StateDir(), "session-index.json") }

// Sessions lists the sessions used in the last `days` days (0 for all), most
// recent first. Sessions without a prompt and child agents' sessions are left out.
func Sessions(days int) ([]Session, error) {
	root := sessionsRoot()
	var paths []string
	for _, pattern := range []string{"*.jsonl", "*/*.jsonl"} {
		m, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			return nil, err
		}
		paths = append(paths, m...)
	}
	index := map[string]indexEntry{}
	if raw, err := os.ReadFile(indexPath()); err == nil {
		_ = json.Unmarshal(raw, &index) // A bad index is rebuilt.
	}

	type job struct {
		path string
		info os.FileInfo
	}
	var jobs []job
	next := map[string]indexEntry{}
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if e, ok := index[p]; ok {
			next[p] = e
			if e.Size == info.Size() && e.ModTime.Equal(info.ModTime()) {
				continue
			}
		}
		if days <= 0 || time.Since(info.ModTime()) < time.Duration(days)*24*time.Hour {
			jobs = append(jobs, job{p, info})
		}
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	slots := make(chan struct{}, runtime.NumCPU())
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			mu.Lock()
			prev := next[j.path]
			mu.Unlock()
			e, err := scan(j.path, j.info, prev)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				delete(next, j.path)
				return
			}
			next[j.path] = e
		}()
	}
	wg.Wait()
	if len(jobs) > 0 || len(next) != len(index) {
		if err := os.MkdirAll(StateDir(), 0o755); err == nil {
			_ = writeJSON(indexPath(), next) // Only a cache.
		}
	}

	children := childSessionIDs()
	repos := map[string]string{}
	var out []Session
	for p, e := range next {
		if e.Prompt == "" || e.Child || children[e.ID] {
			continue
		}
		if days > 0 && time.Since(e.ModTime) >= time.Duration(days)*24*time.Hour {
			continue
		}
		if _, ok := repos[e.Dir]; !ok {
			repos[e.Dir] = RepoName(e.Dir)
		}
		title := e.Name
		if title == "" {
			title = e.Prompt
		}
		out = append(out, Session{ID: e.ID, Path: p, Dir: e.Dir, Repo: repos[e.Dir], Title: title, LastUsed: e.ModTime})
	}
	slices.SortFunc(out, func(a, b Session) int {
		if c := b.LastUsed.Compare(a.LastUsed); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

type entry struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Cwd     string `json:"cwd"`
	Name    string `json:"name"`
	Message struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func scan(path string, info os.FileInfo, prev indexEntry) (indexEntry, error) {
	e := prev
	if e.Offset > info.Size() || e.ID == "" {
		e = indexEntry{}
	}
	fh, err := os.Open(path)
	if err != nil {
		return e, err
	}
	defer fh.Close()
	if _, err := fh.Seek(e.Offset, io.SeekStart); err != nil {
		return e, err
	}
	r := bufio.NewReaderSize(fh, 256*1024)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				break // A line without its newline is still being written.
			}
			return e, err
		}
		e.Offset += int64(len(line))
		switch {
		case bytes.HasPrefix(line, []byte(`{"type":"session"`)), bytes.HasPrefix(line, []byte(`{"type":"session_info"`)):
			var x entry
			if json.Unmarshal(line, &x) != nil {
				continue
			}
			if x.Type == "session" {
				e.ID, e.Dir = x.ID, x.Cwd
			} else {
				e.Name = oneLine(x.Name, 200)
			}
		case e.Prompt == "" && bytes.Contains(line, []byte(`"role":"user"`)):
			var x entry
			if json.Unmarshal(line, &x) == nil && x.Message.Role == "user" {
				e.Prompt = oneLine(messageText(x.Message.Content), 200)
			}
		case !e.Child && bytes.Contains(line, []byte(`"name":"reply_to_parent"`)):
			// Only child agents have this tool. Their mailbox records them too, but
			// it can be cleaned up while the session stays.
			var x entry
			e.Child = json.Unmarshal(line, &x) == nil && x.Message.Role == "assistant"
		}
	}
	if e.ID == "" {
		return e, errors.New("not a Pi session")
	}
	e.Size, e.ModTime = info.Size(), info.ModTime()
	return e, nil
}

func firstTitle(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	e, err := scan(path, info, indexEntry{})
	if err != nil {
		return ""
	}
	if e.Name != "" {
		return e.Name
	}
	return e.Prompt
}

func messageText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(raw, &parts)
	var texts []string
	for _, p := range parts {
		if p.Type == "text" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func oneLine(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return s
}

// Tail returns the last prompt and the last reply of a session.
func Tail(path string) (prompt, reply string) {
	fh, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer fh.Close()
	size, err := fh.Seek(0, io.SeekEnd)
	if err != nil {
		return "", ""
	}
	// Tool output can put megabytes between two prompts, so widen until both show up.
	for window := int64(256 * 1024); ; window *= 8 {
		start := max(0, size-window)
		buf := make([]byte, size-start)
		if _, err := fh.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
			return "", ""
		}
		prompt, reply = "", ""
		lines := bytes.Split(buf, []byte("\n"))
		for i := len(lines) - 1; i >= 0 && prompt == ""; i-- {
			isUser := bytes.Contains(lines[i], []byte(`"role":"user"`))
			if !isUser && (reply != "" || !bytes.Contains(lines[i], []byte(`"role":"assistant"`))) {
				continue
			}
			var x entry
			if json.Unmarshal(lines[i], &x) != nil {
				continue
			}
			text := strings.TrimSpace(messageText(x.Message.Content))
			switch {
			case x.Message.Role == "user":
				prompt = text
			case x.Message.Role == "assistant" && reply == "":
				reply = text
			}
		}
		if prompt != "" || start == 0 || window > 32*1024*1024 {
			return prompt, reply
		}
	}
}

// SessionFile finds the file of a session.
func SessionFile(id string) string {
	if id == "" {
		return ""
	}
	for _, pattern := range []string{"*/*_" + id + ".jsonl", "*_" + id + ".jsonl"} {
		if m, _ := filepath.Glob(filepath.Join(sessionsRoot(), pattern)); len(m) > 0 {
			return m[0]
		}
	}
	return ""
}

// WorktreeRoot is where `wt` keeps managed worktrees, as <repo>/<slug>.
func WorktreeRoot() string {
	if d := os.Getenv("WT_ROOT"); d != "" {
		return d
	}
	return filepath.Join(stateHome(), "worktrees")
}

// RepoName is the name of the repository a directory belongs to. A worktree
// counts as its main repository, also after the worktree has been removed if
// `wt` managed it.
func RepoName(dir string) string {
	if dir == "" {
		return ""
	}
	if rel, err := filepath.Rel(WorktreeRoot(), dir); err == nil && filepath.IsLocal(rel) && rel != "." {
		return strings.Split(rel, string(filepath.Separator))[0]
	}
	for d := dir; d != home(); d = filepath.Dir(d) {
		dotgit := filepath.Join(d, ".git")
		if info, err := os.Stat(dotgit); err == nil {
			if !info.IsDir() {
				raw, _ := os.ReadFile(dotgit)
				gitdir := strings.TrimSpace(strings.TrimPrefix(string(raw), "gitdir:"))
				if main, _, ok := strings.Cut(gitdir, "/.git/worktrees/"); ok {
					return filepath.Base(main)
				}
			}
			return filepath.Base(d)
		}
		if d == filepath.Dir(d) {
			break
		}
	}
	if dir == home() {
		return "~"
	}
	for _, tmp := range []string{"/tmp/", "/private/tmp/", "/var/folders/", "/private/var/folders/"} {
		if strings.HasPrefix(dir+"/", tmp) {
			return "tmp"
		}
	}
	return filepath.Base(dir)
}
