package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/keel/themes"
)

// The tests below cover what a first mutation run found untested: command
// dispatch and the wording of ages and sizes.

// drive runs a command line and returns the exit code, stdout and stderr.
func drive(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errs)
	return code, out.String(), errs.String()
}

// rewoundFixture is a transcript with a branch abandoned by a rewind. The
// record after the first one is dead; the branch after the cut is current.
const rewoundFixture = `{"type":"user","timestamp":"2026-10-08T07:03:00.000Z","message":{"role":"user","content":"before the cut"},"uuid":"00000000-0000-0000-0000-000000000001"}
{"type":"user","timestamp":"2026-10-08T07:04:00.000Z","message":{"role":"user","content":"a path not taken"},"uuid":"00000000-0000-0000-0000-000000000002","parentUuid":"00000000-0000-0000-0000-000000000001"}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T08:00:00.000Z","compactMetadata":{},"uuid":"00000000-0000-0000-0000-000000000003","logicalParentUuid":"00000000-0000-0000-0000-000000000001"}
{"type":"user","timestamp":"2026-10-08T08:01:00.000Z","message":{"role":"user","content":"the path taken"},"uuid":"00000000-0000-0000-0000-000000000004","parentUuid":"00000000-0000-0000-0000-000000000003"}
`

func TestRunNeedsArguments(t *testing.T) {
	t.Setenv("KEEL_VORRH", mainVorrh(t))
	setup(t, sessionFixture)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"ask"}, "ask needs a question"},
		{[]string{"write"}, "write needs a window number"},
		{[]string{"write", "x"}, `write: "x" is not a window number`},
		{[]string{"write", "0"}, `write: "0" is not a window number`},
		{[]string{"touched"}, "touched needs a PATH"},
		{[]string{"receipt"}, "receipt needs FROM TO"},
		{[]string{"receipt", "2026-10-09"}, "receipt needs FROM TO"},
		{[]string{"seam", "--hook"}, "seam --hook: no session_id on stdin"},
		{[]string{"themes", "show", "nothing"}, `no theme "nothing"`},
		{[]string{"digest", "frob"}, `keel digest: no verb "frob"`},
		{[]string{"digest", "index"}, "windows.json"},
		{[]string{"add-session"}, "keel add-session NAME"},
		{[]string{"import-agent"}, "keel import-agent NAME"},
		{[]string{"create-neighborhood"}, "keel create-neighborhood NAME"},
		{[]string{"remove-neighborhood", "probe"}, "no neighborhood probe"},
		{[]string{"wake"}, "no wake"},
		{[]string{"check"}, "check(s) failed; do not clear"},
		{[]string{"show"}, "CURRENT.md"},
		{[]string{"write", "99"}, "no window 99"},
		{[]string{"handshake", "answer"}, "no checks"},
	}
	for _, scenario := range cases {
		code, _, errs := drive(t, "", scenario.args...)
		if code != 1 || !strings.Contains(errs, scenario.want) {
			t.Errorf("%v: %d %q", scenario.args, code, errs)
		}
	}
	code, _, errs := drive(t, `{"source":"x"}`, "seam", "--hook")
	if code != 1 || !strings.Contains(errs, "no session_id") {
		t.Errorf("seam --hook without a session id: %d %q", code, errs)
	}
}

// mainVerbCases lists every command run drives on a record, with its stdin and
// a string its output must contain.
var mainVerbCases = []struct {
	args  []string
	stdin string
	want  string
}{
	{[]string{"status"}, "", "session     syn-2  (from KEEL_SID)"},
	{[]string{"themes"}, "", ""},
	{[]string{"themes", "list"}, "", ""},
	{[]string{"seams"}, "", ""},
	{[]string{"weight"}, "", "now: 0 tool results"},
	{[]string{"weight", "w01"}, "", "w01"},
	{[]string{"ask", "wow", "buses"}, "", "question: wow buses"},
	{[]string{"ask", "buses"}, "", "question: buses"},
	{[]string{"handshake"}, "", ""},
	{[]string{"handshake", "--hook"}, `{"source":"resume"}`, "(hook: resume)"},
	{[]string{"handshake", "--hook"}, `{}`, "(hook: hook)"},
	{[]string{"windows", "--list"}, "", "windows laid out: ["},
	{[]string{"windows"}, "", "window(s) laid out"},
	{[]string{"now"}, "", ""},
	{[]string{"seam"}, "", ""},
	{[]string{"seam", "--hook"}, `{"session_id":"syn-2"}`, ""},
	{[]string{"seam", "--hook"}, `{"session_id":"other"}`, "seam for another session"},
	{[]string{"current"}, "", ""},
	{[]string{"replies"}, "", "REPLIES"},
	{[]string{"write", "1"}, "", ""},
	{[]string{"show"}, "", ""},
	{[]string{"receipt", "2026-10-08", "07:00", "2026-10-08", "09:00"}, "", "receipt, 2026-10-08 07:00 to 2026-10-08 09:00"},
	{[]string{"touched", "/nowhere/at/all"}, "", "/nowhere/at/all"},
	{[]string{"update-agent-homes"}, "", ""},
}

