package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/janearc/keel/homes"
)

// callsNow is a fixed time, used to name the log files.
var callsNow = time.Date(2026, 10, 12, 15, 0, 0, 0, time.UTC)

// callsDay is the day file that a call at callsNow is logged to.
const callsDay = "2026-10-12.jsonl"

// callsGit runs git in a repository and fails the test if git fails.
func callsGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, repo, err, out)
	}
	return string(out)
}

// callsRepo makes a git repository with an identity and one commit, isolated
// from any git configuration outside the temp directories.
func callsRepo(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", signerConfig(t))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.MkdirAll(dir, 0o755)
	callsGit(t, dir, "init", "-q")
	callsGit(t, dir, "config", "user.name", "owner")
	callsGit(t, dir, "config", "user.email", "owner")
	callsGit(t, dir, "config", "commit.gpgsign", "false")
	os.WriteFile(filepath.Join(dir, "seed"), []byte("seed"), 0o644)
	callsGit(t, dir, "add", "-A")
	callsGit(t, dir, "commit", "-q", "-m", "seed")
}

// callsCount returns the number of commits in a repository.
func callsCount(t *testing.T, repo string) string {
	t.Helper()
	return strings.TrimSpace(callsGit(t, repo, "rev-list", "--count",
		"HEAD"))
}

// callsHook builds a hook call in the harness's format.
func callsHook(event, tool, input, cwd, agent string) string {
	call := `{"session_id":"sess-1234567890","hook_event_name":"` + event +
		`","tool_name":"` + tool + `","tool_input":` + input +
		`,"tool_use_id":"use-1","cwd":"` + cwd + `"`
	if agent != "" {
		call += `,"agent_id":"` + agent + `"`
	}
	return call + `}`
}

// callsUmask sets the umask to zero for the test, so files and directories get
// exactly the modes requested.
func callsUmask(t *testing.T) {
	t.Helper()
	old := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(old) })
}

// TestCallsReadHook checks parsing a hook call, and the error for bad input.
func TestCallsReadHook(t *testing.T) {
	hook, err := readHook(strings.NewReader(callsHook("PreToolUse", "Bash",
		`{"command":"ls"}`, "/w", "sub")))
	if err != nil || hook.Tool != "Bash" || hook.Agent != "sub" ||
		hook.Session != "sess-1234567890" || hook.UseID != "use-1" {
		t.Errorf("hook: %+v %v", hook, err)
	}
	_, err = readHook(strings.NewReader("not json"))
	if err == nil || !strings.Contains(err.Error(), "no hook call on stdin") {
		t.Errorf("not json: %v", err)
	}
}

// TestCallsLogHookRefusals checks that the log hook refuses a call it cannot
// log and writes nothing.
func TestCallsLogHookRefusals(t *testing.T) {
	root := homesVorrh(t)
	if err := logHook(strings.NewReader("{"), callsNow); err == nil {
		t.Error("a half call is an error")
	}
	if _, err := os.Stat(filepath.Join(root, "data")); err == nil {
		t.Error("a refused call was logged")
	}
	homesNoVorrh(t)
	call := callsHook("PreToolUse", "Bash", `{}`, "/w", "")
	if err := logHook(strings.NewReader(call), callsNow); err == nil ||
		!strings.Contains(err.Error(), "no vorrh") {
		t.Errorf("no vorrh: %v", err)
	}
}

// TestCallsLogHookLines checks that each call adds one line, with the agent id
// if there is one, the input before the call and the size and outcome after
// it, and that files and directories get the right modes.
func TestCallsLogHookLines(t *testing.T) {
	root := homesVorrh(t)
	callsUmask(t)
	dir := filepath.Join(root, "data", "calls", "sess-123")
	pre := callsHook("PreToolUse", "Bash", `{"command":"ls"}`, "/w", "sub")
	if err := logHook(strings.NewReader(pre), callsNow); err != nil {
		t.Fatal(err)
	}
	solo := callsHook("PreToolUse", "Bash", `bare words`, "/w", "")
	solo = strings.Replace(solo, `"tool_input":bare words`,
		`"tool_input":"bare words"`, 1)
	if err := logHook(strings.NewReader(solo), callsNow); err != nil {
		t.Fatal(err)
	}
	post := strings.Replace(callsHook("PostToolUse", "Bash", `{}`, "/w",
		""), `"cwd"`, `"tool_response":{"is_error":true},"cwd"`, 1)
	if err := logHook(strings.NewReader(post), callsNow); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, callsDay))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("lines:\n%s", raw)
	}
	if !strings.Contains(lines[0], `"agent_id":"sub"`) ||
		!strings.Contains(lines[0], `"input":{"command":"ls"}`) {
		t.Errorf("first:\n%s", lines[0])
	}
	if strings.Contains(lines[1], "agent_id") ||
		!strings.Contains(lines[1], `"input":"bare words"`) {
		t.Errorf("second:\n%s", lines[1])
	}
	if strings.Contains(lines[2], "agent_id") ||
		!strings.Contains(lines[2], `"ok":false`) ||
		!strings.Contains(lines[2], `"response_bytes":`) {
		t.Errorf("third:\n%s", lines[2])
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("directory mode: %v %v", info, err)
	}
	info, err = os.Stat(filepath.Join(dir, callsDay))
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("file mode: %v %v", info, err)
	}
}

