package homes

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// noUmask clears the umask for a test, so files get exactly the requested
// modes.
func noUmask(t *testing.T) {
	t.Helper()
	old := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(old) })
}

// notRoot skips a test that depends on permission checks.
func notRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
}

// wantPerm fails the test unless path has exactly the given permissions.
func wantPerm(t *testing.T, path string, want fs.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Errorf("%s: %v", path, err)
		return
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s: mode %o, want %o", path, got, want)
	}
}

// wantOp fails the test unless err is a path error from the operation op.
func wantOp(t *testing.T, err error, op string) {
	t.Helper()
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Op != op {
		t.Errorf("want a %s error, got %v", op, err)
	}
}

// exists reports whether path exists.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// write creates a fixture file and its parent directories.
func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// unreadable sets path to mode 0 and restores it after the test.
func unreadable(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o755) })
}

// agentIn returns an agent with its home and record in a temporary directory.
func agentIn(t *testing.T) Agent {
	t.Helper()
	root := t.TempDir()
	return Agent{name: "sam", home: filepath.Join(root, "home"),
		data: filepath.Join(root, "data")}
}

// TestInitRepoNoGit checks that a missing git is an error even if the home
// already has a repository.
func TestInitRepoNoGit(t *testing.T) {
	agent := agentIn(t)
	os.MkdirAll(filepath.Join(agent.home, ".git"), 0o755)
	t.Setenv("PATH", t.TempDir())
	err := initRepo(agent)
	if err == nil || !strings.Contains(err.Error(), "no git") {
		t.Errorf("want the no git error, got %v", err)
	}
}

// TestInitRepoExisting checks that a repository with history is left alone.
func TestInitRepoExisting(t *testing.T) {
	agent := agentIn(t)
	os.MkdirAll(agent.home, 0o755)
	if err := Git(agent.home, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(agent.home, "f"), "x")
	Git(agent.home, "add", "-A")
	Git(agent.home, "-c", "user.name=x", "-c", "user.email=x@x",
		"commit", "-q", "-m", "history")
	before, _ := gitOut(agent.home, "rev-parse", "HEAD")
	write(t, filepath.Join(agent.home, "g"), "y")
	if err := initRepo(agent); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(agent.home, ".gitignore")) {
		t.Error("a repository with history got a .gitignore")
	}
	if after, _ := gitOut(agent.home, "rev-parse", "HEAD"); after != before {
		t.Error("a repository with history got a commit")
	}
}

// TestInitRepoIgnore checks that .gitignore is created with the right mode, and
// that one the home already had is kept.
func TestInitRepoIgnore(t *testing.T) {
	noUmask(t)
	agent := agentIn(t)
	os.MkdirAll(agent.home, 0o755)
	if err := initRepo(agent); err != nil {
		t.Fatal(err)
	}
	ignore := filepath.Join(agent.home, ".gitignore")
	raw, _ := os.ReadFile(ignore)
	if string(raw) != ".DS_Store\n" {
		t.Errorf(".gitignore: %q", raw)
	}
	wantPerm(t, ignore, 0o644)

	other := agentIn(t)
	write(t, filepath.Join(other.home, ".gitignore"), "mine\n")
	if err := initRepo(other); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(filepath.Join(other.home, ".gitignore"))
	if string(raw) != "mine\n" {
		t.Errorf("the home's own .gitignore was replaced: %q", raw)
	}
}

// TestInitRepoIgnoreFails checks that a .gitignore that cannot be written, a
// link into a read-only directory, is reported.
func TestInitRepoIgnoreFails(t *testing.T) {
	notRoot(t)
	agent := agentIn(t)
	os.MkdirAll(agent.home, 0o755)
	ro := t.TempDir()
	os.Symlink(filepath.Join(ro, "target"),
		filepath.Join(agent.home, ".gitignore"))
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ro, 0o755) })
	if err := initRepo(agent); err == nil {
		t.Error("an ignore file that cannot be written")
	}
}

// TestInitRepoGitFails checks that a failing git step is reported. An
// unreadable file makes git add fail.
func TestInitRepoGitFails(t *testing.T) {
	notRoot(t)
	agent := agentIn(t)
	secret := filepath.Join(agent.home, "secret")
	write(t, secret, "x")
	unreadable(t, secret)
	if err := initRepo(agent); err == nil {
		t.Error("git add of an unreadable file")
	}
}

