package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/janearc/keel/internal/testhome"
)

// TestMain gives the whole test binary its own HOME before any test runs.
//
// keel takes the vorrh and the record from KEEL_VORRH and KEEL_ROOT, and
// falls back to other places when they are unset. A test that forgets to set
// them, or a mutant that breaks the check on them, could otherwise write into
// the owner's real vorrh.
//
// That has happened: a mutation run added an agent there and logged test
// calls into its record.
func TestMain(runs *testing.M) {
	home, err := testhome.Make()
	if err != nil {
		fmt.Fprintln(os.Stderr, "no temporary home:", err)
		os.Exit(2)
	}
	os.Setenv("HOME", home)
	for _, name := range []string{"KEEL_VORRH", "KEEL_ROOT", "KEEL_WAKE",
		"KEEL_SID", "KEEL_TRANSCRIPT", "KEEL_CONFIG", "KEEL_PROJECTS", "KEEL_MEMORY", "KEEL_SPOOL",
		"CLAUDE_CODE_SESSION_ID", "GIT_CONFIG_GLOBAL", "CODEX_HOME",
		"CODEX_THREAD_ID"} {
		os.Unsetenv(name)
	}
	// Set a git user name, which adding an agent needs, but no email address.
	// A test that needs the owner's commits adds one itself.
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"),
		[]byte("[user]\n\tname = test signer\n"), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "no git config in the home:", err)
		os.Exit(2)
	}
	code := runs.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
