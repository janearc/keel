package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/keel/homes"
	"github.com/janearc/keel/themes"
)

// integrityRun runs keel integrity and returns its report and error.
func integrityRun(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := integrity(&out, args)
	return out.String(), err
}

// wants fails the test for each line missing from the report.
func wants(t *testing.T, report string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if !strings.Contains(report, line) {
			t.Errorf("report lacks %q:\n%s", line, report)
		}
	}
}

// TestIntegrityFreshCarve checks that a newly added agent has nothing to fix
// and one thing to look at, the placeholder HELLO.md, and that it is ready
// once the owner has written that file.
func TestIntegrityFreshCarve(t *testing.T) {
	rig := homesCarved(t)
	report, err := integrityRun(t, "marigold")
	if err != nil {
		t.Fatalf("%v\n%s", err, report)
	}
	wants(t, report, "marigold  ("+rig.home+")",
		"  ok    home, its repository, and record are there",
		"  ok    settings: every program its hooks run is there (0)",
		"  ok    the home matches the skel",
		"  look  the hello is keel's placeholder: write "+rig.data+
			"/wake/HELLO.md",
		"  ok    record: 0 window(s), each with its handoff",
		"  ok    the wake page builds (",
		"  0 to fix, 1 to look at")
	os.WriteFile(filepath.Join(rig.data, "wake", "HELLO.md"),
		[]byte("# hello\n\nhi.\n"), 0o644)
	report, _ = integrityRun(t)
	wants(t, report, "  ok    the hello is hers", "  ready")
}

// TestIntegrityHooks checks that a hook running a missing program, or the
// fence without its roots file, is reported to fix, and that the error says
// how many there are.
func TestIntegrityHooks(t *testing.T) {
	rig := homesCarved(t)
	bin := t.TempDir()
	fence := filepath.Join(bin, "fence")
	os.WriteFile(fence, []byte("#!/bin/sh\n"), 0o755)
	idle := filepath.Join(bin, "idle")
	os.WriteFile(idle, nil, 0o644)
	settings := `{"hooks": {"PreToolUse": [{"hooks": [` +
		`{"command": "` + fence + `"},` +
		`{"command": "` + idle + ` --hook"},` +
		`{"command": "/nowhere/keel log --hook"},` +
		`{"command": "[ -n \"$X\" ] && true"}]}]}}`
	os.WriteFile(filepath.Join(rig.home, ".claude", "settings.json"),
		[]byte(settings), 0o644)
	report, err := integrityRun(t, "marigold")
	if err == nil || err.Error() != "3 to fix" {
		t.Errorf("error %v", err)
	}
	userHome, _ := os.UserHomeDir()
	wants(t, report,
		"  fix   a hook runs "+idle+", which is not there or cannot run",
		"  fix   a hook runs /nowhere/keel, which is not there or "+
			"cannot run",
		"  fix   no "+filepath.Join(userHome, ".config", "fence", "roots")+
			": the fence refuses every Bash, Edit and Write")
	roots := filepath.Join(userHome, ".config", "fence", "roots")
	os.MkdirAll(filepath.Dir(roots), 0o755)
	os.WriteFile(roots, []byte("~/.config/fence\n"), 0o644)
	defer os.Remove(roots)
	if report, _ := integrityRun(t); strings.Contains(report,
		"the fence refuses") {
		t.Errorf("roots there:\n%s", report)
	}
}

// TestIntegrityBroken checks that settings that do not parse, a home with no
// repository and a record with no HELLO.md are each reported to fix.
func TestIntegrityBroken(t *testing.T) {
	rig := homesCarved(t)
	os.WriteFile(filepath.Join(rig.home, ".claude", "settings.json"),
		[]byte("{"), 0o644)
	os.RemoveAll(filepath.Join(rig.home, ".git"))
	os.Remove(filepath.Join(rig.data, "wake", "HELLO.md"))
	report, err := integrityRun(t, "marigold")
	if err == nil {
		t.Error("broken, and no error")
	}
	wants(t, report, "  fix   settings.json: unexpected end of JSON input",
		"  fix   the home has no repository, so nothing it writes is kept",
		"  fix   no hello at "+rig.data+"/wake/HELLO.md",
		"  fix   the wake page does not build: no wake: ")
	os.RemoveAll(rig.data)
	report, _ = integrityRun(t, "marigold")
	wants(t, report, "  fix   "+rig.data+" is not there")
}

