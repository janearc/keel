package main

import (
	"fmt"
	"os"
	"testing"

	"github.com/janearc/keel/internal/testhome"
)

// TestMain gives the whole test binary its own home before any test runs. The
// code locates the vorrh and record from KEEL_VORRH and KEEL_ROOT, or else from
// the home directory. A test that forgets to set them, or a mutant that breaks
// the check, would otherwise write into the owner's real vorrh.
//
// This has happened: a mutation run created an agent there and logged test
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
		"CLAUDE_CODE_SESSION_ID"} {
		os.Unsetenv(name)
	}
	code := runs.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