// TestCallsLogHookCannotWrite checks that a failed write is an error.
func TestCallsLogHookCannotWrite(t *testing.T) {
	root := homesVorrh(t)
	call := callsHook("PreToolUse", "Bash", `{}`, "/w", "")
	data := filepath.Join(root, "data")
	os.WriteFile(data, []byte("a file"), 0o644)
	if err := logHook(strings.NewReader(call), callsNow); err == nil {
		t.Error("a data path that is a file is an error")
	}
	os.Remove(data)
	day := filepath.Join(data, "calls", "sess-123", callsDay)
	os.MkdirAll(day, 0o755)
	if err := logHook(strings.NewReader(call), callsNow); err == nil {
		t.Error("a day file that is a directory is an error")
	}
}

// TestCallsSubjectLength checks that a commit subject, the tool and what it
// touched, is cut only past sixty characters.
func TestCallsSubjectLength(t *testing.T) {
	for _, scenario := range []struct {
		length int
		cut    bool
	}{{59, false}, {60, false}, {61, true}, {90, true}} {
		path := "/elsewhere/" + strings.Repeat("p", scenario.length-len("/elsewhere/"))
		hook := hookCall{Tool: "Edit", Input: []byte(`{"file_path":"` + path +
			`"}`)}
		want := "Edit " + path
		if scenario.cut {
			want = "Edit " + path[:57] + "..."
		}
		if got := subjectOf(hook, "/v/homes/x"); got != want {
			t.Errorf("%d characters: %q, want %q", scenario.length, got, want)
		}
	}
}

// TestCallsCommitHookQuiet checks that a hook call that cannot be parsed is an
// error, and that a tool that does not write, or a call from outside every
// home, commits nothing and reports nothing.
func TestCallsCommitHookQuiet(t *testing.T) {
	root := homesVorrh(t)
	callsRepo(t, root)
	var out bytes.Buffer
	if err := addSession(&out, []string{"ann"}, callsNow); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "homes", "ann")
	os.WriteFile(filepath.Join(home, "new.md"), []byte("x"), 0o644)
	before := callsCount(t, home)
	if err := commitHook(strings.NewReader("{"), callsNow); err == nil {
		t.Error("a half call is an error")
	}
	read := callsHook("PostToolUse", "Read", `{"file_path":"x"}`, home, "")
	if err := commitHook(strings.NewReader(read), callsNow); err != nil {
		t.Error(err)
	}
	if callsCount(t, home) != before {
		t.Error("a read was committed")
	}
	// A writing call from outside every home, run from a repository that has
	// uncommitted changes.
	elsewhere := t.TempDir()
	callsRepo(t, elsewhere)
	os.WriteFile(filepath.Join(elsewhere, "pending"), []byte("x"), 0o644)
	t.Chdir(elsewhere)
	write := callsHook("PostToolUse", "Write", `{"file_path":"x"}`, "/w", "")
	if err := commitHook(strings.NewReader(write), callsNow); err != nil {
		t.Error(err)
	}
	if callsCount(t, elsewhere) != "1" {
		t.Error("a call from outside every home made a commit")
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "calls")); err == nil {
		t.Error("a call from outside every home left a note")
	}
	if callsCount(t, home) != before {
		t.Error("a call from outside every home committed in a home")
	}
}

// TestCallsCommitHookNoVorrh checks that a writing call with no vorrh is an
// error.
func TestCallsCommitHookNoVorrh(t *testing.T) {
	homesNoVorrh(t)
	write := callsHook("PostToolUse", "Write", `{"file_path":"x"}`, "/w", "")
	if err := commitHook(strings.NewReader(write), callsNow); err == nil ||
		!strings.Contains(err.Error(), "no vorrh") {
		t.Errorf("no vorrh: %v", err)
	}
}