// TestOwner reads an absent, empty, blank and set owner file.
func TestOwner(t *testing.T) {
	vorrh := Vorrh{root: t.TempDir()}
	if got := vorrh.owner(); got != "the owner" {
		t.Errorf("no file: %q", got)
	}
	file := filepath.Join(vorrh.root, "config", "owner")
	for _, blank := range []string{"", "  \n\t\n"} {
		write(t, file, blank)
		if got := vorrh.owner(); got != "the owner" {
			t.Errorf("blank %q: %q", blank, got)
		}
	}
	write(t, file, "  jo \n")
	if got := vorrh.owner(); got != "jo" {
		t.Errorf("set: %q", got)
	}
}

// TestAgentsFields checks that each register field is parsed into the right
// agent field, and that a bad line is reported by number.
func TestAgentsFields(t *testing.T) {
	vorrh := Vorrh{root: t.TempDir()}
	write(t, vorrh.registerFile(), "# header\n\nsam\thood\t/h\t/d\t"+
		"2026-10-12T15:00:00Z\n")
	agents, err := vorrh.Agents()
	if err != nil || len(agents) != 1 {
		t.Fatalf("%v %v", agents, err)
	}
	agent := agents[0]
	if agent.name != "sam" || agent.hood != "hood" || agent.home != "/h" ||
		agent.data != "/d" || !agent.created.Equal(when) {
		t.Errorf("fields: %+v", agent)
	}
	write(t, vorrh.registerFile(), "# header\nsam\thood\t/h\t/d\t"+
		"2026-10-12T15:00:00Z\nbad\tline\n")
	_, err = vorrh.Agents()
	if err == nil || !strings.Contains(err.Error(), "line 3:") ||
		!strings.Contains(err.Error(), "got 2") {
		t.Errorf("a bad line names itself: %v", err)
	}
}

// TestAgentsUnreadable checks that a register that exists but cannot be read is
// an error.
func TestAgentsUnreadable(t *testing.T) {
	vorrh := Vorrh{root: t.TempDir()}
	os.MkdirAll(vorrh.registerFile(), 0o755)
	if _, err := vorrh.Agents(); err == nil {
		t.Error("a register that is a directory")
	}
}

// TestRegisterFile checks that the header is written once and the modes.
func TestRegisterFile(t *testing.T) {
	noUmask(t)
	vorrh := Vorrh{root: t.TempDir()}
	agent := Agent{name: "sam", home: "/h", data: "/d", created: when}
	other := Agent{name: "kit", home: "/h2", data: "/d2", created: when}
	if err := vorrh.register(agent); err != nil {
		t.Fatal(err)
	}
	if err := vorrh.register(other); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(vorrh.registerFile())
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "# the agents") ||
		!strings.HasPrefix(lines[1], "sam\t") ||
		!strings.HasPrefix(lines[2], "kit\t") {
		t.Errorf("register:\n%s", raw)
	}
	wantPerm(t, vorrh.registerFile(), 0o644)
	wantPerm(t, filepath.Dir(vorrh.registerFile()), 0o755)
}

// TestRegisterFails checks that a register that cannot be created or opened is
// reported.
func TestRegisterFails(t *testing.T) {
	agent := Agent{name: "sam"}
	vorrh := Vorrh{root: t.TempDir()}
	write(t, filepath.Join(vorrh.root, "config"), "a file where the "+
		"directory goes")
	err := vorrh.register(agent)
	wantOp(t, err, "mkdir")

	other := Vorrh{root: t.TempDir()}
	os.MkdirAll(other.registerFile(), 0o755)
	err = other.register(agent)
	wantOp(t, err, "open")
}

// TestSumsFile checks the exact contents of a written sums file and reads it
// back.
func TestSumsFile(t *testing.T) {
	noUmask(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "deep", "er", "skel.sums")
	sums := sumSet{"b/two": "bbb", "a": "aaa"}
	if err := sums.write(file); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(file)
	if string(raw) != "aaa  a\nbbb  b/two\n" {
		t.Errorf("sums file: %q", raw)
	}
	wantPerm(t, file, 0o644)
	wantPerm(t, filepath.Dir(file), 0o755)
	back := readSums(file)
	if len(back) != 2 || back["a"] != "aaa" || back["b/two"] != "bbb" {
		t.Errorf("read back: %v", back)
	}
	if got := readSums(filepath.Join(dir, "none")); len(got) != 0 {
		t.Errorf("no file: %v", got)
	}
	// an empty set writes an empty file
	empty := filepath.Join(dir, "empty")
	if err := (sumSet{}).write(empty); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(empty); len(raw) != 0 {
		t.Errorf("empty sums: %q", raw)
	}
	// a parent that is a file cannot be created
	err := sums.write(filepath.Join(file, "x", "sums"))
	wantOp(t, err, "mkdir")
}

