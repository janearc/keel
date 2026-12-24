package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/keel/homes"
)

// homesVorrh is a temporary vorrh with git limited to the temp directories.
func homesVorrh(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return tempVorrh(t)
}

// homesNoVorrh makes sure keel cannot find a vorrh.
func homesNoVorrh(t *testing.T) {
	t.Helper()
	t.Setenv("KEEL_VORRH", "")
	t.Setenv("HOME", t.TempDir())
	saved := vorrh
	vorrh = ""
	t.Cleanup(func() { vorrh = saved })
}

// TestHomesVorrhRoot checks the order for finding the vorrh: KEEL_VORRH, then
// the path set at build time, then the one whose bin/ holds the running binary
// (none for a test binary). keel never looks for a vorrh under the home
// directory.
func TestHomesVorrhRoot(t *testing.T) {
	homesNoVorrh(t)
	if got := vorrhRoot(); got != "" {
		t.Errorf("none: %q", got)
	}
	userHome := os.Getenv("HOME")
	under := filepath.Join(userHome, "vorrh")
	os.MkdirAll(filepath.Join(under, "config"), 0o755)
	if got := vorrhRoot(); got != "" {
		t.Errorf("a vorrh under the home directory is not looked for: %q",
			got)
	}
	baked := t.TempDir()
	vorrh = baked
	if got := vorrhRoot(); got != baked {
		t.Errorf("made in: %q", got)
	}
	given := t.TempDir()
	t.Setenv("KEEL_VORRH", given)
	if got := vorrhRoot(); got != given {
		t.Errorf("from the environment: %q", got)
	}
}

// homesRegister writes an agent register into a vorrh.
func homesRegister(t *testing.T, root string, lines ...string) {
	t.Helper()
	os.MkdirAll(filepath.Join(root, "config"), 0o755)
	body := strings.Join(lines, "\n") + "\n"
	err := os.WriteFile(filepath.Join(root, "config", "agents"),
		[]byte(body), 0o644)
	if err != nil {
		t.Fatal(err)
	}
}

// homesLine is one agent's line in the register.
func homesLine(name, home, data string) string {
	return strings.Join([]string{name, "", home, data,
		"2026-10-12T09:00:00Z"}, "\t")
}

// TestHomesCallerAgentWithoutVorrh checks that with no vorrh there is no
// calling agent, even if a register exists under the working directory.
func TestHomesCallerAgentWithoutVorrh(t *testing.T) {
	homesNoVorrh(t)
	cwd := t.TempDir()
	t.Chdir(cwd)
	here, _ := os.Getwd()
	homesRegister(t, ".", homesLine("lost", here, filepath.Join(here, "d")))
	if agent, ok := callerAgent(); ok {
		t.Errorf("a caller without a vorrh: %+v", agent)
	}
}

// TestHomesCallerAgent checks that the calling agent is identified by the
// working directory.
func TestHomesCallerAgent(t *testing.T) {
	root := homesVorrh(t)
	home := filepath.Join(root, "homes", "ann")
	os.MkdirAll(filepath.Join(home, "sub"), 0o755)
	homesRegister(t, root, homesLine("ann", home, filepath.Join(root, "d")))
	t.Chdir(filepath.Join(home, "sub"))
	if agent, ok := callerAgent(); !ok || agent.Name() != "ann" {
		t.Errorf("in a home: %+v %v", agent, ok)
	}
	t.Chdir(root)
	if agent, ok := callerAgent(); ok {
		t.Errorf("outside a home: %+v", agent)
	}
}

// TestHomesCallerAgentWithoutCwd checks that when the working directory is
// unknown there is no calling agent, even if a home is registered as ".".
func TestHomesCallerAgentWithoutCwd(t *testing.T) {
	root := homesVorrh(t)
	homesRegister(t, root, homesLine("dot", ".", filepath.Join(root, "d")))
	gone := t.TempDir()
	t.Chdir(gone)
	os.Remove(gone)
	if _, err := os.Getwd(); err == nil {
		t.Skip("the working directory is known after it is removed")
	}
	if agent, ok := callerAgent(); ok {
		t.Errorf("no working directory: %+v", agent)
	}
}