// callsFailingHook makes every commit in a repository fail.
func callsFailingHook(t *testing.T, repo string) {
	t.Helper()
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	script := "#!/bin/sh\necho refused >&2\nexit 1\n"
	if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TestCallsCommitHookNotesMisses checks that a failed commit, in the home or
// the vorrh, is logged in the record and the hook still returns nil.
func TestCallsCommitHookNotesMisses(t *testing.T) {
	root := homesVorrh(t)
	callsRepo(t, root)
	var out bytes.Buffer
	if err := addSession(&out, []string{"ann"}, callsNow); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "homes", "ann")
	data := filepath.Join(root, "data", "ann")
	callsFailingHook(t, home)
	callsFailingHook(t, root)
	os.WriteFile(filepath.Join(home, "new.md"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(data, "themes", "t.md"), []byte("t"), 0o644)
	write := callsHook("PostToolUse", "Write",
		`{"file_path":"`+home+`/new.md"}`, home, "")
	if err := commitHook(strings.NewReader(write), callsNow); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(data, "calls", "uncommitted.log"))
	if err != nil {
		t.Fatal(err)
	}
	log := string(raw)
	if !strings.Contains(log, "2026-10-12T15:00:00Z  home: ") ||
		!strings.Contains(log, "2026-10-12T15:00:00Z  vorrh: ") {
		t.Errorf("misses:\n%s", log)
	}
}

// TestCallsCommitIn checks that commitIn ignores a directory that is not a
// repository, stages only the paths it is given, reports a failure to stage
// and never makes an empty commit.
func TestCallsCommitIn(t *testing.T) {
	plain := t.TempDir()
	if err := commitIn(plain, nil, "s", "b", ""); err != nil {
		t.Errorf("not a repository: %v", err)
	}
	repo := filepath.Join(t.TempDir(), "r")
	callsRepo(t, repo)
	if err := commitIn(repo, nil, "s", "b", ""); err != nil ||
		callsCount(t, repo) != "1" {
		t.Errorf("nothing to commit: %v %s", err, callsCount(t, repo))
	}
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(repo, "b.txt"), []byte("b"), 0o644)
	err := commitIn(repo, []string{"a.txt"}, "just a", "body", "ann <ann>")
	if err != nil || callsCount(t, repo) != "2" {
		t.Fatalf("one path: %v", err)
	}
	if !strings.HasPrefix(gitLog(t, repo), "ann\njust a\nbody") {
		t.Errorf("commit:\n%s", gitLog(t, repo))
	}
	if !strings.Contains(callsGit(t, repo, "status", "--porcelain"),
		"?? b.txt") {
		t.Error("a path that was not given was staged")
	}
	if err := commitIn(repo, nil, "the rest", "body", ""); err != nil ||
		callsCount(t, repo) != "3" {
		t.Errorf("all paths: %v", err)
	}
	if callsGit(t, repo, "status", "--porcelain") != "" {
		t.Error("the rest was not committed")
	}
	if err := commitIn(repo, []string{"nowhere"}, "s", "b", ""); err == nil {
		t.Error("a path that matches nothing is an error")
	}
}

// callsFakeGit puts a fake git on the PATH that logs each run and fails with
// an index lock error the first failures times.
func callsFakeGit(t *testing.T, failures int) string {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "calls.log")
	count := filepath.Join(bin, "count")
	script := "#!/bin/sh\necho x >> '" + log + "'\n" +
		"n=0\nif [ -f '" + count + "' ]; then read n < '" + count + "'; fi\n" +
		"n=$((n+1))\necho $n > '" + count + "'\n" +
		"if [ $n -le " + itoa(failures) + " ]; then\n" +
		"  echo \"fatal: Unable to create '.git/index.lock': " +
		"File exists.\" >&2\n  exit 128\nfi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script),
		0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return log
}

// itoa formats a small count.
func itoa(number int) string { return strconv.Itoa(number) }

// callsTries returns how many times the fake git ran.
func callsTries(t *testing.T, log string) int {
	t.Helper()
	raw, err := os.ReadFile(log)
	if err != nil {
		return 0
	}
	return strings.Count(string(raw), "x")
}

// TestCallsRetry checks that a lock that stays is tried five times, and that a
// lock that clears is waited out.
func TestCallsRetry(t *testing.T) {
	log := callsFakeGit(t, 100)
	start := time.Now()
	err := retry(t.TempDir(), "add", ".")
	if err == nil || callsTries(t, log) != 5 {
		t.Errorf("a lock that stays: %v after %d tries", err,
			callsTries(t, log))
	}
	if took := time.Since(start); took < 900*time.Millisecond {
		t.Errorf("five waits of 200 ms took %v", took)
	}
	log = callsFakeGit(t, 2)
	start = time.Now()
	if err := retry(t.TempDir(), "add", "."); err != nil ||
		callsTries(t, log) != 3 {
		t.Errorf("a lock that goes: %v after %d tries", err,
			callsTries(t, log))
	}
	if took := time.Since(start); took < 380*time.Millisecond {
		t.Errorf("two waits of 200 ms took %v", took)
	}
}

