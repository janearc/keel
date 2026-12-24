package digest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An id shorter than eight characters is kept whole. One that is only dashes
// falls back to the hash, like a missing id.
func TestTurnIDShortIds(t *testing.T) {
	if got := turnID("ab-c", "s", "c"); got != "abc" {
		t.Errorf("short id: %q", got)
	}
	if got := turnID("---", "s", "c"); got != turnID("", "s", "c") {
		t.Errorf("dashes only: %q", got)
	}
	if got := turnID("0123456789-abcdef", "s", "c"); got != "01234567" {
		t.Errorf("long id: %q", got)
	}
}

// A seams file whose directory cannot be created reports a directory error.
func TestWriteSeamsDirectoryError(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	err := WriteSeams(nil, filepath.Join(blocker, "sub", "seams.json"))
	if err == nil || !strings.Contains(err.Error(), "mkdir") {
		t.Errorf("a directory that cannot be made: %v", err)
	}
}
