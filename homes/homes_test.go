package homes

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tempVorrh makes a temporary vorrh with a small skel and a test signer, so
// results do not depend on who runs the tests.
func tempVorrh(t *testing.T) Vorrh {
	t.Helper()
	withSigner(t, "test signer")
	vorrh := Vorrh{root: t.TempDir()}
	os.MkdirAll(filepath.Join(vorrh.skel(), ".claude"), 0o755)
	os.WriteFile(filepath.Join(vorrh.skel(), ".claude", "settings.json"), []byte(`{
  "autoMemoryDirectory": "__HOME__/memory",
  "env": {"KEEL_ROOT": "__DATA__"},
  "hooks": {"PreCompact": [{"matcher": "manual|auto", "hooks": [
    {"type": "command", "command": "__VORRH__/bin/keel seam --hook"}]}]}
}
`), 0o644)
	os.MkdirAll(filepath.Join(vorrh.skel(), ".claude", "keel"), 0o755)
	os.WriteFile(filepath.Join(vorrh.skel(), ".claude", "keel", "rules.md"),
		[]byte("# rules for __NAME__\n"), 0o644)
	return vorrh
}

func doc(agent Agent) string { return "# keel for __NAME__\n" }

var when = time.Date(2026, 10, 12, 15, 0, 0, 0, time.UTC)

func TestAddSession(t *testing.T) {
	vorrh := tempVorrh(t)
	agent, changes, err := vorrh.AddSession("marigold", "", doc, when, false)
	if err != nil {
		t.Fatal(err)
	}
	addSessionHome(t, vorrh, agent)
	addSessionRecord(t, agent)
	if len(changes) != 3 {
		t.Errorf("changes: %+v", changes)
	}
	addSessionRegistered(t, vorrh, agent)
	addSessionRefused(t, vorrh)
}

// addSessionHome checks the new home's paths, filled settings, local file and
// keel doc.
func addSessionHome(t *testing.T, vorrh Vorrh, agent Agent) {
	if agent.home != filepath.Join(vorrh.root, "homes", "marigold") ||
		agent.data != filepath.Join(vorrh.root, "data", "marigold") {
		t.Errorf("paths: %+v", agent)
	}
	settings, _ := os.ReadFile(filepath.Join(agent.home, ".claude",
		"settings.json"))
	if !strings.Contains(string(settings), `"KEEL_ROOT": "`+agent.data+`"`) ||
		!strings.Contains(string(settings), vorrh.root+"/bin/keel seam") ||
		strings.Contains(string(settings), "__") {
		t.Errorf("tokens filled: %s", settings)
	}
	local, _ := os.ReadFile(filepath.Join(agent.home, "CLAUDE.local.md"))
	for _, want := range []string{"# marigold\n", beginMark,
		"@.claude/keel/keel.md\n", "@.claude/keel/rules.md\n",
		endMark} {
		if !strings.Contains(string(local), want) {
			t.Errorf("CLAUDE.local.md lacks %q:\n%s", want, local)
		}
	}
	keel, _ := os.ReadFile(filepath.Join(agent.home, ".claude", "keel",
		"keel.md"))
	if string(keel) != "# keel for marigold\n" {
		t.Errorf("keel.md: %q", keel)
	}
}

// addSessionRecord checks the record's directories, the memory path in its
// config and the placeholder hello.
func addSessionRecord(t *testing.T, agent Agent) {
	for _, dir := range recordDirs {
		if _, err := os.Stat(filepath.Join(agent.data, dir)); err != nil {
			t.Errorf("record lacks %s", dir)
		}
	}
	config, _ := os.ReadFile(filepath.Join(agent.data, "keel", "config.yml"))
	if !strings.Contains(string(config), "memory: "+agent.home+"/memory") {
		t.Errorf("config.yml: %s", config)
	}
	hello := filepath.Join(agent.data, "wake", "HELLO.md")
	if _, err := os.Stat(hello); err != nil {
		t.Error("HELLO.md placeholder")
	}
}

