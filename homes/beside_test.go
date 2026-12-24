package homes

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestBeside checks that only a binary directly in a vorrh's bin/, next to a
// config directory, finds the vorrh.
func TestBeside(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	exe := filepath.Join(root, "bin", "keel")
	if got := Beside(exe); got != "" {
		t.Errorf("no config directory yet: %q", got)
	}
	os.MkdirAll(filepath.Join(root, "config"), 0o755)
	if got := Beside(exe); got != root {
		t.Errorf("in its bin: %q", got)
	}
	if got := Beside(filepath.Join(root, "keel")); got != "" {
		t.Errorf("not in a bin: %q", got)
	}
	if got := Beside(filepath.Join(root, "config", "keel")); got != "" {
		t.Errorf("in another directory of the vorrh: %q", got)
	}
	if got := Beside(filepath.Join(root, "bin", "sub", "keel")); got != "" {
		t.Errorf("below the vorrh's bin: %q", got)
	}
}

// TestBesideThroughLinks checks that a keel linking to the vorrh's bin/keel
// finds the vorrh, whether the link is absolute, relative or chained. A link to
// a binary outside any vorrh finds none.
func TestBesideThroughLinks(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "config"), 0o755)
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	built := filepath.Join(t.TempDir(), "keel")
	os.WriteFile(built, []byte("k"), 0o755)
	os.Symlink(built, filepath.Join(root, "bin", "keel"))
	path := t.TempDir()
	mine := filepath.Join(path, "bin", "keel")
	os.MkdirAll(filepath.Dir(mine), 0o755)
	os.Symlink(filepath.Join(root, "bin", "keel"), mine)
	if got := Beside(mine); got != root {
		t.Errorf("absolute link: %q", got)
	}
	rel, _ := filepath.Rel(path, filepath.Join(root, "bin", "keel"))
	relative := filepath.Join(path, "relative")
	os.Symlink(rel, relative)
	if got := Beside(relative); got != root {
		t.Errorf("relative link %s: %q", rel, got)
	}
	twice := filepath.Join(path, "twice")
	os.Symlink(mine, twice)
	if got := Beside(twice); got != root {
		t.Errorf("a link to a link: %q", got)
	}
	if got := Beside(built); got != "" {
		t.Errorf("the build outside the vorrh: %q", got)
	}
}

// TestBesideCircleEnds checks that a symlink loop ends and finds no vorrh.
func TestBesideCircleEnds(t *testing.T) {
	dir := t.TempDir()
	one, two := filepath.Join(dir, "one"), filepath.Join(dir, "two")
	os.Symlink(two, one)
	os.Symlink(one, two)
	done := make(chan string)
	go func() { done <- Beside(one) }()
	select {
	case got := <-done:
		if got != "" {
			t.Errorf("a circle: %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a circle of links did not end")
	}
}
