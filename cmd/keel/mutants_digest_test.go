package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// digestUser returns a user record at a UTC time on October 9.
func digestUser(clock, id, text string) string {
	return `{"type":"user","timestamp":"2026-10-09T` + clock +
		`.000Z","uuid":"` + id + `-turn0000","message":{"role":"user",` +
		`"content":"` + text + `"}}`
}

// digestVoice returns an assistant record.
func digestVoice(clock, id, text string) string {
	return `{"type":"assistant","timestamp":"2026-10-09T` + clock +
		`.000Z","uuid":"` + id + `-turn0000","message":{"role":"assistant",` +
		`"content":[{"type":"text","text":"` + text + `"}]}}`
}

// digestBoundary returns a compaction record.
func digestBoundary(clock, id string) string {
	return `{"type":"system","subtype":"compact_boundary","timestamp":"` +
		`2026-10-09T` + clock + `.000Z","uuid":"` + id +
		`-turn0000","compactMetadata":{"trigger":"auto"}}`
}

// digestFiller returns count unremarkable turns.
func digestFiller(count int, tag string) []string {
	var out []string
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("%s%d", tag, i)
		out = append(out, digestUser("21:00:00", id, "filler"))
	}
	return out
}

// digestSetup makes a vorrh, a record in a temp dir and a transcript with the
// given lines. It returns the record and the vorrh's root.
func digestSetup(t *testing.T, lines []string) (*paths, string) {
	t.Helper()
	root := tempVorrh(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("KEEL_ROOT", filepath.Join(t.TempDir(), "data"))
	t.Setenv("KEEL_SID", "dg-2")
	os.MkdirAll(os.Getenv("KEEL_ROOT"), 0o755)
	dir := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "dg-2.jsonl"),
		[]byte(strings.Join(lines, "\n")+"\n"), 0o600)
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	return home, root
}

// digestTurns returns a window, a compaction and a second window.
func digestTurns() []string {
	return []string{
		digestUser("20:26:00", "u1", "add a block please"),
		digestVoice("20:27:00", "a1", "adding it"),
		digestBoundary("20:35:00", "b1"),
		digestUser("20:37:00", "u2", "thanks"),
	}
}

// digestDo runs the digest command and returns its output and error.
func digestDo(home *paths, args ...string) (string, error) {
	var out bytes.Buffer
	now := time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC)
	err := digestVerb(home, &out, args, now)
	return out.String(), err
}

// TestDigestWhoName checks that the name is the --name flag, else the agent
// whose home this is, else the first eight characters of the session id.
func TestDigestWhoName(t *testing.T) {
	root := tempVorrh(t)
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2026, 10, 12, 15, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	if err := addSession(&out, []string{"marigold"}, now); err != nil {
		t.Fatal(err)
	}
	home := &paths{keel: t.TempDir()}
	opts := digestOpts{session: "abcdefghijkl"}
	t.Chdir(t.TempDir())
	_, name, _, err := digestWho(home, opts)
	if err != nil || name != "abcdefgh" {
		t.Errorf("outside a home: %q %v", name, err)
	}
	t.Chdir(filepath.Join(root, "homes", "marigold"))
	_, name, _, err = digestWho(home, opts)
	if err != nil || name != "marigold" {
		t.Errorf("in a home: %q %v", name, err)
	}
	opts.name = "given"
	_, name, names, _ := digestWho(home, opts)
	if name != "given" || names.Voice() != "given" {
		t.Errorf("flag: %q %+v", name, names)
	}
}

// TestDigestWhoVoices checks that the voice and the asker come from their
// flags, else default to the name and the record's owner.
func TestDigestWhoVoices(t *testing.T) {
	tempVorrh(t)
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	home := &paths{keel: t.TempDir()}
	opts := digestOpts{session: "abcdefghijkl", name: "n"}
	_, _, names, _ := digestWho(home, opts)
	if names.Voice() != "n" || names.Asker() != "the owner" {
		t.Errorf("defaults: %+v", names)
	}
	os.WriteFile(filepath.Join(home.keel, "config.yml"),
		[]byte("owner: morgan\n"), 0o644)
	_, _, names, _ = digestWho(home, opts)
	if names.Asker() != "morgan" {
		t.Errorf("owner from the record: %+v", names)
	}
	opts.voice, opts.asker = "v", "a"
	_, _, names, _ = digestWho(home, opts)
	if names.Voice() != "v" || names.Asker() != "a" {
		t.Errorf("flags: %+v", names)
	}
}

// TestDigestWhoNoSession checks that with no session given and none in the
// record, digest fails.
func TestDigestWhoNoSession(t *testing.T) {
	tempVorrh(t)
	_, _, _, err := digestWho(&paths{}, digestOpts{})
	if err == nil || !strings.Contains(err.Error(), "no session") {
		t.Errorf("no session: %v", err)
	}
	session, _, _, err := digestWho(&paths{session: "held"}, digestOpts{})
	if err != nil || session != "held" {
		t.Errorf("the record's session: %q %v", session, err)
	}
}

