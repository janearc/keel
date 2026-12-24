package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"go.uber.org/mock/gomock"
)

// thread is a made-up Codex thread id.
const thread = "thread-1"

// errStep is the error a test uses to make a step fail.
var errStep = errors.New("the step failed")

// steps returns a mock of keel's steps that accepts only the calls a test
// sets up.
func steps(t *testing.T) *MockcodexSteps {
	return NewMockcodexSteps(gomock.NewController(t))
}

// hooked runs codexHook on event with mock, the way Codex would call it.
func hooked(t *testing.T, mock *MockcodexSteps, event string) error {
	t.Helper()
	return codexHook(strings.NewReader(event), &bytes.Buffer{}, mock,
		thread)
}

// field returns one string field of a JSON event.
func field(t *testing.T, event []byte, key string) string {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal(event, &object); err != nil {
		t.Fatal(err)
	}
	text, _ := object[key].(string)
	return text
}

// sessionIs matches an event whose session_id is want.
func sessionIs(t *testing.T, want string) gomock.Matcher {
	return gomock.Cond(func(event any) bool {
		return field(t, event.([]byte), "session_id") == want
	})
}

// TestCodexWakesAndSeamsWithItsSession checks that a session start runs wake
// and a compaction runs seam. Each uses the event's session id if it has one,
// and Codex's thread id if not.
func TestCodexWakesAndSeamsWithItsSession(t *testing.T) {
	mock := steps(t)
	mock.EXPECT().wake(sessionIs(t, thread), gomock.Any()).Return(nil)
	mock.EXPECT().seam(sessionIs(t, thread), gomock.Any()).Return(nil)
	mock.EXPECT().seam(sessionIs(t, "own"), gomock.Any()).Return(nil)
	for _, event := range []string{
		`{"hook_event_name":"SessionStart","source":"startup"}`,
		`{"hook_event_name":"PreCompact"}`,
		`{"hook_event_name":"PreCompact","session_id":"own"}`,
	} {
		if err := hooked(t, mock, event); err != nil {
			t.Errorf("%s: %v", event, err)
		}
	}
}

// TestCodexLogsAReadingCall checks that a call that writes nothing is logged
// before and after but not committed, and that an event keel does not handle
// does nothing.
func TestCodexLogsAReadingCall(t *testing.T) {
	mock := steps(t)
	mock.EXPECT().log(gomock.Any()).Return(nil).Times(2)
	for _, event := range []string{
		`{"hook_event_name":"PreToolUse","tool_name":"Read"}`,
		`{"hook_event_name":"PostToolUse","tool_name":"Read"}`,
		`{"hook_event_name":"Stop"}`,
	} {
		if err := hooked(t, mock, event); err != nil {
			t.Errorf("%s: %v", event, err)
		}
	}
}

