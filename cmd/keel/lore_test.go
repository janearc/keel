package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// loreSource commits a lore file to a repository of its own, the usual way one
// is drafted, and returns the file and the short commit.
func loreSource(test *testing.T, text string) (string, string) {
	test.Helper()
	dir := test.TempDir()
	file := filepath.Join(dir, "cryptid.md")
	os.WriteFile(file, []byte(text), 0o644)
	for _, step := range [][]string{{"init", "-q"},
		{"-c", "user.name=p", "-c", "user.email=p@x", "-c",
			"commit.gpgsign=false", "commit", "-q", "--allow-empty",
			"-m", "first"},
		{"add", "cryptid.md"},
		{"-c", "user.name=p", "-c", "user.email=p@x", "-c",
			"commit.gpgsign=false", "commit", "-q", "-m", "lore"}} {
		if err := exec.Command("git", append([]string{"-C", dir},
			step...)...).Run(); err != nil {
			test.Fatal(err)
		}
	}
	return file, gitText(test, dir, "rev-parse", "--short", "HEAD")
}

// lore runs keel lore and returns what it printed and its error.
func lore(args ...string) (string, error) {
	var out bytes.Buffer
	err := loreVerb(&out, args)
	return out.String(), err
}

// TestLoreForAnAgent checks that an agent's lore is written to its home and
// referenced from CLAUDE.local.md, committed under the name of whoever ran the
// command, with the source named. The same text again does nothing. Different
// text is refused with a diff unless --replace is given.
func TestLoreForAnAgent(test *testing.T) {
	rig := updateRig(test, "[user]\n\tname = owner\n\temail = o@x\n")
	file, at := loreSource(test, "who she is\n")
	out, err := lore("marigold", file)
	subject := gitText(test, rig.home, "log", "-1", "--format=%an|%s")
	files := gitText(test, rig.home, "show", "--name-only", "--format=",
		"HEAD")
	if err != nil || subject != "owner|lore: from "+file+" at "+at ||
		files != ".claude/keel/lore.md\nCLAUDE.local.md" ||
		!strings.Contains(out, "committed as owner") {
		test.Fatalf("%v %q %q\n%s", err, subject, files, out)
	}
	head := gitText(test, rig.home, "rev-parse", "HEAD")
	if out, err := lore("marigold", file); err != nil ||
		!strings.Contains(out, "1 unchanged") ||
		gitText(test, rig.home, "rev-parse", "HEAD") != head {
		test.Errorf("the same text again: %v\n%s", err, out)
	}
	os.WriteFile(file, []byte("who she is now\n"), 0o644)
	out, err = lore("marigold", file)
	laid := filepath.Join(rig.home, ".claude", "keel", "lore.md")
	if err == nil || !strings.Contains(out, "+who she is now") ||
		!strings.Contains(err.Error(), "--replace") ||
		read(laid) != "who she is\n" {
		test.Errorf("different text: %v\n%s", err, out)
	}
	out, err = lore("marigold", file, "--replace")
	if err != nil || read(laid) != "who she is now\n" ||
		!strings.Contains(gitText(test, rig.home, "log", "-1",
			"--format=%s"), "changed since") {
		test.Errorf("--replace: %v\n%s", err, out)
	}
}

// read returns a file's text, or "" if it cannot be read.
func read(file string) string {
	raw, _ := os.ReadFile(file)
	return string(raw)
}

// hoodRig adds marigold and the neighborhood allotment, and makes the vorrh a
// repository that ignores homes and records, as the owner's does.
func hoodRig(test *testing.T) *homesRig {
	test.Helper()
	rig := updateRig(test, "[user]\n\tname = owner\n\temail = o@x\n")
	createNeighborhood(&bytes.Buffer{}, []string{"allotment"})
	os.WriteFile(filepath.Join(rig.root, ".gitignore"),
		[]byte("homes/\ndata/\n"), 0o644)
	for _, step := range [][]string{{"init", "-q"}, {"add", "-A"},
		{"-c", "user.name=o", "-c", "user.email=o@x", "-c",
			"commit.gpgsign=false", "commit", "-q", "-m", "vorrh"}} {
		exec.Command("git", append([]string{"-C", rig.root},
			step...)...).Run()
	}
	return rig
}

// TestLoreForANeighborhood checks that a neighborhood's lore goes in
// claude.local.md in its directory, and that the vorrh commits only that
// path. Other changes there stay uncommitted.
func TestLoreForANeighborhood(test *testing.T) {
	rig := hoodRig(test)
	os.WriteFile(filepath.Join(rig.root, "README.md"), []byte("x"),
		0o644)
	file, at := loreSource(test, "where it lives\n")
	out, err := lore("--neighborhood", "allotment", file)
	files := gitText(test, rig.root, "show", "--name-only", "--format=",
		"HEAD")
	if err != nil || read(filepath.Join(rig.root, "neighborhoods",
		"allotment", "claude.local.md")) != "where it lives\n" ||
		files != "neighborhoods/allotment/claude.local.md" ||
		gitText(test, rig.root, "log", "-1", "--format=%s") !=
			"lore: allotment's, from "+file+" at "+at ||
		gitText(test, rig.root, "status", "--porcelain") !=
			"?? README.md" {
		test.Errorf("%v %q\n%s", err, files, out)
	}
}

