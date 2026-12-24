package fence

import (
	"strings"
	"testing"
)

// relativeCases lists ways a call writes to a root through a relative path,
// plus near misses that do not reach it. home is /srv/owner and the root is
// ~/.config.
var relativeCases = []struct {
	name  string
	tool  string
	input any
	cwd   string
	hit   bool
}{
	{"cd home, then relative", "Bash",
		bash("cd ~ && echo x > .config/x"), "/tmp", true},
	{"cd home by path, then relative", "Bash",
		bash("cd /srv/owner; echo x > .config/x"), "/tmp", true},
	{"cd home by variable, quoted", "Bash",
		bash(`cd "$HOME" && echo x > .config/x`), "/tmp", true},
	{"cd home by ~user", "Bash",
		bash("cd ~owner && echo x > .config/x"), "/tmp", true},
	{"a bare cd is home", "Bash", bash("cd; echo x > .config/x"),
		"/tmp", true},
	{"cd up into home", "Bash", bash("cd .. && echo x > .config/x"),
		"/srv/owner/mesh", true},
	{"from home, relative", "Bash", bash("echo x > .config/x"),
		"/srv/owner", true},
	{"from home, dot slash", "Bash", bash("echo x > ./.config/x"),
		"/srv/owner", true},
	{"from below home, climbing", "Bash", bash("echo x > ../.config/x"),
		"/srv/owner/mesh", true},
	{"a write by relative path", "Write",
		map[string]any{"file_path": ".config/x", "content": "y"},
		"/srv/owner", true},
	{"working inside the root", "Bash", bash("ls"),
		"/srv/owner/.config/game", true},
	{"a file inside the root by a bare name", "Write",
		map[string]any{"file_path": "x", "content": "y"},
		"/srv/owner/.config", true},
	{"another directory's .config", "Bash",
		bash("echo x > foo/.config/x"), "/srv/owner", false},
	{"a longer name", "Bash", bash("ls .configs"), "/srv/owner", false},
	{"relative from elsewhere", "Bash",
		bash("cd /tmp && echo x > .config/x"), "/tmp", false},
	{"cd somewhere else first", "Bash",
		bash("echo x > .config/x"), "/tmp", false},
	{"a write elsewhere by relative path", "Write",
		map[string]any{"file_path": ".config/x", "content": "y"},
		"/tmp", false},
	{"cd - is not known", "Bash", bash("cd - && echo x > .config/x"),
		"/tmp", false},
	{"no working directory given", "Bash", bash("echo x > .config/x"),
		"", false},
	{"no working directory, but a cd home", "Bash",
		bash("cd ~ && echo x > .config/x"), "", true},
	{"dot slash, then climbing", "Bash",
		bash("echo x > ./../.config/x"), "/srv/owner/mesh", true},
	{"a command that is the path", "Bash", bash("./.config/x"),
		"/srv/owner", true},
	{"the whole command is the root", "Bash", bash(".config"),
		"/srv/owner", true},
	{"after a redirect with no space", "Bash", bash("echo x>.config/y"),
		"/srv/owner", true},
	{"an absolute path elsewhere from inside the root", "Write",
		map[string]any{"file_path": "/tmp/x", "content": "y"},
		"/srv/owner/.config", false},
	{"an absolute path at the top of the disk", "Write",
		map[string]any{"file_path": "/.config/x", "content": "y"},
		"/srv/owner", false},
	{"an empty path", "Write",
		map[string]any{"file_path": "", "content": "y"},
		"/srv/owner", false},
	{"a cd in a file tool's path is not followed", "Write",
		map[string]any{"file_path": "cd ~ ; .config/x", "content": "y"},
		"/tmp", false},
	{"cd - is not taken for a directory", "Bash",
		bash("cd - && echo x > ../.config/x"), "/srv/owner", false},
	{"two cds up, one after the other", "Bash",
		bash("cd ..; cd ..; echo x > .config/x"), "/srv/owner/mesh/work",
		true},
	{"a cd in a subshell, then a cd up", "Bash",
		bash("(cd /tmp); cd .. && echo x > .config/x"), "/srv/owner/mesh",
		true},
	{"cd with an option", "Bash", bash("cd -P ~ && echo x > .config/x"),
		"/tmp", true},
	{"a bare cd with an option is home", "Bash",
		bash("cd -L; echo x > .config/x"), "/tmp", true},
	{"pushd", "Bash", bash("pushd ~ && echo x > .config/x"), "/tmp", true},
	{"a bare pushd goes nowhere known", "Bash",
		bash("pushd && echo x > .config/x"), "/tmp", false},
	{"a dot in an absolute name from inside the root", "Write",
		map[string]any{"file_path": "/tmp/a ./b", "content": "y"},
		"/srv/owner/.config", false},
}

// TestDecideRelative checks that a relative path is judged from the call's
// working directory and from every directory a shell command changes into.
func TestDecideRelative(t *testing.T) {
	rs := rules(t)
	for _, tc := range relativeCases {
		hit, ok := Decide(tc.tool, tc.input, tc.cwd, home, rs)
		if ok != tc.hit {
			t.Errorf("%s: hit %v, want %v (%+v)", tc.name, ok, tc.hit,
				hit)
		}
		if ok && hit.root != "/srv/owner/.config" {
			t.Errorf("%s: root %q", tc.name, hit.root)
		}
	}
}

// TestDecideRelativeAllowed checks that an allowed command may also name a root
// by a relative path.
func TestDecideRelativeAllowed(t *testing.T) {
	rs := rules(t)
	if _, ok := Decide("Bash", bash("keel touched .config/x"),
		"/srv/owner", home, rs); ok {
		t.Error("an allowed command is allowed from home as well")
	}
}

// TestDecideRelativeSnippet checks that the snippet shows where the command
// wrote the root: here the second occurrence, since the first is under a
// different directory.
func TestDecideRelativeSnippet(t *testing.T) {
	rs := rules(t)
	hit, ok := Decide("Bash",
		bash("cat foo/.config; echo x > .config/x"), "/srv/owner",
		home, rs)
	if !ok || hit.form != ".config" ||
		!strings.Contains(hit.snippet, "echo x > .config/x") {
		t.Errorf("hit %v %+v", ok, hit)
	}
}

// TestWorkingDirsBounded checks that a command with many cds is judged from at
// most maxDirs directories, and that the starting directory is one of them.
func TestWorkingDirsBounded(t *testing.T) {
	command := strings.Repeat("cd ..; ", 200) + "echo x"
	dirs := workingDirs("Bash", []string{command}, "/a/b/c", home)
	if len(dirs) > maxDirs || dirs[0] != "/a/b/c" {
		t.Errorf("%d dirs, first %q", len(dirs), dirs[0])
	}
	many := ""
	for i := 0; i < 100; i++ {
		many += "cd /d" + strings.Repeat("x", i) + "; "
	}
	if got := workingDirs("Bash", []string{many}, "/a", home); len(got) !=
		64 {
		t.Errorf("a hundred cds to new places: %d dirs", len(got))
	}
}

// TestWorkingDirsOnceEach checks that each directory is listed once, and that a
// cd to an unknown place adds none.
func TestWorkingDirsOnceEach(t *testing.T) {
	got := workingDirs("Bash", []string{"cd ~; cd ~; cd -; pushd"}, "/a",
		home)
	if strings.Join(got, " ") != "/a /srv/owner" {
		t.Errorf("%q", got)
	}
}
