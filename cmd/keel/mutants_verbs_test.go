package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/janearc/keel/themes"
)

// The tests below cover what mutation testing found untested in verbs.go.

// verbsWrite writes a file, creating its directory.
func verbsWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// verbsDir makes a directory, used to block a path where a file is expected.
func verbsDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// verbsUmask sets the umask to 022 for the test, so directory and file modes
// are the same on any machine.
func verbsUmask(t *testing.T) {
	t.Helper()
	old := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(old) })
}

// verbsContains fails the test for each string missing from the output.
func verbsContains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

// verbsUnreadable makes a file unreadable for the duration of the test.
func verbsUnreadable(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o600) })
}

// TestVerbsLogfPairs checks that log fields are taken in pairs and a key with
// no value is dropped.
func TestVerbsLogfPairs(t *testing.T) {
	var out bytes.Buffer
	logf(&out, "m", "a", 1, "b")
	line := out.String()
	if !strings.HasSuffix(line, `"msg": "m", "a": 1}`+"\n") {
		t.Errorf("a dangling key:\n%s", line)
	}
	out.Reset()
	logf(&out, "m", "a", 1, "b", "two")
	if !strings.HasSuffix(
		out.String(),
		`"msg": "m", "a": 1, "b": "two"}`+"\n",
	) {
		t.Errorf("two pairs:\n%s", out.String())
	}
}

// TestVerbsAtomic checks that atomic creates the directory and file with the
// record's modes and names the step that failed.
func TestVerbsAtomic(t *testing.T) {
	verbsUmask(t)
	root := t.TempDir()
	path := filepath.Join(root, "a", "b", "file.md")
	if err := atomic(path, []byte("body")); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []struct {
		path string
		want os.FileMode
	}{
		{filepath.Join(root, "a", "b"), 0o755},
		{path, 0o644},
	} {
		info, err := os.Stat(scenario.path)
		if err != nil || info.Mode().Perm() != scenario.want {
			t.Errorf("%s: %v %v, want %v", scenario.path, info, err, scenario.want)
		}
	}
	if raw, _ := os.ReadFile(path); string(raw) != "body" {
		t.Errorf("body: %q", raw)
	}
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Error("the temporary name was left behind")
	}
	// The directory cannot be made under a file.
	err := atomic(filepath.Join(path, "under", "x.md"), []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "mkdir") {
		t.Errorf("under a file: %v", err)
	}
	// A directory is in the temporary file's place: the write fails and nothing
	// is renamed over the target.
	target := filepath.Join(root, "target.md")
	verbsDir(t, target+".tmp")
	err = atomic(target, []byte("x"))
	if err == nil {
		t.Error("a temporary name that is a directory")
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("the directory was renamed into place")
	}
}

// TestVerbsCurrentFailures checks that current reports rebuilding the page,
// and fails on anything it cannot read, write or build from.
func TestVerbsCurrentFailures(t *testing.T) {
	home := setup(t, sessionFixture)
	var out bytes.Buffer
	verbsWrite(t, filepath.Join(home.handoffs, "01.md"), "# handoff w01\n")
	if err := current(home, &out); err != nil {
		t.Fatal(err)
	}
	verbsContains(t, out.String(), `"msg": "CURRENT.md rebuilt", "handoffs": 1`)
	if _, err := os.Stat(filepath.Join(home.keel, "CURRENT.md")); err != nil {
		t.Error("no page")
	}
	// A window file that cannot be read.
	os.Remove(filepath.Join(home.keel, "CURRENT.md"))
	verbsDir(t, filepath.Join(home.windows, "01-window.md"))
	if err := current(home, &out); err == nil {
		t.Error("signals that cannot be read are an error")
	}
	os.Remove(filepath.Join(home.windows, "01-window.md"))
	// A handoff that cannot be read.
	verbsDir(t, filepath.Join(home.handoffs, "02.md"))
	if err := current(home, &out); err == nil {
		t.Error("a handoff that cannot be read is an error")
	}
	if _, err := os.Stat(filepath.Join(home.keel, "CURRENT.md")); err == nil {
		t.Error("a page was written from handoffs that could not be read")
	}
	os.Remove(filepath.Join(home.handoffs, "02.md"))
	// A page that cannot be written.
	verbsDir(t, filepath.Join(home.keel, "CURRENT.md.tmp"))
	out.Reset()
	if err := current(home, &out); err == nil || out.Len() != 0 {
		t.Errorf("a page that cannot be written: %v %q", err, out.String())
	}
}

