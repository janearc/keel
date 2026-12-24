package main

import (
	"bytes"
	"fmt"
	"github.com/janearc/keel/windows"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/keel/ledger"
	"github.com/janearc/keel/transcript"
)

// seamsRecord is a record whose transcript has the given lines.
func seamsRecord(t *testing.T, lines ...string) *paths {
	t.Helper()
	home := setupRecord(t)
	dir := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(
		filepath.Join(dir, seamsSession+".jsonl"),
		[]byte(strings.Join(lines, "\n")+"\n"),
		0o600,
	)
	return home
}

// seamsClean removes the record's two gaps: the window with no handoff and the
// handoff with no window.
func seamsClean(home *paths) {
	os.Remove(filepath.Join(home.windows, "03-window.md"))
	os.Remove(filepath.Join(home.handoffs, "02.md"))
}

// seamsReport returns what the seams command prints for a record.
func seamsReport(t *testing.T, home *paths) string {
	t.Helper()
	var out bytes.Buffer
	if err := seams(home, &out, askClock); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestSeamsCrossingsAreCounted checks that a record stamped a few minutes
// before the previous one is a timestamp crossing, counted on one line. A jump
// of over an hour is listed on its own and not counted again.
func TestSeamsCrossingsAreCounted(t *testing.T) {
	home := seamsRecord(t,
		record(1, "null", "10:00:00", "", "", "", `"one"`),
		record(2, quoted(1), "10:10:00", "", "", "", `"two"`),
		record(3, quoted(2), "10:07:00", "", "", "", `"three"`),
		record(4, quoted(3), "10:20:00", "", "", "", `"four"`),
		record(5, quoted(4), "08:50:00", "", "", "", `"five"`),
		record(6, quoted(5), "08:55:00", "", "", "", `"six"`),
	)
	seamsClean(home)
	report := seamsReport(t, home)
	want := "  (1 records stamped between 2m0s and 1h0m0s before the one " +
		"before them: timestamps cross."
	if !strings.Contains(report, want) {
		t.Errorf("crossings:\n%s", report)
	}
	if !strings.Contains(report, "jump: stamped 1h30m0s earlier") {
		t.Errorf("the jump is listed:\n%s", report)
	}
	// A file with no crossings says nothing about them.
	clean := seamsRecord(t,
		record(1, "null", "10:00:00", "", "", "", `"one"`),
		record(2, quoted(1), "10:01:00", "", "", "", `"two"`),
	)
	seamsClean(clean)
	if report := seamsReport(t, clean); strings.Contains(report, "cross") {
		t.Errorf("nothing crossed:\n%s", report)
	}
	// A single crossing under an hour counts as one.
	one := seamsRecord(t,
		record(1, "null", "10:10:00", "", "", "", `"one"`),
		record(2, quoted(1), "10:07:00", "", "", "", `"two"`),
	)
	seamsClean(one)
	if report := seamsReport(t, one); !strings.Contains(report, "(1 records") {
		t.Errorf("one crossing:\n%s", report)
	}
}

// TestSeamsHeaderSession checks that the header shows only the first eight
// characters of the session id.
func TestSeamsHeaderSession(t *testing.T) {
	home := setupSeams(t)
	report := seamsReport(t, home)
	if !strings.Contains(report, "session bbbbbbbb  (1 ledger entries)") {
		t.Errorf("header:\n%s", report)
	}
	if !strings.Contains(report, "carry session aaaaaaaa: this file") {
		t.Errorf("fork line:\n%s", report)
	}
}

// TestSeamsNoneLines checks that the "none" lines appear only when there is
// nothing to list.
func TestSeamsNoneLines(t *testing.T) {
	clean := seamsRecord(t,
		record(1, "null", "10:00:00", "", "", "", `"one"`))
	seamsClean(clean)
	if report := seamsReport(t, clean); !strings.Contains(report, "none: the file") {
		t.Errorf("clean with a transcript:\n%s", report)
	}
	bare := setupRecord(t)
	seamsClean(bare)
	report := seamsReport(t, bare)
	if !strings.Contains(report, "none in the record:") ||
		strings.Contains(report, "none: the file") {
		t.Errorf("clean without a transcript:\n%s", report)
	}
	// One gap and no transcript: the gap is listed, with no "none" line.
	one := setupRecord(t)
	os.Remove(filepath.Join(one.handoffs, "02.md"))
	report = seamsReport(t, one)
	if !strings.Contains(report, "no handoff: window 03") ||
		strings.Contains(report, "none") {
		t.Errorf("one gap:\n%s", report)
	}
	// Two gaps and no transcript.
	two := setupRecord(t)
	if report := seamsReport(t, two); strings.Contains(report, "none") {
		t.Errorf("two gaps:\n%s", report)
	}
}

// TestSeamsReadTranscript checks that a missing or unreadable transcript is
// reported as a reason, not an error.
func TestSeamsReadTranscript(t *testing.T) {
	home := setupRecord(t)
	tr, problem := readTranscript(home)
	if tr != nil || !strings.Contains(problem, "no "+seamsSession+".jsonl") {
		t.Errorf("none: %v %q", tr, problem)
	}
	home = seamsRecord(t, record(1, "null", "10:00:00", "", "", "", `"x"`))
	file := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p",
		seamsSession+".jsonl")
	os.Chmod(file, 0)
	defer os.Chmod(file, 0o600)
	if opened, err := os.Open(file); err == nil {
		opened.Close()
		t.Skip("permissions are not enforced here")
	}
	tr, problem = readTranscript(home)
	if tr != nil || !strings.Contains(problem, "permission denied") {
		t.Errorf("unreadable: %v %q", tr, problem)
	}
	if report := seamsReport(t, home); !strings.Contains(report, "transcript not read") {
		t.Errorf("seams on an unreadable file:\n%s", report)
	}
}

