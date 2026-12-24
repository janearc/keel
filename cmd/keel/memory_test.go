package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/keel/transcript"
)

// memoryRig makes a temporary vorrh and an old home to import that holds one
// notes file and no memory.
func memoryRig(test *testing.T) (root, old string) {
	test.Helper()
	root = tempVorrh(test)
	old = test.TempDir()
	os.WriteFile(filepath.Join(old, "notes.md"), []byte("n"), 0o644)
	return root, old
}

// memoryAt creates a two-file memory at dir.
func memoryAt(test *testing.T, dir string) {
	test.Helper()
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "MEMORY.md"), []byte("- [a](a.md)\n"),
		0o644)
	os.WriteFile(filepath.Join(dir, "a.md"), []byte("a fact\n"), 0o644)
}

// importWith imports the agent cryptid from old with extra arguments. It
// returns the output, the import report and the error.
func importWith(root, old string, more ...string) (string, string,
	error) {
	var out bytes.Buffer
	err := importAgent(&out, append([]string{"cryptid", "--from", old},
		more...), time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC))
	report, _ := os.ReadFile(filepath.Join(root, "data", "cryptid",
		"keel", "import.md"))
	return out.String(), string(report), err
}

// TestImportMemoryGiven checks that --memory DIR is copied to the home's
// memory/ and reported. A dry run says what it would copy and does not claim
// to have compared anything.
func TestImportMemoryGiven(test *testing.T) {
	root, old := memoryRig(test)
	memory := filepath.Join(test.TempDir(), "memory")
	memoryAt(test, memory)
	out, _, err := importWith(root, old, "--memory", memory, "--dry-run")
	if err != nil || !strings.Contains(out, "memory  would copy 2 files "+
		"from "+memory+"\n") || strings.Contains(out, "compared") {
		test.Errorf("dry: %v\n%s", err, out)
	}
	out, report, err := importWith(root, old, "--memory", memory)
	copied, _ := os.ReadFile(filepath.Join(root, "homes", "cryptid",
		"memory", "a.md"))
	if err != nil || string(copied) != "a fact\n" ||
		!strings.Contains(out, "memory  2 files from "+memory) ||
		!strings.Contains(report, "copied from "+memory) {
		test.Errorf("%v\n%s\n%s", err, out, report)
	}
}

// TestImportMemoryFromSettings checks that without --memory, the old home's
// settings.local.json is read first, with ~ expanded to the user's home.
func TestImportMemoryFromSettings(test *testing.T) {
	root, old := memoryRig(test)
	user := test.TempDir()
	test.Setenv("HOME", user)
	memoryAt(test, filepath.Join(user, "kept"))
	os.MkdirAll(filepath.Join(old, ".claude"), 0o755)
	os.WriteFile(filepath.Join(old, ".claude", "settings.local.json"),
		[]byte(`{"autoMemoryDirectory": "~/kept"}`), 0o644)
	os.WriteFile(filepath.Join(old, ".claude", "settings.json"),
		[]byte(`{"autoMemoryDirectory": "/nowhere"}`), 0o644)
	out, _, err := importWith(root, old)
	if err != nil || !strings.Contains(out, "memory  2 files from "+
		filepath.Join(user, "kept")) {
		test.Errorf("%v\n%s", err, out)
	}
}

// TestImportMemoryFromTheHarness checks that without --memory or a setting,
// the memory is the harness's directory for the old home's path.
func TestImportMemoryFromTheHarness(test *testing.T) {
	root, old := memoryRig(test)
	abs, _ := filepath.Abs(old)
	memory := filepath.Join(transcript.Projects(),
		transcript.ProjectDir(abs), "memory")
	memoryAt(test, memory)
	out, _, err := importWith(root, old)
	if err != nil || !strings.Contains(out, "memory  2 files from "+
		memory) {
		test.Errorf("%v\n%s", err, out)
	}
}

// TestImportMemoryInsideTheHome checks that memory kept inside the old home
// comes over with it and is compared, not copied again. A relative setting is
// resolved against the old home.
func TestImportMemoryInsideTheHome(test *testing.T) {
	root, old := memoryRig(test)
	memoryAt(test, filepath.Join(old, "memory"))
	os.MkdirAll(filepath.Join(old, ".claude"), 0o755)
	os.WriteFile(filepath.Join(old, ".claude", "settings.json"),
		[]byte(`{"autoMemoryDirectory": "memory"}`), 0o644)
	out, _, err := importWith(root, old, "--dry-run")
	if err != nil || !strings.Contains(out,
		"memory  would come with the home, at memory") {
		test.Errorf("dry: %v\n%s", err, out)
	}
	out, report, err := importWith(root, old)
	if err != nil || !strings.Contains(out, "memory  2 files") ||
		!strings.Contains(report, "came with the home, at memory") {
		test.Errorf("%v\n%s\n%s", err, out, report)
	}
}

