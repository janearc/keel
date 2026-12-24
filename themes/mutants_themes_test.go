package themes

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unicode/utf8"
)

// noUmask clears the process umask for a test, so that files get exactly the
// modes the code asks for.
func noUmask(t *testing.T) {
	t.Helper()
	old := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(old) })
}

// notRoot skips a test that depends on permission checks when run as root.
func notRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
}

// wantPerm fails the test unless path has exactly these permissions.
func wantPerm(t *testing.T, path string, want fs.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Errorf("%s: %v", path, err)
		return
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s: mode %o, want %o", path, got, want)
	}
}

// chmodBack sets a mode and restores 0o755 when the test ends.
func chmodBack(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o755) })
}

// writeTheme writes a theme file with a touched date, state and body.
func writeTheme(t *testing.T, dir, name, touched, state, body string) {
	t.Helper()
	text := "# " + name + "\nstate: " + state + "\nopened: 2026-09-01\n" +
		"touched: " + touched + "\n\n" + body
	err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(text),
		0o644)
	if err != nil {
		t.Fatal(err)
	}
}

// aFile returns a path under a regular file, where no directory can be created
// or listed.
func aFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestParseMissing checks that a missing file is an error, not an empty theme.
func TestParseMissing(t *testing.T) {
	theme, err := parse(filepath.Join(t.TempDir(), "none.md"))
	if err == nil || theme != nil {
		t.Errorf("a missing file: %v %v", theme, err)
	}
}

// TestSummarySkipsDated checks that the summary is the first line that is
// neither blank nor dated.
func TestSummarySkipsDated(t *testing.T) {
	cases := map[string]string{
		"\n- dated\n  the gist  \n": "the gist",
		"- dated\nthe gist\n":       "the gist",
		"\n\nthe gist\n- dated\n":   "the gist",
		"- only dated\n":            "",
		"":                          "",
	}
	for body, want := range cases {
		theme := &Theme{body: body}
		if got := theme.summary(); got != want {
			t.Errorf("%q: got %q, want %q", body, got, want)
		}
	}
}

// TestSetKeys checks that a new key is appended once and an existing one stays
// in place.
func TestSetKeys(t *testing.T) {
	theme := &Theme{head: map[string]string{"state": "live"},
		keys: []string{"state"}}
	theme.set("state", "closed")
	theme.set("extra", "1")
	theme.set("extra", "2")
	if strings.Join(theme.keys, ",") != "state,extra" ||
		theme.head["state"] != "closed" || theme.head["extra"] != "2" {
		t.Errorf("keys %v head %v", theme.keys, theme.head)
	}
}

// TestWriteMode checks the mode of a new file.
func TestWriteMode(t *testing.T) {
	noUmask(t)
	path := filepath.Join(t.TempDir(), "n.md")
	theme := &Theme{path: path, name: "n", head: map[string]string{}}
	if err := theme.write(); err != nil {
		t.Fatal(err)
	}
	wantPerm(t, path, 0o644)
}

// TestAllShapes checks that directories, other files and the readme are
// skipped, equal dates keep their order, and listing or read errors are
// reported.
func TestAllShapes(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "sub.md"), 0o755)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("x"), 0o644)
	for _, name := range []string{"c", "a", "d", "b"} {
		writeTheme(t, dir, name, "2026-09-20", "live", "gist\n")
	}
	all, err := All(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, theme := range all {
		got = append(got, theme.name)
	}
	if strings.Join(got, ",") != "a,b,c,d" {
		t.Errorf("order: %v", got)
	}
	// A missing directory has no themes. One that cannot be listed is an
	// error.
	if all, err := All(filepath.Join(dir, "none")); err != nil || all != nil {
		t.Errorf("a missing directory: %v %v", all, err)
	}
	if _, err := All(aFile(t)); err == nil {
		t.Error("a file where the directory goes")
	}
}

// TestAllUnreadable checks that an unreadable theme is reported by All, Live,
// Find and Wake.
func TestAllUnreadable(t *testing.T) {
	notRoot(t)
	dir := t.TempDir()
	writeTheme(t, dir, "a", "2026-09-20", "live", "gist\n")
	chmodBack(t, filepath.Join(dir, "a.md"), 0)
	if _, err := All(dir); err == nil {
		t.Error("All")
	}
	if _, err := Live(dir); err == nil {
		t.Error("Live")
	}
	if _, err := Find(dir, []string{"gist"}); err == nil {
		t.Error("Find")
	}
	text, used, live, err := Wake(dir, 1000)
	if err == nil || text != "" || used != 0 || live != 0 {
		t.Errorf("Wake: %q %d %d %v", text, used, live, err)
	}
}

// TestOpenFailures covers a directory that cannot be created and a file that
// cannot be written, and checks the new directory's mode.
func TestOpenFailures(t *testing.T) {
	notRoot(t)
	noUmask(t)
	dir := filepath.Join(t.TempDir(), "themes")
	if _, err := Open(dir, "a", "w", clock); err != nil {
		t.Fatal(err)
	}
	wantPerm(t, dir, 0o755)
	wantPerm(t, filepath.Join(dir, "a.md"), 0o644)

	_, err := Open(filepath.Join(aFile(t), "x"), "a", "w", clock)
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Op != "mkdir" {
		t.Errorf("a directory that cannot be made: %v", err)
	}
	chmodBack(t, dir, 0o555)
	msg, err := Open(dir, "b", "w", clock)
	if err == nil || msg != "" {
		t.Errorf("a directory nobody can write: %q %v", msg, err)
	}
}