// addSessionRegistered checks that the agent is registered, its home is a
// repository it authors, and a directory under the home finds it.
func addSessionRegistered(t *testing.T, vorrh Vorrh, agent Agent) {
	got, ok := vorrh.find("marigold")
	if !ok || got.home != agent.home || !got.created.Equal(when) {
		t.Errorf("register: %+v %v", got, ok)
	}
	// the home has its own repository, authored by the agent
	author, err := gitOut(agent.home, "log", "-1", "--format=%an <%ae>%n%s")
	if err != nil || author != "marigold <marigold@the-vorrh>\n"+
		"carved by keel add-session" {
		t.Errorf("home repo: %q %v", author, err)
	}
	if by, ok := vorrh.ByDir(filepath.Join(agent.home, "scratch", "x")); !ok ||
		by.name != "marigold" {
		t.Error("ByDir finds the agent from a directory under its home")
	}
	if _, ok := vorrh.ByDir(vorrh.root); ok {
		t.Error("the vorrh root is nobody's home")
	}
}

// addSessionRefused checks that a duplicate name, a non-empty home and a bad
// name are refused.
func addSessionRefused(t *testing.T, vorrh Vorrh) {
	// a duplicate is refused, and a non-empty home needs an import
	_, _, err := vorrh.AddSession("marigold", "", doc, when, false)
	if err == nil {
		t.Error("already registered")
	}
	os.MkdirAll(filepath.Join(vorrh.root, "homes", "old"), 0o755)
	os.WriteFile(filepath.Join(vorrh.root, "homes", "old", "x"), []byte("x"),
		0o644)
	_, _, err = vorrh.AddSession("old", "", doc, when, false)
	if !errors.Is(err, errNotEmpty) {
		t.Errorf("a home with something in it: %v", err)
	}
	_, _, err = vorrh.AddSession("Bad Name", "", doc, when, false)
	if err == nil {
		t.Error("a bad name")
	}
}

