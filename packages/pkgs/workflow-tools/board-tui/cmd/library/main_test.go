package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestInitNeverTouchesAnExistingLibrary(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "library")
	if err := create(dir); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(dir, "INDEX.md")
	if err := os.WriteFile(mine, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if create(dir) == nil || fetch(dir, "/nowhere") == nil {
		t.Error("init went ahead over an existing library")
	}
	if got, _ := os.ReadFile(mine); string(got) != "mine" {
		t.Errorf("INDEX.md is now %q", got)
	}
}

func TestListed(t *testing.T) {
	dir := t.TempDir()
	if got, err := listed(dir); got != nil || err != nil {
		t.Errorf("without skills.txt: %v, %v", got, err)
	}
	text := "# comment\n~/a  # mine\n\nwith#hash\n"
	if err := os.WriteFile(filepath.Join(dir, "skills.txt"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := listed(dir); !reflect.DeepEqual(got, []string{"~/a", "with#hash"}) {
		t.Errorf("listed = %v", got)
	}
}
