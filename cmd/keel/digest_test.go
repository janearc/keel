package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// digestFixture makes a temporary vorrh and a session with two windows: one
// compaction, with a message from the owner on each side of it. It returns the
// vorrh's root and the record.
func digestFixture(t *testing.T) (string, *paths) {
	t.Helper()
	root := tempVorrh(t)
	t.Setenv("KEEL_SID", "dg-1")
	dir := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p")
	os.MkdirAll(dir, 0o755)
	lines := []string{
		`{"type":"user","timestamp":"2026-10-09T20:26:00.000Z","uuid":` +
			`"aaaaaaaa-0000-0000-0000-000000000000","message":{"role":"user",` +
			`"content":"add a block please"}}`,
		`{"type":"assistant","timestamp":"2026-10-09T20:27:00.000Z","uuid":` +
			`"bbbbbbbb-0000-0000-0000-000000000000","message":{"role":` +
			`"assistant","content":[{"type":"text","text":"adding it"}]}}`,
		`{"type":"system","subtype":"compact_boundary","timestamp":` +
			`"2026-10-09T20:35:00.000Z","uuid":"77777777-0000-0000-0000-` +
			`000000000000","compactMetadata":{"trigger":"auto"}}`,
		`{"type":"user","timestamp":"2026-10-09T20:37:00.000Z","uuid":` +
			`"44444444-0000-0000-0000-000000000000","message":{"role":"user",` +
			`"content":"thanks"}}`,
	}
	os.WriteFile(filepath.Join(dir, "dg-1.jsonl"),
		[]byte(strings.Join(lines, "\n")+"\n"), 0o600)
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	return root, home
}

// digestCutAll checks that cutall writes both windows and the index, and
// returns the windows directory.
func digestCutAll(t *testing.T, root string, home *paths,
	now time.Time) string {
	t.Helper()
	var out bytes.Buffer
	args := []string{"cutall", "--name", "marigold"}
	if err := digestVerb(home, &out, args, now); err != nil {
		t.Fatal(err)
	}
	windows := filepath.Join(root, "digests", "marigold", "windows")
	if !strings.Contains(out.String(), "2 windows cut into "+windows) {
		t.Errorf("cutall:\n%s", out.String())
	}
	first, err := os.ReadFile(filepath.Join(windows, "w00-2026-10-09.md"))
	if err != nil || !strings.Contains(string(first), "## marigold  10-09 "+
		"13:27  {#bbbbbbbb}") {
		t.Errorf("window 0: %v\n%s", err, first)
	}
	if _, err := os.Stat(filepath.Join(windows, "index.md")); err != nil {
		t.Error("cutall writes the index too")
	}
	return windows
}

// digestOthers checks that cut, outline, seams and stats run and write their
// files, and that a missing or unknown verb is an error.
func digestOthers(t *testing.T, root string, home *paths, now time.Time,
	windows string) {
	t.Helper()
	var out bytes.Buffer
	for _, args := range [][]string{
		{"cut", "13:00", "13:30", "--day", "2026-10-09", "--name", "marigold"},
		{"outline", "--name", "marigold"},
		{"seams", "--name", "marigold"},
		{"stats", filepath.Join(windows, "w00-2026-10-09.md"), "--name",
			"marigold"},
	} {
		out.Reset()
		if err := digestVerb(home, &out, args, now); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	cuts, _ := filepath.Glob(filepath.Join(root, "digests", "marigold",
		"cuts", "*.md"))
	if len(cuts) != 1 {
		t.Errorf("cut wrote %v", cuts)
	}
	if _, err := os.Stat(filepath.Join(root, "digests", "marigold",
		"seams.json")); err != nil {
		t.Error("seams.json")
	}
	if err := digestVerb(home, &out, nil, now); err == nil {
		t.Error("no verb is an error")
	}
	if err := digestVerb(home, &out, []string{"sing"}, now); err == nil {
		t.Error("an unknown verb is an error")
	}
}

func TestDigestVerb(t *testing.T) {
	root, home := digestFixture(t)
	now := time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC)
	windows := digestCutAll(t, root, home, now)
	digestOthers(t, root, home, now, windows)
}
