package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// receiptWanted are the lines the receipt for the span must contain.
var receiptWanted = []string{
	"## what (receipt, 2026-10-09 11:00 to 2026-10-09 13:00",
	"- window 01 closed 2026-10-09 13:00 (manual); handoff 01.md; 01-20261009-200049.md",
	"the-work: 2026-10-09  touched on the day of the span.",
	"- 20261009-120000.md",
	"- 20261009-123000.json",
	"commits signed jm/bbbbbbbb:",
	"signed work",
	"tree /no/such/tree: not a git working tree here; skipped",
}

// receiptSeedFiles writes a window, its summary and handoff, a theme, an ask
// and a handshake that all fall in the span.
func receiptSeedFiles(t *testing.T, home *paths) {
	t.Helper()
	// Window 01 closed 49 seconds after the span ends, which the margin covers.
	// A ledger entry's end time is often given only to the minute.
	os.WriteFile(
		filepath.Join(home.windows, "01-window.md"),
		[]byte(
			"<!-- window 1: everything said between compaction 0 and 1 (2026-10-09T15:00:00+00:00 -- 2026-10-09T20:00:49+00:00).\n     Compare against summaries/01-*.md, which is what survived. -->\n\n",
		),
		0o644,
	)
	os.WriteFile(
		filepath.Join(home.root, "summaries", "01-20261009-200049.md"),
		[]byte(
			"<!-- compaction summary 1 of 1, written 2026-10-09T20:00:49+00:00, transcript line 10, trigger manual -->\n",
		),
		0o644,
	)
	os.WriteFile(
		filepath.Join(home.handoffs, "01.md"),
		[]byte("# handoff w01\n"),
		0o644,
	)
	os.WriteFile(
		filepath.Join(home.root, "themes", "the-work.md"),
		[]byte(
			"# the-work\nstate: live\nopened: 2026-10-01\ntouched: 2026-10-09\n\nthe thread\n- 2026-10-01  began.\n- 2026-10-09  touched on the day of the span.\n",
		),
		0o644,
	)
	os.MkdirAll(filepath.Join(home.root, "asks"), 0o755)
	os.WriteFile(
		filepath.Join(home.root, "asks", "20261009-120000.md"),
		[]byte("# ask\n"),
		0o644,
	)
	os.MkdirAll(hsDir(home), 0o755)
	os.WriteFile(
		filepath.Join(hsDir(home), "20261009-123000.json"),
		[]byte("{}"),
		0o644,
	)
}

// receiptSeedTree makes a git tree with one commit signed by this session and
// one signed by another, and lists it and a missing tree in the config.
func receiptSeedTree(t *testing.T, home *paths) {
	t.Helper()
	tree := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command(
			"git",
			append([]string{"-C", tree}, args...)...)
		cmd.Env = append(
			os.Environ(),
			"GIT_AUTHOR_NAME=t",
			"GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t",
			"GIT_COMMITTER_EMAIL=t@t",
			"GIT_AUTHOR_DATE=2026-10-09T12:15:00-07:00",
			"GIT_COMMITTER_DATE=2026-10-09T12:15:00-07:00",
		)
		if result, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git not usable here: %v %s", err, result)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(tree, "a"), []byte("a"), 0o644)
	git("add", "a")
	git("commit", "-q", "-m", "signed work\n\njm/bbbbbbbb")
	os.WriteFile(filepath.Join(tree, "b"), []byte("b"), 0o644)
	git("add", "b")
	git("commit", "-q", "-m", "someone else's work\n\njm/cccccccc")
	os.WriteFile(
		filepath.Join(home.keel, "config.yml"),
		[]byte("trees:\n  - "+tree+"\n  - /no/such/tree\n"),
		0o644,
	)
}

// TestReceipt checks that the receipt is built from the record and the trees
// alone. There is no transcript file.
func TestReceipt(t *testing.T) {
	home := setupRecord(t)
	receiptSeedFiles(t, home)
	receiptSeedTree(t, home)

	from := time.Date(2026, 10, 9, 11, 0, 0, 0, local())
	to := time.Date(2026, 10, 9, 13, 0, 0, 0, local())
	var out bytes.Buffer
	if err := receipt(home, &out, from, to, time.Now()); err != nil {
		t.Fatal(err)
	}
	report := out.String()
	for _, want := range receiptWanted {
		if !strings.Contains(report, want) {
			t.Errorf("receipt lacks %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "window 03") {
		t.Error("a window from another day was listed")
	}
	if strings.Contains(report, "someone else's work") {
		t.Error("another session's commit was listed")
	}
}

func TestReceiptArgs(t *testing.T) {
	from, to, err := receiptArgs(
		[]string{"2026-10-09", "14:10", "2026-10-10", "15:40"},
	)
	if err != nil || from.Day() != 9 || to.Day() != 10 ||
		from.Hour() != 14 {
		t.Errorf("two local times: %v %v %v", from, to, err)
	}
	if _, _, err := receiptArgs([]string{"2026-10-10 15:40", "2026-10-09 14:10"}); err == nil {
		t.Error("TO before FROM should error")
	}
	if _, _, err := receiptArgs([]string{"yesterday"}); err == nil {
		t.Error("one bad arg should error")
	}
	dir := t.TempDir()
	os.WriteFile(
		filepath.Join(dir, "e.md"),
		[]byte(
			"---\nat: 2026-10-09T14:10:00-07:00\nkind: rewind\nsession: x\nfrom: 2026-10-09T14:10:00-07:00\nto: 2026-10-10T15:40:00-07:00\n---\n\n## what\n\nx\n",
		),
		0o644,
	)
	from, to, err = receiptArgs([]string{filepath.Join(dir, "e.md")})
	if err != nil || from.Hour() != 14 || to.Day() != 10 {
		t.Errorf("from an entry: %v %v %v", from, to, err)
	}
}