// TestCodexLogsAndCommitsAWrite checks that a writing call is logged before
// and after, is not refused, and is committed once it has run.
func TestCodexLogsAndCommitsAWrite(t *testing.T) {
	mock := steps(t)
	mock.EXPECT().log(gomock.Any()).Return(nil).Times(2)
	mock.EXPECT().commit(gomock.Any()).Return(nil)
	for _, kind := range []string{"PreToolUse", "PostToolUse"} {
		event := `{"hook_event_name":"` + kind +
			`","tool_name":"Write","cwd":"/w"}`
		if err := hooked(t, mock, event); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

// TestCodexPatchIsAnEditOfEachFile checks that a patch is committed as one
// edit per file. That covers every file it adds, updates or deletes and both
// sides of a move, each once, with relative paths resolved against cwd.
func TestCodexPatchIsAnEditOfEachFile(t *testing.T) {
	patch := "*** Begin Patch\n*** Add File: a.go\n*** Update File: " +
		"/abs/b.go\n*** Move to: c.go\n*** Delete File: a.go\n" +
		"*** End Patch\n"
	input, _ := json.Marshal(map[string]string{"command": patch})
	event := `{"hook_event_name":"PostToolUse","tool_name":"apply_patch",` +
		`"cwd":"/w","tool_input":` + string(input) + `}`
	var committed []string
	mock := steps(t)
	mock.EXPECT().log(gomock.Any()).Return(nil)
	mock.EXPECT().commit(gomock.Any()).DoAndReturn(func(edit []byte) error {
		var seen struct {
			Tool  string `json:"tool_name"`
			Input struct {
				Path string `json:"file_path"`
			} `json:"tool_input"`
		}
		json.Unmarshal(edit, &seen)
		if seen.Tool != "Edit" {
			t.Errorf("committed as %q", seen.Tool)
		}
		committed = append(committed, seen.Input.Path)
		return nil
	}).Times(3)
	if err := hooked(t, mock, event); err != nil {
		t.Fatal(err)
	}
	want := "/w/a.go /abs/b.go /w/c.go"
	if strings.Join(committed, " ") != want {
		t.Errorf("committed %v, want %s", committed, want)
	}
}

// TestCodexUnreadablePatchIsAnErrorAfter is the negative case. A patch whose
// files cannot be read is only logged before it runs, since nothing is
// refused. After it runs it is an error, so that its files are not left
// uncommitted without anyone knowing.
func TestCodexUnreadablePatchIsAnErrorAfter(t *testing.T) {
	mock := steps(t)
	mock.EXPECT().log(gomock.Any()).Return(nil).Times(3)
	for _, input := range []string{`"not a patch"`,
		`{"command":"*** Begin Patch\n*** End Patch\n"}`} {
		err := hooked(t, mock, `{"hook_event_name":"PostToolUse",`+
			`"tool_name":"apply_patch","tool_input":`+input+`}`)
		if !errors.Is(err, errPatch) {
			t.Errorf("%s: %v", input, err)
		}
	}
	err := hooked(t, mock, `{"hook_event_name":"PreToolUse",`+
		`"tool_name":"apply_patch","tool_input":"no"}`)
	if err != nil {
		t.Errorf("before: %v", err)
	}
}

// TestCodexKeepsEachStepsError checks that a failure in the log or the commit
// is returned, and that the commit's error does not hide the log's.
func TestCodexKeepsEachStepsError(t *testing.T) {
	mock := steps(t)
	mock.EXPECT().log(gomock.Any()).Return(errStep).Times(2)
	mock.EXPECT().commit(gomock.Any()).Return(errStep)
	for _, event := range []string{
		`{"hook_event_name":"PreToolUse","tool_name":"Bash"}`,
		`{"hook_event_name":"PostToolUse","tool_name":"Bash"}`,
	} {
		if err := hooked(t, mock, event); !errors.Is(err, errStep) {
			t.Errorf("%s: %v", event, err)
		}
	}
}

// TestCodexUnreadableEventIsRefused checks that an event that does not parse,
// or a failing stdin, is an error and runs nothing.
func TestCodexUnreadableEventIsRefused(t *testing.T) {
	mock := steps(t)
	if err := hooked(t, mock, "not json"); !errors.Is(err, errNoEvent) {
		t.Errorf("not json: %v", err)
	}
	err := codexHook(iotest.ErrReader(errStep), &bytes.Buffer{}, mock,
		thread)
	if !errors.Is(err, errStep) {
		t.Errorf("stdin: %v", err)
	}
}

// TestWithFieldRefuses checks that a field cannot be set on a non-object or
// given a value that cannot be encoded as JSON. Filling in the session of an
// event that is not an object returns that error.
func TestWithFieldRefuses(t *testing.T) {
	if _, err := withField([]byte(`[1]`), "k", "v"); err == nil {
		t.Error("set a field on an array")
	}
	if _, err := withField([]byte(`{}`), "k", make(chan int)); err == nil {
		t.Error("set a field to a channel")
	}
	if _, err := asEdit([]byte(`[1]`), nil, "/p"); err == nil {
		t.Error("an edit of an array")
	}
	if err := hooked(t, steps(t), `null`); err == nil {
		t.Error("a session filled on null")
	}
}

// TestKeelStepsRefuseAnEmptyEvent checks that keel's own seam, log and commit
// steps reject an empty or unreadable event before touching any record.
func TestKeelStepsRefuseAnEmptyEvent(t *testing.T) {
	var out bytes.Buffer
	if err := (keelSteps{}).seam([]byte(`{}`), &out); err == nil {
		t.Error("seam with no session")
	}
	if err := (keelSteps{}).log([]byte(`no`)); err == nil {
		t.Error("log of nothing")
	}
	if err := (keelSteps{}).commit([]byte(`no`)); err == nil {
		t.Error("commit of nothing")
	}
}

// TestCodexEditsAndEnvRefuse checks two errors: a patched file in an event
// that is not an object cannot be turned into an edit, and a variable with an
// invalid name cannot be set.
func TestCodexEditsAndEnvRefuse(t *testing.T) {
	patch, _ := json.Marshal("*** Begin Patch\n*** Add File: a\n")
	event := codexEvent{Tool: "apply_patch", Input: patch}
	if _, err := codexEdits(event, []byte(`[1]`)); err == nil {
		t.Error("an edit of an array")
	}
	env := filepath.Join(t.TempDir(), "environment.json")
	os.WriteFile(env, []byte(`{"A=B":"x"}`), 0o644)
	if err := codexEnv(env); err == nil {
		t.Error("a variable named A=B was set")
	}
}

// TestKeelStepsWake runs keel's own wake on a record that belongs to the test,
// so that no real config, transcripts or musts are read.
func TestKeelStepsWake(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, "keel.config")
	os.WriteFile(config, nil, 0o644)
	os.MkdirAll(filepath.Join(root, "wake"), 0o755)
	for _, name := range []string{"HELLO.md", "HANDOFF.md"} {
		os.WriteFile(filepath.Join(root, "wake", name),
			[]byte("a test's "+name+"\n"), 0o644)
	}
	for name, value := range map[string]string{"KEEL_ROOT": root,
		"KEEL_WAKE": filepath.Join(root, "wake"), "KEEL_CONFIG": config,
		"KEEL_PROJECTS": root, "CODEX_HOME": root, "KEEL_SID": thread} {
		t.Setenv(name, value)
	}
	var out bytes.Buffer
	err := (keelSteps{}).wake([]byte(`{"source":"startup"}`), &out)
	if err != nil || !strings.Contains(out.String(), "a test's HELLO.md") {
		t.Fatalf("wake: %v\n%s", err, out.String())
	}
}

// TestCodexHookVerb checks that codex-hook --env sets the variables before the
// event is read, and that a bad env file or an extra argument exits with 1.
func TestCodexHookVerb(t *testing.T) {
	t.Setenv("CODEX_HOOK_TEST", "")
	env := filepath.Join(t.TempDir(), "environment.json")
	os.WriteFile(env, []byte(`{"CODEX_HOOK_TEST":"set"}`), 0o644)
	code, _, errs := drive(t, `{"hook_event_name":"Stop"}`, "codex-hook",
		"--env", env)
	if code != 0 || os.Getenv("CODEX_HOOK_TEST") != "set" {
		t.Errorf("--env: %d %q, %q", code, errs,
			os.Getenv("CODEX_HOOK_TEST"))
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	os.WriteFile(bad, []byte(`[1]`), 0o644)
	for _, args := range [][]string{{"codex-hook", "--env", bad},
		{"codex-hook", "--env", bad + ".missing"}, {"codex-hook", "x"}} {
		if code, _, errs := drive(t, `{}`, args...); code != 1 {
			t.Errorf("%v: %d %q", args, code, errs)
		}
	}
}
