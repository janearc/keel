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

// The tests below cover what mutation testing found untested in receipt.go.
// The span crosses midnight, so a theme's first and last dated lines in it
// fall on different days.

// receiptSpan is 23:30 on October 9 to 00:30 on October 10, local time.
func receiptSpan() (time.Time, time.Time) {
	return time.Date(2026, 10, 9, 23, 30, 0, 0, local()),
		time.Date(2026, 10, 10, 0, 30, 0, 0, local())
}

// receiptWindowFile writes one window file whose header says when it closed.
func receiptWindowFile(t *testing.T, home *paths, number, closed string) {
	t.Helper()
	head := "<!-- window " + number + ": everything said between " +
		"compaction 0 and 1 (2026-10-09T15:00:00+00:00 -- " + closed +
		").\n     Compare against the summary. -->\n\n"
	file := filepath.Join(home.windows, number+"-window.md")
	if err := os.WriteFile(file, []byte(head), 0o644); err != nil {
		t.Fatal(err)
	}
}

// receiptWrite writes a file in the record, creating its directory.
func receiptWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// receiptRun returns the receipt command's output for the span.
func receiptRun(t *testing.T, home *paths) string {
	t.Helper()
	from, to := receiptSpan()
	var out bytes.Buffer
	clock := time.Date(2026, 10, 10, 9, 0, 0, 0, local())
	if err := receipt(home, &out, from, to, clock); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

const receiptHeader = "## what (receipt, 2026-10-09 23:30 to " +
	"2026-10-10 00:30 PDT, session bbbbbbbb, computed " +
	"2026-10-10 09:00)\n\n"

const receiptNoTrees = "trees: none named in config.yml (add `trees:` " +
	"with the working trees to search for commits signed " +
	"jm/bbbbbbbb)\n\n"

// receiptSectionsWant is the expected receipt for the span, given the seeded
// record and no trees.
const receiptSectionsWant = receiptHeader +
	"windows and handoffs:\n" +
	"- window 01 closed 2026-10-09 23:30 (auto); no handoff; " +
	"01-20261010-063000.md\n" +
	"- window 02 closed 2026-10-09 23:16 (trigger unknown); " +
	"handoff 02.md; no summary\n" +
	"- window 04 closed 2026-10-10 00:44 (trigger unknown); " +
	"handoff 04.md; 04-20261010-074400.md\n\n" +
	"themes touched (by date; the day, not the hour):\n" +
	"- alpha: 2026-10-09  on the first day.\n" +
	"- alpha: 2026-10-10\n\n" +
	"asks recorded:\n" +
	"- 20261009-231600.md\n" +
	"- 20261010-004400.md\n\n" +
	"handshakes recorded:\n" +
	"- 20261009-232000.json\n" +
	"- 20261010-004000.json\n\n" +
	receiptNoTrees

// receiptSeedWindows writes the windows around the span, with summaries and a
// handoff, and a theme touched during it.
func receiptSeedWindows(t *testing.T, home *paths) {
	t.Helper()
	receiptWindowFile(t, home, "01", "2026-10-10T06:30:00+00:00")
	receiptWindowFile(t, home, "02", "2026-10-10T06:16:00.5+00:00")
	receiptWindowFile(t, home, "04", "2026-10-10T07:44:00+00:00")
	receiptWindowFile(t, home, "05", "2026-10-10T06:14:00+00:00")
	receiptWindowFile(t, home, "06", "2026-10-10T07:46:00+00:00")
	receiptWrite(t, filepath.Join(home.windows, "07-window.md"), "none\n")
	receiptWrite(
		t,
		filepath.Join(home.root, "summaries", "01-20261010-063000.md"),
		"<!-- compaction summary 1 of 2, written 2026-10-10, trigger "+
			"auto -->\nbody\n",
	)
	receiptWrite(
		t,
		filepath.Join(home.root, "summaries", "01-20261010-063001.md"),
		"<!-- compaction summary 1 of 2, written 2026-10-10, trigger "+
			"manual -->\nbody\n",
	)
	receiptWrite(
		t,
		filepath.Join(home.root, "summaries", "04-20261010-074400.md"),
		"<!-- a summary whose first line names no cause -->\n"+
			"trigger manual\n",
	)
	receiptWrite(t, filepath.Join(home.handoffs, "04.md"), "# w04\n")
	receiptWrite(
		t,
		filepath.Join(home.root, "themes", "alpha.md"),
		"# alpha\nstate: live\nopened: 2026-10-01\ntouched: "+
			"2026-10-10\n\nthe thread\n"+
			"- 2026-10-08  before the span.\n"+
			"- 2026-10-09  on the first day.\n"+
			"- 2026-10-10\n"+
			"- 2026-10-11  after the span.\n"+
			"  2026-10-09 is not a bullet\n"+
			"- short\n",
	)
}

// receiptSeedStamps writes asks and handshakes inside and outside the span,
// and some whose names are not timestamps.
func receiptSeedStamps(t *testing.T, home *paths) {
	t.Helper()
	asks := filepath.Join(home.root, "asks")
	for _, name := range []string{
		"20261009-231400.md", "20261009-231600.md",
		"20261010-004400.md", "20261010-004600.md",
		"not-a-stamp-at-all.md", "short.md",
	} {
		receiptWrite(t, filepath.Join(asks, name), "# ask\n")
	}
	for _, name := range []string{
		"20261009-231400.json", "20261009-232000.json",
		"20261010-004000.json", "20261010-004600.json",
	} {
		receiptWrite(t, filepath.Join(hsDir(home), name), "{}")
	}
}

// TestReceiptSections checks the windows, themes, asks and handshakes listed
// for a span. Anything within a quarter hour of the span is included, and
// anything further out is not.
func TestReceiptSections(t *testing.T) {
	home := setupRecord(t)
	receiptSeedWindows(t, home)
	receiptSeedStamps(t, home)
	if got := receiptRun(t, home); got != receiptSectionsWant {
		t.Errorf("receipt:\n%s\nwant:\n%s", got, receiptSectionsWant)
	}
}

// TestReceiptOneLineEach checks sections with a single entry, and that an
// empty span prints only the header and the note about trees.
func TestReceiptOneLineEach(t *testing.T) {
	home := setupRecord(t)
	if got := receiptRun(t, home); got != receiptHeader+receiptNoTrees {
		t.Errorf("an empty span:\n%s", got)
	}
	receiptWindowFile(t, home, "01", "2026-10-10T06:30:00+00:00")
	receiptWrite(
		t,
		filepath.Join(home.root, "themes", "beta.md"),
		"# beta\nstate: live\n\nthe thread\n- 2026-10-10  one line.\n",
	)
	receiptWrite(
		t,
		filepath.Join(home.root, "asks", "20261010-000000.md"),
		"# ask\n",
	)
	receiptWrite(
		t,
		filepath.Join(hsDir(home), "20261010-000000.json"),
		"{}",
	)
	want := receiptHeader +
		"windows and handoffs:\n" +
		"- window 01 closed 2026-10-09 23:30 (trigger unknown); " +
		"no handoff; no summary\n\n" +
		"themes touched (by date; the day, not the hour):\n" +
		"- beta: 2026-10-10  one line.\n\n" +
		"asks recorded:\n- 20261010-000000.md\n\n" +
		"handshakes recorded:\n- 20261010-000000.json\n\n" +
		receiptNoTrees
	if got := receiptRun(t, home); got != want {
		t.Errorf("receipt:\n%s\nwant:\n%s", got, want)
	}
}

// TestReceiptThemesUnreadable checks that an unreadable themes directory is
// reported in the themes section and the rest of the receipt still prints.
func TestReceiptThemesUnreadable(t *testing.T) {
	home := setupRecord(t)
	themesPath := filepath.Join(home.root, "themes")
	if err := os.Remove(themesPath); err != nil {
		t.Fatal(err)
	}
	receiptWrite(t, themesPath, "a file where the directory should be")
	got := receiptRun(t, home)
	if !strings.Contains(
		got,
		"themes touched (by date; the day, not the hour):\n"+
			"- themes not read: ",
	) || !strings.HasSuffix(got, receiptNoTrees) {
		t.Errorf("themes not said:\n%s", got)
	}
}

// receiptGitEnv keeps the user's git configuration and hooks out of the test
// repositories.
func receiptGitEnv(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git here")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// receiptGit runs git in a tree with every date set to when.
func receiptGit(t *testing.T, tree, when string, args ...string) {
	t.Helper()
	all := append(
		[]string{
			"-C", tree, "-c", "core.hooksPath=" + os.DevNull,
			"-c", "commit.gpgsign=false",
		},
		args...,
	)
	cmd := exec.Command("git", all...)
	cmd.Env = append(
		os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_AUTHOR_DATE="+when, "GIT_COMMITTER_DATE="+when,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// receiptCommit makes an empty commit with the given date and message.
func receiptCommit(t *testing.T, tree, when, message string) {
	t.Helper()
	receiptGit(
		t, tree, when,
		"commit", "-q", "--allow-empty", "--no-verify", "-m", message,
	)
}

// receiptTree makes a git repository in a temp directory.
func receiptTree(t *testing.T) string {
	t.Helper()
	tree := t.TempDir()
	receiptGit(t, tree, "2026-10-01T00:00:00-07:00", "init", "-q")
	return tree
}

// receiptSeedSigned adds commits signed by this session inside the span, in
// the margin around it and outside both, plus one signed by another session.
func receiptSeedSigned(t *testing.T, signed string) {
	t.Helper()
	// Commit in date order, which git's --since relies on. A commit well before
	// the span is out, one ten minutes before is within the margin, and the
	// same goes for the far end.
	receiptCommit(
		t, signed, "2026-10-09T23:00:00-07:00",
		"too early\n\njm/bbbbbbbb",
	)
	receiptCommit(
		t, signed, "2026-10-09T23:20:00-07:00",
		"inside the slack\n\njm/bbbbbbbb",
	)
	receiptCommit(
		t, signed, "2026-10-10T00:00:00-07:00",
		"another session's\n\njm/cccccccc",
	)
	receiptGit(t, signed, "2026-10-10T00:00:00-07:00", "checkout", "-q", "-b", "side")
	receiptCommit(
		t, signed, "2026-10-10T00:10:00-07:00",
		"on another branch\n\njm/bbbbbbbb",
	)
	receiptGit(t, signed, "2026-10-10T00:10:00-07:00", "checkout", "-q", "-")
	receiptCommit(
		t, signed, "2026-10-10T00:40:00-07:00",
		"at the far end\n\njm/bbbbbbbb",
	)
	receiptCommit(
		t, signed, "2026-10-10T00:50:00-07:00",
		"too late\n\njm/bbbbbbbb",
	)
}

// receiptCommitsCheck checks that the receipt lists the commits in the span,
// reports on every tree, and lists nothing from outside the span or from
// another session.
func receiptCommitsCheck(
	t *testing.T,
	got, signed, quiet, notGit, broken string,
) {
	t.Helper()
	for _, want := range []string{
		"tree " + signed + ", commits signed jm/bbbbbbbb:\n",
		"  inside the slack\n",
		"  at the far end\n",
		"  on another branch\n",
		"tree " + quiet + ": no commits signed jm/bbbbbbbb in the span\n",
		"tree " + notGit + ": not a git working tree here; skipped\n",
		"tree " + broken + ": git log failed or timed out: ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("receipt lacks %q:\n%s", want, got)
		}
	}
	for _, absent := range []string{
		"too early", "too late", "another session's", "someone else's",
	} {
		if strings.Contains(got, absent) {
			t.Errorf("receipt carries %q:\n%s", absent, got)
		}
	}
	if strings.Count(got, "- ") < 3 || !strings.HasSuffix(got, "\n\n") {
		t.Errorf("the commit lines or the closing blank line:\n%s", got)
	}
	// The signature is the first eight characters of the session id and no
	// more.
	if strings.Contains(got, "jm/bbbbbbbb-") {
		t.Errorf("the signature is longer than eight:\n%s", got)
	}
}

// TestReceiptCommits checks the commits listed for the trees in config.yml:
// only those this session signed in the span and margin, on any branch. A tree
// that cannot be searched is reported and skipped.
func TestReceiptCommits(t *testing.T) {
	receiptGitEnv(t)
	home := setupRecord(t)
	signed := receiptTree(t)
	receiptSeedSigned(t, signed)
	quiet := receiptTree(t)
	receiptCommit(
		t, quiet, "2026-10-10T00:00:00-07:00",
		"someone else's\n\njm/dddddddd",
	)
	notGit := t.TempDir()
	broken := t.TempDir()
	if err := os.Mkdir(filepath.Join(broken, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	receiptWrite(
		t,
		filepath.Join(home.keel, "config.yml"),
		"trees:\n  - "+signed+"\n  - "+quiet+"\n  - "+notGit+
			"\n  - "+broken+"\n",
	)
	got := receiptRun(t, home)
	receiptCommitsCheck(t, got, signed, quiet, notGit, broken)
}

// TestReceiptConfigUnreadable checks that an unreadable config.yml is reported
// where the trees would be listed.
func TestReceiptConfigUnreadable(t *testing.T) {
	home := setupRecord(t)
	receiptWrite(t, filepath.Join(home.keel, "config.yml"), "trees: [\n")
	got := receiptRun(t, home)
	if !strings.HasPrefix(got, receiptHeader+"trees: config.yml not read: ") ||
		!strings.HasSuffix(got, "\n\n") {
		t.Errorf("config.yml not said:\n%s", got)
	}
	if strings.Contains(got, "none named") {
		t.Errorf("a config that cannot be read names no trees:\n%s", got)
	}
}

// TestReceiptArgsRefusals checks the errors for a bad span: one time or three,
// a word that is not a time, and a ledger entry given along with another
// argument, which is read as two times.
func TestReceiptArgsRefusals(t *testing.T) {
	for _, scenario := range []struct {
		args []string
		want string
	}{
		{[]string{"2026-10-09 14:10"}, "got 1 times"},
		{[]string{"2026-10-09", "2026-10-10", "2026-10-11"}, "got 3 times"},
		{[]string{"yesterday"}, `not a time: "yesterday"`},
		{[]string{"2026-10-09", "tomorrow"}, `not a time: "tomorrow"`},
		{
			[]string{"entry.md", "2026-10-09 14:10"},
			`not a time: "entry.md"`,
		},
		{[]string{"2026-10-09 14:10", "entry.md"}, `not a time: "entry.md"`},
	} {
		_, _, err := receiptArgs(scenario.args)
		if err == nil || !strings.Contains(err.Error(), scenario.want) {
			t.Errorf("%v: %v, want it to say %q", scenario.args, err, scenario.want)
		}
	}
	missing := filepath.Join(t.TempDir(), "gone.md")
	_, _, err := receiptArgs([]string{missing})
	if err == nil || !strings.Contains(
		err.Error(),
		missing+" is not a ledger entry keel can read",
	) {
		t.Errorf("an entry that is not there: %v", err)
	}
	from, to, err := receiptArgs([]string{"2026-10-09", "2026-10-09"})
	if err != nil || !from.Equal(to) {
		t.Errorf("the same day twice is a span of no length: %v", err)
	}
}
