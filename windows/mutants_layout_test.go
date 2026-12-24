package windows

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/janearc/keel/transcript"
)

// noUmask clears the process umask for the test, so that files get exactly the
// modes Layout asks for.
func noUmask(t *testing.T) {
	t.Helper()
	old := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(old) })
}

// at returns a time on a fixed day.
func at(hour, minute int) time.Time {
	return time.Date(2026, 10, 8, hour, minute, 0, 0, time.UTC)
}

// perm returns a path's permission bits, and fails the test if it is missing.
func perm(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

// dangle makes path a symlink to a target that cannot exist, so writing
// through it fails and stat reports it as missing.
func dangle(t *testing.T, path string) {
	t.Helper()
	target := filepath.Join(t.TempDir(), "nodir", "x")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// readOnly makes dir unwritable for the test. It skips the test if the process
// ignores file modes.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("running as root: modes do not stop a write")
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

// wholeDay covers the day, so every window in the session is closed.
var wholeDay = []Period{{from: at(0, 0), to: at(23, 59)}}

// Layout creates directories and files with the modes it asks for.
func TestLayoutModes(t *testing.T) {
	noUmask(t)
	root := t.TempDir()
	if _, err := Layout(scan(t), root, nil, 1); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{
		"summaries", "windows", filepath.Join("windows", "filtered"),
	} {
		if mode := perm(t, filepath.Join(root, dir)); mode != 0o755 {
			t.Errorf("%s: %v", dir, mode)
		}
	}
	files := []string{
		filepath.Join("summaries", "01-20261008-080000.md"),
		filepath.Join("windows", "01-window.md"),
		filepath.Join("windows", "filtered", "01-window.filtered.md"),
	}
	for _, file := range files {
		if mode := perm(t, filepath.Join(root, file)); mode != 0o644 {
			t.Errorf("%s: %v", file, mode)
		}
	}
	// A backfilled filtered copy gets the same mode.
	fl := filepath.Join(root, files[2])
	os.Remove(fl)
	if made, err := Layout(scan(t), root, nil, 1); err != nil || made != 1 {
		t.Fatalf("backfill: %d %v", made, err)
	}
	if mode := perm(t, fl); mode != 0o644 {
		t.Errorf("backfilled: %v", mode)
	}
}

// Stubs for a closed window get the same mode.
func TestLayoutStubModes(t *testing.T) {
	noUmask(t)
	root := t.TempDir()
	if _, err := Layout(scan(t), root, wholeDay, 1); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{
		filepath.Join("summaries", "01-20261008-080000.md"),
		filepath.Join("windows", "01-window.md"),
	} {
		if mode := perm(t, filepath.Join(root, file)); mode != 0o644 {
			t.Errorf("%s: %v", file, mode)
		}
	}
}

// A root that cannot be created is an error, and nothing is created.
func TestLayoutRootUnderAFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	made, err := Layout(scanLines(t), filepath.Join(file, "sub"), nil, 1)
	if err == nil || made != 0 {
		t.Errorf("got %d %v", made, err)
	}
}

// Failing to write a missing filtered copy is an error.
func TestLayoutBackfillWriteFails(t *testing.T) {
	root := t.TempDir()
	windowsDir := filepath.Join(root, "windows")
	if err := os.MkdirAll(filepath.Join(windowsDir, "filtered"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := Block(at(7, 3), "OPERATOR", "hello")
	if err := os.WriteFile(
		filepath.Join(windowsDir, "01-window.md"), []byte(body), 0o644,
	); err != nil {
		t.Fatal(err)
	}
	dangle(t, filepath.Join(windowsDir, "filtered", "01-window.filtered.md"))
	made, err := Layout(scanLines(t), root, nil, 1)
	if err == nil || made != 0 {
		t.Errorf("got %d %v", made, err)
	}
}

// Failing to write a closed window's summary stub is an error.
func TestLayoutStubSummaryWriteFails(t *testing.T) {
	root := t.TempDir()
	dangle(t, filepath.Join(root, "summaries", "01-20261008-080000.md"))
	_, err := Layout(scan(t), root, wholeDay, 1)
	if err == nil {
		t.Error("want an error")
	}
}

// Failing to write a closed window's stub is an error.
func TestLayoutStubWindowWriteFails(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(
		filepath.Join(root, "windows", "filtered"), 0o755,
	); err != nil {
		t.Fatal(err)
	}
	readOnly(t, filepath.Join(root, "windows"))
	_, err := Layout(scan(t), root, wholeDay, 1)
	if err == nil {
		t.Error("want an error")
	}
}

// Failing to write a summary is an error.
func TestLayoutSummaryWriteFails(t *testing.T) {
	root := t.TempDir()
	dangle(t, filepath.Join(root, "summaries", "01-20261008-080000.md"))
	_, err := Layout(scan(t), root, nil, 1)
	if err == nil {
		t.Error("want an error")
	}
}

// Failing to write a window is an error.
func TestLayoutWindowWriteFails(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(
		filepath.Join(root, "windows", "filtered"), 0o755,
	); err != nil {
		t.Fatal(err)
	}
	readOnly(t, filepath.Join(root, "windows"))
	_, err := Layout(scan(t), root, nil, 1)
	if err == nil {
		t.Error("want an error")
	}
}

// Failing to write a filtered copy is an error.
func TestLayoutFilteredWriteFails(t *testing.T) {
	root := t.TempDir()
	dangle(
		t,
		filepath.Join(root, "windows", "filtered", "01-window.filtered.md"),
	)
	_, err := Layout(scan(t), root, nil, 1)
	if err == nil {
		t.Error("want an error")
	}
}

// scanLines scans a transcript made of the given records, one per line, as the
// harness writes them.
func scanLines(t *testing.T, lines ...string) *transcript.Transcript {
	t.Helper()
	file := filepath.Join(t.TempDir(), "s.jsonl")
	body := strings.Join(lines, "\n")
	if len(lines) > 0 {
		body += "\n"
	}
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	ts, err := transcript.Scan(file)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// summaryRecord returns a record of the harness's window summary.
func summaryRecord(stamp time.Time, text string) string {
	return `{"type":"user","timestamp":"` + stamp.Format(time.RFC3339) +
		`","message":{"role":"user","content":"This session is being ` +
		`continued from a previous conversation. ` + text + `"}}`
}

// A window's summary is the first summary turn on a line after its boundary.
// One on an earlier line does not count.
func TestLayoutSummaryIsAfterTheBoundary(t *testing.T) {
	tr := scanLines(t,
		summaryRecord(at(7, 59), "BEFORE"),
		`{"type":"system","subtype":"compact_boundary","timestamp":"`+
			at(8, 0).Format(time.RFC3339)+`","compactMetadata":{}}`,
		summaryRecord(at(7, 59), "AFTER"),
	)
	root := t.TempDir()
	if _, err := Layout(tr, root, nil, 1); err != nil {
		t.Fatal(err)
	}
	summary := read(t, filepath.Join(root, "summaries", "01-20261008-080000.md"))
	if !strings.HasSuffix(summary, " AFTER\n") ||
		strings.Contains(summary, "BEFORE") {
		t.Errorf("got %q", summary)
	}
}

// Missing lists every number from 1 to the count that has no window.
func TestMissingNumbers(t *testing.T) {
	dir := t.TempDir()
	if got := Missing(dir, 1, 3); len(got) != 3 ||
		got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Errorf("none laid out: %v", got)
	}
	os.WriteFile(filepath.Join(dir, "02-window.md"), nil, 0o644)
	if got := Missing(dir, 1, 3); len(got) != 2 ||
		got[0] != 1 || got[1] != 3 {
		t.Errorf("two laid out: %v", got)
	}
	if got := Missing(dir, 1, 0); len(got) != 0 {
		t.Errorf("zero compactions: %v", got)
	}
}

// Only files named like a window count: two or more digits, then -window.md,
// and nothing after. A stray note or backup file does not.
func TestHaveNames(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"07-window.md", "19-window.md", "10-window.md", "95-window.md",
		"116-window.md", "11a-window.md", "+7-window.md", "5-window.md",
		"07-window.md.bak", "2026-notes.md", "07", "x",
	} {
		os.WriteFile(filepath.Join(dir, name), nil, 0o644)
	}
	have := Have(dir)
	want := []int{7, 19, 10, 95, 116}
	if len(have) != len(want) {
		t.Errorf("have: %v", have)
	}
	for _, number := range want {
		if !have[number] {
			t.Errorf("missing %d: %v", number, have)
		}
	}
	if len(Have(filepath.Join(dir, "07"))) != 0 {
		t.Error("a file is not a directory of windows")
	}
}

// A closed period includes both its start and its end.
func TestInClosedEdges(t *testing.T) {
	periods := []Period{{from: at(10, 0), to: at(12, 0)}}
	cases := []struct {
		when time.Time
		want bool
	}{
		{at(9, 59), false},
		{at(10, 0), true},
		{at(11, 0), true},
		{at(12, 0), true},
		{at(12, 1), false},
	}
	for _, scenario := range cases {
		if got := InClosed(scenario.when, periods); got != scenario.want {
			t.Errorf("%v: got %v", scenario.when, got)
		}
	}
	if InClosed(at(11, 0), nil) {
		t.Error("no periods, nothing closed")
	}
}

// A period closes a window if it starts in it, ends in it, or contains it.
func TestWindowClosedShapes(t *testing.T) {
	start, finish := at(10, 0), at(12, 0)
	cases := []struct {
		name     string
		from, to time.Time
		want     bool
	}{
		{"starts inside, ends after", at(11, 0), at(13, 0), true},
		{"starts before, ends inside", at(9, 0), at(11, 0), true},
		{"holds the window", at(9, 0), at(13, 0), true},
		{"inside the window", at(10, 30), at(11, 30), true},
		{"before", at(8, 0), at(9, 0), false},
		{"after", at(13, 0), at(14, 0), false},
	}
	for _, scenario := range cases {
		got := windowClosed(start, finish, []Period{{from: scenario.from, to: scenario.to}})
		if got != scenario.want {
			t.Errorf("%s: got %v", scenario.name, got)
		}
	}
}

// The owner's turns are cut at 700 characters and the agent's at 600. An agent
// turn is kept only if its first 1500 characters are about how the two work
// together.
func TestFilteredCuts(t *testing.T) {
	long := strings.Repeat("y", 800)
	run := func(who, text string) string {
		return filtered(1, "", func(emit func(hdr, who, text string)) {
			emit("### hdr", who, text)
		})
	}
	body := func(out string) string {
		return out[strings.Index(out, "### hdr"):]
	}
	out := run("OPERATOR", long)
	if count := strings.Count(body(out), "y"); count != 700 {
		t.Errorf("her turn: %d characters", count)
	}
	out = run("assistant", "I "+long)
	if count := strings.Count(body(out), "y"); count != 598 {
		t.Errorf("agent's turn: %d characters", count)
	}
	late := strings.Repeat("x ", 750)
	if out := run("assistant", late+"I"); strings.Contains(out, "### hdr") {
		t.Error("a match past 1500 characters should not keep the turn")
	}
	if out := run("assistant", late[:1498]+" I"); !strings.Contains(
		out, "### hdr",
	) {
		t.Error("a match inside 1500 characters keeps the turn")
	}
}
