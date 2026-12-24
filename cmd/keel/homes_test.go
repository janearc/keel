package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tempVorrh makes a temporary vorrh with the one skel file the tests need.
func tempVorrh(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	skel := filepath.Join(root, "config", "skel", ".claude")
	os.MkdirAll(skel, 0o755)
	os.WriteFile(filepath.Join(skel, "settings.json"),
		[]byte(`{"env": {"KEEL_ROOT": "__DATA__"}}`+"\n"), 0o644)
	t.Setenv("KEEL_VORRH", root)
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	t.Setenv("KEEL_ROOT", "")
	t.Setenv("KEEL_WAKE", "")
	t.Setenv("KEEL_SID", "x")
	t.Setenv("GIT_CONFIG_GLOBAL", signerConfig(t))
	return root
}

// signerConfig writes a global git config with a user name, which adding an
// agent needs, and nothing else: no email address and no key.
func signerConfig(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(file, []byte("[user]\n\tname = test signer\n"),
		0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// homesRig is a temporary vorrh with the agent marigold in it.
type homesRig struct {
	root, home, data string
	now              time.Time
	out              bytes.Buffer
}

// homesCarved adds marigold to a temporary vorrh and checks the report and
// the keel.md written to the agent's home.
func homesCarved(t *testing.T) *homesRig {
	t.Helper()
	rig := &homesRig{root: tempVorrh(t)}
	rig.now = time.Date(2026, 10, 12, 15, 0, 0, 0, time.UTC)
	if err := addSession(&rig.out, []string{"marigold"}, rig.now); err != nil {
		t.Fatal(err)
	}
	rig.home = filepath.Join(rig.root, "homes", "marigold")
	rig.data = filepath.Join(rig.root, "data", "marigold")
	report := rig.out.String()
	if !strings.Contains(report, "carved marigold\n  home    "+rig.home) ||
		!strings.Contains(report,
			"next: write "+rig.data+"/wake/HELLO.md") {
		t.Errorf("add-session:\n%s", rig.out.String())
	}
	doc, _ := os.ReadFile(filepath.Join(rig.home, ".claude", "keel",
		"keel.md"))
	if !strings.Contains(string(doc), "# keel, for marigold") ||
		!strings.Contains(string(doc),
			"read "+rig.data+"/keel/handoffs/now.md") ||
		strings.Contains(string(doc), "__") {
		t.Errorf("keel.md:\n%s", doc)
	}
	return rig
}

// homesCheckCaller checks that keel identifies the calling agent from the
// working directory.
func homesCheckCaller(t *testing.T, rig *homesRig) {
	t.Helper()
	sub := filepath.Join(rig.home, "scratch")
	os.MkdirAll(sub, 0o755)
	t.Chdir(sub)
	place, err := resolve()
	if err != nil || place.root != rig.data ||
		wakeDir(place) != filepath.Join(rig.data, "wake") {
		t.Errorf("resolve in a home: %+v %v", place, err)
	}
	t.Chdir(rig.root)
}

// homesCheckRefused checks that adding an agent twice, or into a home that is
// not empty, is refused with an error naming the command to use instead.
func homesCheckRefused(t *testing.T, rig *homesRig) {
	t.Helper()
	err := addSession(&rig.out, []string{"marigold"}, rig.now)
	if err == nil || !strings.Contains(err.Error(), "update-agent-homes") {
		t.Errorf("twice: %v", err)
	}
	oldHome := filepath.Join(rig.root, "homes", "old")
	os.MkdirAll(oldHome, 0o755)
	os.WriteFile(filepath.Join(oldHome, "x"), []byte("x"), 0o644)
	err = addSession(&rig.out, []string{"old"}, rig.now)
	if err == nil ||
		!strings.Contains(err.Error(), "keel import-agent old") {
		t.Errorf("not empty: %v", err)
	}
}

// homesCheckUpdate checks that an update with nothing to change says so.
func homesCheckUpdate(t *testing.T, rig *homesRig) {
	t.Helper()
	rig.out.Reset()
	if err := updateHomes(&rig.out, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rig.out.String(), "marigold  ("+rig.home+")") ||
		!strings.Contains(rig.out.String(), "unchanged") {
		t.Errorf("update:\n%s", rig.out.String())
	}
}

// homesCheckHood checks creating a neighborhood and adding an agent to it.
func homesCheckHood(t *testing.T, rig *homesRig) {
	t.Helper()
	rig.out.Reset()
	if err := createNeighborhood(&rig.out, []string{"menlo-park"}); err != nil {
		t.Fatal(err)
	}
	hood := []string{"r1", "--neighborhood", "menlo-park"}
	if err := addSession(&rig.out, hood, rig.now); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rig.out.String(), filepath.Join(rig.root,
		"neighborhoods", "menlo-park", "homes", "r1")) {
		t.Errorf("neighborhood:\n%s", rig.out.String())
	}
}

// homesCheckImport checks that a dry-run import writes no home, and that an
// import needs --from.
func homesCheckImport(t *testing.T, rig *homesRig) {
	t.Helper()
	rig.out.Reset()
	old := t.TempDir()
	os.WriteFile(filepath.Join(old, "CLAUDE.local.md"), []byte("mine\n"),
		0o644)
	record := t.TempDir()
	for _, name := range []string{"windows/99-window.md",
		"windows/100-window.md", "memories/99-memories.md", "compost.md"} {
		os.MkdirAll(filepath.Dir(filepath.Join(record, name)), 0o755)
		os.WriteFile(filepath.Join(record, name), nil, 0o644)
	}
	dry := []string{"imported", "--from", old, "--data", record,
		"--dry-run"}
	if err := importAgent(&rig.out, dry, rig.now); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"would import imported from " + old,
		"windows   2 files, 2 windows, 99 to 100",
		"memories  1 files", "    compost.md"} {
		if !strings.Contains(rig.out.String(), want) {
			t.Errorf("import: %q is not in\n%s", want, rig.out.String())
		}
	}
	imported := filepath.Join(rig.root, "homes", "imported")
	if _, err := os.Stat(imported); err == nil {
		t.Error("a dry import wrote a home")
	}
	if err := importAgent(&rig.out, []string{"imported"}, rig.now); err == nil {
		t.Error("import needs --from")
	}
}

func TestCarvingVerbs(t *testing.T) {
	rig := homesCarved(t)
	homesCheckCaller(t, rig)
	homesCheckRefused(t, rig)
	homesCheckUpdate(t, rig)
	homesCheckHood(t, rig)
	homesCheckImport(t, rig)
}

func TestNoVorrh(t *testing.T) {
	t.Setenv("KEEL_VORRH", "")
	saved := vorrh
	vorrh = ""
	defer func() { vorrh = saved }()
	t.Setenv("HOME", t.TempDir())
	var out bytes.Buffer
	if err := addSession(&out, []string{"x"}, time.Now()); err == nil ||
		!strings.Contains(err.Error(), "no vorrh") {
		t.Errorf("no vorrh: %v", err)
	}
}
