package transcript

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain points CODEX_HOME at a directory that does not exist and unsets
// Codex's session id before any test runs, so that no test reads the owner's
// ~/.codex or the session it runs in. A test that needs a Codex home creates
// one and sets CODEX_HOME to it.
func TestMain(runs *testing.M) {
	scratch, err := os.MkdirTemp("", "transcript-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "no temporary folder:", err)
		os.Exit(2)
	}
	os.Setenv("CODEX_HOME", filepath.Join(scratch, "no-codex"))
	os.Unsetenv("CODEX_THREAD_ID")
	code := runs.Run()
	os.RemoveAll(scratch)
	os.Exit(code)
}
