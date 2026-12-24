package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/keel/transcript"
)

// followLines writes a transcript and scans it.
func followLines(t *testing.T, lines ...string) *transcript.Transcript {
	t.Helper()
	file := filepath.Join(t.TempDir(), "s.jsonl")
	body := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	tr, err := transcript.Scan(file)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// windowsGone counts the "window gone" gaps in a record.
func windowsGone(home *paths, tr *transcript.Transcript) int {
	gone := 0
	for _, gap := range recordGaps(home, tr) {
		if gap.kind == "window gone" {
			gone++
		}
	}
	return gone
}

// Ids used in the transcripts below.
const (
	one = "00000000-0000-0000-0000-000000000001"
	two = "00000000-0000-0000-0000-000000000002"
	aaa = "aaaaaaaa-0000-0000-0000-000000000000"
	bbb = "bbbbbbbb-0000-0000-0000-000000000000"
)

// TestEarlierWindowsAreNotGone checks that a window that closed before a whole
// transcript began belongs to an earlier session and is not reported gone. For
// a transcript that was cut, or began as a fork, the same window may have lost
// its compaction, so it is reported.
func TestEarlierWindowsAreNotGone(t *testing.T) {
	home := &paths{windows: t.TempDir(), handoffs: t.TempDir(),
		session: bbb}
	os.WriteFile(filepath.Join(home.windows, "01-window.md"), []byte(
		"<!-- window 1: (2026-10-08T00:00:00Z -- "+
			"2026-10-08T06:00:00Z) -->\n"), 0o644)
	os.WriteFile(filepath.Join(home.handoffs, "01.md"), nil, 0o644)
	turn := func(uuid, parent, session, stamp string) string {
		return `{"type":"user","uuid":"` + uuid + `","parentUuid":` +
			parent + `,"sessionId":"` + session +
			`","timestamp":"2026-10-08T` + stamp +
			`Z","message":{"role":"user","content":"x"}}`
	}
	whole := followLines(t, turn(one, "null", bbb, "09:00:00"),
		turn(two, `"`+one+`"`, bbb, "09:30:00"))
	if got := windowsGone(home, whole); got != 0 {
		t.Errorf("whole: %d gone", got)
	}
	cut := followLines(t, turn(two, `"`+one+`"`, bbb, "09:30:00"))
	if got := windowsGone(home, cut); got != 1 {
		t.Errorf("cut: %d gone", got)
	}
	forked := followLines(t, turn(one, "null", aaa, "09:00:00"),
		turn(two, `"`+one+`"`, bbb, "09:30:00"))
	if got := windowsGone(home, forked); got != 1 {
		t.Errorf("forked: %d gone", got)
	}
	late := followLines(t, turn(one, "null", bbb, "05:00:00"))
	if got := windowsGone(home, late); got != 1 {
		t.Errorf("a window that closed after the file began: %d gone",
			got)
	}
}