// TestVerbsWriteSaysAndFails checks that write reports what it wrote and fails
// when it cannot write.
func TestVerbsWriteSaysAndFails(t *testing.T) {
	home := setup(t, sessionFixture)
	verbsWrite(
		t, filepath.Join(home.windows, "03-window.md"),
		"<!-- window 3 -->\n\n### 2026-10-08T07:03:00  OPERATOR\n\n"+
			"thanks, man\n\n",
	)
	var out bytes.Buffer
	if err := write(home, &out, 3); err != nil {
		t.Fatal(err)
	}
	verbsContains(
		t, out.String(),
		`"msg": "handoff written (mechanical)", "label": "w03", "bytes": `,
	)
	if err := os.RemoveAll(home.handoffs); err != nil {
		t.Fatal(err)
	}
	verbsWrite(t, home.handoffs, "a file where the directory should be")
	if err := write(home, &out, 3); err == nil {
		t.Error("handoffs that cannot be written are an error")
	}
}

// TestVerbsSeamHook checks that a hook's seam takes the hook's session id when
// none was found, and that it prints a line for each way the record is behind
// without stopping.
func TestVerbsSeamHook(t *testing.T) {
	home := setup(t, sessionFixture)
	t.Setenv("KEEL_SID", "")
	home.session, home.sessionFrom = "", "none found"
	var out bytes.Buffer
	if err := seamFor(home, &out, clock, "syn-2"); err != nil {
		t.Fatal(err)
	}
	if home.session != "syn-2" || home.sessionFrom != "the hook payload" {
		t.Errorf("the session: %q from %q", home.session, home.sessionFrom)
	}
	want := "NO-GO: no live theme has been touched since the last " +
		"compaction at 2026-10-08 01:00 PDT (0 live): keel themes " +
		"touch NAME for what moved (seam --hook goes on)\n"
	verbsContains(t, out.String(), want)
	if _, err := os.Stat(filepath.Join(home.handoffs, "now.md")); err != nil {
		t.Error("the seam went on, and wrote no now.md")
	}
	// A theme touched since the compaction leaves nothing to report.
	if _, err := themes.Open(
		themesDir(home), "moving", "words", clock,
	); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := seamFor(home, &out, clock, "syn-2"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "NO-GO") {
		t.Errorf("the record is level:\n%s", out.String())
	}
	// The hook names a different session, so the one on disk is kept.
	p2 := setup(t, sessionFixture)
	out.Reset()
	if err := seamFor(p2, &out, clock, "other"); err != nil {
		t.Fatal(err)
	}
	if p2.session != "syn-2" || strings.Contains(out.String(), "NO-GO") {
		t.Errorf("another session's hook:\n%s", out.String())
	}
}

// TestVerbsSeamFailures checks that a seam stops at the first failure. An
// unreadable config.yml stops it before any handoff is written, and an
// unreadable window is an error.
func TestVerbsSeamFailures(t *testing.T) {
	home := setup(t, sessionFixture)
	verbsWrite(
		t, filepath.Join(home.windows, "01-window.md"),
		"<!-- window 1 -->\n\n### 2026-10-08T07:03:00  OPERATOR\n\n"+
			"words\n\n",
	)
	verbsWrite(t, filepath.Join(home.keel, "config.yml"), "closed: [\n")
	var out bytes.Buffer
	if err := seam(home, &out, clock); err == nil {
		t.Error("a config that cannot be read stops the seam")
	}
	if _, err := os.Stat(filepath.Join(home.handoffs, "01.md")); err == nil {
		t.Error("a handoff was written after the layout failed")
	}
	// The window cannot be read. seam sees it as already written out, and the
	// handoff for it cannot be written.
	home = setup(t, sessionFixture)
	verbsDir(t, filepath.Join(home.windows, "01-window.md"))
	if err := seam(home, &out, clock); err == nil ||
		!strings.Contains(err.Error(), "no window 1; run keel windows") {
		t.Errorf("a window that cannot be read is an error: %v", err)
	}
}

