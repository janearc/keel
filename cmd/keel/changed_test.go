package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// changedRig is a vorrh with the agent ann in it, whose home holds changes
// that were made before any call.
type changedRig struct {
	root, home string
	before     time.Time
}

// changedSetup adds ann and commits some files in the agent's home. It then
// writes a new file and changes a committed one, both dated an hour ago.
func changedSetup(t *testing.T) changedRig {
	t.Helper()
	root := homesVorrh(t)
	callsRepo(t, root)
	var out bytes.Buffer
	if err := addSession(&out, []string{"ann"}, callsNow); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "homes", "ann")
	for _, name := range []string{"kept.md", "gone.md", "theirs.md"} {
		os.WriteFile(filepath.Join(home, name), []byte("1"), 0o644)
	}
	callsGit(t, home, "add", "-A")
	callsGit(t, home, "commit", "-q", "-m", "kept")
	before := time.Now().Add(-time.Hour)
	for name, text := range map[string]string{"dropped.md": "hers",
		"theirs.md": "2"} {
		file := filepath.Join(home, name)
		os.WriteFile(file, []byte(text), 0o644)
		os.Chtimes(file, before, before)
	}
	return changedRig{root: root, home: home, before: before}
}

// committed returns the paths changed by the home's last commit.
func committed(t *testing.T, home string) string {
	t.Helper()
	return strings.Join(strings.Fields(callsGit(t, home, "show",
		"--name-only", "--format=", "HEAD")), " ")
}

// TestBashCommitsItsOwn checks that a Bash call commits what it wrote, made or
// removed while it ran, and leaves alone what was already changed.
func TestBashCommitsItsOwn(t *testing.T) {
	rig := changedSetup(t)
	pre := callsHook("PreToolUse", "Bash", `{"command":"x"}`, rig.home, "")
	if err := logHook(strings.NewReader(pre), time.Now()); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(rig.home, "made.md"), []byte("m"), 0o644)
	os.WriteFile(filepath.Join(rig.home, "kept.md"), []byte("k"), 0o644)
	os.Remove(filepath.Join(rig.home, "gone.md"))
	post := callsHook("PostToolUse", "Bash", `{"command":"x"}`, rig.home,
		"")
	if err := commitHook(strings.NewReader(post), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := committed(t, rig.home); got != "gone.md kept.md made.md" {
		t.Errorf("committed %q", got)
	}
	left := callsGit(t, rig.home, "status", "--porcelain")
	if !strings.Contains(left, "?? dropped.md") ||
		!strings.Contains(left, " M theirs.md") {
		t.Errorf("left:\n%s", left)
	}
}