func TestUpdate(t *testing.T) {
	vorrh := tempVorrh(t)
	agent, _, err := vorrh.AddSession("marigold", "", doc, when, false)
	if err != nil {
		t.Fatal(err)
	}
	// with nothing changed, every file is unchanged
	changes, err := vorrh.Update(agent, doc, false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range changes {
		if change.what != "unchanged" && change.path != ".claude/keel/keel.md" {
			t.Errorf("%+v", change)
		}
	}
	updateSkelChanged(t, vorrh, agent)
	updateHomeEdited(t, vorrh, agent)
	updateForce(t, vorrh, agent)
	updateKeepsHerLines(t, vorrh, agent)
	updateDry(t, vorrh, agent)
}

// updateSkelChanged edits the skel and checks that an unedited home copy is
// updated.
func updateSkelChanged(t *testing.T, vorrh Vorrh, agent Agent) {
	os.WriteFile(filepath.Join(vorrh.skel(), ".claude", "keel", "rules.md"),
		[]byte("# rules for __NAME__, second edition\n"), 0o644)
	changes, _ := vorrh.Update(agent, doc, false, false)
	if !has(changes, ".claude/keel/rules.md", "updated") {
		t.Errorf("skel change: %+v", changes)
	}
}

// updateHomeEdited edits both the home's copy and the skel's, and checks that
// the update reports a conflict and keeps the home's text.
func updateHomeEdited(t *testing.T, vorrh Vorrh, agent Agent) {
	rules := filepath.Join(agent.home, ".claude", "keel", "rules.md")
	os.WriteFile(rules, []byte("# my own rules\n"), 0o644)
	os.WriteFile(filepath.Join(vorrh.skel(), ".claude", "keel", "rules.md"),
		[]byte("# rules, third edition\n"), 0o644)
	changes, _ := vorrh.Update(agent, doc, false, false)
	if !has(changes, ".claude/keel/rules.md", "conflict") {
		t.Errorf("edited home: %+v", changes)
	}
	kept, _ := os.ReadFile(rules)
	if string(kept) != "# my own rules\n" {
		t.Error("the home's own copy was overwritten")
	}
}

// updateForce checks that force overwrites an edited copy.
func updateForce(t *testing.T, vorrh Vorrh, agent Agent) {
	changes, _ := vorrh.Update(agent, doc, true, false)
	if !has(changes, ".claude/keel/rules.md", "updated") {
		t.Errorf("force: %+v", changes)
	}
}

// updateKeepsHerLines checks that rewriting the keel block keeps a line added
// below it.
func updateKeepsHerLines(t *testing.T, vorrh Vorrh, agent Agent) {
	local := filepath.Join(agent.home, "CLAUDE.local.md")
	text, _ := os.ReadFile(local)
	os.WriteFile(local, append(text, "\nher line.\n"...), 0o644)
	vorrh.Update(agent, doc, false, false)
	text, _ = os.ReadFile(local)
	if !strings.HasSuffix(string(text), "\nher line.\n") ||
		strings.Count(string(text), beginMark) != 1 {
		t.Errorf("rewrite: %s", text)
	}
}

// updateDry adds a skel file and checks that a dry run reports it without
// writing it.
func updateDry(t *testing.T, vorrh Vorrh, agent Agent) {
	os.WriteFile(filepath.Join(vorrh.skel(), "new.txt"), []byte("n"), 0o644)
	changes, _ := vorrh.Update(agent, doc, false, true)
	if !has(changes, "new.txt", "written") {
		t.Errorf("dry: %+v", changes)
	}
	newFile := filepath.Join(agent.home, ".claude", "new.txt")
	if _, err := os.Stat(newFile); err == nil {
		t.Error("dry run wrote a file")
	}
}

func has(changes []Change, path, what string) bool {
	for _, change := range changes {
		if change.path == path && strings.HasPrefix(change.what, what) {
			return true
		}
	}
	return false
}

func TestImport(t *testing.T) {
	vorrh := tempVorrh(t)
	old, oldData := importSource(t)
	agent, changes, conflicts, err := vorrh.Import("imported", "", old,
		oldData, doc, when, false)
	if err != nil {
		t.Fatal(err)
	}
	theme := filepath.Join(agent.data, "themes", "t.md")
	if _, err := os.Stat(theme); err != nil {
		t.Error("the record came along")
	}
	link, err := os.Readlink(filepath.Join(agent.home, "link.md"))
	if err != nil || link != "CLAUDE.local.md" {
		t.Error("links are copied as links")
	}
	local, _ := os.ReadFile(filepath.Join(agent.home, "CLAUDE.local.md"))
	if !strings.HasPrefix(string(local), beginMark) ||
		!strings.HasSuffix(string(local),
			"# imported\n\nits own rules.\n") {
		t.Errorf("his words below keel's block:\n%s", local)
	}
	importConflictKeys(t, conflicts)
	if has(changes, "settings.local.json", "updated") {
		t.Error("their settings were overwritten")
	}
	report, _ := os.ReadFile(filepath.Join(agent.data, "keel", "import.md"))
	if !strings.Contains(string(report), "hooks.PreCompact") ||
		!strings.Contains(string(report), "nothing at the source") {
		t.Errorf("report:\n%s", report)
	}
	got, _ := os.ReadFile(filepath.Join(old, "CLAUDE.local.md"))
	if string(got) != "# imported\n\nits own rules.\n" {
		t.Error("the source was changed")
	}
	if _, _, _, err := vorrh.Import("ghost", "", filepath.Join(old, "nope"),
		"", doc, when, false); err == nil {
		t.Error("nothing to import")
	}
}

// importSource creates an old home with settings, a local file and a symlink,
// plus an old record. It returns both directories.
func importSource(t *testing.T) (old, oldData string) {
	old = t.TempDir()
	os.MkdirAll(filepath.Join(old, ".claude"), 0o755)
	os.WriteFile(filepath.Join(old, ".claude", "settings.local.json"),
		[]byte(`{"autoMemoryDirectory": "/elsewhere/memory",
  "hooks": {"PreCompact": [{"matcher": "manual", "hooks": [
    {"type": "command", "command": "/old/keel seam"}]}]},
  "permissions": {"allow": ["Bash(ls)"]}}`), 0o644)
	os.WriteFile(filepath.Join(old, "CLAUDE.local.md"),
		[]byte("# imported\n\nits own rules.\n"), 0o644)
	os.Symlink("CLAUDE.local.md", filepath.Join(old, "link.md"))
	oldData = t.TempDir()
	os.MkdirAll(filepath.Join(oldData, "themes"), 0o755)
	os.WriteFile(filepath.Join(oldData, "themes", "t.md"), []byte("t"),
		0o644)
	return old, oldData
}

// importConflictKeys checks that exactly the settings both sides set
// differently are reported.
func importConflictKeys(t *testing.T, conflicts []Conflict) {
	keys := map[string]bool{}
	for _, conflict := range conflicts {
		keys[conflict.key] = true
	}
	if !keys["autoMemoryDirectory"] || !keys["hooks.PreCompact"] ||
		keys["permissions"] || keys["env"] {
		t.Errorf("conflicts: %+v", conflicts)
	}
}

func TestNeighborhood(t *testing.T) {
	vorrh := tempVorrh(t)
	_, _, err := vorrh.AddSession("r1", "menlo-park", doc, when, false)
	if err == nil {
		t.Error("a neighborhood must exist first")
	}
	if err := vorrh.CreateNeighborhood("menlo-park"); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(vorrh.hoodSkel("menlo-park"), ".claude"), 0o755)
	os.WriteFile(
		filepath.Join(vorrh.hoodSkel("menlo-park"), ".claude", "review.md"),
		[]byte("review rules for __NAME__ in __HOOD__\n"), 0o644)
	agent, changes, err := vorrh.AddSession("r1", "menlo-park", doc, when, false)
	if err != nil {
		t.Fatal(err)
	}
	if agent.home != filepath.Join(vorrh.Hood("menlo-park"), "homes", "r1") ||
		agent.data != filepath.Join(vorrh.root, "data", "menlo-park", "r1") {
		t.Errorf("paths: %+v", agent)
	}
	if !has(changes, ".claude/review.md", "written") {
		t.Errorf("overlay: %+v", changes)
	}
	got, _ := os.ReadFile(filepath.Join(agent.home, ".claude", "review.md"))
	if string(got) != "review rules for r1 in menlo-park\n" {
		t.Errorf("overlay tokens: %q", got)
	}
	if err := vorrh.CreateNeighborhood("menlo-park"); err == nil {
		t.Error("twice")
	}
}