// TestVerbsLayoutFailures checks that layout reports a missing session or
// transcript, an unreadable config or transcript and a failed write, and that
// list mode only lists.
func TestVerbsLayoutFailures(t *testing.T) {
	home := setup(t, sessionFixture)
	var out bytes.Buffer
	if err := layout(home, &out, false); err != nil {
		t.Fatal(err)
	}
	verbsContains(
		t, out.String(),
		"windows: 1 window(s) laid out; 1 compactions total\n",
	)
	out.Reset()
	if err := layout(home, &out, true); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1 compactions; windows laid out: [1]\n"+
		"missing: []\n" {
		t.Errorf("list:\n%s", out.String())
	}
	saved := home.session
	home.session = ""
	if err := layout(home, &out, true); err == nil ||
		!strings.Contains(err.Error(), "no session") {
		t.Errorf("no session: %v", err)
	}
	home.session = "nothere"
	if err := layout(home, &out, true); err == nil ||
		!strings.Contains(err.Error(), "no nothere.jsonl") {
		t.Errorf("no transcript: %v", err)
	}
	home.session = saved
	verbsWrite(t, filepath.Join(home.keel, "config.yml"), "closed: [\n")
	if err := layout(home, &out, false); err == nil {
		t.Error("a config that cannot be read")
	}
	os.Remove(filepath.Join(home.keel, "config.yml"))
	if err := os.RemoveAll(filepath.Join(home.root, "summaries")); err != nil {
		t.Fatal(err)
	}
	verbsWrite(t, filepath.Join(home.root, "summaries"), "a file")
	if err := layout(home, &out, false); err == nil {
		t.Error("summaries that cannot be made")
	}
	path := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p", "syn-2.jsonl")
	verbsUnreadable(t, path)
	if err := layout(home, &out, true); err == nil {
		t.Error("a transcript that cannot be read")
	}
}

// verbsRepliesFixture has two compactions, tool calls ahead of some of the
// owner's short turns, the harness's interruption line and a summary stamped
// after the second compaction.
const verbsRepliesFixture = `{"type":"user","timestamp":"2026-10-08T06:00:00.000Z","message":{"role":"user","content":"pre one"}}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T07:00:00.000Z","compactMetadata":{"trigger":"manual"}}
{"type":"user","timestamp":"2026-10-08T07:30:00.000Z","message":{"role":"user","content":"between the two"}}
{"type":"assistant","timestamp":"2026-10-08T07:40:00.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"t0","name":"Bash","input":{"command":"echo old"}}]}}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T08:00:00.000Z","compactMetadata":{"trigger":"manual"}}
{"type":"user","timestamp":"2026-10-08T08:00:02.000Z","message":{"role":"user","content":"This session is being continued from a previous conversation. Summary."}}
{"type":"user","timestamp":"2026-10-08T08:00:30.000Z","message":{"role":"user","content":"thanks, got it"}}
{"type":"assistant","timestamp":"2026-10-08T08:01:00.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls first"}}]}}
{"type":"user","timestamp":"2026-10-08T08:02:00.000Z","message":{"role":"user","content":"yes please"}}
{"type":"user","timestamp":"2026-10-08T08:03:00.000Z","message":{"role":"user","content":"[Request interrupted by user]"}}
{"type":"assistant","timestamp":"2026-10-08T08:03:30.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"ls again"}}]}}
{"type":"user","timestamp":"2026-10-08T08:04:00.000Z","message":{"role":"user","content":"ok, that works"}}
{"type":"user","timestamp":"2026-10-08T08:05:00.000Z","message":{"role":"user","content":"a middling turn of hers that runs to somewhere between eighty and a hundred and sixty characters"}}
`