// TestIntegrityLooks checks that a pinned session, a window with no handoff, a
// home that differs from the skel and a repository with no commits are each
// reported to look at.
func TestIntegrityLooks(t *testing.T) {
	rig := homesCarved(t)
	os.WriteFile(filepath.Join(rig.data, "keel", "SESSION"),
		[]byte("0123456789abcdef\n"), 0o644)
	os.MkdirAll(filepath.Join(rig.data, "windows"), 0o755)
	os.WriteFile(filepath.Join(rig.data, "windows", "01-window.md"),
		[]byte("<!-- window 1 -->\n"), 0o644)
	os.WriteFile(filepath.Join(rig.home, ".claude", "settings.json"),
		[]byte("{}\n"), 0o644)
	os.RemoveAll(filepath.Join(rig.home, ".git"))
	exec.Command("git", "-C", rig.home, "init", "-q").Run()
	report, _ := integrityRun(t, "marigold")
	wants(t, report,
		"  look  keel/SESSION pins 01234567: a new session started in "+
			"the home is not kept while it does",
		"  look  no handoff: window 01 is laid out and has no handoff",
		"  look  .claude/settings.json differs from the skel and is kept",
		"  look  .git/config user.email: keel update-agent-homes "+
			"marigold would say updated",
		"  look  the home's repository has no commits yet")
}

// TestIntegrityNoAgent checks that naming an agent that is not in the vorrh is
// an error, and that a vorrh with no agents says so.
func TestIntegrityNoAgent(t *testing.T) {
	tempVorrh(t)
	if report, err := integrityRun(t); err != nil ||
		report != "no agents registered\n" {
		t.Errorf("%q %v", report, err)
	}
	homesCarved(t)
	if _, err := integrityRun(t, "nobody"); err == nil ||
		err.Error() != "no agent nobody in the vorrh" {
		t.Errorf("%v", err)
	}
}

// TestIntegrityOneOfTwo checks that naming one agent reports only that agent,
// that fixes and looks are counted separately, that an empty session file
// pins nothing and that an empty hook command names no program.
func TestIntegrityOneOfTwo(t *testing.T) {
	rig := homesCarved(t)
	var out bytes.Buffer
	if err := addSession(&out, []string{"vera"}, rig.now); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(rig.home, ".claude", "settings.json"),
		[]byte(`{"hooks": {"Stop": [{"hooks": [{"command": ""}]}]}}`),
		0o644)
	os.WriteFile(filepath.Join(rig.data, "keel", "SESSION"), nil, 0o644)
	report, err := integrityRun(t, "marigold")
	if strings.Contains(report, "vera  (") || err != nil {
		t.Errorf("named marigold: %v\n%s", err, report)
	}
	wants(t, report, "  ok    settings: every program its hooks run "+
		"is there (0)", "  0 to fix, 2 to look at")
	if strings.Contains(report, "pins") {
		t.Errorf("an empty session file pins:\n%s", report)
	}
	os.WriteFile(filepath.Join(rig.home, ".claude", "settings.json"),
		[]byte("{"), 0o644)
	os.WriteFile(filepath.Join(rig.data, "wake", "HELLO.md"),
		[]byte("# hello\n"), 0o644)
	report, err = integrityRun(t, "marigold")
	wants(t, report, "  1 to fix, 1 to look at")
	if err == nil || err.Error() != "1 to fix" {
		t.Errorf("one to fix: %v", err)
	}
}

