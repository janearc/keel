package homes

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// read returns a file's text, or "" if it cannot be read.
func read(file string) string {
	raw, _ := os.ReadFile(file)
	return string(raw)
}

// TestPlaceLore checks that lore is written when there is none, left alone when
// it matches, and refused when it differs unless replace is set. A dry run
// writes nothing.
func TestPlaceLore(test *testing.T) {
	file := filepath.Join(test.TempDir(), "in", "lore.md")
	steps := []struct {
		text          string
		replace, dry  bool
		what, onDisk  string
		refusedAsDiff bool
	}{
		{"a", false, true, "written", "", false},
		{"a", false, false, "written", "a", false},
		{"a", false, false, "unchanged", "a", false},
		{"b", false, false, "", "a", true},
		{"b", true, true, "updated", "a", false},
		{"b", true, false, "updated", "b", false},
	}
	for at, step := range steps {
		what, err := placeLore(file, []byte(step.text), step.replace,
			step.dry)
		if what != step.what || read(file) != step.onDisk ||
			errors.Is(err, ErrLoreDiffers()) != step.refusedAsDiff ||
			(err != nil) != step.refusedAsDiff {
			test.Errorf("step %d: %q %v, on disk %q", at, what, err,
				read(file))
		}
	}
}

// TestPlaceLoreUnreadable checks that an unreadable lore file is an error, not
// ErrLoreDiffers, and that a directory that cannot be created is reported.
func TestPlaceLoreUnreadable(test *testing.T) {
	dir := test.TempDir()
	if _, err := placeLore(dir, []byte("a"), true, false); err == nil ||
		errors.Is(err, ErrLoreDiffers()) {
		test.Errorf("a directory in the way: %v", err)
	}
	if os.Geteuid() == 0 {
		return
	}
	shut := filepath.Join(dir, "shut")
	os.Mkdir(shut, 0o555)
	defer os.Chmod(shut, 0o755)
	_, err := placeLore(filepath.Join(shut, "keel", "lore.md"),
		[]byte("a"), false, false)
	if err == nil || !strings.HasPrefix(err.Error(), "mkdir ") {
		test.Errorf("a directory it may not write in: %v", err)
	}
}

// TestSetLore checks that an agent's lore is written and included in its keel
// block, and that the text below the block stays.
func TestSetLore(test *testing.T) {
	vorrh := tempVorrh(test)
	agent, _, err := vorrh.AddSession("cryptid", "", doc, when, false)
	if err != nil {
		test.Fatal(err)
	}
	local := filepath.Join(agent.Home(), "CLAUDE.local.md")
	os.WriteFile(local, []byte(read(local)+"its own words\n"), 0o644)
	changes, err := vorrh.SetLore(agent, []byte("who it is\n"), false,
		false)
	if err != nil || !has(changes, ".claude/keel/lore.md", "written") ||
		!has(changes, "CLAUDE.local.md", "updated") {
		test.Fatalf("%v %v", changes, err)
	}
	if read(agent.LoreFile()) != "who it is\n" ||
		!strings.Contains(read(local), "@.claude/keel/lore.md\n") ||
		!strings.HasSuffix(read(local), "its own words\n") {
		test.Errorf("lore %q, local:\n%s", read(agent.LoreFile()),
			read(local))
	}
	again, err := vorrh.SetLore(agent, []byte("who it is\n"), false,
		false)
	if err != nil || len(again) != 1 ||
		!has(again, ".claude/keel/lore.md", "unchanged") {
		test.Errorf("the same text again: %v %v", again, err)
	}
}

// TestSetLoreRefusals checks that different lore returns ErrLoreDiffers without
// writing, and that an unreadable CLAUDE.local.md is an error.
func TestSetLoreRefusals(test *testing.T) {
	vorrh := tempVorrh(test)
	agent, _, err := vorrh.AddSession("cryptid", "", doc, when, false)
	if err != nil {
		test.Fatal(err)
	}
	vorrh.SetLore(agent, []byte("a"), false, false)
	if _, err := vorrh.SetLore(agent, []byte("b"), false,
		false); !errors.Is(err, ErrLoreDiffers()) ||
		read(agent.LoreFile()) != "a" {
		test.Errorf("different text: %v %q", err, read(agent.LoreFile()))
	}
	local := filepath.Join(agent.Home(), "CLAUDE.local.md")
	os.Remove(local)
	os.Mkdir(local, 0o755)
	if _, err := vorrh.SetLore(agent, []byte("c"), true,
		false); err == nil {
		test.Error("a CLAUDE.local.md that is a directory")
	}
}

