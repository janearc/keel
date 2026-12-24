package windows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/keel/transcript"
)

// session is synthetic: two compactions, each followed by a summary, with
// made-up text.
const session = `{"type":"user","timestamp":"2026-10-08T07:03:00.000Z","message":{"role":"user","content":"first words"}}
{"type":"assistant","timestamp":"2026-10-08T07:03:30.500Z","message":{"role":"assistant","content":[{"type":"text","text":"I read the timetable."}]}}
{"type":"assistant","timestamp":"2026-10-08T07:03:40.000Z","message":{"role":"assistant","content":[{"type":"text","text":"Build log only."}]}}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T08:00:00.000Z","compactMetadata":{"trigger":"auto"}}
{"type":"user","timestamp":"2026-10-08T07:59:58.000Z","message":{"role":"user","content":"This session is being continued from a previous conversation. One."}}
{"type":"user","timestamp":"2026-10-08T08:01:00.000Z","message":{"role":"user","content":"second window words"}}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T09:00:00.000Z"}
{"type":"user","timestamp":"2026-10-08T08:59:58.000Z","message":{"role":"user","content":"This session is being continued from a previous conversation. Two."}}
{"type":"user","timestamp":"2026-10-08T09:01:00.000Z","message":{"role":"user","content":"after the last cut"}}
`

func scan(t *testing.T) *transcript.Transcript {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(session), 0o600); err != nil {
		t.Fatal(err)
	}
	tr, err := transcript.Scan(path)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return string(raw)
}

// checkFirstWindow fails the test unless the first window, its summary and its
// filtered copy under root match what Layout should write.
func checkFirstWindow(t *testing.T, root string) {
	w1 := read(t, filepath.Join(root, "windows", "01-window.md"))
	want1 := "<!-- window 1: everything said between compaction 0 and 1 (0001-01-01T00:00:00+00:00 -- 2026-10-08T08:00:00+00:00).\n     Compare against summaries/01-*.md, which is what survived. -->\n\n" +
		"### 2026-10-08T07:03:00  OPERATOR\n\nfirst words\n\n" +
		"### 2026-10-08T07:03:30  assistant\n\nI read the timetable.\n\n" +
		"### 2026-10-08T07:03:40  assistant\n\nBuild log only.\n\n"
	if w1 != want1 {
		t.Errorf("window 1:\n%q\nwant\n%q", w1, want1)
	}
	s1 := read(t, filepath.Join(root, "summaries", "01-20261008-080000.md"))
	if s1 != "<!-- compaction summary 1 of 2, written 2026-10-08T08:00:00+00:00, transcript line 4, trigger auto -->\n\nThis session is being continued from a previous conversation. One.\n" {
		t.Errorf("summary 1:\n%q", s1)
	}
	// The filtered copy keeps the owner's turns, and only the agent's
	// turns about how the two work together.
	f1 := read(
		t,
		filepath.Join(
			root,
			"windows",
			"filtered",
			"01-window.filtered.md",
		),
	)
	if !strings.Contains(
		f1,
		"### 2026-10-08T07:03:30  assistant\n\nI read the timetable.\n\n",
	) ||
		strings.Contains(f1, "Build log only") ||
		!strings.HasPrefix(
			f1,
			"<!-- window 1, filtered for one reader",
		) {
		t.Errorf("filtered 1:\n%q", f1)
	}
}

// checkSecondWindow fails the test unless the second window and its summary
// under root match what Layout should write.
func checkSecondWindow(t *testing.T, root string) {
	// Window 2 starts strictly after boundary 1 and excludes the summary
	// turn. Its trigger was not recorded.
	w2 := read(t, filepath.Join(root, "windows", "02-window.md"))
	if !strings.Contains(
		w2,
		"(2026-10-08T08:00:00+00:00 -- 2026-10-08T09:00:00+00:00)",
	) ||
		!strings.Contains(w2, "second window words") ||
		strings.Contains(w2, "being continued") ||
		strings.Contains(w2, "first words") {
		t.Errorf("window 2:\n%q", w2)
	}
	s2 := read(t, filepath.Join(root, "summaries", "02-20261008-090000.md"))
	if !strings.Contains(s2, "trigger None -->") ||
		!strings.Contains(s2, "Two.") {
		t.Errorf("summary 2:\n%q", s2)
	}
}