// TestVerbsRepliesSince checks that replies starts at the last compaction,
// pairs each short turn with the turn before it (a tool call counts), and
// leaves out the summary and the interruption line.
func TestVerbsRepliesSince(t *testing.T) {
	home := setup(t, verbsRepliesFixture)
	var out bytes.Buffer
	if err := replies(home, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	verbsContains(
		t, got,
		"REPLIES (her turns of 65 characters or fewer, with the tail "+
			"of the turn before)\n",
		"\nJ =\"thanks, got it\" [now 01:00]\n",
		"J =\"yes please\" to P =\"ran Bash: ls first\" [now 01:02]\n",
		"J =\"ok, that works\" to P =\"ran Bash: ls again\" [now 01:04]\n",
		"\nREGISTER SAMPLES (her turns of 80 to 160 characters)\n",
		"a middling turn of hers",
	)
	for _, absent := range []string{
		"pre one", "between the two", "echo old", "being continued",
		"Request interrupted",
	} {
		if strings.Contains(got, absent) {
			t.Errorf("replies carries %q:\n%s", absent, got)
		}
	}
	verbsRepliesOne(t)
	verbsRepliesNone(t)
}

// verbsRepliesOne cuts the fixture to one compaction and checks that what
// preceded it is still left out.
func verbsRepliesOne(t *testing.T) {
	t.Helper()
	var out bytes.Buffer
	// With one compaction, what came before it is left out.
	one := strings.Join(strings.Split(verbsRepliesFixture, "\n")[:2], "\n") +
		"\n" + `{"type":"assistant","timestamp":"2026-10-08T07:20:00.000Z",` +
		`"message":{"role":"assistant","content":[{"type":"tool_use",` +
		`"id":"t9","name":"Bash","input":{"command":"ls x"}}]}}` + "\n" +
		`{"type":"user","timestamp":"2026-10-08T07:30:00.000Z",` +
		`"message":{"role":"user","content":"after the one"}}` + "\n"
	home := setup(t, one)
	if err := replies(home, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "pre one") {
		t.Errorf("one compaction:\n%s", out.String())
	}
	verbsContains(
		t, out.String(),
		`J ="after the one" to P ="ran Bash: ls x" [now 00:30]`,
	)
}

// verbsRepliesNone cuts the fixture to no compaction and checks that
// everything is included.
func verbsRepliesNone(t *testing.T) {
	t.Helper()
	var out bytes.Buffer
	// With no compaction, everything is included.
	none := strings.Join(strings.Split(verbsRepliesFixture, "\n")[:1], "\n") +
		"\n"
	home := setup(t, none)
	if err := replies(home, &out); err != nil {
		t.Fatal(err)
	}
	verbsContains(t, out.String(), "J =\"pre one\" [now 23:00]")
}

// TestVerbsRepliesFailures checks that replies needs a transcript it can find
// and read.
func TestVerbsRepliesFailures(t *testing.T) {
	home := setup(t, verbsRepliesFixture)
	var out bytes.Buffer
	home.session = "nothere"
	if err := replies(home, &out); err == nil ||
		!strings.Contains(err.Error(), "no nothere.jsonl") {
		t.Errorf("no transcript: %v", err)
	}
	home.session = "syn-2"
	verbsUnreadable(
		t, filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p", "syn-2.jsonl"),
	)
	if err := replies(home, &out); err == nil {
		t.Error("a transcript that cannot be read")
	}
}

// TestVerbsThemes checks each themes subcommand, and the usage line for each
// one that is missing arguments.
func TestVerbsThemes(t *testing.T) {
	home := setup(t, sessionFixture)
	usage := "themes: list | show NAME | open NAME WORDS | touch NAME " +
		"WORDS | close NAME | find WORDS | wake [--budget N]"
	day := time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := themesVerb(home, &out, args, day)
		return out.String(), err
	}
	verbsThemesUsage(t, run, usage)
	raw := verbsThemesWrite(t, home, run)
	verbsThemesRead(t, home, run, raw)
}