// TestInstallMissingSkel checks that a missing skel is not an error.
func TestInstallMissingSkel(t *testing.T) {
	changes, err := install(filepath.Join(t.TempDir(), "none"),
		t.TempDir(), nil, sumSet{}, false, false)
	if err != nil || len(changes) != 0 {
		t.Errorf("%v %v", changes, err)
	}
}

// TestInstallUnreadable checks that an unreadable skel file is reported.
func TestInstallUnreadable(t *testing.T) {
	notRoot(t)
	src := t.TempDir()
	file := filepath.Join(src, "a.md")
	write(t, file, "x")
	unreadable(t, file)
	_, err := install(src, t.TempDir(), nil, sumSet{}, false, false)
	if err == nil {
		t.Error("an unreadable skel file")
	}
}

// TestPlace checks the modes place uses, and that a file as a parent or a
// directory as the target is an error.
func TestPlace(t *testing.T) {
	noUmask(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "a", "b.md")
	change, err := place(target, []byte("x"), "a/b.md", sumSet{}, false, false)
	if err != nil || change.what != "written" {
		t.Fatalf("%v %v", change, err)
	}
	wantPerm(t, target, 0o644)
	wantPerm(t, filepath.Dir(target), 0o755)

	_, err = place(filepath.Join(target, "c", "d.md"), []byte("x"), "d",
		sumSet{}, false, false)
	wantOp(t, err, "mkdir")

	os.MkdirAll(filepath.Join(dir, "isdir"), 0o755)
	change, err = place(filepath.Join(dir, "isdir"), []byte("x"), "isdir",
		sumSet{}, false, false)
	if err == nil {
		t.Errorf("a directory in the way: %+v", change)
	}
}

// TestWriteLocalShapes covers where the block goes in existing files: at the
// top, after a preamble, with nothing after it, and with only one of the two
// markers or with them in the wrong order.
func TestWriteLocalShapes(t *testing.T) {
	noUmask(t)
	home := t.TempDir()
	block := keelBlock(home)
	file := filepath.Join(home, "CLAUDE.local.md")
	old := beginMark + "\nstale\n" + endMark + "\n"
	cases := []struct{ name, in, out string }{
		{"top", old + "after\n", block + "after\n"},
		{"preamble", "before\n" + old + "after\n",
			"before\n" + block + "after\n"},
		{"nothing after", old, block},
		{"no newline after", beginMark + endMark + "tail",
			block + "tail"},
		{"end alone", "x\n" + endMark + "\ny\n",
			block + "\nx\n" + endMark + "\ny\n"},
		{"begin alone", "x\n" + beginMark + "\ny\n",
			block + "\nx\n" + beginMark + "\ny\n"},
		{"end before begin", endMark + "\n" + beginMark + "\n",
			block + "\n" + endMark + "\n" + beginMark + "\n"},
	}
	for _, shape := range cases {
		write(t, file, shape.in)
		text, err := writeLocal(home, "sam", false)
		if err != nil || text != shape.out {
			t.Errorf("%s: %q %v, want %q", shape.name, text, err, shape.out)
		}
		raw, _ := os.ReadFile(file)
		if string(raw) != shape.out {
			t.Errorf("%s: on disk %q", shape.name, raw)
		}
	}
	wantPerm(t, file, 0o644)
}

// TestWriteLocalNew checks the mode of a new CLAUDE.local.md.
func TestWriteLocalNew(t *testing.T) {
	noUmask(t)
	home := t.TempDir()
	if _, err := writeLocal(home, "sam", false); err != nil {
		t.Fatal(err)
	}
	wantPerm(t, filepath.Join(home, "CLAUDE.local.md"), 0o644)
}

// TestWriteLocalDry checks that a dry run returns the text and writes nothing.
func TestWriteLocalDry(t *testing.T) {
	home := t.TempDir()
	text, err := writeLocal(home, "sam", true)
	if err != nil || !strings.HasPrefix(text, "# sam\n") {
		t.Errorf("%q %v", text, err)
	}
	if exists(filepath.Join(home, "CLAUDE.local.md")) {
		t.Error("a dry run wrote the file")
	}
	file := filepath.Join(home, "CLAUDE.local.md")
	write(t, file, "mine\n")
	writeLocal(home, "sam", true)
	if raw, _ := os.ReadFile(file); string(raw) != "mine\n" {
		t.Errorf("a dry run changed the file: %q", raw)
	}
}

// TestWriteLocalUnreadable checks that an unreadable CLAUDE.local.md is
// reported.
func TestWriteLocalUnreadable(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "CLAUDE.local.md"), 0o755)
	if _, err := writeLocal(home, "sam", false); err == nil {
		t.Error("a directory where the file goes")
	}
}