// TestImportMemoryRelative checks that a relative --memory is resolved against
// the directory keel runs in, not against the old home.
func TestImportMemoryRelative(test *testing.T) {
	root, old := memoryRig(test)
	beside := test.TempDir()
	memoryAt(test, filepath.Join(beside, "mem"))
	test.Chdir(beside)
	where, _ := filepath.Abs("mem")
	out, _, err := importWith(root, old, "--memory", "mem")
	if err != nil || !strings.Contains(out, "memory  2 files from "+
		where) {
		test.Errorf("%v\n%s", err, out)
	}
}

// TestImportMemoryRefusedBeforeCarving checks that a problem with the memory
// stops the import before any home is created: an old home with its own
// memory/ when another memory is given, or a memory that cannot be read.
func TestImportMemoryRefusedBeforeCarving(test *testing.T) {
	root, old := memoryRig(test)
	os.MkdirAll(filepath.Join(old, "memory"), 0o755)
	os.WriteFile(filepath.Join(old, "memory", "one.md"), []byte("o"),
		0o644)
	other := filepath.Join(test.TempDir(), "other")
	memoryAt(test, other)
	_, _, err := importWith(root, old, "--memory", other)
	if err == nil || !strings.Contains(err.Error(), "of its own") ||
		!holdsNothing(filepath.Join(root, "homes", "cryptid")) {
		test.Errorf("its own memory/: %v", err)
	}
	if os.Geteuid() == 0 {
		return
	}
	os.RemoveAll(filepath.Join(old, "memory"))
	shut := filepath.Join(other, "a.md")
	os.Chmod(shut, 0o000)
	defer os.Chmod(shut, 0o644)
	if _, _, err := importWith(root, old, "--memory", other); err == nil ||
		!holdsNothing(filepath.Join(root, "homes", "cryptid")) {
		test.Errorf("an unreadable memory: %v", err)
	}
}

// TestImportMemoryHeldAfterCarving checks that a memory that cannot be copied
// after the home is created fails the import with an error. Here the skel puts
// a file in memory/, and keel never copies a memory over one.
func TestImportMemoryHeldAfterCarving(test *testing.T) {
	root, old := memoryRig(test)
	seed := filepath.Join(root, "config", "skel", "memory", "seed.md")
	os.MkdirAll(filepath.Dir(seed), 0o755)
	os.WriteFile(seed, []byte("s"), 0o644)
	other := filepath.Join(test.TempDir(), "other")
	memoryAt(test, other)
	_, _, err := importWith(root, old, "--memory", other)
	if err == nil || !strings.Contains(err.Error(), "the memory at "+
		other) {
		test.Errorf("%v", err)
	}
}

// TestInside checks that inside returns a path relative to home, and "" for
// home's parent, a sibling, or a path that only shares home's prefix.
func TestInside(test *testing.T) {
	for path, want := range map[string]string{
		"/a/b/m":   "m",
		"/a":       "",
		"/a/c":     "",
		"/a/b-not": "",
	} {
		if got := inside("/a/b", path); got != want {
			test.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

// TestImportMemoryNoneAndRefused checks that finding no memory is reported,
// with where keel looked, and the import continues. A --memory that is not a
// directory imports nothing, and a dry run copies nothing.
func TestImportMemoryNoneAndRefused(test *testing.T) {
	root, old := memoryRig(test)
	none := "memory  no Claude Code memory folder found"
	out, report, err := importWith(root, old, "--dry-run")
	if err != nil || !strings.Contains(out, none) ||
		report != "" {
		test.Errorf("dry: %v\n%s", err, out)
	}
	if _, _, err := importWith(root, old, "--memory",
		filepath.Join(old, "notes.md")); err == nil ||
		!holdsNothing(filepath.Join(root, "homes", "cryptid")) {
		test.Errorf("a file for --memory: %v", err)
	}
	out, report, err = importWith(root, old)
	if err != nil || !strings.Contains(out, none) ||
		!strings.Contains(report, "no memory found. looked at:") {
		test.Errorf("none: %v\n%s\n%s", err, out, report)
	}
}

// holdsNothing reports whether a directory is absent or empty.
func holdsNothing(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err != nil || len(entries) == 0
}