// TestRunVerbsOnARecord runs each command on a record and checks its output.
// It also checks that the hooks exit cleanly and that handshake answer is
// refused when there are no checks.
func TestRunVerbsOnARecord(t *testing.T) {
	home := setup(t, sessionFixture)
	t.Setenv("KEEL_OLLAMA", "http://127.0.0.1:1")
	t.Setenv("KEEL_VORRH", mainVorrh(t))
	for _, scenario := range mainVerbCases {
		code, out, errs := drive(t, scenario.stdin, scenario.args...)
		if code != 0 || !strings.Contains(out, scenario.want) {
			t.Errorf("%v: %d %q\n%s", scenario.args, code, errs, out)
		}
	}
	mainHooksSayNothing(t, home)
	// There are no checks, so handshake answer is refused.
	if code, _, errs := drive(t, "", "handshake", "answer", "1", "2"); code != 1 || !strings.Contains(errs, "no checks") {
		t.Errorf("handshake answer with nothing asked: %d %q", code, errs)
	}
}

// mainHooksSayNothing runs the log and commit hooks with a payload on stdin
// and checks that they exit cleanly.
func mainHooksSayNothing(t *testing.T, home *paths) {
	t.Helper()
	// The hooks read their payload from stdin.
	payload := `{"session_id":"syn-2","hook_event_name":"PostToolUse",` +
		`"tool_name":"Bash","tool_input":{"command":"true"},"cwd":"` +
		home.root + `"}`
	for _, verb := range []string{"log", "commit"} {
		if code, _, errs := drive(t, payload, verb); code != 0 {
			t.Errorf("%s: %d %q", verb, code, errs)
		}
	}
}

func TestResolveFallbacks(t *testing.T) {
	t.Setenv("KEEL_ROOT", "")
	t.Setenv("KEEL_VORRH", mainVorrh(t))
	t.Setenv("KEEL_SID", "s")
	defer func() { home = "" }()
	home = t.TempDir()
	place, err := resolve()
	if err != nil || place.root != filepath.Join(home, "data") {
		t.Errorf("the baked home: %+v %v", place, err)
	}
	home = ""
	place, err = resolve()
	exe, _ := os.Executable()
	exe, _ = filepath.EvalSymlinks(exe)
	if err != nil || place.root != filepath.Join(filepath.Dir(filepath.Dir(exe)), "data") {
		t.Errorf("beside the binary: %+v %v", place, err)
	}
	root := t.TempDir()
	t.Setenv("KEEL_ROOT", root)
	t.Setenv("KEEL_SID", "")
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	os.MkdirAll(filepath.Join(root, "keel"), 0o755)
	os.WriteFile(filepath.Join(root, "keel", "SESSION"), []byte(" \n"), 0o644)
	t.Chdir(t.TempDir())
	place, err = resolve()
	if err != nil || place.session != "" || place.sessionFrom != "none found" {
		t.Errorf("a blank SESSION file names no session: %+v %v", place, err)
	}
}

func TestLocalIsOwners(t *testing.T) {
	if got := local().String(); got != "America/Los_Angeles" {
		t.Errorf("%q", got)
	}
}

func TestAgePhrases(t *testing.T) {
	now := time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC)
	cases := map[time.Duration]string{
		30 * time.Minute:              "30 min ago",
		59 * time.Minute:              "59 min ago",
		time.Hour:                     "1.0 h ago",
		47*time.Hour + 59*time.Minute: "48.0 h ago",
		48 * time.Hour:                "2 days ago",
		72 * time.Hour:                "3 days ago",
		100 * time.Hour:               "4 days ago",
	}
	for elapsed, want := range cases {
		if got := age(now.Add(-elapsed), now); got != want {
			t.Errorf("%v: %q, want %q", elapsed, got, want)
		}
	}
}