// TestMakeRecord checks the record's modes and that a dry run creates nothing.
func TestMakeRecord(t *testing.T) {
	noUmask(t)
	vorrh := tempVorrh(t)
	agent := agentIn(t)
	if err := vorrh.makeRecord(agent, true); err != nil {
		t.Fatal(err)
	}
	if exists(agent.data) || exists(agent.home) {
		t.Error("a dry run made the record")
	}
	if err := vorrh.makeRecord(agent, false); err != nil {
		t.Fatal(err)
	}
	for _, dir := range recordDirs {
		wantPerm(t, filepath.Join(agent.data, dir), 0o755)
	}
	wantPerm(t, filepath.Join(agent.home, "memory"), 0o755)
	wantPerm(t, filepath.Join(agent.data, "keel", "config.yml"), 0o644)
	wantPerm(t, filepath.Join(agent.data, "wake", "HELLO.md"), 0o644)
	// a second run keeps what the agent or the owner wrote
	hello := filepath.Join(agent.data, "wake", "HELLO.md")
	config := filepath.Join(agent.data, "keel", "config.yml")
	write(t, hello, "mine")
	write(t, config, "mine")
	if err := vorrh.makeRecord(agent, false); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{hello, config} {
		if raw, _ := os.ReadFile(file); string(raw) != "mine" {
			t.Errorf("%s was rewritten: %q", file, raw)
		}
	}
}

// TestMakeRecordFails checks that each failing step of makeRecord is reported.
func TestMakeRecordFails(t *testing.T) {
	notRoot(t)
	vorrh := tempVorrh(t)
	agent := agentIn(t)
	write(t, agent.data, "a file where the record goes")
	wantOp(t, vorrh.makeRecord(agent, false), "mkdir")

	// config.yml cannot be written into a read-only directory
	noConfig := agentIn(t)
	vorrh.makeRecord(noConfig, false)
	os.Remove(filepath.Join(noConfig.data, "keel", "config.yml"))
	ro := filepath.Join(noConfig.data, "keel")
	os.Chmod(ro, 0o555)
	t.Cleanup(func() { os.Chmod(ro, 0o755) })
	wantOp(t, vorrh.makeRecord(noConfig, false), "open")

	// nor can HELLO.md
	noHello := agentIn(t)
	vorrh.makeRecord(noHello, false)
	os.Remove(filepath.Join(noHello.data, "wake", "HELLO.md"))
	wake := filepath.Join(noHello.data, "wake")
	os.Chmod(wake, 0o555)
	t.Cleanup(func() { os.Chmod(wake, 0o755) })
	wantOp(t, vorrh.makeRecord(noHello, false), "open")
}

// TestUpdateRecordFails checks that Update installs nothing if the record
// cannot be created.
func TestUpdateRecordFails(t *testing.T) {
	vorrh := tempVorrh(t)
	agent := agentIn(t)
	write(t, agent.data, "a file where the record goes")
	if _, err := vorrh.Update(agent, doc, false, false); err == nil {
		t.Error("a record that cannot be made")
	}
	if exists(filepath.Join(agent.home, ".claude")) {
		t.Error("the skel was laid anyway")
	}
}

// TestLayFailures checks that an unreadable skel or overlay, a keel doc that
// cannot be written and unwritable sums are each reported.
func TestLayFailures(t *testing.T) {
	notRoot(t)
	vorrh := tempVorrh(t)
	os.MkdirAll(vorrh.Hood("h"), 0o755)
	agent := agentIn(t)
	agent.hood = "h"
	vorrh.makeRecord(agent, false)

	rules := filepath.Join(vorrh.skel(), ".claude", "keel", "rules.md")
	unreadable(t, rules)
	if _, err := vorrh.Update(agent, doc, false, false); err == nil {
		t.Error("an unreadable skel file")
	}
	os.Chmod(rules, 0o644)

	overlay := filepath.Join(vorrh.hoodSkel("h"), "over.md")
	write(t, overlay, "x")
	unreadable(t, overlay)
	if _, err := vorrh.Update(agent, doc, false, false); err == nil {
		t.Error("an unreadable overlay file")
	}
	os.Chmod(overlay, 0o644)

	keel := filepath.Join(agent.home, ".claude", "keel", "keel.md")
	os.MkdirAll(keel, 0o755)
	if _, err := vorrh.Update(agent, doc, false, false); err == nil {
		t.Error("a keel doc that is a directory")
	}
	os.Remove(keel)

	os.MkdirAll(sumsFile(agent), 0o755)
	if _, err := vorrh.Update(agent, doc, false, false); err == nil {
		t.Error("sums that are a directory")
	}
}