// TestHomesPrintChanges checks that an update is summarized by kind, listing
// only the kinds that happened: here edited settings, a new skel file and an
// unchanged keel doc.
func TestHomesPrintChanges(t *testing.T) {
	root := homesVorrh(t)
	theVorrh, err := homes.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 12, 15, 0, 0, 0, time.UTC)
	agent, _, err := theVorrh.AddSession("ann", "", keelDoc, now, false)
	if err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(agent.Home(), ".claude", "settings.json")
	os.WriteFile(settings, []byte("{\"mine\": true}\n"), 0o644)
	rules := filepath.Join(root, "config", "skel", ".claude", "rules.md")
	os.WriteFile(rules, []byte("# rules\n"), 0o644)
	changes, err := theVorrh.Update(agent, keelDoc, false, false)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printChanges(&out, changes, false)
	want := "    conflict  .claude/settings.json  (kept the home's own)\n" +
		"    1 written\n    1 unchanged\n"
	if out.String() != want {
		t.Errorf("changes:\n%s\nwant:\n%s", out.String(), want)
	}
	// The negative case: a dry run writes nothing and says so.
	out.Reset()
	printChanges(&out, changes, true)
	want = "    conflict  .claude/settings.json  (would keep the home's " +
		"own)\n    1 would be written\n    1 would be unchanged\n"
	if out.String() != want {
		t.Errorf("dry changes:\n%s\nwant:\n%s", out.String(), want)
	}
}

// TestHomesAddSession checks that add-session requires a name and valid flags,
// and that a dry run creates nothing.
func TestHomesAddSession(t *testing.T) {
	root := homesVorrh(t)
	now := time.Date(2026, 10, 12, 15, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	for _, args := range [][]string{nil, {"--dry-run"}, {"ann", "--bogus"},
		{"ann", "--neighborhood"}} {
		err := addSession(&out, args, now)
		if err == nil || !strings.Contains(err.Error(),
			"keel add-session NAME") && !strings.Contains(err.Error(),
			"needs an argument") &&
			!strings.Contains(err.Error(), "unknown flag") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "homes", "ann")); err == nil {
		t.Error("a refused add-session carved a home")
	}
	out.Reset()
	if err := addSession(&out, []string{"ann", "--dry-run"}, now); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "would carve ann\n") {
		t.Errorf("dry run:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(root, "homes", "ann")); err == nil {
		t.Error("a dry run carved a home")
	}
	if _, err := os.Stat(filepath.Join(root, "config", "agents")); err == nil {
		t.Error("a dry run registered an agent")
	}
	out.Reset()
	if err := addSession(&out, []string{"ann"}, now); err != nil ||
		!strings.HasPrefix(out.String(), "carved ann\n") {
		t.Errorf("carve: %v\n%s", err, out.String())
	}
}

// TestHomesUpdateRefusals checks that update-agent-homes reports a missing
// vorrh, a bad flag and a bad register.
func TestHomesUpdateRefusals(t *testing.T) {
	var out bytes.Buffer
	homesNoVorrh(t)
	if err := updateHomes(&out, nil); err == nil ||
		!strings.Contains(err.Error(), "no vorrh") {
		t.Errorf("no vorrh: %v", err)
	}
	root := homesVorrh(t)
	if err := updateHomes(&out, []string{"--bogus"}); err == nil {
		t.Error("a bad flag is an error")
	}
	homesRegister(t, root, "ann only two\tfields")
	if err := updateHomes(&out, nil); err == nil ||
		!strings.Contains(err.Error(), "want five") {
		t.Errorf("a bad register: %v", err)
	}
}

// TestHomesUpdateAgents checks that an empty register is reported, that a name
// selects one agent, and that an agent that cannot be updated is named and
// skipped.
func TestHomesUpdateAgents(t *testing.T) {
	root := homesVorrh(t)
	var out bytes.Buffer
	if err := updateHomes(&out, nil); err != nil ||
		out.String() != "no agents registered\n" {
		t.Errorf("none: %v %q", err, out.String())
	}
	now := time.Date(2026, 10, 12, 15, 0, 0, 0, time.UTC)
	for _, name := range []string{"ann", "bob"} {
		if err := addSession(&out, []string{name}, now); err != nil {
			t.Fatal(err)
		}
	}
	out.Reset()
	if err := updateHomes(&out, []string{"bob"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "bob  (") ||
		strings.Contains(out.String(), "ann") {
		t.Errorf("one agent:\n%s", out.String())
	}
	// An agent whose record cannot be created.
	blocked := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocked, []byte("a file"), 0o644)
	line := homesLine("cat", filepath.Join(root, "homes", "cat"),
		filepath.Join(blocked, "data"))
	raw, _ := os.ReadFile(filepath.Join(root, "config", "agents"))
	homesRegister(t, root, strings.TrimSuffix(string(raw), "\n"), line)
	out.Reset()
	if err := updateHomes(&out, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "cat: ") ||
		strings.Contains(out.String(), "cat  (") ||
		!strings.Contains(out.String(), "bob  (") {
		t.Errorf("a failing agent:\n%s", out.String())
	}
}