// TestBashWithoutStart checks that a Bash call with no recorded start commits
// only changes to tracked files, never a new file.
func TestBashWithoutStart(t *testing.T) {
	rig := changedSetup(t)
	os.WriteFile(filepath.Join(rig.home, "made.md"), []byte("m"), 0o644)
	post := callsHook("PostToolUse", "Bash", `{"command":"x"}`, rig.home,
		"")
	if err := commitHook(strings.NewReader(post), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := committed(t, rig.home); got != "theirs.md" {
		t.Errorf("committed %q", got)
	}
}

// TestEditCommitsItsFile checks that an editing call commits the file it
// names, and nothing if that file is ignored or outside the home.
func TestEditCommitsItsFile(t *testing.T) {
	rig := changedSetup(t)
	note := filepath.Join(rig.home, "note.md")
	os.WriteFile(note, []byte("n"), 0o644)
	write := callsHook("PostToolUse", "Write", `{"file_path":"`+note+`"}`,
		rig.home, "")
	commitHook(strings.NewReader(write), time.Now())
	if got := committed(t, rig.home); got != "note.md" {
		t.Errorf("committed %q", got)
	}
	book := filepath.Join(rig.home, "a.ipynb")
	os.WriteFile(book, []byte("{}"), 0o644)
	edit := callsHook("PostToolUse", "NotebookEdit",
		`{"notebook_path":"`+book+`"}`, rig.home, "")
	commitHook(strings.NewReader(edit), time.Now())
	if got := committed(t, rig.home); got != "a.ipynb" {
		t.Errorf("notebook committed %q", got)
	}
	ignore := filepath.Join(rig.home, ".gitignore")
	raw, _ := os.ReadFile(ignore)
	os.WriteFile(ignore, append(raw, "/aside/\n"...), 0o644)
	callsGit(t, rig.home, "commit", "-q", "-am", "aside")
	count := callsCount(t, rig.home)
	aside := filepath.Join(rig.home, "aside", "s.md")
	os.MkdirAll(filepath.Dir(aside), 0o755)
	os.WriteFile(aside, []byte("s"), 0o644)
	for _, file := range []string{aside, "/elsewhere/x.md",
		"relative.md", rig.home} {
		call := callsHook("PostToolUse", "Edit",
			`{"file_path":"`+file+`"}`, rig.home, "")
		commitHook(strings.NewReader(call), time.Now())
	}
	if callsCount(t, rig.home) != count {
		t.Errorf("committed a file not the home's to keep")
	}
	missed := filepath.Join(homesAgent(t, "ann").Data(), "calls",
		"uncommitted.log")
	if raw, err := os.ReadFile(missed); err == nil {
		t.Errorf("tried to commit an ignored file: %q", raw)
	}
	os.WriteFile(note, []byte("read me"), 0o644)
	read := callsHook("PostToolUse", "Read", `{"file_path":"`+note+`"}`,
		rig.home, "")
	commitHook(strings.NewReader(read), time.Now())
	if callsCount(t, rig.home) != count {
		t.Error("a read was committed")
	}
}

// TestGitChangesCopy checks that with copy detection on in the git config, a
// staged copy is listed by its new path, and its source gets no entry.
func TestGitChangesCopy(t *testing.T) {
	repo := t.TempDir()
	callsRepo(t, repo)
	callsGit(t, repo, "config", "status.renames", "copies")
	body := strings.Repeat("a line that stays the same\n", 20)
	os.WriteFile(filepath.Join(repo, "a.md"), []byte(body), 0o644)
	callsGit(t, repo, "add", "-A")
	callsGit(t, repo, "commit", "-q", "-m", "a")
	os.WriteFile(filepath.Join(repo, "a.md"), []byte(body+"more\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "b.md"), []byte(body), 0o644)
	callsGit(t, repo, "add", "-A")
	status := callsGit(t, repo, "status", "--porcelain")
	if !strings.Contains(status, "C  a.md -> b.md") {
		t.Skipf("git made no copy entry:\n%s", status)
	}
	var got []string
	for _, one := range gitChanges(repo) {
		got = append(got, one.path)
	}
	if strings.Join(got, ",") != "a.md,b.md" {
		t.Errorf("%v", got)
	}
}

// TestGitChanges checks that git status is parsed entry by entry. A staged
// rename is listed by its new path, and the old path gets no entry.
func TestGitChanges(t *testing.T) {
	repo := t.TempDir()
	callsRepo(t, repo)
	os.WriteFile(filepath.Join(repo, "old.md"), []byte("o"), 0o644)
	callsGit(t, repo, "add", "-A")
	callsGit(t, repo, "commit", "-q", "-m", "o")
	callsGit(t, repo, "mv", "old.md", "new name.md")
	os.WriteFile(filepath.Join(repo, "fresh.md"), []byte("f"), 0o644)
	os.WriteFile(filepath.Join(repo, "f"), []byte("f"), 0o644)
	var got []string
	for _, one := range gitChanges(repo) {
		got = append(got, one.path+map[bool]string{true: "+",
			false: "-"}[one.tracked])
	}
	if strings.Join(got, ",") != "new name.md+,f-,fresh.md-" {
		t.Errorf("%v", got)
	}
	if gitChanges(t.TempDir()) != nil {
		t.Error("a directory that is not a repository has changes")
	}
}

// TestCallStart checks that a call's start time comes from its PreToolUse line
// in today's or yesterday's log. It is unknown if there is no call id, no
// matching line, or a time that does not parse.
func TestCallStart(t *testing.T) {
	changedSetup(t)
	agent := homesAgent(t, "ann")
	dir := filepath.Join(agent.Data(), "calls")
	os.MkdirAll(dir, 0o755)
	now := time.Date(2026, 10, 14, 0, 5, 0, 0, local())
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	os.WriteFile(filepath.Join(dir, yesterday+".jsonl"), []byte(
		`{"at":"2026-10-13T23:59:00Z","event":"PostToolUse",`+
			`"tool_use_id":"u1"}`+"\n"+
			`{"at":"2026-10-13T23:58:00Z","event":"PreToolUse",`+
			`"tool_use_id":"u1"}`+"\n"+
			`{"at":"x","event":"PreToolUse","tool_use_id":"u2"}`+
			"\n"+`{"at":"2026-10-13T23:00:00Z","event":"PreToolUse",`+
			`"tool_use_id":""}`+"\n"), 0o644)
	at, ok := callStart(agent, hookCall{UseID: "u1"}, now)
	if !ok || !at.Equal(time.Date(2026, 10, 13, 23, 58, 0, 0, time.UTC)) {
		t.Errorf("u1: %v %v", at, ok)
	}
	for _, id := range []string{"", "u2", "u3"} {
		if _, ok := callStart(agent, hookCall{UseID: id}, now); ok {
			t.Errorf("%q has a start", id)
		}
	}
}

// TestHookLeavesWhatTheAgentStaged checks that the hook commits only the file
// the call named. Anything the agent staged stays staged for its own commit.
func TestHookLeavesWhatTheAgentStaged(t *testing.T) {
	rig := changedSetup(t)
	callsGit(t, rig.home, "add", "dropped.md")
	note := filepath.Join(rig.home, "note.md")
	os.WriteFile(note, []byte("n"), 0o644)
	write := callsHook("PostToolUse", "Write", `{"file_path":"`+note+`"}`,
		rig.home, "")
	commitHook(strings.NewReader(write), time.Now())
	if got := committed(t, rig.home); got != "note.md" {
		t.Errorf("committed %q", got)
	}
	if staged := strings.TrimSpace(callsGit(t, rig.home, "diff",
		"--cached", "--name-only")); staged != "dropped.md" {
		t.Errorf("still staged: %q", staged)
	}
}
