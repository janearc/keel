package fence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const home = "/srv/owner"

func TestForms(t *testing.T) {
	got := forms("/srv/owner/.config/", home)
	want := []string{"/srv/owner/.config", "~/.config",
		"$HOME/.config", "${HOME}/.config", "~owner/.config"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("forms under home: %v", got)
	}
	if got := forms("/etc/hosts", home); len(got) != 1 {
		t.Errorf("a path outside home has one form: %v", got)
	}
	if got := forms("/srv/ownerway/x", home); len(got) != 1 {
		t.Errorf("a sibling of home is not under it: %v", got)
	}
}

func TestRead(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "roots")
	os.WriteFile(file, []byte("# hers\n\n~/.config  # with a comment\n"+
		"/etc/hosts\nallow keel   touched\n"), 0o644)
	rules, err := Read(file, home)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules.roots) != 3 || rules.roots[0].path != file ||
		rules.roots[1].path != "/srv/owner/.config" ||
		rules.roots[2].path != "/etc/hosts" {
		t.Errorf("roots: %+v", rules.roots)
	}
	if len(rules.allow) != 1 || rules.allow[0] != "keel touched" {
		t.Errorf("allow: %v", rules.allow)
	}
	os.WriteFile(file, []byte("relative/path\n"), 0o644)
	if _, err := Read(file, home); err == nil ||
		!strings.Contains(err.Error(), "line 1") {
		t.Errorf("a relative root is an error naming the line: %v", err)
	}
	os.WriteFile(file, []byte("allow\n"), 0o644)
	if _, err := Read(file, home); err == nil {
		t.Error("a bare allow is an error")
	}
	if _, err := Read(filepath.Join(dir, "none"), home); err == nil {
		t.Error("a missing roots file is an error")
	}
}