// TestTouchCloseFailures covers a theme that cannot be read or written.
func TestTouchCloseFailures(t *testing.T) {
	notRoot(t)
	dir := t.TempDir()
	writeTheme(t, dir, "a", "2026-09-20", "live", "gist\n")
	path := filepath.Join(dir, "a.md")
	chmodBack(t, path, 0)
	if msg, err := Touch(dir, "a", "w", clock); err == nil || msg != "" {
		t.Errorf("touch unreadable: %q %v", msg, err)
	}
	if msg, err := Close(dir, "a", clock); err == nil || msg != "" {
		t.Errorf("close unreadable: %q %v", msg, err)
	}
	chmodBack(t, path, 0o444)
	if msg, err := Touch(dir, "a", "w", clock); err == nil || msg != "" {
		t.Errorf("touch unwritable: %q %v", msg, err)
	}
	if msg, err := Close(dir, "a", clock); err == nil || msg != "" {
		t.Errorf("close unwritable: %q %v", msg, err)
	}
	if _, err := Close(dir, "none", clock); err == nil {
		t.Error("close of a theme that is not there")
	}
}

// TestFindTerms checks that every word of three or more letters counts, and
// that themes matching nothing are left out.
func TestFindTerms(t *testing.T) {
	dir := t.TempDir()
	writeTheme(t, dir, "one", "2026-09-20", "live", "alpha only\n")
	writeTheme(t, dir, "two", "2026-09-19", "live", "beta only\n")
	writeTheme(t, dir, "three", "2026-09-18", "live", "gas and go\n")
	writeTheme(t, dir, "none", "2026-09-17", "live", "nothing here\n")
	hits, err := Find(dir, []string{"alpha beta", "gas"})
	if err != nil || len(hits) != 3 {
		t.Fatalf("%+v %v", hits, err)
	}
	// "go" has two letters and does not count, while "gas" has three.
	hits, _ = Find(dir, []string{"go"})
	if len(hits) != 0 {
		t.Errorf("two letters: %+v", hits)
	}
	hits, _ = Find(dir, []string{"gas"})
	if len(hits) != 1 || hits[0].theme.name != "three" {
		t.Errorf("three letters: %+v", hits)
	}
	if _, err := Find(aFile(t), []string{"gas"}); err == nil {
		t.Error("a file where the directory goes")
	}
}

// TestFindOrderAndLimit checks that equal scores keep their order and at most
// six hits are returned.
func TestFindOrderAndLimit(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"h", "b", "e", "a", "g", "c", "f", "d"} {
		writeTheme(t, dir, name, "2026-09-20", "live", "word\n")
	}
	hits, _ := Find(dir, []string{"word"})
	var got []string
	for _, hit := range hits {
		got = append(got, hit.theme.name)
	}
	if strings.Join(got, ",") != "a,b,c,d,e,f" {
		t.Errorf("eight equal hits: %v", got)
	}
	os.Remove(filepath.Join(dir, "a.md"))
	hits, _ = Find(dir, []string{"word"})
	if len(hits) != 6 {
		t.Errorf("seven hits: %d", len(hits))
	}
	os.Remove(filepath.Join(dir, "b.md"))
	hits, _ = Find(dir, []string{"word"})
	if len(hits) != 6 {
		t.Errorf("six hits: %d", len(hits))
	}
	os.Remove(filepath.Join(dir, "c.md"))
	hits, _ = Find(dir, []string{"word"})
	if len(hits) != 5 {
		t.Errorf("five hits: %d", len(hits))
	}
}

// block returns what Wake writes for one theme: its heading and body.
func block(name, touched, body string) string {
	return "## " + name + "  (touched " + touched + ")\n" +
		strings.TrimRight(body, " \n") + "\n"
}

// TestWakeBudget checks that characters are counted exactly: a block that
// fills the budget fits, and the characters used add up.
func TestWakeBudget(t *testing.T) {
	dir := t.TempDir()
	writeTheme(t, dir, "b", "2026-09-20", "live", "secondé gist\n")
	writeTheme(t, dir, "a", "2026-09-19", "live", "first gist\n")
	b1 := block("b", "2026-09-20", "secondé gist")
	b2 := block("a", "2026-09-19", "first gist")
	n1, n2 := utf8.RuneCountInString(b1), utf8.RuneCountInString(b2)

	text, used, live, err := Wake(dir, n1+n2)
	if err != nil || live != 2 || used != n1+n2 ||
		text != b1+"\n"+b2 {
		t.Errorf("both fit: %q %d %d %v", text, used, live, err)
	}
	text, used, _, _ = Wake(dir, n1+n2-1)
	if used != n1 || !strings.HasPrefix(text, b1) ||
		!strings.Contains(text, "## a  (touched 2026-09-19) -- over "+
			"budget\n") {
		t.Errorf("one fits: %q %d", text, used)
	}
	text, used, _, _ = Wake(dir, 5)
	if used != 0 || strings.Contains(text, "first gist") {
		t.Errorf("none fit: %q %d", text, used)
	}
	if _, used, live, _ := Wake(t.TempDir(), 100); used != 0 || live != 0 {
		t.Errorf("no themes: %d %d", used, live)
	}
}

// TestListLineCut checks that the summary is cut at 60 characters, not before.
func TestListLineCut(t *testing.T) {
	for _, size := range []int{59, 60, 61, 62, 80} {
		gist := strings.Repeat("é", size)
		theme := &Theme{name: "x", body: gist + "\n", head: map[string]string{}}
		want := gist
		if size > 60 {
			want = strings.Repeat("é", 60)
		}
		line := ListLine(theme)
		if !strings.HasSuffix(line, "  "+want) ||
			utf8.RuneCountInString(line) !=
				utf8.RuneCountInString(
					"  "+"x                            0000-00-00  "+want) {
			t.Errorf("%d characters: %q", size, line)
		}
	}
}