// homesOld is an existing home elsewhere, with its own settings.
func homesOld(t *testing.T, settings string) string {
	t.Helper()
	old := t.TempDir()
	os.WriteFile(filepath.Join(old, "CLAUDE.local.md"), []byte("mine\n"),
		0o644)
	if settings != "" {
		os.MkdirAll(filepath.Join(old, ".claude"), 0o755)
		os.WriteFile(filepath.Join(old, ".claude", "settings.json"),
			[]byte(settings), 0o644)
	}
	return old
}

// TestHomesImportNoVorrh checks that with no vorrh an import is refused before
// anything is read or created.
func TestHomesImportNoVorrh(t *testing.T) {
	homesNoVorrh(t)
	t.Chdir(t.TempDir())
	old := homesOld(t, "")
	var out bytes.Buffer
	err := importAgent(&out, []string{"ann", "--from", old}, callsNow)
	if err == nil || !strings.Contains(err.Error(), "no vorrh") {
		t.Errorf("no vorrh: %v", err)
	}
	if _, err := os.Stat("homes"); err == nil {
		t.Error("an import with no vorrh made a home")
	}
}

// TestHomesImportRefusals checks that import-agent requires a name, a source
// and valid flags, and says what is wrong.
func TestHomesImportRefusals(t *testing.T) {
	root := homesVorrh(t)
	now := time.Date(2026, 10, 12, 15, 0, 0, 0, time.UTC)
	old := homesOld(t, "")
	var out bytes.Buffer
	usage := "keel import-agent NAME --from DIR"
	for _, args := range [][]string{
		{"--from", old},
		{"ann"},
		{"ann", "--from", old, "--bogus"},
		{"ann", "--from", old, "--data"},
	} {
		err := importAgent(&out, args, now)
		if err == nil || !strings.Contains(err.Error(), usage) &&
			!strings.Contains(err.Error(), "needs an argument") &&
			!strings.Contains(err.Error(), "unknown flag") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "homes", "ann")); err == nil {
		t.Error("a refused import carved a home")
	}
	err := importAgent(&out, []string{"ann", "--from",
		filepath.Join(old, "none")}, now)
	if err == nil || !strings.Contains(err.Error(), "nothing to import") {
		t.Errorf("a source that is not there: %v", err)
	}
	home := filepath.Join(root, "homes", "bob")
	os.MkdirAll(home, 0o755)
	os.WriteFile(filepath.Join(home, "x"), []byte("x"), 0o644)
	err = importAgent(&out, []string{"bob", "--from", old}, now)
	if err == nil || !strings.Contains(err.Error(),
		"has something in it already") {
		t.Errorf("a home with something in it: %v", err)
	}
}

// TestHomesImportReport checks that an import says where its report is and
// which settings both sides set differently. A dry run gives no report path.
func TestHomesImportReport(t *testing.T) {
	root := homesVorrh(t)
	now := time.Date(2026, 10, 12, 15, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	plain := homesOld(t, "")
	if err := importAgent(&out, []string{"ann", "--from", plain}, now); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(root, "data", "ann", "keel", "import.md")
	if !strings.Contains(out.String(), "the report is "+report+
		". nothing at "+plain+" was changed.") ||
		strings.Contains(out.String(), "settings both sides set") {
		t.Errorf("no conflicts:\n%s", out.String())
	}
	out.Reset()
	clash := homesOld(t, `{"env": {"KEEL_ROOT": "/elsewhere"}}`)
	args := []string{"bob", "--from", clash}
	if err := importAgent(&out, args, now); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "  settings both sides set, "+
		"differently:\n    settings.json env\n      theirs ") ||
		!strings.Contains(out.String(), "\n      skel   ") {
		t.Errorf("one conflict:\n%s", out.String())
	}
	out.Reset()
	args = []string{"cat", "--from", clash, "--dry-run"}
	if err := importAgent(&out, args, now); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "the report is") ||
		!strings.HasPrefix(out.String(), "would import cat from ") {
		t.Errorf("dry run:\n%s", out.String())
	}
}