// TestCallsRetryOtherFailure checks that a failure other than a lock is not
// retried.
func TestCallsRetryOtherFailure(t *testing.T) {
	bin := t.TempDir()
	log := filepath.Join(bin, "calls.log")
	script := "#!/bin/sh\necho x >> '" + log + "'\n" +
		"echo 'fatal: something else' >&2\nexit 1\n"
	os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755)
	t.Setenv("PATH", bin)
	if err := retry(t.TempDir(), "add", "."); err == nil ||
		callsTries(t, log) != 1 {
		t.Errorf("one failure, one try: %v after %d", err,
			callsTries(t, log))
	}
}

// TestCallsNoteMiss checks that a miss is a timestamped line in the agent's
// calls directory, with the same modes as the rest of the record.
func TestCallsNoteMiss(t *testing.T) {
	callsUmask(t)
	theVorrh, err := homes.Open(tempVorrh(t))
	if err != nil {
		t.Fatal(err)
	}
	agent, _, err := theVorrh.AddSession("ann", "", keelDoc, callsNow, false)
	if err != nil {
		t.Fatal(err)
	}
	noteMiss(agent, callsNow, "home: refused")
	noteMiss(agent, callsNow, "vorrh: refused")
	file := filepath.Join(agent.Data(), "calls", "uncommitted.log")
	raw, err := os.ReadFile(file)
	want := "2026-10-12T15:00:00Z  home: refused\n" +
		"2026-10-12T15:00:00Z  vorrh: refused\n"
	if err != nil || string(raw) != want {
		t.Errorf("note: %v %q", err, raw)
	}
	info, _ := os.Stat(filepath.Dir(file))
	if info == nil || info.Mode().Perm() != 0o755 {
		t.Errorf("directory mode: %v", info)
	}
	info, _ = os.Stat(file)
	if info == nil || info.Mode().Perm() != 0o644 {
		t.Errorf("file mode: %v", info)
	}
}

// TestCallsCommitInTooMany checks that a list of paths over the limit is
// refused in a few words, with nothing staged, and that a list at the limit
// still commits.
func TestCallsCommitInTooMany(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "r")
	callsRepo(t, repo)
	os.WriteFile(filepath.Join(repo, "a"), []byte("a"), 0o644)
	over := []string{"a", strings.Repeat("b", maxPathBytes-18)}
	err := commitIn(repo, over, "s", "b", "")
	if err == nil || !strings.HasPrefix(err.Error(), "2 changed files ") ||
		len(err.Error()) > 200 {
		t.Errorf("over the limit: %.300v", err)
	}
	if callsCount(t, repo) != "1" || homes.Git(repo, "diff", "--cached",
		"--quiet") != nil {
		t.Error("a refused list leaves nothing staged or committed")
	}
	// Two spellings of one path, repeated until they fill the limit exactly.
	at := []string{"././a"}
	for pathBytes(at) < maxPathBytes {
		at = append(at, "a")
	}
	if pathBytes(at) != maxPathBytes {
		t.Fatalf("the list is %d bytes", pathBytes(at))
	}
	if err := commitIn(repo, at, "s", "b", ""); err != nil ||
		callsCount(t, repo) != "2" {
		t.Errorf("at the limit: %.300v", err)
	}
}

// TestCallsNoteMissShortens checks that a long failure is cut in the middle, so
// that the log cannot grow by megabytes a line, and that one at the limit is
// kept whole.
func TestCallsNoteMissShortens(t *testing.T) {
	theVorrh, err := homes.Open(tempVorrh(t))
	if err != nil {
		t.Fatal(err)
	}
	agent, _, err := theVorrh.AddSession("ann", "", keelDoc, callsNow, false)
	if err != nil {
		t.Fatal(err)
	}
	whole := strings.Repeat("w", maxMiss)
	noteMiss(agent, callsNow, whole)
	noteMiss(agent, callsNow, "git add"+strings.Repeat("é", 1<<20)+"too long")
	raw, _ := os.ReadFile(filepath.Join(agent.Data(), "calls",
		"uncommitted.log"))
	lines := strings.Split(string(raw), "\n")
	if len(lines) != 3 || !strings.HasSuffix(lines[0], "  "+whole) {
		t.Fatalf("%d lines; the first must be whole", len(lines))
	}
	cut := lines[1]
	if len(cut) > maxMiss+100 || !utf8.ValidString(cut) ||
		!strings.Contains(cut, "  git add") ||
		!strings.Contains(cut, " bytes left out] ") ||
		!strings.HasSuffix(cut, "too long") {
		t.Errorf("cut to %d bytes: %.80q", len(cut), cut)
	}
}