// TestLayNeighborhood checks that an agent in a neighborhood gets the keel doc,
// sums and local file as well as the overlay.
func TestLayNeighborhood(t *testing.T) {
	vorrh := tempVorrh(t)
	if err := vorrh.CreateNeighborhood("hood"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(vorrh.hoodSkel("hood"), ".claude", "o.md"), "o")
	agent, _, err := vorrh.AddSession("sam", "hood", doc, when, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(agent.home, ".claude", "keel", "keel.md"),
		filepath.Join(agent.home, ".claude", "o.md"),
		filepath.Join(agent.home, "CLAUDE.local.md"),
		sumsFile(agent),
		filepath.Join(agent.home, ".git"),
	} {
		if !exists(path) {
			t.Errorf("%s was not made", path)
		}
	}
	raw, _ := os.ReadFile(sumsFile(agent))
	if !strings.Contains(string(raw), "  .claude/o.md\n") {
		t.Errorf("sums lack the overlay: %s", raw)
	}
	// an unreadable neighborhood skel fails AddSession
	notRoot(t)
	hs := filepath.Join(vorrh.hoodSkel("hood"), ".claude", "o.md")
	unreadable(t, hs)
	_, _, err = vorrh.AddSession("kit", "hood", doc, when, false)
	if err == nil {
		t.Error("an unreadable overlay")
	}
}

// TestAddSessionRegistered checks that a duplicate is reported as registered,
// and that an empty existing home can be used.
func TestAddSessionRegistered(t *testing.T) {
	vorrh := tempVorrh(t)
	if _, _, err := vorrh.AddSession("sam", "", doc, when, false); err != nil {
		t.Fatal(err)
	}
	_, _, err := vorrh.AddSession("sam", "", doc, when, false)
	if err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Errorf("want already registered, got %v", err)
	}
	os.MkdirAll(vorrh.home("kit", ""), 0o755)
	agent, _, err := vorrh.AddSession("kit", "", doc, when, false)
	if err != nil {
		t.Errorf("an empty home: %v", err)
	}
	if !exists(filepath.Join(agent.home, "CLAUDE.local.md")) {
		t.Error("the empty home was not carved")
	}
}

// TestAddSessionDry checks that a dry run creates and registers nothing.
func TestAddSessionDry(t *testing.T) {
	vorrh := tempVorrh(t)
	agent, changes, err := vorrh.AddSession("sam", "", doc, when, true)
	if err != nil || len(changes) == 0 {
		t.Errorf("%v %v", changes, err)
	}
	if exists(vorrh.registerFile()) || exists(agent.home) || exists(agent.data) {
		t.Error("a dry run left something behind")
	}
}

// TestAddSessionFailures checks that a failure at any step registers nothing.
func TestAddSessionFailures(t *testing.T) {
	notRoot(t)
	// if the record cannot be created, nothing is installed
	vorrh := tempVorrh(t)
	write(t, filepath.Join(vorrh.root, "data"), "a file")
	agent, _, err := vorrh.AddSession("sam", "", doc, when, false)
	if err == nil {
		t.Error("a record that cannot be made")
	}
	if exists(filepath.Join(agent.home, ".claude")) {
		t.Error("laid after the record failed")
	}

	// if installing fails, the agent is not registered
	badSkel := tempVorrh(t)
	rules := filepath.Join(badSkel.skel(), ".claude", "keel", "rules.md")
	unreadable(t, rules)
	if _, _, err := badSkel.AddSession("sam", "", doc, when, false); err == nil {
		t.Error("an unreadable skel")
	}
	if exists(badSkel.registerFile()) {
		t.Error("registered after the lay failed")
	}

	// the register cannot be written
	x := tempVorrh(t)
	os.MkdirAll(x.registerFile(), 0o755)
	if _, _, err := x.AddSession("sam", "", doc, when, false); err == nil {
		t.Error("a register that is a directory")
	}
}

// TestEmpty checks that absent and empty directories are empty, and others are
// not.
func TestEmpty(t *testing.T) {
	dir := t.TempDir()
	if !empty(filepath.Join(dir, "none")) || !empty(dir) {
		t.Error("absent and empty directories are empty")
	}
	write(t, filepath.Join(dir, "f"), "x")
	if empty(dir) {
		t.Error("a directory with a file is not empty")
	}
}

// oldHome creates a home to import, with settings.json set to settings unless
// it is empty.
func oldHome(t *testing.T, settings string) string {
	t.Helper()
	old := t.TempDir()
	write(t, filepath.Join(old, "CLAUDE.local.md"), "its words\n")
	if settings != "" {
		write(t, filepath.Join(old, ".claude", "settings.json"), settings)
	}
	return old
}