// TestLoreWords checks that arguments keel lore does not take, including
// --neighborhood given last, are refused with the usage.
func TestLoreWords(test *testing.T) {
	updateRig(test, "[user]\n\tname = owner\n\temail = o@x\n")
	file, _ := loreSource(test, "x\n")
	for _, args := range [][]string{{}, {"marigold"},
		{"marigold", file, "more"}, {"--neighborhood", "a"},
		{"marigold", "--neighborhood", "allotment", file}} {
		if _, err := lore(args...); err == nil ||
			!strings.Contains(err.Error(), "keel lore NAME FILE") {
			test.Errorf("%q: %v", args, err)
		}
	}
	// pzm refuses a flag with no value.
	if _, err := lore("marigold", "--neighborhood"); err == nil ||
		!strings.Contains(err.Error(), "needs an argument") {
		test.Error(err)
	}
}

// TestLoreRefusesByName checks that a missing neighborhood, an unregistered
// agent, an unreadable file and no vorrh are each refused by name.
func TestLoreRefusesByName(test *testing.T) {
	updateRig(test, "[user]\n\tname = owner\n\temail = o@x\n")
	file, _ := loreSource(test, "x\n")
	for _, each := range []struct {
		args []string
		said string
	}{
		{[]string{"--neighborhood", "nowhere", file}, "no neighborhood"},
		{[]string{"nobody", file}, "no agent nobody"},
		{[]string{"marigold", file + ".none"}, "the lorrh to lay"},
	} {
		if _, err := lore(each.args...); err == nil ||
			!strings.Contains(err.Error(), each.said) {
			test.Errorf("%q: %v", each.args, err)
		}
	}
	test.Setenv("KEEL_VORRH", "")
	if _, err := lore("marigold", file); err == nil ||
		!strings.Contains(err.Error(), "no vorrh") {
		test.Errorf("no vorrh: %v", err)
	}
}

// TestLoreDry checks that a dry run writes and commits nothing, for an agent
// or a neighborhood.
func TestLoreDry(test *testing.T) {
	rig := updateRig(test, "[user]\n\tname = owner\n\temail = o@x\n")
	createNeighborhood(&bytes.Buffer{}, []string{"allotment"})
	file, _ := loreSource(test, "x\n")
	head := gitText(test, rig.home, "rev-parse", "HEAD")
	out, err := lore("marigold", file, "--dry-run")
	if err != nil || !strings.Contains(out, "1 would be written") ||
		strings.Contains(out, "committed") ||
		read(filepath.Join(rig.home, ".claude", "keel",
			"lore.md")) != "" ||
		gitText(test, rig.home, "rev-parse", "HEAD") != head {
		test.Errorf("an agent's: %v\n%s", err, out)
	}
	out, err = lore("--neighborhood", "allotment", file, "--dry-run")
	if err != nil || !strings.Contains(out, "1 would be written") ||
		strings.Contains(out, "committed") ||
		read(filepath.Join(rig.root, "neighborhoods", "allotment",
			"claude.local.md")) != "" {
		test.Errorf("a neighborhood's: %v\n%s", err, out)
	}
}

// TestNeighborhoodLoreAgain checks that the same text again commits nothing,
// and that different text is refused with a diff unless --replace is given.
func TestNeighborhoodLoreAgain(test *testing.T) {
	rig := hoodRig(test)
	file, _ := loreSource(test, "where it lives\n")
	lore("--neighborhood", "allotment", file)
	head := gitText(test, rig.root, "rev-parse", "HEAD")
	out, err := lore("--neighborhood", "allotment", file)
	if err != nil || !strings.Contains(out, "1 unchanged") ||
		strings.Contains(out, "committed") ||
		gitText(test, rig.root, "rev-parse", "HEAD") != head {
		test.Errorf("the same text: %v\n%s", err, out)
	}
	os.WriteFile(file, []byte("where it lives now\n"), 0o644)
	laid := filepath.Join(rig.root, "neighborhoods", "allotment",
		"claude.local.md")
	out, err = lore("--neighborhood", "allotment", file)
	if err == nil || !strings.Contains(out, "+where it lives now") ||
		!strings.Contains(err.Error(), "--replace") ||
		read(laid) != "where it lives\n" {
		test.Errorf("different text: %v\n%s", err, out)
	}
	if _, err := lore("--neighborhood", "allotment", file,
		"--replace"); err != nil || read(laid) != "where it lives now\n" {
		test.Errorf("--replace: %v", err)
	}
}