// TestDigestCutSpan checks that two clock times and a day make a span in local
// time. An end time at or before the start time means the next day.
func TestDigestCutSpan(t *testing.T) {
	at := func(clock string) time.Time {
		moment, err := time.ParseInLocation("2006-01-02 15:04", "2026-10-09 "+
			clock, local())
		if err != nil {
			t.Fatal(err)
		}
		return moment
	}
	from, to, err := cutSpan(digestOpts{day: "2026-10-09",
		rest: []string{"13:00", "14:30"}})
	if err != nil || !from.Equal(at("13:00")) || !to.Equal(at("14:30")) {
		t.Errorf("same day: %v %v %v", from, to, err)
	}
	from, to, _ = cutSpan(digestOpts{day: "2026-10-09",
		rest: []string{"23:00", "01:00"}})
	if !to.Equal(at("01:00").Add(24*time.Hour)) || !from.Equal(at("23:00")) {
		t.Errorf("past midnight: %v %v", from, to)
	}
	_, to, _ = cutSpan(digestOpts{day: "2026-10-09",
		rest: []string{"13:00", "13:00"}})
	if !to.Equal(at("13:00").Add(24 * time.Hour)) {
		t.Errorf("equal times: %v", to)
	}
	for _, rest := range [][]string{{"noon", "13:00"}, {"13:00", "later"}} {
		_, _, err := cutSpan(digestOpts{day: "2026-10-09", rest: rest})
		if err == nil {
			t.Errorf("%v must be refused", rest)
		}
	}
	// Two full timestamps need no day, and a single time with a day is not a
	// span.
	from, to, err = cutSpan(digestOpts{rest: []string{"2026-10-09 13:00",
		"2026-10-09 14:00"}})
	if err != nil || !from.Equal(at("13:00")) || !to.Equal(at("14:00")) {
		t.Errorf("full times: %v %v %v", from, to, err)
	}
	if _, _, err := cutSpan(digestOpts{day: "2026-10-09",
		rest: []string{"13:00"}}); err == nil {
		t.Error("one time and a day is not a span")
	}
}

