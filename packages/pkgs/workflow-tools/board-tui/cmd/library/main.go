// Command library sets up and checks the library: a private directory of
// project knowledge that every Pi session reads (see library.ts in the pi
// wrapper). This program knows the layout, never the contents.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const usage = `Usage:
  library init             create an empty library
  library init <git-url>   fetch an existing one
  library status           show what Pi sessions get from it, and what is missing

The library is ~/.local/share/library, or $PI_LIBRARY.
`

var layout = map[string]string{
	"INDEX.md": "", // Pi leaves out an empty index.
	"skills.txt": `# Skills every Pi session sees, whatever directory it starts in. Only what is
# listed here is loaded, besides the library's own skills/. A line is one skill
# or a folder of skills; list single skills from repos where others add them too.
`,
	"README.md": `# Library

Project knowledge for every Pi session on this machine.

- INDEX.md: one page that every session sees. Say what exists and where to look.
- topics/: one short file per topic, read when needed.
- skills/: skills that belong to no other repository.
- skills.txt: skills in other repositories.

Restart Pi after changing INDEX.md or the skills.
`,
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "library:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "init":
		return create(root())
	case len(args) == 2 && args[0] == "init" && !strings.HasPrefix(args[1], "-"):
		return fetch(root(), args[1])
	case len(args) == 1 && args[0] == "status":
		return status(root())
	case len(args) == 1 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help"):
		fmt.Print(usage)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	os.Exit(2)
	return nil
}

func expand(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return home + p[1:]
	}
	return p
}

// root matches libraryRoot in library.ts.
func root() string {
	if p := os.Getenv("PI_LIBRARY"); p != "" {
		return expand(p)
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = expand("~/.local/share")
	}
	return filepath.Join(data, "library")
}

func mustBeFree(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(entries) == 0) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%s already exists; see `library status`", dir)
}

func create(dir string) error {
	if err := mustBeFree(dir); err != nil {
		return err
	}
	for _, d := range []string{"topics", "skills"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return err
		}
	}
	for name, text := range layout {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return err
		}
	}
	fmt.Println("Created", dir)
	return nil
}

func fetch(dir, url string) error {
	if err := mustBeFree(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	cmd := exec.Command("git", "clone", "--", url, dir)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git clone: %w", err)
	}
	return status(dir)
}

var comment = regexp.MustCompile(`(^|\s)#.*$`)

// listed reads skills.txt the way skillDirectories in library.ts does.
func listed(dir string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "skills.txt"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(comment.ReplaceAllString(line, "")); line != "" {
			out = append(out, line)
		}
	}
	return out, err
}

func skillsIn(dir string) []string {
	var names []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "SKILL.md" {
			names = append(names, filepath.Base(filepath.Dir(p)))
		}
		return nil
	})
	return names
}

func status(dir string) error {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("no library at %s; create one with `library init`", dir)
	}
	fmt.Println("Library:", dir)
	index, err := os.ReadFile(filepath.Join(dir, "INDEX.md"))
	switch words := len(strings.Fields(string(index))); {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	case words == 0:
		fmt.Println("Index:   empty")
	default:
		fmt.Printf("Index:   %d words, in every session's prompt\n", words)
	}
	paths, err := listed(dir)
	if err != nil {
		return err
	}
	fmt.Println("Skills:")
	for i, line := range append([]string{"skills"}, paths...) {
		p := expand(line)
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		names := skillsIn(p)
		switch _, err := os.Stat(p); {
		case i == 0 && len(names) == 0: // The library has none of its own.
		case err != nil:
			fmt.Printf("  missing  %s\n", line)
		case len(names) == 0:
			fmt.Printf("  no skill %s\n", line)
		default:
			fmt.Printf("  %-8d %s: %s\n", len(names), line, strings.Join(names, ", "))
		}
	}
	return nil
}
