package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// staleRecord is a record whose transcript is the given text.
func staleRecord(t *testing.T, body string) *paths {
	t.Helper()
	home := setupRecord(t)
	dir := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(
		filepath.Join(dir, seamsSession+".jsonl"),
		[]byte(body),
		0o600,
	)
	return home
}

// TestStaleNoBoundaryIsSilent checks that a transcript that was never
// compacted gives no reasons and no note.
func TestStaleNoBoundaryIsSilent(t *testing.T) {
	line := record(1, "null", "20:26:00", "", "", "", `"hello"`)
	home := staleRecord(t, line+"\n")
	reasons, note := stale(home)
	if len(reasons) != 0 || note != "" {
		t.Errorf("no boundary: %v %q", reasons, note)
	}
}

// TestStaleThemesDirUnreadable checks that an unreadable themes directory is
// noted, and the reason already found for the handoff is kept.
func TestStaleThemesDirUnreadable(t *testing.T) {
	home := staleRecord(t, staleTranscript)
	handoff := filepath.Join(wakeDir(home), "HANDOFF.md")
	os.MkdirAll(wakeDir(home), 0o755)
	os.WriteFile(handoff, []byte("no stamp\n"), 0o644)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	os.Chtimes(handoff, old, old)
	os.RemoveAll(themesDir(home))
	os.WriteFile(themesDir(home), []byte("a file"), 0o644)
	reasons, note := stale(home)
	if !strings.HasPrefix(note, "the themes rule did not run: ") {
		t.Errorf("note: %q", note)
	}
	if len(reasons) != 1 || !strings.Contains(reasons[0], "HANDOFF.md") {
		t.Errorf("reasons: %v", reasons)
	}
}