// TestDigestVerbRefusals checks that a bad flag, no vorrh or no session stops
// the command before it writes anything.
func TestDigestVerbRefusals(t *testing.T) {
	home, root := digestSetup(t, digestTurns())
	if _, err := digestDo(home, "cutall", "--bogus", "1"); err == nil ||
		!strings.Contains(err.Error(), "unknown flag") {
		t.Errorf("a bad flag is an error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "digests")); err == nil {
		t.Error("a bad flag wrote")
	}
	if _, err := digestDo(&paths{}, "index"); err == nil ||
		!strings.Contains(err.Error(), "no session") {
		t.Errorf("no session: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "digests")); err == nil {
		t.Error("a refused verb wrote")
	}
	saved := vorrh
	vorrh = ""
	defer func() { vorrh = saved }()
	t.Setenv("KEEL_VORRH", "")
	if _, err := digestDo(home, "index"); err == nil ||
		!strings.Contains(err.Error(), "no vorrh") {
		t.Errorf("no vorrh: %v", err)
	}
}

// TestDigestCutallRows checks that cutall prints one row per window, and that
// index and stats need no transcript once the windows are written.
func TestDigestCutallRows(t *testing.T) {
	home, root := digestSetup(t, digestTurns())
	out, err := digestDo(home, "cutall", "--name", "marigold",
		"--asker", "owner")
	if err != nil {
		t.Fatal(err)
	}
	windows := filepath.Join(root, "digests", "marigold", "windows")
	want := fmt.Sprintf("  %-24s %5d turns  %8s words  ~%8s tokens\n",
		"w00-2026-10-09.md", 2, "6", "8") +
		fmt.Sprintf("  %-24s %5d turns  %8s words  ~%8s tokens\n",
			"w01-2026-10-09.md", 1, "1", "1") +
		"2 windows cut into " + windows + "\n"
	if out != want {
		t.Errorf("cutall:\n%s\nwant:\n%s", out, want)
	}
	os.Remove(filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p", "dg-2.jsonl"))
	if _, err := digestDo(home, "index", "--name", "marigold"); err != nil {
		t.Errorf("index needs no transcript: %v", err)
	}
	file := filepath.Join(windows, "w00-2026-10-09.md")
	out, err = digestDo(home, "stats", file, "--name", "marigold",
		"--asker", "owner")
	if err != nil || !strings.Contains(out, file+"\n  words ") {
		t.Errorf("stats needs no transcript: %v\n%s", err, out)
	}
	_, err = digestDo(home, "cutall", "--name", "marigold")
	if err == nil || !strings.Contains(err.Error(), "no dg-2.jsonl") {
		t.Errorf("cutall needs the transcript: %v", err)
	}
}

// TestDigestCutallUnreadable checks that cutall fails on an unreadable
// transcript even when windows are already on disk.
func TestDigestCutallUnreadable(t *testing.T) {
	home, _ := digestSetup(t, digestTurns())
	if _, err := digestDo(home, "cutall", "--name", "n"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p", "dg-2.jsonl")
	os.Chmod(file, 0)
	defer os.Chmod(file, 0o600)
	if opened, err := os.Open(file); err == nil {
		opened.Close()
		t.Skip("permissions are not enforced here")
	}
	out, err := digestDo(home, "cutall", "--name", "n")
	if err == nil || strings.Contains(out, "windows cut") {
		t.Errorf("unreadable: %v\n%s", err, out)
	}
}

// TestDigestVerbWriteFailures checks that cutall, cut, outline and seams
// report a failed write.
func TestDigestVerbWriteFailures(t *testing.T) {
	home, root := digestSetup(t, digestTurns())
	os.WriteFile(filepath.Join(root, "digests"), []byte("a file"), 0o644)
	for _, args := range [][]string{
		{"cutall", "--name", "n"},
		{"cut", "13:00", "14:00", "--day", "2026-10-09", "--name", "n"},
		{"outline", "--name", "n"},
		{"seams", "--name", "n"},
	} {
		if _, err := digestDo(home, args...); err == nil {
			t.Errorf("%v: a digests path that is a file is an error", args)
		}
	}
	os.Remove(filepath.Join(root, "digests"))
	out := filepath.Join(t.TempDir(), "plain")
	os.WriteFile(out, []byte("a file"), 0o644)
	_, err := digestDo(home, "cut", "13:00", "14:00", "--day",
		"2026-10-09", "--name", "n", "--out", filepath.Join(out, "x.md"))
	if err == nil {
		t.Error("an --out under a file is an error")
	}
	if _, err := digestDo(home, "outline", "--name", "n"); err != nil {
		t.Errorf("outline once the way is clear: %v", err)
	}
	if _, err := digestDo(home, "cut", "noon", "--name", "n"); err == nil {
		t.Error("a span that is not times is an error")
	}
}

// TestDigestStatsArguments checks that stats takes exactly one file and
// reports one it cannot read.
func TestDigestStatsArguments(t *testing.T) {
	home, _ := digestSetup(t, digestTurns())
	for _, args := range [][]string{
		{"stats"},
		{"stats", "a", "b"},
		{"stats", filepath.Join(t.TempDir(), "none")},
	} {
		if _, err := digestDo(home, args...); err == nil {
			t.Errorf("%v must be an error", args)
		}
	}
}

// TestDigestUnreadableTranscript checks that seams and outline fail on an
// unreadable transcript.
func TestDigestUnreadableTranscript(t *testing.T) {
	home, _ := digestSetup(t, digestTurns())
	file := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p", "dg-2.jsonl")
	os.Chmod(file, 0)
	defer os.Chmod(file, 0o600)
	if opened, err := os.Open(file); err == nil {
		opened.Close()
		t.Skip("permissions are not enforced here")
	}
	for _, verb := range []string{"seams", "outline"} {
		if _, err := digestDo(home, verb, "--name", "n"); err == nil {
			t.Errorf("%s on an unreadable transcript", verb)
		}
	}
}

// TestDigestSeamsCounts checks the counts seams prints: compactions, those
// with a line from the owner, and those with a summary.
func TestDigestSeamsCounts(t *testing.T) {
	compact := digestUser("21:00:00", "c1", "<command-name>/compact</"+
		"command-name><command-args>trim the tests</command-args>")
	summary := digestUser("21:00:01", "s1",
		"This session is being continued from a previous one.")
	lines := []string{compact, digestBoundary("21:01:00", "b1"), summary}
	lines = append(lines, digestFiller(14, "f")...)
	lines = append(lines, digestBoundary("21:02:00", "b2"),
		digestUser("21:02:01", "s2",
			"This session is being continued from another one."))
	lines = append(lines, digestFiller(14, "g")...)
	lines = append(lines, digestBoundary("21:03:00", "b3"))
	home, root := digestSetup(t, lines)
	out, err := digestDo(home, "seams", "--name", "marigold")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "digests", "marigold", "seams.json")
	want := "wrote " + file + ": 3 seams, 1 with her line, 2 with a " +
		"summary\n"
	if out != want {
		t.Errorf("seams:\n%s\nwant:\n%s", out, want)
	}
}

// TestDigestCharsRefused checks that --chars needs a number of at least 20.
func TestDigestCharsRefused(t *testing.T) {
	for _, value := range []string{"19", "0", "many",
		"99999999999999999999"} {
		var out bytes.Buffer
		err := through(usual(), &out, "digest", "outline", "--chars", value)
		if err == nil || !strings.Contains(err.Error(), "at least 20") {
			t.Errorf("--chars %s: %v", value, err)
		}
	}
}