// TestNeighborhoodLoreWithoutARepository checks that a vorrh that is not a
// repository still gets the lore, and is told once that nothing was committed.
func TestNeighborhoodLoreWithoutARepository(test *testing.T) {
	rig := updateRig(test, "[user]\n\tname = owner\n\temail = o@x\n")
	createNeighborhood(&bytes.Buffer{}, []string{"allotment"})
	file, _ := loreSource(test, "where\n")
	out, err := lore("--neighborhood", "allotment", file)
	if err != nil || strings.Count(out, "not committed") != 1 ||
		!strings.Contains(out, "not committed: git add") ||
		read(filepath.Join(rig.root, "neighborhoods", "allotment",
			"claude.local.md")) != "where\n" {
		test.Errorf("%v\n%s", err, out)
	}
}

// TestLoreThatCannotBeLaid checks that when a directory is in the way of the
// lore file, keel lore fails, and so does an add-session or import-agent that
// asks for lore.
func TestLoreThatCannotBeLaid(test *testing.T) {
	rig := updateRig(test, "[user]\n\tname = owner\n\temail = o@x\n")
	file, _ := loreSource(test, "x\n")
	os.MkdirAll(filepath.Join(rig.home, ".claude", "keel", "lore.md"),
		0o755)
	if _, err := lore("marigold", file); err == nil ||
		strings.Contains(err.Error(), "--replace") {
		test.Errorf("keel lore: %v", err)
	}
	skel := filepath.Join(rig.root, "config", "skel", ".claude", "keel",
		"lore.md")
	os.MkdirAll(skel, 0o755)
	os.WriteFile(filepath.Join(skel, "x"), []byte("x"), 0o644)
	if err := addSession(&bytes.Buffer{}, []string{"cryptid", "--lore",
		file}, rig.now); err == nil {
		test.Error("add-session")
	}
	from := test.TempDir()
	os.WriteFile(filepath.Join(from, "notes.md"), []byte("n"), 0o644)
	if err := importAgent(&bytes.Buffer{}, []string{"other", "--from",
		from, "--lore", file}, rig.now); err == nil {
		test.Error("import-agent")
	}
}

// TestImportAgentWithLore checks that import-agent --lore imports the agent
// and then commits its lore separately, and that an unreadable lore file
// imports nothing.
func TestImportAgentWithLore(test *testing.T) {
	rig := updateRig(test, "[user]\n\tname = owner\n\temail = o@x\n")
	file, at := loreSource(test, "who it is\n")
	from := test.TempDir()
	os.WriteFile(filepath.Join(from, "notes.md"), []byte("n"), 0o644)
	var out bytes.Buffer
	if err := importAgent(&out, []string{"cryptid", "--from", from,
		"--lore", file}, rig.now); err != nil {
		test.Fatal(err)
	}
	home := filepath.Join(rig.root, "homes", "cryptid")
	if read(filepath.Join(home, ".claude", "keel", "lore.md")) !=
		"who it is\n" || gitText(test, home, "log", "-1",
		"--format=%s") != "lore: from "+file+" at "+at ||
		!strings.Contains(out.String(), "the report is") {
		test.Errorf("%s", out.String())
	}
	if err := importAgent(&out, []string{"other", "--from", from,
		"--lore", file + ".none"}, rig.now); err == nil ||
		!empty(filepath.Join(rig.root, "homes", "other")) {
		test.Errorf("an unreadable lorrh imported anyway: %v", err)
	}
}

// TestSourceOf checks that a source is named by its absolute path, with a
// commit only if it has one.
func TestSourceOf(test *testing.T) {
	dir := test.TempDir()
	os.WriteFile(filepath.Join(dir, "plain.md"), []byte("p"), 0o644)
	test.Chdir(dir)
	abs, _ := filepath.Abs("plain.md")
	if got := sourceOf("plain.md"); got != abs {
		test.Errorf("%q, want %q", got, abs)
	}
}

// TestAddSessionWithLore checks that add-session --lore creates the home and
// then commits the lore separately, after the initial commit.
func TestAddSessionWithLore(test *testing.T) {
	rig := updateRig(test, "[user]\n\tname = owner\n\temail = o@x\n")
	file, at := loreSource(test, "who it is\n")
	var out bytes.Buffer
	if err := addSession(&out, []string{"cryptid", "--lore", file},
		rig.now); err != nil {
		test.Fatal(err)
	}
	home := filepath.Join(rig.root, "homes", "cryptid")
	log := gitText(test, home, "log", "--format=%s")
	if read(filepath.Join(home, ".claude", "keel", "lore.md")) !=
		"who it is\n" || log != "lore: from "+file+" at "+at+
		"\ncarved by keel add-session" ||
		!strings.Contains(out.String(), "next: write") {
		test.Errorf("log %q\n%s", log, out.String())
	}
	if err := addSession(&out, []string{"other", "--lore",
		file + ".none"}, rig.now); err == nil ||
		!empty(filepath.Join(rig.root, "homes", "other")) {
		test.Errorf("an unreadable lorrh carved anyway: %v", err)
	}
}

// empty reports whether a directory is absent or empty.
func empty(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err != nil || len(entries) == 0
}