// seamsHandshake writes a handshake that saw a transcript of seen bytes.
func seamsHandshake(t *testing.T, home *paths, seen int64) {
	t.Helper()
	os.MkdirAll(hsDir(home), 0o755)
	body := fmt.Sprintf(`{"at":"2026-10-09T13:00:00-07:00",`+
		`"transcript_bytes":%d}`, seen)
	err := os.WriteFile(filepath.Join(hsDir(home), "20261009-130000.json"),
		[]byte(body), 0o600)
	if err != nil {
		t.Fatal(err)
	}
}

// TestSeamsRewriteBoundary checks that a transcript smaller than the last
// handshake saw counts as rewritten, and one the same size or larger does not.
func TestSeamsRewriteBoundary(t *testing.T) {
	home := seamsRecord(t,
		record(1, "null", "10:00:00", "", "", "", `"one"`))
	file := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p",
		seamsSession+".jsonl")
	info, _ := os.Stat(file)
	size := info.Size()
	seamsClean(home)
	for seen, want := range map[int64]bool{
		size - 1: false, size: false, size + 1: true, 0: false,
	} {
		seamsHandshake(t, home, seen)
		got := strings.Contains(seamsReport(t, home), "rewrite: ")
		if got != want {
			t.Errorf("handshake saw %d of %d: rewrite %v", seen, size, got)
		}
	}
}

// TestSeamsRewriteOfAnEmptyFile checks that an empty file after a handshake
// that saw one byte is a rewrite.
func TestSeamsRewriteOfAnEmptyFile(t *testing.T) {
	home := setupRecord(t)
	dir := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, seamsSession+".jsonl"), nil, 0o600)
	seamsClean(home)
	seamsHandshake(t, home, 1)
	if report := seamsReport(t, home); !strings.Contains(report, "rewrite: ") {
		t.Errorf("one byte seen, none now:\n%s", report)
	}
}

// TestSeamsWindowCloseReadsFourHundredBytes checks that only the first 400
// bytes of a window file's header are read for the closing time.
func TestSeamsWindowCloseReadsFourHundredBytes(t *testing.T) {
	span := "(2026-10-08T00:00:00+00:00 -- 2026-10-08T06:00:00+00:00)"
	dir := t.TempDir()
	for pad, want := range map[int]bool{400 - len(span): true,
		401 - len(span): false} {
		file := filepath.Join(dir, fmt.Sprintf("w%d.md", pad))
		os.WriteFile(file, []byte(strings.Repeat("x", pad)+span+"\n"),
			0o644)
		closed, ok := windows.ClosedAt(file)
		if ok != want {
			t.Errorf("pad %d: %v %v", pad, closed, ok)
		}
		if ok && !closed.Equal(time.Date(2026, 10, 8, 6, 0, 0, 0,
			time.UTC)) {
			t.Errorf("closed: %v", closed)
		}
	}
	plain := filepath.Join(dir, "plain.md")
	os.WriteFile(plain, []byte("no span in here\n"), 0o644)
	if _, ok := windows.ClosedAt(plain); ok {
		t.Error("a header with no span has no closing time")
	}
	if _, ok := windows.ClosedAt(filepath.Join(dir, "none.md")); ok {
		t.Error("a missing file has no closing time")
	}
}