// TestImportRefusals checks that a refused import explains why and creates
// nothing.
func TestImportRefusals(t *testing.T) {
	vorrh := tempVorrh(t)
	old := oldHome(t, "")
	agent, _, _, err := vorrh.Import("Bad Name", "", old, "", doc, when, false)
	if err == nil || !strings.Contains(err.Error(), "not a name") {
		t.Errorf("a bad name: %v", err)
	}
	if exists(agent.home) || exists(vorrh.home("Bad Name", "")) {
		t.Error("a bad name was copied")
	}
	_, _, _, err = vorrh.Import("ghost", "", filepath.Join(old, "none"), "",
		doc, when, false)
	if err == nil || !strings.Contains(err.Error(), "nothing to import") {
		t.Errorf("nothing at from: %v", err)
	}
	if exists(vorrh.home("ghost", "")) {
		t.Error("something was made for a missing source")
	}
}

// TestImportNotEmpty checks that a non-empty home or record is refused.
func TestImportNotEmpty(t *testing.T) {
	vorrh := tempVorrh(t)
	old := oldHome(t, "")
	data := t.TempDir()
	write(t, filepath.Join(data, "d.md"), "d")

	write(t, filepath.Join(vorrh.home("a", ""), "x"), "x")
	_, _, _, err := vorrh.Import("a", "", old, "", doc, when, false)
	if !errors.Is(err, errNotEmpty) {
		t.Errorf("a home with something in it: %v", err)
	}
	_, _, _, err = vorrh.Import("a", "", old, data, doc, when, false)
	if !errors.Is(err, errNotEmpty) {
		t.Errorf("a home with something in it, and a record: %v", err)
	}

	write(t, filepath.Join(vorrh.data("b", ""), "x"), "x")
	_, _, _, err = vorrh.Import("b", "", old, data, doc, when, false)
	if !errors.Is(err, errNotEmpty) {
		t.Errorf("a record with something in it: %v", err)
	}
	if exists(vorrh.home("b", "")) {
		t.Error("copied before refusing")
	}
	// an existing record does not matter when no record is being imported
	_, _, _, err = vorrh.Import("b", "", old, "", doc, when, false)
	if err != nil {
		t.Errorf("no record given: %v", err)
	}
}

// TestImportDry checks that a dry run copies and registers nothing.
func TestImportDry(t *testing.T) {
	vorrh := tempVorrh(t)
	old := oldHome(t, "")
	agent, _, _, err := vorrh.Import("sam", "", old, "", doc, when, true)
	if err != nil {
		t.Fatal(err)
	}
	if exists(vorrh.registerFile()) || exists(agent.home) || exists(agent.data) {
		t.Error("a dry run left something behind")
	}
}

// TestImportFailures checks that a failure at any step is reported.
func TestImportFailures(t *testing.T) {
	notRoot(t)
	importFailsOnSource(t)
	importFailsOnRecordFile(t)
	importFailsOnRecord(t)
	importFailsOnLay(t)
	importFailsOnReport(t)
	importFailsOnRegister(t)
}

// importFailsOnSource checks that an unreadable file in the source fails the
// import.
func importFailsOnSource(t *testing.T) {
	vorrh := tempVorrh(t)
	old := oldHome(t, "")
	unreadable(t, filepath.Join(old, "CLAUDE.local.md"))
	if _, _, _, err := vorrh.Import("sam", "", old, "", doc, when,
		false); err == nil {
		t.Error("an unreadable source file")
	}
}

// importFailsOnRecordFile checks the same for a file in the record.
func importFailsOnRecordFile(t *testing.T) {
	badData := tempVorrh(t)
	data := t.TempDir()
	write(t, filepath.Join(data, "d.md"), "d")
	unreadable(t, filepath.Join(data, "d.md"))
	if _, _, _, err := badData.Import("sam", "", oldHome(t, ""), data, doc,
		when, false); err == nil {
		t.Error("an unreadable record file")
	}
}

// importFailsOnRecord checks that if the record cannot be created, the import
// fails before the skel is installed.
func importFailsOnRecord(t *testing.T) {
	x := tempVorrh(t)
	write(t, filepath.Join(x.root, "data"), "a file")
	agent, _, _, err := x.Import("sam", "", oldHome(t, ""), "", doc, when,
		false)
	if err == nil {
		t.Error("a record that cannot be made")
	}
	if exists(filepath.Join(agent.home, ".claude", "keel")) {
		t.Error("laid after the record failed")
	}
}