// verbsThemesRunner runs the themes command with args and returns its output
// and error.
type verbsThemesRunner func(args ...string) (string, error)

// verbsThemesUsage checks that a subcommand missing arguments returns the
// usage line and prints nothing, and that an empty store lists nothing.
func verbsThemesUsage(t *testing.T, run verbsThemesRunner, usage string) {
	t.Helper()
	for _, args := range [][]string{
		{"show"}, {"open"}, {"open", "x"}, {"touch"}, {"touch", "x"},
		{"close"}, {"find"}, {"frobnicate"},
	} {
		if out, err := run(args...); err == nil || err.Error() != usage ||
			out != "" {
			t.Errorf("%v: %q %v", args, out, err)
		}
	}
	if out, err := run(); err != nil || out != "" {
		t.Errorf("no themes: %q %v", out, err)
	}
}

// verbsThemesWrite opens and touches themes and returns the text of alpha,
// which later checks compare against.
func verbsThemesWrite(
	t *testing.T,
	home *paths,
	run verbsThemesRunner,
) []byte {
	t.Helper()
	if out, err := run("open", "alpha", "the", "first", "words"); err != nil ||
		out != "opened alpha\n" {
		t.Errorf("open: %q %v", out, err)
	}
	if out, err := run("touch", "alpha", "and", "then"); err != nil ||
		out != "touched alpha\n" {
		t.Errorf("touch: %q %v", out, err)
	}
	if out, err := run("touch", "delta", "one"); err != nil ||
		out != "opened delta\n" {
		t.Errorf("touch with one word: %q %v", out, err)
	}
	if out, err := run("open", "beta", "more words"); err != nil ||
		out != "opened beta\n" {
		t.Errorf("open: %q %v", out, err)
	}
	raw, _ := os.ReadFile(themes.PathFor(themesDir(home), "alpha"))
	if !strings.Contains(string(raw), "the first words\n") ||
		!strings.Contains(string(raw), "- 2026-10-08  and then\n") {
		t.Errorf("alpha:\n%s", raw)
	}
	return raw
}

// verbsThemesRead lists, shows and closes the themes written above.
func verbsThemesRead(
	t *testing.T,
	home *paths,
	run verbsThemesRunner,
	raw []byte,
) {
	t.Helper()
	for _, verb := range []string{"list", ""} {
		args := []string{verb}
		if verb == "" {
			args = nil
		}
		out, err := run(args...)
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if err != nil || len(lines) != 3 ||
			!strings.HasPrefix(lines[0], "  alpha ") ||
			!strings.HasPrefix(lines[1], "  beta ") ||
			!strings.HasPrefix(lines[2], "  delta ") {
			t.Errorf("list %q: %q %v", verb, out, err)
		}
	}
	// show uses only its first argument.
	out, err := run("show", "alpha", "beta")
	if err != nil || out != string(raw) {
		t.Errorf("show: %q %v", out, err)
	}
	if _, err := run("show", "nothing", "alpha"); err == nil ||
		err.Error() != `no theme "nothing"` {
		t.Errorf("show nothing: %v", err)
	}
	if out, err := run("close", "beta", "ignored"); err != nil ||
		out != "closed beta\n" {
		t.Errorf("close: %q %v", out, err)
	}
	if out, err := run("close", "delta"); err != nil ||
		out != "closed delta\n" {
		t.Errorf("close with one name: %q %v", out, err)
	}
	raw, _ = os.ReadFile(themes.PathFor(themesDir(home), "beta"))
	if !strings.Contains(string(raw), "state: closed\n") {
		t.Errorf("beta:\n%s", raw)
	}
}