// TestSeamsWindowCloseTolerance checks that a window matches a compaction
// still in the file only if their times are less than two seconds apart.
func TestSeamsWindowCloseTolerance(t *testing.T) {
	closeAt := time.Date(2026, 10, 8, 6, 0, 0, 0, time.UTC)
	for _, scenario := range []struct {
		delta time.Duration
		found bool
	}{
		{0, true},
		{1500 * time.Millisecond, true},
		{-1500 * time.Millisecond, true},
		{2 * time.Second, false},
		{-2 * time.Second, false},
		{2500 * time.Millisecond, false},
		{-2500 * time.Millisecond, false},
	} {
		home := &paths{windows: t.TempDir(), handoffs: t.TempDir()}
		header := "<!-- window 1: (2026-10-08T00:00:00+00:00 -- " +
			"2026-10-08T06:00:00+00:00) -->\n"
		os.WriteFile(filepath.Join(home.windows, "01-window.md"),
			[]byte(header), 0o644)
		tr := seamsBoundaryAt(t, closeAt.Add(scenario.delta))
		gone := false
		for _, gap := range recordGaps(home, tr) {
			if gap.kind == "window gone" {
				gone = true
			}
		}
		if gone == scenario.found {
			t.Errorf("delta %v: found %v but gone %v", scenario.delta, scenario.found, gone)
		}
	}
}

// TestSeamsNoWindowGapIsDatedByTheFile checks that a handoff with no window is
// dated by its file.
func TestSeamsNoWindowGapIsDatedByTheFile(t *testing.T) {
	home := &paths{windows: t.TempDir(), handoffs: t.TempDir()}
	file := filepath.Join(home.handoffs, "04.md")
	os.WriteFile(file, []byte("# handoff\n"), 0o644)
	when := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	os.Chtimes(file, when, when)
	gaps := recordGaps(home, nil)
	if len(gaps) != 1 || gaps[0].kind != "no window" ||
		!gaps[0].at.Equal(when) {
		t.Errorf("gaps: %+v", gaps)
	}
}

// TestSeamsPrintGaps checks that each gap prints its time, its line number if
// it has one, and the ask when nothing covers it.
func TestSeamsPrintGaps(t *testing.T) {
	var out bytes.Buffer
	at := time.Date(2026, 10, 9, 20, 0, 0, 0, time.UTC)
	printGaps(&out, []gap{
		{at: at, line: 1, kind: "cut", what: "one"},
		{kind: "rewrite", what: "two"},
		{at: at.Add(time.Hour), line: 7, kind: "jump", what: "three"},
		{at: at.Add(2 * time.Hour), kind: "fork", what: "four"},
	}, nil, "s", "the owner")
	ask := "    " + ledger.Ask("the owner") + "\n"
	want := "  time unknown  rewrite: two\n" + ask +
		"  2026-10-09 13:00 PDT  line 1  cut: one\n" + ask +
		"  2026-10-09 14:00 PDT  line 7  jump: three\n" + ask +
		"  2026-10-09 15:00 PDT  fork: four\n" + ask
	if out.String() != want {
		t.Errorf("gaps:\n%s\nwant:\n%s", out.String(), want)
	}
}

// TestSeamsOwnerAndAgent checks that the owner and agent names come from the
// record's config, with generic names when it does not parse.
func TestSeamsOwnerAndAgent(t *testing.T) {
	home := &paths{keel: t.TempDir()}
	config := filepath.Join(home.keel, "config.yml")
	os.WriteFile(config, []byte("owner: morgan\nagent: sage\n"), 0o644)
	if ownerOf(home) != "morgan" || agentOf(home) != "sage" {
		t.Errorf("from the config: %q %q", ownerOf(home), agentOf(home))
	}
	os.WriteFile(config, []byte("owner: [\n"), 0o644)
	if ownerOf(home) != "the owner" || agentOf(home) != "the agent" {
		t.Errorf("a wrong config: %q %q", ownerOf(home), agentOf(home))
	}
}

// seamsBoundaryAt returns a transcript with one compaction at the given time,
// in the harness's format.
func seamsBoundaryAt(t *testing.T, at time.Time) *transcript.Transcript {
	t.Helper()
	file := filepath.Join(t.TempDir(), "s.jsonl")
	line := `{"type":"system","subtype":"compact_boundary","timestamp":"` +
		at.UTC().Format("2006-01-02T15:04:05.000Z") +
		`","compactMetadata":{"trigger":"auto"}}` + "\n"
	if err := os.WriteFile(file, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	tr, err := transcript.Scan(file)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}