// TestIntegrityEdges checks that a program this user can run passes whatever
// its other mode bits, that a skel that cannot be read is reported to look at,
// and that an unreadable agent list, or no vorrh, is an error.
func TestIntegrityEdges(t *testing.T) {
	rig := homesCarved(t)
	ran := filepath.Join(t.TempDir(), "runs")
	os.WriteFile(ran, []byte("#!/bin/sh\n"), 0o500)
	os.WriteFile(filepath.Join(rig.home, ".claude", "settings.json"),
		[]byte(`{"hooks": {"Stop": [{"hooks": [{"command": "`+ran+
			`"}]}]}}`), 0o644)
	report, _ := integrityRun(t, "marigold")
	wants(t, report, "  ok    settings: every program its hooks run "+
		"is there (1)")
	skel := filepath.Join(rig.root, "config", "skel", ".claude",
		"settings.json")
	if os.Geteuid() != 0 {
		os.Chmod(skel, 0o000)
		report, _ = integrityRun(t, "marigold")
		os.Chmod(skel, 0o644)
		wants(t, report, "  look  the skel could not be compared: ")
	}
	register := filepath.Join(rig.root, "config", "agents")
	os.Remove(register)
	os.Mkdir(register, 0o755)
	if _, err := integrityRun(t); err == nil {
		t.Error("an agent list that cannot be read")
	}
	t.Setenv("KEEL_VORRH", "")
	saved := vorrh
	vorrh = ""
	defer func() { vorrh = saved }()
	if _, err := integrityRun(t); err == nil ||
		!strings.Contains(err.Error(), "no vorrh") {
		t.Errorf("no vorrh: %v", err)
	}
}

// TestIntegrityWakeCap checks that a wake page exactly as long as a hook can
// deliver passes, and that one character more is reported to look at.
func TestIntegrityWakeCap(t *testing.T) {
	rig := homesCarved(t)
	hello := filepath.Join(rig.data, "wake", "HELLO.md")
	record := agentPaths(homesAgent(t, "marigold"))
	var page bytes.Buffer
	wake(record, &page)
	base := len([]rune(page.String()))
	raw, _ := os.ReadFile(hello)
	pad := strings.Repeat("x", hookCap-base)
	os.WriteFile(hello, []byte(strings.TrimRight(string(raw), "\n")+
		pad+"\n"), 0o644)
	if found := integrityWake(record); found[0].level != "ok" {
		t.Errorf("at the cap: %+v", found)
	}
	os.WriteFile(hello, []byte(strings.TrimRight(string(raw), "\n")+
		pad+"x\n"), 0o644)
	if found := integrityWake(record); found[0].level != "look" {
		t.Errorf("one over: %+v", found)
	}
}

// homesAgent returns the registered agent with that name.
func homesAgent(t *testing.T, name string) homes.Agent {
	t.Helper()
	theVorrh, err := needVorrh()
	if err != nil {
		t.Fatal(err)
	}
	agents, _ := theVorrh.Agents()
	for _, agent := range agents {
		if agent.Name() == name {
			return agent
		}
	}
	t.Fatalf("no %s", name)
	return noAgent
}

// TestIntegrityWritesNothing checks that building the wake page for the check
// writes nothing, including the themes file that wake writes beside the page.
func TestIntegrityWritesNothing(t *testing.T) {
	rig := homesCarved(t)
	record := agentPaths(homesAgent(t, "marigold"))
	if _, err := themes.Open(themesDir(record), "one", "words",
		rig.now); err != nil {
		t.Fatal(err)
	}
	integrityRun(t, "marigold")
	file := filepath.Join(record.handoffs, "themes.md")
	if _, err := os.Stat(file); err == nil {
		t.Errorf("integrity wrote %s", file)
	}
	var page bytes.Buffer
	wake(record, &page)
	if _, err := os.Stat(file); err != nil {
		t.Errorf("wake did not write %s: %v", file, err)
	}
}

// TestIntegrityLocalHooks checks that a hook whose program is a directory is
// reported to fix, that hooks in the local settings file are read, and that a
// local file that does not parse is reported to fix.
func TestIntegrityLocalHooks(t *testing.T) {
	rig := homesCarved(t)
	dir := t.TempDir()
	local := filepath.Join(rig.home, ".claude", "settings.local.json")
	os.WriteFile(local, []byte(`{"hooks": {"Stop": [{"hooks": [`+
		`{"command": "`+dir+` --hook"},`+
		`{"command": "/nowhere/local"}]}]}}`), 0o644)
	report, _ := integrityRun(t, "marigold")
	wants(t, report,
		"  fix   a hook runs "+dir+", which is not there or cannot run",
		"  fix   a hook runs /nowhere/local, which is not there or "+
			"cannot run")
	os.WriteFile(local, []byte("{"), 0o644)
	report, _ = integrityRun(t, "marigold")
	wants(t, report,
		"  fix   settings.local.json: unexpected end of JSON input")
}