// importFailsOnLay checks that if installing fails, the agent is not
// registered.
func importFailsOnLay(t *testing.T) {
	y := tempVorrh(t)
	unreadable(t, filepath.Join(y.skel(), ".claude", "keel", "rules.md"))
	if _, _, _, err := y.Import("sam", "", oldHome(t, ""), "", doc, when,
		false); err == nil {
		t.Error("an unreadable skel")
	}
	if exists(y.registerFile()) {
		t.Error("registered after the lay failed")
	}
}

// importFailsOnReport checks that an unwritable report fails the import.
func importFailsOnReport(t *testing.T) {
	z := tempVorrh(t)
	data := t.TempDir()
	os.MkdirAll(filepath.Join(data, "keel", "import.md"), 0o755)
	write(t, filepath.Join(data, "keel", "import.md", "x"), "x")
	if _, _, _, err := z.Import("sam", "", oldHome(t, ""), data, doc, when,
		false); err == nil {
		t.Error("a report that cannot be written")
	}
}

// importFailsOnRegister checks that an unwritable register fails the import.
func importFailsOnRegister(t *testing.T) {
	badRegister := tempVorrh(t)
	os.MkdirAll(badRegister.registerFile(), 0o755)
	if _, _, _, err := badRegister.Import("sam", "", oldHome(t, ""), "", doc,
		when, false); err == nil {
		t.Error("a register that is a directory")
	}
}

// TestImportReportFile checks the report's mode.
func TestImportReportFile(t *testing.T) {
	noUmask(t)
	vorrh := tempVorrh(t)
	agent, _, _, err := vorrh.Import("sam", "", oldHome(t, ""), "", doc, when,
		false)
	if err != nil {
		t.Fatal(err)
	}
	wantPerm(t, filepath.Join(agent.data, "keel", "import.md"), 0o644)
}

// TestCopyTree checks that modes are kept and directories stay writable.
func TestCopyTree(t *testing.T) {
	noUmask(t)
	src := t.TempDir()
	write(t, filepath.Join(src, "a", "f"), "x")
	os.Chmod(filepath.Join(src, "a", "f"), 0o640)
	os.MkdirAll(filepath.Join(src, "ro"), 0o755)
	os.Chmod(filepath.Join(src, "ro"), 0o500)
	t.Cleanup(func() { os.Chmod(filepath.Join(src, "ro"), 0o755) })
	dst := filepath.Join(t.TempDir(), "out")
	if err := copyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	wantPerm(t, filepath.Join(dst, "a", "f"), 0o640)
	wantPerm(t, filepath.Join(dst, "ro"), 0o700)
}

// TestCopyTreeFailures checks that an unlistable directory, unexaminable
// entries and an unreadable file are reported.
func TestCopyTreeFailures(t *testing.T) {
	notRoot(t)
	src := t.TempDir()
	write(t, filepath.Join(src, "closed", "f"), "x")
	unreadable(t, filepath.Join(src, "closed"))
	if err := copyTree(src, filepath.Join(t.TempDir(), "o")); err == nil {
		t.Error("a directory that cannot be listed")
	}

	src2 := t.TempDir()
	write(t, filepath.Join(src2, "listed", "f"), "x")
	os.Chmod(filepath.Join(src2, "listed"), 0o600)
	t.Cleanup(func() { os.Chmod(filepath.Join(src2, "listed"), 0o755) })
	if err := copyTree(src2, filepath.Join(t.TempDir(), "o")); err == nil {
		t.Error("entries that cannot be examined")
	}

	src3 := t.TempDir()
	write(t, filepath.Join(src3, "f"), "x")
	unreadable(t, filepath.Join(src3, "f"))
	if err := copyTree(src3, filepath.Join(t.TempDir(), "o")); err == nil {
		t.Error("a file that cannot be read")
	}
}

// TestSettingsConflictsShapes covers a missing or invalid skel settings file,
// and missing or invalid settings in the home.
func TestSettingsConflictsShapes(t *testing.T) {
	vorrh := tempVorrh(t)
	agent := agentIn(t)
	// the home has no settings files
	os.MkdirAll(filepath.Join(agent.home, ".claude"), 0o755)
	if got := settingsConflicts(vorrh, agent); len(got) != 0 {
		t.Errorf("no settings in the home: %+v", got)
	}
	// a settings file that is not JSON
	write(t, filepath.Join(agent.home, ".claude", "settings.json"), "{{")
	got := settingsConflicts(vorrh, agent)
	if len(got) != 1 || got[0].file != "settings.json" ||
		got[0].key != "(whole file)" || got[0].theirs != "not json" {
		t.Errorf("not json: %+v", got)
	}
	// a skel that is not JSON leaves nothing to compare
	write(t, filepath.Join(vorrh.skel(), ".claude", "settings.json"), "{{")
	if got := settingsConflicts(vorrh, agent); len(got) != 0 {
		t.Errorf("a skel that is not json: %+v", got)
	}
	// no skel settings
	os.Remove(filepath.Join(vorrh.skel(), ".claude", "settings.json"))
	if got := settingsConflicts(vorrh, agent); len(got) != 0 {
		t.Errorf("no skel settings: %+v", got)
	}
}