// TestVerbsThemesFind checks that find prints the best themes with at most
// four matching lines each.
func TestVerbsThemesFind(t *testing.T) {
	home := setup(t, sessionFixture)
	day := time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)
	for i := 1; i <= 6; i++ {
		_, err := themes.Touch(
			themesDir(home), "gamma", "match number "+string(rune('0'+i)),
			day,
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := themesVerb(
		home, &out, []string{"find", "match", "number"}, day,
	); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.HasPrefix(
		got, "\ngamma  (live, touched 2026-10-08, 12 hits)\n",
	) || strings.Count(got, "\n  ") != 4 {
		t.Errorf("find:\n%s", got)
	}
	if strings.Contains(got, "number 5") {
		t.Errorf("a fifth line:\n%s", got)
	}
	out.Reset()
	if err := themesVerb(home, &out, []string{"find", "zzzzzz"}, day); err != nil ||
		out.Len() != 0 {
		t.Errorf("no hits: %q %v", out.String(), err)
	}
}

// TestVerbsThemesWake checks that the wake budget is 12,000 characters unless
// --budget is given, and that a theme that does not fit is named.
func TestVerbsThemesWake(t *testing.T) {
	home := setup(t, sessionFixture)
	day := time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)
	if _, err := themes.Open(themesDir(home), "alpha", "words", day); err != nil {
		t.Fatal(err)
	}
	wake := func(args ...string) string {
		var out bytes.Buffer
		err := themesVerb(home, &out, append([]string{"wake"}, args...), day)
		if err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	fits := "## alpha  (touched 2026-10-08)\nwords\n"
	if got := wake(); got != fits+"\n" {
		t.Errorf("wake:\n%q", got)
	}
	if got := wake("--budget", "10000"); got != fits+"\n" {
		t.Errorf("wake --budget 10000:\n%q", got)
	}
	over := "## alpha  (touched 2026-10-08) -- over budget\n\n"
	for _, args := range [][]string{
		{"--budget", "5"}, {"x", "--budget", "5"}, {"--budget", "5", "x"},
	} {
		if got := wake(args...); got != over {
			t.Errorf("wake %v:\n%q", args, got)
		}
	}
	// pzm refuses --budget with no number.
	if err := themesVerb(home, &bytes.Buffer{},
		[]string{"wake", "--budget"}, day); err == nil {
		t.Error("wake --budget with no number was taken")
	}
	if got := wake("5"); got != fits+"\n" {
		t.Errorf("wake 5:\n%q", got)
	}
	// A theme one character over the default budget does not fit.
	pad := 12001 - len(fits) + len("words")
	verbsWrite(
		t, themes.PathFor(themesDir(home), "alpha"),
		"# alpha\nstate: live\nopened: 2026-10-08\ntouched: 2026-10-08\n\n"+
			strings.Repeat("w", pad)+"\n",
	)
	if got := wake(); got != over {
		t.Errorf("a theme one character over the budget:\n%.80q", got)
	}
	if got := wake("--budget", "12001"); !strings.HasPrefix(got, "## alpha  (touched") ||
		strings.Contains(got, "over budget") {
		t.Errorf("a theme that just fits:\n%.80q", got)
	}
}

// TestVerbsThemesUnreadable checks that every subcommand that reads themes
// fails when they cannot be read.
func TestVerbsThemesUnreadable(t *testing.T) {
	home := setup(t, sessionFixture)
	verbsWrite(t, themesDir(home), "a file where the directory should be")
	day := time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)
	for _, args := range [][]string{
		{"list"}, {"find", "word"}, {"wake"},
	} {
		var out bytes.Buffer
		if err := themesVerb(home, &out, args, day); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}

// TestVerbsNowKeeps checks when now.md is kept or refreshed. "by hand" counts
// only on the first line, and a mechanical file is kept if it is less than two
// hours old.
func TestVerbsNowKeeps(t *testing.T) {
	home := setup(t, sessionFixture)
	verbsDir(t, home.handoffs)
	nowf := filepath.Join(home.handoffs, "now.md")
	var out bytes.Buffer
	age := func(span time.Duration) {
		at := clock.Add(-span)
		if err := os.Chtimes(nowf, at, at); err != nil {
			t.Fatal(err)
		}
	}
	// "by hand" is on the second line and the file is old, so it is refreshed.
	verbsWrite(t, nowf, "# a note\nwritten by hand\nSTALE\n")
	age(5 * time.Hour)
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readNow(t, home), "STALE") {
		t.Error("a first line without the word is not by hand")
	}
	// Two and a half hours is old. One hour fifty-nine is fresh.
	verbsWrite(t, nowf, "# handoff now (mechanical; x)\nSTALE\n")
	age(150 * time.Minute)
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readNow(t, home), "STALE") {
		t.Error("two and a half hours is not fresh")
	}
	verbsWrite(t, nowf, "# handoff now (mechanical; x)\nSTALE\n")
	age(119 * time.Minute)
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readNow(t, home), "STALE") {
		t.Error("an hour and fifty-nine minutes is fresh")
	}
	verbsNowKeepsEdge(t, home, age)
}

