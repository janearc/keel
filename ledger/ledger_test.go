package ledger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const entry = `---
at: 2026-03-02T14:10:00-07:00
kind: rewind
by: owner
session: cafe0001-0000-4000-8000-000000000001
from: 2026-03-02T14:10:00-07:00
to: 2026-03-03T15:40:00-07:00
tool: rewind
recorded: 2026-03-03T17:30:00-07:00
recorder: the agent
---

## what

- rows 12 and 13 of the timetable dropped.
- the parser changes were kept.

## why

(none; owner did not write one)
`

const cut = `---
at: 2026-03-01T07:45:00Z
kind: cut
by: owner
session: cafe0001-0000-4000-8000-000000000001
from: 2026-03-01T07:40:00Z
to: 2026-03-01T09:00:00Z
tool: editor
---
## what

rows removed.
`

// writeLedger writes two good entries and several unreadable ones into dir.
func writeLedger(dir string) {
	write := func(name, body string) { os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644) }
	write("20260302-1410-rewind.md", entry)
	write("README.md", "the format")
	write("broken.md", "not an entry")
	write("20260301-0745-cut.md", cut)
	write(
		"unclosed.md",
		"---\nat: 2026-03-01T07:45:00Z\nkind: cut\nsession: x\nfrom: 2026-03-01T07:40:00Z\nto: 2026-03-01T09:00:00Z\n\n## what\n\nno closing dashes",
	)
	write(
		"nosession.md",
		"---\nat: 2026-03-01T07:45:00Z\nkind: cut\nfrom: 2026-03-01T07:40:00Z\nto: 2026-03-01T09:00:00Z\n---\n",
	)
	write(
		"nospan.md",
		"---\nat: 2026-03-01T07:45:00Z\nkind: cut\nsession: x\n---\n",
	)
	write(
		"typo.md",
		"---\nat: 2026-03-01T07:45:00Z\nkind: cut\nsesion: x\nfrom: 2026-03-01T07:40:00Z\nto: 2026-03-01T09:00:00Z\n---\n",
	)
}

// skipWants is the reason each unreadable file should be skipped.
var skipWants = map[string]string{"broken.md": "no frontmatter", "unclosed.md": "no closing ---", "nosession.md": "session is missing", "nospan.md": "from or to is missing", "typo.md": "unknown key: sesion"}

// checkSkipReasons fails the test unless each unreadable file was skipped for
// the expected reason.
func checkSkipReasons(t *testing.T, skipped []Skipped) {
	reasons := map[string]string{}
	for _, skip := range skipped {
		reasons[skip.file] = skip.reason
	}
	for file, want := range skipWants {
		if !strings.Contains(reasons[file], want) {
			t.Errorf(
				"%s: want reason %q, got %q",
				file,
				want,
				reasons[file],
			)
		}
	}
}

// checkCovers fails the test unless Covers and ForSession handle the rewind's
// span, the slack and the session correctly.
func checkCovers(t *testing.T, entries []Entry) {
	session := "cafe0001-0000-4000-8000-000000000001"
	pdt := time.FixedZone("PDT", -7*3600)
	if found, ok := Covers(entries, session, time.Date(2026, 3, 3, 1, 0, 0, 0, pdt)); !ok ||
		found.kind != "rewind" {
		t.Error("inside the rewind span should be covered")
	}
	if _, ok := Covers(entries, session, time.Date(2026, 3, 3, 15, 50, 0, 0, pdt)); !ok {
		t.Error("ten minutes past the end is within slack")
	}
	if _, ok := Covers(entries, session, time.Date(2026, 3, 3, 16, 0, 0, 0, pdt)); ok {
		t.Error("twenty minutes past the end is not covered")
	}
	if _, ok := Covers(entries, "other", time.Date(2026, 3, 3, 1, 0, 0, 0, time.UTC)); ok {
		t.Error("session must match; there is no wildcard")
	}
	mine := ForSession(entries, session)
	if len(mine) != 2 || mine[0].kind != "rewind" {
		t.Errorf("for session, newest first: %+v", mine)
	}
}

func TestReadAndCovers(t *testing.T) {
	dir := t.TempDir()
	writeLedger(dir)
	entries, skipped := Read(dir)
	if len(entries) != 2 || entries[0].kind != "cut" ||
		entries[1].kind != "rewind" {
		t.Fatalf("entries: %+v", entries)
	}
	checkSkipReasons(t, skipped)
	rewind := entries[1]
	if rewind.by != "owner" || rewind.recorder != "the agent" ||
		!strings.Contains(rewind.what, "rows 12 and 13") ||
		!strings.Contains(rewind.why, "none") ||
		rewind.to.Day() != 3 {
		t.Errorf("rewind entry: %+v", rewind)
	}
	// The cut entry has no blank line after its closing --- and still
	// reads.
	if !strings.Contains(entries[0].what, "rows removed") {
		t.Errorf("cut entry body: %q", entries[0].what)
	}
	checkCovers(t, entries)
}

func TestReadMissingDir(t *testing.T) {
	entries, skipped := Read(filepath.Join(t.TempDir(), "nope"))
	if len(entries) != 0 || len(skipped) != 0 {
		t.Errorf("missing dir: %v %v", entries, skipped)
	}
}