// TestCompareKeys checks that an empty key only one side has is not reported.
func TestCompareKeys(t *testing.T) {
	skel := map[string]any{"a": 1.0, "b": 2.0}
	theirs := map[string]any{"": 5.0, "a": 1.0, "b": 3.0}
	got := compare("f", skel, theirs)
	if len(got) != 1 || got[0].key != "b" || got[0].theirs != "3" ||
		got[0].skel != "2" {
		t.Errorf("%+v", got)
	}
}

// TestHookConflicts checks that only events both sides set differently are
// listed.
func TestHookConflicts(t *testing.T) {
	skel := map[string]any{"A": 1.0, "B": 2.0, "C": 3.0}
	theirs := map[string]any{"": 9.0, "A": 1.0, "C": 4.0, "D": 5.0}
	got := hookConflicts("f", skel, theirs)
	if len(got) != 1 || got[0].key != "hooks.C" || got[0].theirs != "4" ||
		got[0].skel != "3" || got[0].file != "f" {
		t.Errorf("%+v", got)
	}
	if got := hookConflicts("f", "x", theirs); len(got) != 0 {
		t.Errorf("hooks that are not objects: %+v", got)
	}
}

// TestBrief checks that values over 120 characters are cut to 117 plus "...".
func TestBrief(t *testing.T) {
	for _, size := range []int{5, 119, 120} {
		text := strings.Repeat("a", size-2)
		if got := brief(text); got != `"`+text+`"` {
			t.Errorf("%d characters: %q", size, got)
		}
	}
	for _, size := range []int{121, 122, 300} {
		text := strings.Repeat("a", size-2)
		want := `"` + text + `"`
		want = want[:117] + "..."
		if got := brief(text); got != want || len(got) != 120 {
			t.Errorf("%d characters: %q", size, got)
		}
	}
}

// TestImportReport checks that the record is mentioned only when imported, and
// "none." only when there are no conflicts.
func TestImportReport(t *testing.T) {
	agent := Agent{name: "sam", home: "/h", data: "/d"}
	one := []Conflict{{file: "settings.json", key: "k", theirs: "t",
		skel: "s"}}
	text := importReport(agent, "/from", "", nil, nil, when)
	if strings.Contains(text, ", and ") || !strings.Contains(text,
		"none.\n") {
		t.Errorf("no record, no conflicts:\n%s", text)
	}
	text = importReport(agent, "/from", "/rec", nil, one, when)
	if !strings.Contains(text, "copied /from to /h, and /rec to /d.") ||
		strings.Contains(text, "none.") ||
		!strings.Contains(text, "- settings.json k\n  theirs: t\n"+
			"  skel:   s\n") {
		t.Errorf("a record and one conflict:\n%s", text)
	}
	two := append(one, Conflict{file: "f", key: "k2"})
	text = importReport(agent, "/from", "", []Change{{"p", "written"}}, two,
		when)
	if strings.Contains(text, "none.") ||
		!strings.Contains(text, "- p: written\n") {
		t.Errorf("two conflicts and a file:\n%s", text)
	}
}

// TestCreateNeighborhoodFiles checks refused names, and the directories, README
// and modes it creates.
func TestCreateNeighborhoodFiles(t *testing.T) {
	noUmask(t)
	vorrh := Vorrh{root: t.TempDir()}
	if err := vorrh.CreateNeighborhood("Bad"); err == nil {
		t.Error("a bad name")
	}
	if exists(vorrh.Hood("Bad")) {
		t.Error("a bad name made a directory")
	}
	if err := vorrh.CreateNeighborhood("good"); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"config/skel", "homes"} {
		wantPerm(t, filepath.Join(vorrh.Hood("good"), sub), 0o755)
	}
	wantPerm(t, filepath.Join(vorrh.Hood("good"), "README.md"), 0o644)
	raw, _ := os.ReadFile(filepath.Join(vorrh.Hood("good"), "README.md"))
	if !strings.HasPrefix(string(raw), "# good\n") {
		t.Errorf("readme: %q", raw)
	}
	// a neighborhoods path that is a file cannot hold a neighborhood
	other := Vorrh{root: t.TempDir()}
	write(t, filepath.Join(other.root, "neighborhoods"), "a file")
	wantOp(t, other.CreateNeighborhood("good"), "mkdir")
}
