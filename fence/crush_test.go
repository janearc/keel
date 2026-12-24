package fence

import "testing"

// crushCases has a call for each of Crush's tools that can change a file,
// under Crush's lower-case names, plus near misses. As in the other cases,
// home is /srv/owner and the root is ~/.config.
var crushCases = []struct {
	name  string
	tool  string
	input any
	cwd   string
	hit   bool
}{
	{"bash names the root", "bash", bash("echo x >> ~/.config/x"),
		"/tmp", true},
	{"bash cds home, then writes relative", "bash",
		bash("cd ~ && echo x > .config/x"), "/tmp", true},
	{"bash runs inside the root", "bash", bash("ls"),
		"/srv/owner/.config", true},
	{"bash runs an allowed command", "bash", bash("keel touched"),
		"/srv/owner/.config", false},
	{"edit", "edit", map[string]any{"file_path": "~/.config/x",
		"old_string": "a", "new_string": "b"}, "/tmp", true},
	{"an edit whose text names the root", "edit", map[string]any{
		"file_path": "/tmp/ok", "old_string": "a",
		"new_string": "see ~/.config/x"}, "/tmp", false},
	{"multiedit", "multiedit", map[string]any{
		"file_path": "/srv/owner/.config/x",
		"edits":     []any{toolEdit}}, "/tmp", true},
	{"write by a relative path", "write", map[string]any{
		"file_path": ".config/x", "content": "y"}, "/srv/owner", true},
	{"download", "download", map[string]any{
		"url": "https://example.com/x", "file_path": "~/.config/x"},
		"/tmp", true},
	{"a download's url is not where it writes", "download",
		map[string]any{"url": "https://example.com/.config/x",
			"file_path": "/tmp/x"}, "/srv/owner", false},
	{"lsp_replace_symbol", "lsp_replace_symbol", map[string]any{
		"symbol": "a", "file_path": "~/.config/x.go",
		"replacement": "b"}, "/tmp", true},
	{"view is a read, and reads are not the fence's", "view",
		map[string]any{"file_path": "~/.config/x"}, "/tmp", false},
}

// TestDecideCrushTools checks that fence judges Crush's calls like Claude
// Code's: a shell command by its text and working directory, and a file tool by
// the path it writes.
func TestDecideCrushTools(test *testing.T) {
	rs := rules(test)
	for _, each := range crushCases {
		hit, ok := Decide(each.tool, each.input, each.cwd, home, rs)
		if ok != each.hit {
			test.Errorf("%s: hit %v, want %v (%+v)", each.name, ok,
				each.hit, hit)
		}
	}
}

// rename is a Crush lsp_rename of symbol a to b that searches path, or the
// working directory if path is "".
func rename(path string) map[string]any {
	call := map[string]any{"symbol": "a", "new_name": "b"}
	if path != "" {
		call["path"] = path
	}
	return call
}

// renameCases varies where lsp_rename searches, and therefore writes: its
// path, or else the working directory. Home is /srv/owner and the root is
// ~/.config. A search inside a root or containing one is refused.
var renameCases = []struct {
	name, path, cwd string
	hit             bool
}{
	{"from inside the root", "", "/srv/owner/.config/game", true},
	{"from home, which holds the root", "", "/srv/owner", true},
	{"from elsewhere", "", "/tmp", false},
	{"a path naming the root", "~/.config/x", "/tmp", true},
	{"a path spelled through HOME", "$HOME/.config", "/tmp", true},
	{"home as ~", "~", "/tmp", true},
	{"home as $HOME", "$HOME", "/tmp", true},
	{"home as ~user", "~owner", "/tmp", true},
	{"a ~user path that holds the root", "~owner/", "/tmp", true},
	{"the top of the disk", "/", "/tmp", true},
	{"dot, from home", ".", "/srv/owner", true},
	{"a relative path into the root", "game", "/srv/owner/.config", true},
	{"a sibling of the root", "/srv/owner/mesh", "/tmp", false},
	{"a name that only begins like the root", "/srv/owner/.configs",
		"/tmp", false},
	{"no path and no working directory", "", "", false},
	{"a relative path and no working directory", "game", "", false},
}

// TestDecideRename checks that lsp_rename, which names no file, is judged by
// the directory it searches.
func TestDecideRename(test *testing.T) {
	rs := rules(test)
	for _, each := range renameCases {
		hit, ok := Decide("lsp_rename", rename(each.path), each.cwd,
			home, rs)
		if ok != each.hit {
			test.Errorf("%s: hit %v, want %v (%+v)", each.name, ok,
				each.hit, hit)
		}
	}
}

// TestSetsEitherSession checks that a shell command under either harness may
// not set Crush's session id variable or Claude Code's, and that a tool that is
// not a shell sets neither.
func TestSetsEitherSession(test *testing.T) {
	for _, call := range []struct {
		tool, command string
		sets          bool
	}{
		{"bash", "CRUSH_SESSION_ID=x ls", true},
		{"bash", "export CLAUDE_CODE_SESSION_ID=x", true},
		{"Bash", "env CRUSH_SESSION_ID=x keel log", true},
		{"bash", "echo ${CRUSH_SESSION_ID:=x}", true},
		{"bash", "echo $CRUSH_SESSION_ID", false},
		{"bash", "MY_CRUSH_SESSION_ID=x ls", false},
		{"edit", "CRUSH_SESSION_ID=x", false},
	} {
		input := map[string]any{"command": call.command}
		if SetsSession(call.tool, input) != call.sets {
			test.Errorf("%s %q: want %v", call.tool, call.command,
				call.sets)
		}
	}
}
