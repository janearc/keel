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

// gitLog returns the author, subject and body of the last commit.
func gitLog(t *testing.T, repo string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "log", "-1",
		"--format=%an%n%s%n%b").Output()
	if err != nil {
		t.Fatalf("git log in %s: %v", repo, err)
	}
	return string(out)
}

// callsRig is a vorrh with one agent, plus the two hook payloads for a write
// in that agent's home.
type callsRig struct {
	root, home, data, sid string
	now                   time.Time
	pre, post             string
}

// callsSetup makes a vorrh that is a git repository, adds the agent marigold
// to it, and builds the payloads for before and after the write.
func callsSetup(t *testing.T) callsRig {
	t.Helper()
	root := tempVorrh(t)
	for _, args := range [][]string{{"init", "-q"},
		{"config", "user.name", "owner"},
		{"config", "user.email", "j@x"}} {
		git := append([]string{"-C", root}, args...)
		exec.Command("git", git...).Run()
	}
	now := time.Date(2026, 10, 12, 15, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	if err := addSession(&out, []string{"marigold"}, now); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "homes", "marigold")
	data := filepath.Join(root, "data", "marigold")
	sid := "5e55104a-0000-4000-8000-00000000000a"
	pre := `{"session_id":"` + sid + `","hook_event_name":"PreToolUse",` +
		`"tool_name":"Write","tool_input":{"file_path":"` + home +
		`/note.md","content":"x"},` +
		`"tool_use_id":"toolu_1","cwd":"` + home + `"}`
	post := `{"session_id":"` + sid + `","hook_event_name":"PostToolUse",` +
		`"tool_name":"Write","tool_input":{"file_path":"` + home +
		`/note.md","content":"x"},` +
		`"tool_use_id":"toolu_1","cwd":"` + home +
		`","tool_response":{"filePath":"` + home + `/note.md"}}`
	return callsRig{root: root, home: home, data: data, sid: sid,
		now: now, pre: pre, post: post}
}

// callsDrive runs one call: the pre-call log hook, the write itself, then the
// post-call log and commit hooks.
func callsDrive(t *testing.T, rig callsRig) {
	t.Helper()
	if err := logHook(strings.NewReader(rig.pre), rig.now); err != nil {
		t.Fatal(err)
	}
	// The call happens here.
	os.WriteFile(filepath.Join(rig.home, "note.md"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(rig.data, "themes", "t.md"), []byte("t"), 0o644)
	if err := logHook(strings.NewReader(rig.post), rig.now); err != nil {
		t.Fatal(err)
	}
	if err := commitHook(strings.NewReader(rig.post), rig.now); err != nil {
		t.Fatal(err)
	}
	if miss, err := os.ReadFile(filepath.Join(rig.data, "calls",
		"uncommitted.log")); err == nil {
		t.Logf("uncommitted.log:\n%s", miss)
	}
}

// callsCheckLog checks that the agent's log for the day has both lines.
func callsCheckLog(t *testing.T, rig callsRig) {
	t.Helper()
	logged, err := os.ReadFile(filepath.Join(rig.data, "calls",
		"2026-10-12.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(logged)), "\n")
	if len(lines) != 2 ||
		!strings.Contains(lines[0], `"event":"PreToolUse"`) ||
		!strings.Contains(lines[0], `"input":{"file_path":"`) ||
		!strings.Contains(lines[1], `"event":"PostToolUse"`) ||
		!strings.Contains(lines[1], `"ok":true`) ||
		!strings.Contains(lines[1], `"tool_use_id":"toolu_1"`) {
		t.Errorf("log:\n%s", logged)
	}
}

// callsCheckCommits checks the home's commit and the vorrh's. The agent
// authors both, and both name the call.
func callsCheckCommits(t *testing.T, rig callsRig) {
	t.Helper()
	log := gitLog(t, rig.home)
	if !strings.HasPrefix(log, "marigold\nWrite note.md\nsession "+
		rig.sid+"\nagent none\ntool_use toolu_1") {
		t.Errorf("home commit:\n%s", log)
	}
	// The vorrh commits the record, with the agent as author too.
	log = gitLog(t, rig.root)
	if !strings.HasPrefix(log, "marigold\nWrite note.md\n") {
		t.Errorf("vorrh commit:\n%s", log)
	}
}

// callsCheckQuiet checks that a call that changed nothing makes no commit,
// that a read is not committed, and that a session with no home is logged
// under data/calls.
func callsCheckQuiet(t *testing.T, rig callsRig) {
	t.Helper()
	before := gitLog(t, rig.home)
	commitHook(strings.NewReader(rig.post), rig.now)
	if gitLog(t, rig.home) != before {
		t.Error("a call that changed nothing made a commit")
	}
	read := strings.Replace(rig.pre, `"Write"`, `"Read"`, 1)
	if err := commitHook(strings.NewReader(read), rig.now); err != nil {
		t.Error(err)
	}
	elsewhere := strings.Replace(rig.pre, `"cwd":"`+rig.home,
		`"cwd":"/tmp`, 1)
	if err := logHook(strings.NewReader(elsewhere), rig.now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(rig.root, "data", "calls",
		"5e55104a", "2026-10-12.jsonl")); err != nil {
		t.Error("a session with no home is logged under data/calls")
	}
}

func TestLogAndCommitHooks(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	rig := callsSetup(t)
	callsDrive(t, rig)
	callsCheckLog(t, rig)
	callsCheckCommits(t, rig)
	callsCheckQuiet(t, rig)
}

func TestSubjectOf(t *testing.T) {
	home := "/v/homes/x"
	cases := []struct{ in, want string }{
		{`{"tool_name":"Bash","tool_input":{"command":"ls",` +
			`"description":"List files"}}`, "Bash List files"},
		{`{"tool_name":"Bash","tool_input":` +
			`{"command":"go test ./..."}}`, "Bash go test ./..."},
		{`{"tool_name":"Edit","tool_input":` +
			`{"file_path":"/v/homes/x/a/b.md"}}`, "Edit a/b.md"},
		{`{"tool_name":"Write","tool_input":` +
			`{"file_path":"/elsewhere/c.md"}}`,
			"Write /elsewhere/c.md"},
		{`{"tool_name":"NotebookEdit","tool_input":` +
			`{"notebook_path":"/v/homes/x/n"}}`, "NotebookEdit n"},
	}
	for _, scenario := range cases {
		hook, _ := readHook(strings.NewReader(scenario.in))
		if got := subjectOf(hook, home); got != scenario.want {
			t.Errorf("%s: %q, want %q", scenario.in, got, scenario.want)
		}
	}
}