// TestSetLoreLeavesAStaleBlock checks that a dry run or unchanged lore does not
// touch CLAUDE.local.md, even if its block lacks the lore. update-agent-homes
// is what repairs the block.
func TestSetLoreLeavesAStaleBlock(test *testing.T) {
	vorrh := tempVorrh(test)
	agent, _, err := vorrh.AddSession("cryptid", "", doc, when, false)
	if err != nil {
		test.Fatal(err)
	}
	vorrh.SetLore(agent, []byte("a"), false, false)
	local := filepath.Join(agent.Home(), "CLAUDE.local.md")
	stale := strings.Replace(read(local), "@.claude/keel/lore.md\n", "",
		1)
	os.WriteFile(local, []byte(stale), 0o644)
	for _, call := range []struct {
		text         string
		replace, dry bool
	}{{"a", false, false}, {"b", true, true}} {
		if _, err := vorrh.SetLore(agent, []byte(call.text),
			call.replace, call.dry); err != nil || read(local) != stale {
			test.Errorf("%+v: %v\n%s", call, err, read(local))
		}
	}
}

// TestPlaceLoreModes checks that new lore files and directories get the same
// modes as other files in a home.
func TestPlaceLoreModes(test *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	file := filepath.Join(test.TempDir(), "keel", "lore.md")
	if _, err := placeLore(file, []byte("a"), false, false); err != nil {
		test.Fatal(err)
	}
	dir, _ := os.Stat(filepath.Dir(file))
	laid, _ := os.Stat(file)
	if dir.Mode().Perm() != 0o755 || laid.Mode().Perm() != 0o644 {
		test.Errorf("modes %v %v", dir.Mode(), laid.Mode())
	}
}

// TestSetLoreDry checks that a dry run reports the write and changes nothing,
// including the keel block.
func TestSetLoreDry(test *testing.T) {
	vorrh := tempVorrh(test)
	agent, _, err := vorrh.AddSession("cryptid", "", doc, when, false)
	if err != nil {
		test.Fatal(err)
	}
	local := read(filepath.Join(agent.Home(), "CLAUDE.local.md"))
	changes, err := vorrh.SetLore(agent, []byte("x"), false, true)
	if err != nil || len(changes) != 1 ||
		!has(changes, ".claude/keel/lore.md", "written") ||
		read(agent.LoreFile()) != "" ||
		read(filepath.Join(agent.Home(), "CLAUDE.local.md")) != local {
		test.Errorf("%v %v", changes, err)
	}
}

// TestSetHoodLore checks that a neighborhood's lore goes to claude.local.md in
// its directory, where Claude Code reads it from above every home. A missing
// neighborhood or invalid name is refused.
func TestSetHoodLore(test *testing.T) {
	vorrh := tempVorrh(test)
	if err := vorrh.CreateNeighborhood("ambergris"); err != nil {
		test.Fatal(err)
	}
	change, err := vorrh.SetHoodLore("ambergris", []byte("where\n"),
		false, false)
	file := filepath.Join(vorrh.Hood("ambergris"), "claude.local.md")
	if err != nil || change.What() != "written" ||
		change.Path() != "neighborhoods/ambergris/claude.local.md" ||
		read(file) != "where\n" || vorrh.HoodLoreFile("ambergris") != file {
		test.Errorf("%+v %v %q", change, err, read(file))
	}
	for _, hood := range []string{"nowhere", "../up", ""} {
		if _, err := vorrh.SetHoodLore(hood, []byte("x"), false,
			false); err == nil {
			test.Errorf("%q was not refused", hood)
		}
	}
}