func TestSizePhrases(t *testing.T) {
	cases := map[int64]string{
		0:         "0 B",
		1023:      "1023 B",
		1 << 10:   "1.0 KB",
		3 << 10:   "3.0 KB",
		1<<20 - 1: "1024.0 KB",
		1 << 20:   "1.0 MB",
		3 << 20:   "3.0 MB",
	}
	for bytes, want := range cases {
		if got := size(bytes); got != want {
			t.Errorf("%d: %q, want %q", bytes, got, want)
		}
	}
}

func TestStatusDetails(t *testing.T) {
	home := setup(t, rewoundFixture)
	now := time.Now()
	dir := themesDir(home)
	for _, scenario := range []struct {
		name string
		ago  int
	}{{"fresh", 0}, {"week", 7}, {"older", 8}} {
		if _, err := themes.Open(dir, scenario.name, "words", now.In(local()).AddDate(0, 0, -scenario.ago)); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := status(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"rewound     1 records on branches the session left behind",
		"(1 compactions in the file, 1 behind the present)",
		"compactions 1, last 2026-10-08 01:00 PDT",
		"(trigger not recorded)",
		"themes      3 live, 1 touched today, 1 untouched for a week or more",
		"hers 2   the agent 0   summaries 0",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("status lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "ran as") {
		t.Errorf("no assistant turn, so nothing ran:\n%s", out.String())
	}
}

func TestStatusWithoutMuch(t *testing.T) {
	// One agent turn, no compaction and an empty themes directory.
	home := setup(t, `{"type":"assistant","timestamp":"2026-10-08T07:03:30.000Z","message":{"role":"assistant","content":[{"type":"text","text":"hi"}]}}
`)
	os.MkdirAll(themesDir(home), 0o755)
	var out bytes.Buffer
	if err := status(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"compactions none yet", "her last    none"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("status lacks %q:\n%s", want, out.String())
		}
	}
	for _, not := range []string{"rewound", "themes "} {
		if strings.Contains(out.String(), not) {
			t.Errorf("status has %q with nothing to say:\n%s", not, out.String())
		}
	}
	if _, err := themes.Open(themesDir(home), "one", "words", time.Now()); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := status(&out); err != nil || !strings.Contains(out.String(), "themes      1 live, 1 touched today") {
		t.Errorf("one theme is said: %v\n%s", err, out.String())
	}
	// A transcript that cannot be read is an error, not a blank report.
	path := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p", "syn-2.jsonl")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0o600)
	if err := status(&out); err == nil {
		t.Error("a transcript that cannot be read")
	}
}

// TestLoreAndIntegrityThroughMain checks that lore and integrity get the
// arguments after the command: the error names the unregistered agent.
func TestLoreAndIntegrityThroughMain(t *testing.T) {
	t.Setenv("KEEL_VORRH", mainVorrh(t))
	file := filepath.Join(t.TempDir(), "lore.md")
	if err := os.WriteFile(file, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, errs := drive(t, "", "lore", "nobody",
		file); !strings.Contains(errs, "no agent nobody") {
		t.Errorf("lore: %s", errs)
	}
	if _, _, errs := drive(t, "", "integrity",
		"nobody"); !strings.Contains(errs, "no agent nobody") {
		t.Errorf("integrity: %s", errs)
	}
}

// mainVorrh is a vorrh that holds only a config directory, which is what makes
// a directory a vorrh.
func mainVorrh(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestRunHelpAndAge checks that every spelling of help prints the same page,
// that help-claude prints keel's own text and that an unknown command exits 2.
func TestRunHelpAndAge(t *testing.T) {
	_, first, _ := drive(t, "")
	for _, args := range [][]string{{}, {"help"}, {"--help"}, {"-h"}} {
		code, out, _ := drive(t, "", args...)
		if code != 0 || out != first || !strings.Contains(out, "status") {
			t.Errorf("%v: %d %q", args, code, out[:min(40, len(out))])
		}
	}
	for _, arg := range []string{"help-claude", "--help-claude"} {
		code, out, _ := drive(t, "", arg)
		if code != 0 || out != helpClaude {
			t.Errorf("%s: %d", arg, code)
		}
	}
	if code, out, errs := drive(t, "", "--age"); code != 0 ||
		!strings.Contains(out, "go") {
		t.Errorf("--age: %d %q %q", code, out, errs)
	}
	code, out, errs := drive(t, "", "frobnicate")
	if code != 2 || out != "" || !strings.Contains(errs, "frobnicate") {
		t.Errorf("no verb: %d %q %q", code, out, errs)
	}
}
