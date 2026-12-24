package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const staleTranscript = `{"type":"user","timestamp":"2026-10-09T18:00:00.000Z","message":{"role":"user","content":"before"},"uuid":"00000000-0000-0000-0000-000000000001"}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-09T19:00:00.000Z","compactMetadata":{"trigger":"auto"},"uuid":"00000000-0000-0000-0000-000000000002","logicalParentUuid":"00000000-0000-0000-0000-000000000001"}
{"type":"user","timestamp":"2026-10-09T19:01:00.000Z","message":{"role":"user","content":"after"},"uuid":"00000000-0000-0000-0000-000000000003","parentUuid":"00000000-0000-0000-0000-000000000002"}
`

func handoffWrittenAt(stamp string) string {
	body := strings.SplitN(goodHandoff, "\n", 2)[1]
	return "session bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb, written by hand " + stamp + " PDT (by the parser run), test-1.\n" + body
}

// staleSetup makes a record with a handoff written at 11:00, one live theme
// touched on the 8th and a compaction at 12:00. It returns the record, the
// transcript's directory and the theme's path.
func staleSetup(t *testing.T) (*paths, string, string) {
	t.Helper()
	projects := t.TempDir()
	t.Setenv("KEEL_PROJECTS", projects)
	home := setupWake(
		t,
		"# hello\n",
		handoffWrittenAt("2026-10-09 11:00"),
		"# now\n",
	)
	dir := filepath.Join(projects, "-p")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(
		filepath.Join(dir, "x.jsonl"),
		[]byte(staleTranscript),
		0o600,
	)
	os.MkdirAll(themesDir(home), 0o755)
	theme := filepath.Join(themesDir(home), "the-work.md")
	os.WriteFile(
		theme,
		[]byte(
			"# the-work\nstate: live\nopened: 2026-10-01\ntouched: 2026-10-08\n\nthe thread\n",
		),
		0o644,
	)
	return home, dir, theme
}

// staleRefuses checks that a record older than the compaction gives both
// reasons and that check fails on them.
func staleRefuses(t *testing.T, home *paths) {
	t.Helper()
	reasons, note := stale(home)
	if note != "" || len(reasons) != 2 {
		t.Fatalf("stale: %v %q", reasons, note)
	}
	if !strings.Contains(
		reasons[0],
		"HANDOFF.md was written 2026-10-09 11:00 PDT, before the last compaction at 2026-10-09 12:00 PDT",
	) ||
		!strings.Contains(
			reasons[1],
			"no live theme has been touched since the last compaction at 2026-10-09 12:00 PDT (1 live)",
		) {
		t.Errorf("reasons: %v", reasons)
	}
	var out bytes.Buffer
	if err := check(home, &out); err == nil ||
		!strings.Contains(
			out.String(),
			"NO-GO: HANDOFF.md was written",
		) ||
		!strings.Contains(out.String(), "NO-GO: no live theme") {
		t.Errorf(
			"check must refuse on a stale record: %v\n%s",
			err,
			out.String(),
		)
	}
}

// staleFresh checks that with a handoff written after the compaction and a
// theme touched that day, nothing is stale and check prints nothing.
func staleFresh(t *testing.T, home *paths, theme string) {
	t.Helper()
	os.WriteFile(
		filepath.Join(wakeDir(home), "HANDOFF.md"),
		[]byte(handoffWrittenAt("2026-10-09 13:00")),
		0o644,
	)
	os.WriteFile(
		theme,
		[]byte(
			"# the-work\nstate: live\nopened: 2026-10-01\ntouched: 2026-10-09\n\nthe thread\n",
		),
		0o644,
	)
	if reasons, note := stale(home); len(reasons) != 0 || note != "" {
		t.Errorf("a fresh record is GO: %v %q", reasons, note)
	}
	var out bytes.Buffer
	if err := check(home, &out); err != nil || out.Len() != 0 {
		t.Errorf(
			"check on a fresh record is silence: %v\n%s",
			err,
			out.String(),
		)
	}
}

// staleNoTranscript checks that without a transcript the rule notes once that
// it did not run, and fails nothing.
func staleNoTranscript(t *testing.T, home *paths, dir string) {
	t.Helper()
	os.Remove(filepath.Join(dir, "x.jsonl"))
	reasons, note := stale(home)
	if len(reasons) != 0 || !strings.Contains(note, "did not run") {
		t.Errorf("without a transcript: %v %q", reasons, note)
	}
	var out bytes.Buffer
	if err := check(home, &out); err != nil ||
		!strings.Contains(
			out.String(),
			"note: the handoff-age rule did not run",
		) {
		t.Errorf(
			"check without a transcript notes it and passes: %v\n%s",
			err,
			out.String(),
		)
	}
}

// TestStale checks that the hand-written handoff and a live theme must both be
// newer than the last compaction, here 2026-10-09 12:00 PDT.
func TestStale(t *testing.T) {
	home, dir, theme := staleSetup(t)
	staleRefuses(t, home)
	staleFresh(t, home, theme)
	staleNoTranscript(t, home, dir)
}

func TestHandoffWrittenFallsBackToMtime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "HANDOFF.md")
	os.WriteFile(path, []byte("no stamp on this line\n"), 0o644)
	info, _ := os.Stat(path)
	at, ok := handoffWritten(path)
	if !ok || !at.Equal(info.ModTime()) {
		t.Errorf("mtime fallback: %v %v", at, ok)
	}
	if _, ok := handoffWritten(filepath.Join(t.TempDir(), "none")); ok {
		t.Error("a missing handoff is not written")
	}
}
