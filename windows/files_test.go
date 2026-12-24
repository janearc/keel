package windows

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// madeFiles returns a directory with an empty file for each name.
func madeFiles(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		err := os.WriteFile(filepath.Join(dir, name), nil, 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Files finds window files past 99 in numeric order, and skips names that are
// not a number followed by the suffix.
func TestFilesPast99InNumberOrder(t *testing.T) {
	dir := madeFiles(t, "100-window.md", "07-window.md", "99-window.md",
		"116-window.md", "7-window.md", "now-window.md", "1a-window.md",
		"100.md", "99.md", "now.md", "07-window.md.bak")
	var got []string
	var numbers []int
	for _, file := range Files(dir, "-window.md") {
		got, numbers = append(got, file.Name), append(numbers, file.Number)
		if file.Path != filepath.Join(dir, file.Name+"-window.md") {
			t.Errorf("%s: path %s", file.Name, file.Path)
		}
	}
	if !slices.Equal(got, []string{"07", "99", "100", "116"}) ||
		!slices.Equal(numbers, []int{7, 99, 100, 116}) {
		t.Errorf("windows: %v %v", got, numbers)
	}
	handoffs := Paths(Files(dir, ".md"))
	want := []string{filepath.Join(dir, "99.md"),
		filepath.Join(dir, "100.md")}
	if !slices.Equal(handoffs, want) {
		t.Errorf("handoffs: %v", handoffs)
	}
}

// A directory that does not exist has no files.
func TestFilesOfNoFolder(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone")
	if files := Files(missing, ".md"); files != nil {
		t.Errorf("files: %v", files)
	}
	if paths := Paths(nil); len(paths) != 0 {
		t.Errorf("paths: %v", paths)
	}
}

// Numbered reads the window number from a file name or path.
func TestNumbered(t *testing.T) {
	for name, want := range map[string]int{"07.md": 7, "116.md": 116,
		"/a/b/100.md": 100, "99.md": 99} {
		if got, ok := Numbered(name, ".md"); !ok || got != want {
			t.Errorf("%s: %d %v", name, got, ok)
		}
	}
	for _, name := range []string{"now.md", "7.md", "1a.md", "100.txt",
		"07-window.md", ".md", "99999999999999999999999.md"} {
		if got, ok := Numbered(name, ".md"); ok {
			t.Errorf("%s: %d", name, got)
		}
	}
}
