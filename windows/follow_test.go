package windows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// said returns a record of an operator turn.
func said(stamp time.Time, text string) string {
	return `{"type":"user","timestamp":"` + stamp.Format(time.RFC3339) +
		`","message":{"role":"user","content":"` + text + `"}}`
}

// compacted returns a compaction boundary record.
func compacted(stamp time.Time) string {
	return `{"type":"system","subtype":"compact_boundary","timestamp":"` +
		stamp.Format(time.RFC3339) + `","compactMetadata":{}}`
}

// A record's first transcript is numbered from 1. A later transcript of the
// same agent, with no window for any of its compactions, follows the last
// window. Laying out either one again writes nothing, and the earlier one
// keeps its numbers once the later windows are on disk.
func TestLaterTranscriptFollows(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "windows")
	earlier := scanLines(t,
		said(at(1, 0), "one"), compacted(at(2, 0)),
		said(at(3, 0), "two"), compacted(at(4, 0)),
		said(at(5, 0), "left at the end"))
	later := scanLines(t,
		said(at(9, 0), "three"), compacted(at(10, 0)),
		said(at(11, 0), "four"), compacted(at(12, 0)))
	if got := First(dir, earlier); got != 1 {
		t.Fatalf("an empty record: %d", got)
	}
	Layout(earlier, root, nil, First(dir, earlier))
	if got := First(dir, later); got != 3 {
		t.Fatalf("the later transcript starts at %d", got)
	}
	made, err := Layout(later, root, nil, First(dir, later))
	if err != nil || made != 2 {
		t.Fatalf("later: made %d, %v", made, err)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "03-window.md"))
	if !strings.Contains(string(body), "three") ||
		strings.Contains(string(body), "two") {
		t.Errorf("window 3 holds the later file's first stretch:\n%s",
			body)
	}
	if got := First(dir, earlier); got != 1 {
		t.Errorf("the earlier transcript moved to %d", got)
	}
	if got := First(dir, later); got != 3 {
		t.Errorf("the later transcript moved to %d", got)
	}
	again, _ := Layout(later, root, nil, First(dir, later))
	once, _ := Layout(earlier, root, nil, First(dir, earlier))
	if again != 0 || once != 0 {
		t.Errorf("laid out again: later %d, earlier %d", again, once)
	}
	if got := Missing(dir, 3, 2); len(got) != 0 {
		t.Errorf("missing from the later: %v", got)
	}
	summary, _ := filepath.Glob(filepath.Join(root, "summaries", "04-*"))
	text, _ := os.ReadFile(summary[0])
	if !strings.HasPrefix(string(text), "<!-- compaction summary 4 of 4,") {
		t.Errorf("summary 4: %.60s", text)
	}
}

// A transcript can be placed by a window for its second compaction, and the
// missing window is filled in at its own number.
func TestFirstFromAnyWindow(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "windows")
	tr := scanLines(t,
		said(at(1, 0), "one"), compacted(at(2, 0)),
		said(at(3, 0), "two"), compacted(at(4, 0)))
	Layout(tr, root, nil, 5)
	os.Remove(filepath.Join(dir, "05-window.md"))
	if got := First(dir, tr); got != 5 {
		t.Fatalf("placed at %d", got)
	}
	if got := Missing(dir, 5, 2); len(got) != 1 || got[0] != 5 {
		t.Errorf("missing %v", got)
	}
}

// ClosedAt reads a window's closing time from its header, and returns none for
// a file with no header or a missing file.
func TestClosedAt(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "01-window.md")
	os.WriteFile(file, []byte(
		"<!-- window 1: (2026-10-08T07:00:00Z -- "+
			"2026-10-08T08:00:00.5Z). -->\n"), 0o644)
	got, ok := ClosedAt(file)
	if !ok || !near(got, at(8, 0)) || near(got, at(8, 0).Add(3*time.Second)) {
		t.Errorf("%v %v", got, ok)
	}
	os.WriteFile(file, []byte("no header\n"), 0o644)
	if _, ok := ClosedAt(file); ok {
		t.Error("no header")
	}
	if _, ok := ClosedAt(filepath.Join(dir, "none")); ok {
		t.Error("no file")
	}
}

// near excludes times two seconds apart in either direction, and includes
// times just under that.
func TestNear(t *testing.T) {
	base := at(8, 0)
	for delta, want := range map[time.Duration]bool{
		0: true, 1900 * time.Millisecond: true,
		-1900 * time.Millisecond: true, 2 * time.Second: false,
		-2 * time.Second: false, 2500 * time.Millisecond: false,
	} {
		if near(base.Add(delta), base) != want {
			t.Errorf("%v: want %v", delta, want)
		}
	}
}

// ClosedAt reads only the first 400 bytes for the header. A span ending at
// byte 400 is found, and one ending at byte 401 is not.
func TestClosedAtReadsFourHundred(t *testing.T) {
	span := "(2026-10-08T07:00:00Z -- 2026-10-08T08:00:00Z)"
	for pad, want := range map[int]bool{400 - len(span): true,
		401 - len(span): false} {
		file := filepath.Join(t.TempDir(), "01-window.md")
		body := strings.Repeat(" ", pad) + span + "\n"
		os.WriteFile(file, []byte(body), 0o644)
		if _, ok := ClosedAt(file); ok != want {
			t.Errorf("span ending at byte %d: found %v", pad+len(span),
				ok)
		}
	}
}