// TestHomesCreateNeighborhood checks that create-neighborhood requires a name
// and valid flags, and refuses to create the same one twice.
func TestHomesCreateNeighborhood(t *testing.T) {
	root := homesVorrh(t)
	var out bytes.Buffer
	for _, args := range [][]string{nil, {"menlo", "--bogus"}} {
		if err := createNeighborhood(&out, args); err == nil {
			t.Errorf("%v must be refused", args)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "neighborhoods", "menlo")); err == nil {
		t.Error("a refused verb made a neighborhood")
	}
	if err := createNeighborhood(&out, []string{"menlo"}); err != nil {
		t.Fatal(err)
	}
	if err := createNeighborhood(&out, []string{"menlo"}); err == nil ||
		!strings.Contains(err.Error(), "exists and is not empty") {
		t.Errorf("twice: %v", err)
	}
	homesNoVorrh(t)
	if err := createNeighborhood(&out, []string{"other"}); err == nil ||
		!strings.Contains(err.Error(), "no vorrh") {
		t.Errorf("no vorrh: %v", err)
	}
}

// TestHomesRemoveNeighborhood checks that remove-neighborhood requires a name,
// describes a dry run and removes an empty neighborhood.
func TestHomesRemoveNeighborhood(t *testing.T) {
	root := homesVorrh(t)
	var out bytes.Buffer
	if err := removeNeighborhood(&out, nil); err == nil ||
		!strings.Contains(err.Error(), "keel remove-neighborhood NAME") {
		t.Errorf("no name: %v", err)
	}
	if err := createNeighborhood(&out, []string{"hedgerow"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "neighborhoods", "hedgerow")
	out.Reset()
	err := removeNeighborhood(&out, []string{"hedgerow", "--dry-run"})
	if err != nil || out.String() != "would remove "+dir+"\n" {
		t.Errorf("dry: %v %q", err, out.String())
	}
	out.Reset()
	err = removeNeighborhood(&out, []string{"hedgerow"})
	if err != nil || out.String() != "removed "+dir+"\n" {
		t.Errorf("remove: %v %q", err, out.String())
	}
	if err := removeNeighborhood(&out, []string{"hedgerow"}); err == nil {
		t.Error("removing it twice")
	}
	// With no vorrh, nothing is resolved against the working directory, even if
	// it holds a neighborhood with that name.
	t.Setenv("KEEL_VORRH", "")
	here := t.TempDir()
	stray := filepath.Join(here, "neighborhoods", "x")
	os.MkdirAll(filepath.Join(stray, "homes"), 0o755)
	t.Chdir(here)
	err = removeNeighborhood(&out, []string{"x"})
	if err == nil || !strings.Contains(err.Error(), "no vorrh") {
		t.Errorf("no vorrh: %v", err)
	}
	if _, err := os.Stat(stray); err != nil {
		t.Error("a directory under the working directory was removed")
	}
}

// TestHomesVorrhFromBinary checks that keel in a vorrh's bin/ finds that
// vorrh, after KEEL_VORRH and the path set at build time.
func TestHomesVorrhFromBinary(t *testing.T) {
	homesNoVorrh(t)
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	os.MkdirAll(filepath.Join(root, "config"), 0o755)
	exe := filepath.Join(root, "bin", "keel")
	if got := vorrhFrom(exe); got != root {
		t.Errorf("beside the binary: %q", got)
	}
	vorrh = t.TempDir()
	if got := vorrhFrom(exe); got != vorrh {
		t.Errorf("the path made in comes first: %q", got)
	}
}

// TestHomesCarveRefusals checks that add-session refuses an unknown flag, a
// flag with no value and an extra name, and creates nothing.
func TestHomesCarveRefusals(t *testing.T) {
	for want, args := range map[string][]string{
		"unknown flag":   {"ann", "--bogus"},
		"needs an":       {"ann", "--neighborhood"},
		"keel add-sessi": {"ann", "bob"},
	} {
		var out bytes.Buffer
		homesVorrh(t)
		err := addSession(&out, args, time.Now())
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", args, err)
		}
	}
}
