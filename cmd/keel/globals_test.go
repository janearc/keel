package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRunTakesRootAsAFlag checks that status run with --root reads and names
// that record.
func TestRunTakesRootAsAFlag(t *testing.T) {
	unsetGlobals(t)
	root := t.TempDir()
	code, out, errs := drive(t, "", "--root", root, "--session", "s1",
		"--projects", t.TempDir(), "--codex-home", t.TempDir(), "status")
	if code != 0 || !strings.Contains(out, "root        "+root) ||
		!strings.Contains(out, "s1  (from KEEL_SID)") {
		t.Errorf("status: %d %q %q", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(root, "keel")); err == nil {
		t.Errorf("status wrote to the record")
	}
}

// unsetGlobals unsets every variable that a flag sets and restores them after
// the test, so one test's flags do not leak into the next.
func unsetGlobals(t *testing.T) {
	t.Helper()
	for _, global := range globals {
		t.Setenv(global.variable, "")
		os.Unsetenv(global.variable)
	}
}

// TestGlobalsSetTheirVariables checks that each global flag sets its
// variable, written as two words or joined by "=", before or after the
// command.
func TestGlobalsSetTheirVariables(t *testing.T) {
	unsetGlobals(t)
	root := t.TempDir()
	code, _, errs := drive(t, "", "--root", root, "--session=s1",
		"--transcript", "/t/s2.jsonl", "--projects=/p", "--codex-home",
		"/c", "themes", "--config", "/k")
	if code != 0 {
		t.Fatal(code, errs)
	}
	for variable, want := range map[string]string{"KEEL_ROOT": root,
		"KEEL_SID": "s1", "KEEL_TRANSCRIPT": "/t/s2.jsonl",
		"KEEL_PROJECTS": "/p", "CODEX_HOME": "/c", "KEEL_CONFIG": "/k"} {
		if got := os.Getenv(variable); got != want {
			t.Errorf("%s: %q, want %q", variable, got, want)
		}
	}
}

// TestAFlagComesBeforeItsVariable checks that a flag overrides its variable.
func TestAFlagComesBeforeItsVariable(t *testing.T) {
	unsetGlobals(t)
	t.Setenv("KEEL_ROOT", "/from-the-environment")
	flag := t.TempDir()
	if code, _, errs := drive(t, "", "--root", flag, "themes"); code != 0 {
		t.Fatal(code, errs)
	}
	if got := os.Getenv("KEEL_ROOT"); got != flag {
		t.Errorf("KEEL_ROOT: %q", got)
	}
}

// TestAGlobalWithNoValueIsRefused checks that a flag with no value is refused
// and sets nothing.
func TestAGlobalWithNoValueIsRefused(t *testing.T) {
	unsetGlobals(t)
	for _, args := range [][]string{{"--root"}, {"--root=", "themes"},
		{"--session", "", "themes"}} {
		code, _, errs := drive(t, "", args...)
		if code == 0 || !strings.Contains(errs, "needs") {
			t.Errorf("%q: %d %q", args, code, errs)
		}
	}
	if got := os.Getenv("KEEL_ROOT"); got != "" {
		t.Errorf("KEEL_ROOT set to %q", got)
	}
}
