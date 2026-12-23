package main

import "testing"

func TestLocation(t *testing.T) {
	for in, want := range map[string]struct {
		path string
		line int
	}{
		"/a/b.go":                        {"/a/b.go", 0},
		"/a/b.go:12":                     {"/a/b.go", 12},
		"/a/b.go:12-20":                  {"/a/b.go", 12},
		"/a/b.go:12:5-20:3":              {"/a/b.go", 12},
		"nvim-beside:///a/b%20(c).go#L7": {"/a/b (c).go", 7},
		"nvim-beside:///a/b.go":          {"/a/b.go", 0},
	} {
		if path, line, err := location(in); err != nil || path != want.path || line != want.line {
			t.Errorf("location(%q) = %q, %d, %v", in, path, line, err)
		}
	}
}