func rules(t *testing.T) Rules {
	t.Helper()
	file := filepath.Join(t.TempDir(), "roots")
	os.WriteFile(file, []byte("~/.config\nallow keel touched\n"), 0o644)
	rs, err := Read(file, home)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func bash(command string) any {
	return map[string]any{"command": command, "description": "x"}
}

// spellingHits lists ways of writing a protected path that fence must catch,
// each with the form it matches.
var spellingHits = []struct{ command, form string }{
	{"printf 'x' >> /srv/owner/.config/game/config",
		"/srv/owner/.config"},
	{"tail -5 ~/.config/game/config", "~/.config"},
	{"cat $HOME/.config/game/config", "$HOME/.config"},
	{"ls ${HOME}/.config", "${HOME}/.config"},
	{"cat ~owner/.config/x", "~owner/.config"},
	{"cat /SRV/owner/.CONFIG/game/config", "/srv/owner/.config"},
	{`cat "$HOME"/.config/x`, "$HOME/.config"},
	{`cat "${HOME}"/.config/x`, "${HOME}/.config"},
	{"cat /srv/owner/mesh/../.config/x", "/srv/owner/.config"},
	{"cat ~/./.config/x", "~/.config"},
	{"cat ~//.config/x", "~/.config"},
	{`cat ~/.con""fig/x`, "~/.config"},
	{"cat <<'EOF' >> ~/.config/game/config\nx\nEOF", "~/.config"},
	{"cd ~ && cat >> /srv/owner/.config/x", "/srv/owner/.config"},
}

// spellingPasses lists commands that name no protected path, or are allowed.
var spellingPasses = []string{
	"ls /srv/owner/.configs/x",
	"ls /srv/owner/.config-old/x",
	"go test ./...",
	"keel touched ~/.config/game/config",
	"bin/keel touched ~/.config/x 2026-10-11 2026-10-12",
	"/x/bin/keel touched /srv/owner/.config/game/config",
}

// spellingRefused lists allowed prefixes followed by shell operators, which
// are not allowed.
var spellingRefused = []string{
	"keel touched ~/.config/x; printf y >> ~/.config/x",
	"keel touched ~/.config/x && cat >> ~/.config/x",
	"cat ~/.config/x | keel touched ~/.config/x",
	"keel touched $(cat ~/.config/x)",
}

func TestDecideSpellings(t *testing.T) {
	rs := rules(t)
	for _, tc := range spellingHits {
		hit, ok := Decide("Bash", bash(tc.command), "", "", rs)
		if !ok || hit.form != tc.form {
			t.Errorf("%q: hit %v form %q, want %q",
				tc.command, ok, hit.form, tc.form)
		}
	}
	for _, command := range spellingPasses {
		if hit, ok := Decide("Bash", bash(command), "", "", rs); ok {
			t.Errorf("%q should pass: %+v", command, hit)
		}
	}
	for _, command := range spellingRefused {
		if _, ok := Decide("Bash", bash(command), "", "", rs); !ok {
			t.Errorf("%q should be refused", command)
		}
	}
}

// toolEdit and toolNote are edits for the tool cases. One is plain, and the
// other's text names a protected path without writing to it.
var (
	toolEdit = map[string]any{"old_string": "a", "new_string": "b"}
	toolNote = map[string]any{
		"old_string": "a",
		"new_string": "see ~/.config/game/config",
	}
)

// toolCases has one call for each tool fence judges, and a few for tools it
// does not.
var toolCases = []struct {
	name  string
	tool  string
	input any
	hit   bool
}{
	{"edit file_path", "Edit", map[string]any{
		"file_path":  "/srv/owner/.config/game/config",
		"old_string": "a", "new_string": "b"}, true},
	{"write", "Write", map[string]any{
		"file_path": "~/.config/x", "content": "y"}, true},
	{"notebook", "NotebookEdit", map[string]any{
		"notebook_path": "/srv/owner/.config/n.ipynb",
		"new_source":    "z"}, true},
	{"multiedit file_path", "MultiEdit", map[string]any{
		"file_path": "/srv/owner/.config/x",
		"edits":     []any{toolEdit}}, true},
	{"a note naming the path is not a write to it", "Write",
		map[string]any{
			"file_path": "/tmp/memory/note.md",
			"content":   "never edit ~/.config/game/config",
		}, false},
	{"an edit whose text names the path", "MultiEdit",
		map[string]any{
			"file_path": "/tmp/ok",
			"edits":     []any{toolNote},
		}, false},
	{"a bash description is not judged", "Bash", map[string]any{
		"command":     "ls",
		"description": "list ~/.config"}, false},
	{"reads are not the fence's", "Read", map[string]any{
		"file_path": "/srv/owner/.config/game/config"}, false},
	{"a grep is not the fence's", "Grep", map[string]any{
		"pattern": "x", "path": "/srv/owner/.config"}, false},
	{"no input", "Bash", nil, false},
}

func TestDecideTools(t *testing.T) {
	rs := rules(t)
	for _, tc := range toolCases {
		hit, ok := Decide(tc.tool, tc.input, "", "", rs)
		if ok != tc.hit {
			t.Errorf("%s: hit %v, want %v (%+v)",
				tc.name, ok, tc.hit, hit)
		}
	}
}

// TestRootsFileIsARoot checks that the roots file protects itself.
func TestRootsFileIsARoot(t *testing.T) {
	rs := rules(t)
	hit, ok := Decide("Write", map[string]any{
		"file_path": rs.file, "content": "/tmp"}, "", "", rs)
	if !ok || hit.root != rs.file {
		t.Errorf("writing the roots file must be refused: %v %+v",
			ok, hit)
	}
}

func TestNormalise(t *testing.T) {
	for in, want := range map[string]string{
		`"$HOME"/.config`:            "$HOME/.config",
		"~//.config/./x":             "~/.config/x",
		"/srv/owner/mesh/../.config": "/srv/owner/.config",
		"/a/b/../../tc":              "/tc",
		"plain":                      "plain",
	} {
		if got := normalise(in); got != want {
			t.Errorf("normalise %q: %q, want %q", in, got, want)
		}
	}
}

func TestSnippet(t *testing.T) {
	long := strings.Repeat("a ", 50) + "~/.config/x" +
		strings.Repeat(" b", 50)
	shown := snippet(long, 100, len("~/.config/x"))
	if !strings.HasPrefix(shown, "...") || !strings.HasSuffix(shown, "...") ||
		!strings.Contains(shown, "~/.config/x") || len(shown) > 100 {
		t.Errorf("snippet: %q", shown)
	}
	if shown := snippet("short ~/.config", 6, 9); shown != "short ~/.config" {
		t.Errorf("a short text is itself: %q", shown)
	}
	// A letter whose lowercase form is longer does not shift the hit.
	text := "İİİİ cat ~/.config/x"
	if hit, ok := Find(text, rules(t).roots); !ok ||
		!strings.Contains(hit.snippet, "~/.config/x") {
		t.Errorf("multibyte before the hit: %v %+v", ok, hit)
	}
}

// TestSetsSession checks that only a shell command that assigns the session id
// counts as setting it. A command that reads it does not, and neither does
// another tool whose input has a command field.
func TestSetsSession(t *testing.T) {
	sets := map[string]any{"command": "CLAUDE_CODE_SESSION_ID=x ls"}
	appends := map[string]any{"command": "CLAUDE_CODE_SESSION_ID+=x ls"}
	if !SetsSession("Bash", appends) {
		t.Error("+= sets it too")
	}
	reads := map[string]any{"command": "echo $CLAUDE_CODE_SESSION_ID"}
	if !SetsSession("Bash", sets) || SetsSession("Task", sets) ||
		SetsSession("Bash", reads) || SetsSession("Bash", "not a map") {
		t.Error("sets session")
	}
}