func TestRegisterParse(t *testing.T) {
	vorrh := Vorrh{root: t.TempDir()}
	os.MkdirAll(filepath.Dir(vorrh.registerFile()), 0o755)
	os.WriteFile(vorrh.registerFile(), []byte("# header\nbad line\n"), 0o644)
	if _, err := vorrh.Agents(); err == nil {
		t.Error("a bad line is an error naming it")
	}
	if agents, err := (Vorrh{root: t.TempDir()}).Agents(); err != nil ||
		agents != nil {
		t.Error("no register is no agents")
	}
}

// gitOut returns a git command's stdout.
func gitOut(repo string, args ...string) (string, error) {
	out, err := exec.Command("git",
		append([]string{"-C", repo}, args...)...).Output()
	return strings.TrimRight(string(out), "\n"), err
}

// TestSkelIsAPictureOfTheHome checks that files outside .claude in the skel,
// here a game config, land at the same path in the home with tokens filled.
func TestSkelIsAPictureOfTheHome(t *testing.T) {
	vorrh := tempVorrh(t)
	os.MkdirAll(filepath.Join(vorrh.skel(), ".config", "game"), 0o755)
	os.WriteFile(filepath.Join(vorrh.skel(), ".config", "game", "config"),
		[]byte("# game: __NAME__'s own config\nlint width 80\n"), 0o644)
	os.WriteFile(filepath.Join(vorrh.skel(), ".claude", "settings.json"),
		[]byte(`{"env": {"KEEL_ROOT": "__DATA__", "GAME_HOME": "__HOME__"}}
`), 0o644)
	agent, _, err := vorrh.AddSession("vera", "", doc, time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(agent.home, ".config", "game", "config"))
	if err != nil || string(got) != "# game: vera's own config\nlint width 80\n" {
		t.Errorf("game config in the home: %q %v", got, err)
	}
	settings, _ := os.ReadFile(filepath.Join(agent.home, ".claude", "settings.json"))
	if !strings.Contains(string(settings), `"GAME_HOME": "`+agent.home+`"`) {
		t.Errorf("GAME_HOME is the home:\n%s", settings)
	}
}

// TestSkelGitConfigIsTheAgents checks that a git config in the skel is
// installed in the home with the name filled in, and git can read it.
func TestSkelGitConfigIsTheAgents(t *testing.T) {
	vorrh := tempVorrh(t)
	os.MkdirAll(filepath.Join(vorrh.skel(), ".config", "git"), 0o755)
	os.WriteFile(filepath.Join(vorrh.skel(), ".config", "git", "config"),
		[]byte("[user]\n\tname = __NAME__\n\temail = __NAME__@__HOOD__\n"),
		0o644)
	agent, _, err := vorrh.AddSession("vera", "", doc, time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(agent.home, ".config", "git", "config")
	out, err := exec.Command("git", "config", "--file", file,
		"user.name").Output()
	if err != nil || strings.TrimSpace(string(out)) != "vera" {
		t.Errorf("git reads the laid config: %q %v", out, err)
	}
}