func TestLayout(t *testing.T) {
	root := t.TempDir()
	made, err := Layout(scan(t), root, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if made != 2 {
		t.Errorf("made %d, want 2", made)
	}
	checkFirstWindow(t, root)
	checkSecondWindow(t, root)
	// A second run writes nothing.
	made, err = Layout(scan(t), root, nil, 1)
	if err != nil || made != 0 {
		t.Errorf("second run: made %d err %v", made, err)
	}
	if missing := Missing(filepath.Join(root, "windows"), 1, 2); len(missing) != 0 {
		t.Errorf("missing: %v", missing)
	}
}

func TestLayoutClosedPeriodAndBackfill(t *testing.T) {
	root := t.TempDir()
	closed := []Period{
		{
			from: time.Date(2026, 10, 8, 8, 30, 0, 0, time.UTC),
			to:   time.Date(2026, 10, 8, 8, 45, 0, 0, time.UTC),
		},
	}
	made, err := Layout(scan(t), root, closed, 1)
	if err != nil || made != 2 {
		t.Fatalf("made %d err %v", made, err)
	}
	w2 := read(t, filepath.Join(root, "windows", "02-window.md"))
	if !IsClosed(w2) || !strings.Contains(w2, "under the tombstone") {
		t.Errorf("window 2 should be a stub:\n%q", w2)
	}
	if _, err := os.Stat(filepath.Join(root, "windows", "filtered", "02-window.filtered.md")); err == nil {
		t.Error("a closed window has no filtered copy")
	}
	// A window without a filtered copy gets one on the next run.
	os.Remove(
		filepath.Join(
			root,
			"windows",
			"filtered",
			"01-window.filtered.md",
		),
	)
	made, err = Layout(scan(t), root, closed, 1)
	if err != nil || made != 1 {
		t.Errorf("backfill: made %d err %v", made, err)
	}
	f1 := read(
		t,
		filepath.Join(
			root,
			"windows",
			"filtered",
			"01-window.filtered.md",
		),
	)
	if !strings.Contains(
		f1,
		"### 2026-10-08T07:03:00  OPERATOR\n\nfirst words\n\n",
	) {
		t.Errorf("backfilled filtered 1:\n%q", f1)
	}
}

func TestIso(t *testing.T) {
	if got := iso(time.Date(2026, 10, 8, 8, 0, 0, 500_000_000, time.UTC)); got != "2026-10-08T08:00:00.500000+00:00" {
		t.Errorf("fraction: %q", got)
	}
	if got := iso(time.Time{}); got != "0001-01-01T00:00:00+00:00" {
		t.Errorf("zero: %q", got)
	}
}

func TestHave(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"03-window.md", "12-window.md", "README.md", "filtered"} {
		os.WriteFile(filepath.Join(dir, name), nil, 0o644)
	}
	have := Have(dir)
	if len(have) != 2 || !have[3] || !have[12] {
		t.Errorf("have: %v", have)
	}
}

// Windows past 99 are numbered by their full names, not their first two
// digits, so an existing window is not reported missing and written again.
func TestHavePast99(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"99-window.md", "100-window.md",
		"116-window.md"} {
		os.WriteFile(filepath.Join(dir, name), nil, 0o644)
	}
	have := Have(dir)
	if len(have) != 3 || !have[99] || !have[100] || !have[116] {
		t.Errorf("have: %v", have)
	}
	missing := Missing(dir, 99, 18)
	if len(missing) != 15 || missing[0] != 101 || missing[14] != 115 {
		t.Errorf("missing: %v", missing)
	}
}