// verbsNowKeepsEdge checks that exactly two hours is not fresh, and that a
// stale file identical to the new one is rewritten when fresh files are being
// kept, and reported unchanged when they are not.
func verbsNowKeepsEdge(
	t *testing.T,
	home *paths,
	age func(time.Duration),
) {
	t.Helper()
	var out bytes.Buffer
	// Exactly two hours is not fresh.
	age(2 * time.Hour)
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readNow(t, home), "STALE") {
		t.Error("exactly two hours is not fresh")
	}
	// A stale file identical to the new one is rewritten, and reported as
	// written, when keeping fresh files.
	age(3 * time.Hour)
	out.Reset()
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	verbsContains(t, out.String(), `"msg": "handoff written (mechanical)"`)
	if strings.Contains(out.String(), "unchanged") {
		t.Errorf("now keeps nothing unchanged:\n%s", out.String())
	}
	// Without keeping them, the same file is reported unchanged.
	out.Reset()
	if err := writeNow(home, &out, clock, false); err != nil {
		t.Fatal(err)
	}
	verbsContains(t, out.String(), `"msg": "now.md unchanged"`)
}

// TestVerbsNowFailures checks that now reports a failure to read, write or
// replace now.md.
func TestVerbsNowFailures(t *testing.T) {
	home := setup(t, sessionFixture)
	var out bytes.Buffer
	saved := home.session
	home.session = ""
	if err := now(home, &out, clock); err == nil ||
		!strings.Contains(err.Error(), "no session") {
		t.Errorf("no session: %v", err)
	}
	home.session = "nothere"
	if err := now(home, &out, clock); err == nil ||
		!strings.Contains(err.Error(), "no nothere.jsonl") {
		t.Errorf("no transcript: %v", err)
	}
	home.session = saved
	verbsWrite(t, filepath.Join(home.keel, "config.yml"), "closed: [\n")
	if err := now(home, &out, clock); err == nil {
		t.Error("a config that cannot be read")
	}
	os.Remove(filepath.Join(home.keel, "config.yml"))
	nowf := filepath.Join(home.handoffs, "now.md")
	verbsDir(t, nowf+".tmp")
	if err := now(home, &out, clock); err == nil {
		t.Error("a now.md that cannot be written")
	}
	os.RemoveAll(nowf + ".tmp")
	// A fresh now.md that differs, with nowhere to move it aside.
	verbsWrite(t, nowf, "# handoff now (mechanical; x)\nSTALE\n")
	at := clock.Add(-time.Minute)
	os.Chtimes(nowf, at, at)
	verbsWrite(t, filepath.Join(home.handoffs, "now.replaced.md", "x"), "x")
	if err := writeNow(home, &out, clock, false); err == nil {
		t.Error("a now.md that cannot be moved aside")
	}
	if raw, _ := os.ReadFile(nowf); !strings.Contains(string(raw), "STALE") {
		t.Error("the old now.md was overwritten")
	}
	verbsUnreadable(
		t, filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p", "syn-2.jsonl"),
	)
	if err := now(home, &out, clock); err == nil {
		t.Error("a transcript that cannot be read")
	}
}
