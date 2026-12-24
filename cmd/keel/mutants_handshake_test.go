package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The tests below pin down details of handshake.go that mutation testing found
// untested.

// handshakeClock is 13:00 PDT, 20:00 UTC.
var handshakeClock = time.Date(2026, 10, 8, 20, 0, 0, 0, time.UTC)

// handshakeStamp is the record file name for a handshake at handshakeClock.
const handshakeStamp = "20261008-130000.json"

// handshakeBoundary returns a compaction boundary line with its token counts,
// in the harness's format.
func handshakeBoundary(pre, post int) string {
	return `{"type":"system","subtype":"compact_boundary",` +
		`"timestamp":"2026-10-08T08:00:00.000Z","compactMetadata":` +
		`{"trigger":"auto","preTokens":` + strconv.Itoa(pre) +
		`,"postTokens":` + strconv.Itoa(post) + `}}` + "\n"
}

// handshakeTranscript replaces the transcript that setupHandshake wrote.
func handshakeTranscript(t *testing.T, body string) {
	t.Helper()
	path := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p", "hs-1.jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// handshakeWrite writes a file, creating its directory.
func handshakeWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// handshakeRun runs one handshake at clock and returns the report.
func handshakeRun(
	t *testing.T,
	home *paths,
	source string,
	clock time.Time,
) string {
	t.Helper()
	var out bytes.Buffer
	if err := handshake(home, &out, source, clock); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// handshakeLacks fails the test for each line missing from the report.
func handshakeLacks(t *testing.T, report string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
}

// handshakeUmask sets the umask to 022 for the test, so directory and file
// modes are the same on any machine.
func handshakeUmask(t *testing.T) {
	t.Helper()
	old := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(old) })
}

// TestHandshakeCompactionFigures checks that the last compaction's token
// figures are shown only when both counts are above zero, and that the report
// says when there are none.
func TestHandshakeCompactionFigures(t *testing.T) {
	home := setupHandshake(t)
	user := `{"type":"user","timestamp":"2026-10-08T07:03:00.000Z",` +
		`"message":{"role":"user","content":"hello"}}` + "\n"
	for _, scenario := range []struct {
		pre, post int
		want      string
	}{
		{0, 5, "auto: no token figures\n"},
		{5, 0, "auto: no token figures\n"},
		{0, 0, "auto: no token figures\n"},
		{1, 1, "auto: 1 of 1 tokens kept (100.0%)\n"},
		{5, 1, "auto: 1 of 5 tokens kept (20.0%)\n"},
		{1234, 1000, "auto: 1,000 of 1,234 tokens kept (81.0%)\n"},
	} {
		handshakeTranscript(t, user+handshakeBoundary(scenario.pre, scenario.post))
		report := handshakeRun(t, home, "manual", handshakeClock)
		handshakeLacks(
			t,
			report,
			"  compactions 1; last 2026-10-08T08:00Z "+scenario.want,
		)
	}
	handshakeTranscript(t, user)
	report := handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(t, report, "\n  compactions 0\n")
	handshakeLacks(t, report, "her last 2026-10-08 00:03 PDT\n")
}

// TestHandshakeTurnsAndModel checks the report's turn counts, the time of the
// owner's last turn and the model the transcript ran as.
func TestHandshakeTurnsAndModel(t *testing.T) {
	home := setupHandshake(t)
	report := handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(
		t,
		report,
		"  turns       hers 2, the agent 2; her last "+
			"2026-10-08 01:02 PDT\n",
		"keel handshake  Thu 2026-10-08 13:00 PDT  session hs-1 "+
			"(KEEL_SID)\n",
	)
	handshakeTranscript(t, `{"type":"assistant","timestamp":`+
		`"2026-10-08T07:03:30.000Z","message":{"role":"assistant",`+
		`"content":[{"type":"text","text":"hi"}]}}`+"\n")
	report = handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(t, report, "her last none\n")
	if strings.Contains(report, "ran as") {
		t.Errorf("no model was recorded, and none is said:\n%s", report)
	}
}

// TestHandshakeSessionIsEightCharacters checks that the record keeps only the
// first eight characters of the session id.
func TestHandshakeSessionIsEightCharacters(t *testing.T) {
	setupHandshake(t)
	long := "abcdefghijkl"
	dir := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p")
	raw, err := os.ReadFile(filepath.Join(dir, "hs-1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	handshakeWrite(t, filepath.Join(dir, long+".jsonl"), string(raw))
	t.Setenv("KEEL_SID", long)
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	report := handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(t, report, "  session abcdefgh (KEEL_SID)\n")
	rec, _ := lastRecord(home)
	if rec == nil || rec.Session != "abcdefgh" {
		t.Errorf("the record's session: %+v", rec)
	}
}

// TestHandshakeSpoolFromHome checks that the spool is found under HOME when
// KEEL_SPOOL is not set, and that the context line shows whichever figures it
// has, with a question mark for a missing one.
func TestHandshakeSpoolFromHome(t *testing.T) {
	home := setupHandshake(t)
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("KEEL_SPOOL", "")
	spoolDir := filepath.Join(userHome, "var", "the cluster", "claude-spool")
	handshakeWrite(
		t,
		filepath.Join(spoolDir, "hs-1.json"),
		`{"context_window":{"used_percentage":42.5}}`,
	)
	report := handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(
		t, report,
		"  context     42% used; cost ?"+
			" (the statusline's figures, which lag a wake)\n",
	)
	handshakeWrite(
		t,
		filepath.Join(spoolDir, "hs-1.json"),
		`{"cost":{"total_cost_usd":1.239}}`,
	)
	report = handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(t, report, "  context     ? used; cost $1.23 (")
	handshakeWrite(
		t,
		filepath.Join(spoolDir, "hs-1.json"),
		`{"context_window":{"used_percentage":"a lot"},"cost":[]}`,
	)
	report = handshakeRun(t, home, "manual", handshakeClock)
	if strings.Contains(report, "context ") {
		t.Errorf("figures of the wrong type are not figures:\n%s", report)
	}
	handshakeWrite(t, filepath.Join(spoolDir, "hs-1.json"), `not json`)
	report = handshakeRun(t, home, "manual", handshakeClock)
	if strings.Contains(report, "context ") {
		t.Errorf("a spool that is not json says nothing:\n%s", report)
	}
}

// TestHandshakeHandoffLine checks the handoff line: the age of the
// hand-written handoff and of now.md, and the session the handoff names, read
// from its first line only.
func TestHandshakeHandoffLine(t *testing.T) {
	home := setupHandshake(t)
	handoffFile := filepath.Join(os.Getenv("KEEL_WAKE"), "HANDOFF.md")
	nowFile := filepath.Join(home.handoffs, "now.md")
	old := handshakeClock.Add(-90 * time.Minute)
	recent := handshakeClock.Add(-30 * time.Minute)
	os.Chtimes(handoffFile, old, old)
	os.Chtimes(nowFile, recent, recent)
	report := handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(
		t, report,
		"  handoff     by hand 1.5h ago (written from session "+
			"12345678); now.md 30m ago\n",
	)
	handshakeWrite(
		t, handoffFile,
		"by hand\nsession 12345678-1234-1234-1234-123456789abc\n",
	)
	os.Chtimes(handoffFile, old, old)
	report = handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(
		t, report,
		"by hand 1.5h ago (written from session none); now.md 30m ago\n",
	)
	os.Remove(nowFile)
	report = handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(t, report, "(written from session none); now.md MISSING\n")
	os.Remove(handoffFile)
	report = handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(t, report, "  handoff     by hand MISSING; now.md MISSING\n")
}

// TestHandshakeMemoryLine checks the memory line: files, index lines and
// bytes, the index's age, changes since the last run, and a verdict when the
// index is long.
func TestHandshakeMemoryLine(t *testing.T) {
	home := setupHandshake(t)
	mem := t.TempDir()
	t.Setenv("KEEL_MEMORY", mem)
	for _, name := range []string{"old.md"} {
		handshakeWrite(t, filepath.Join(mem, name), "x")
	}
	report := handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(
		t, report,
		"  memory      1 files, 0 index lines, 0 index bytes, no index  ("+
			mem+")\n",
	)
	handshakeMemoryArrive(t, home, mem)
	handshakeMemoryLeave(t, home, mem)
	handshakeMemoryGone(t, home, mem)
}

// handshakeMemoryArrive adds five notes and removes one, and checks that the
// memory line names the first four new ones and gives no verdict on a short
// index.
func handshakeMemoryArrive(t *testing.T, home *paths, mem string) {
	t.Helper()
	// Five are added and one removed. The report names the first four.
	os.Remove(filepath.Join(mem, "old.md"))
	for _, name := range []string{"a.md", "b.md", "c.md", "d.md", "e.md"} {
		handshakeWrite(t, filepath.Join(mem, name), "x")
	}
	handshakeWrite(t, filepath.Join(mem, "MEMORY.md"), "- [a](a.md)\n")
	past := time.Now().Add(-330 * time.Second)
	os.Chtimes(filepath.Join(mem, "MEMORY.md"), past, past)
	report := handshakeRun(
		t, home, "manual", handshakeClock.Add(time.Minute),
	)
	handshakeLacks(
		t, report,
		"  memory      5 files, 1 index lines, 12 index bytes, "+
			"index changed 5m ago; since 2026-10-08T13:00: +5 -1 "+
			"(a, b, c, d)  ("+mem+")\n",
	)
	if strings.Contains(report, "  MEMORY      ") {
		t.Errorf("a short index has no verdict:\n%s", report)
	}
}

// handshakeMemoryLeave removes four notes and checks the memory line, then
// tries an index with no entries and one that is too long.
func handshakeMemoryLeave(t *testing.T, home *paths, mem string) {
	t.Helper()
	// Four removed and none added: no names in parentheses.
	for _, name := range []string{"b.md", "c.md", "d.md", "e.md"} {
		os.Remove(filepath.Join(mem, name))
	}
	report := handshakeRun(
		t, home, "manual", handshakeClock.Add(2*time.Minute),
	)
	handshakeLacks(t, report, "; since 2026-10-08T13:01: +0 -4  ("+mem+")\n")
	// An index with no entries counts as no index, and a long one gets a
	// verdict.
	handshakeWrite(t, filepath.Join(mem, "MEMORY.md"), "words only\n")
	report = handshakeRun(
		t, home, "manual", handshakeClock.Add(3*time.Minute),
	)
	handshakeLacks(t, report, "0 index lines, 11 index bytes, no index")
	handshakeWrite(
		t, filepath.Join(mem, "MEMORY.md"),
		strings.Repeat("- [a](a.md)\n", 201),
	)
	report = handshakeRun(
		t, home, "manual", handshakeClock.Add(4*time.Minute),
	)
	handshakeLacks(
		t, report,
		"\n  MEMORY      INDEX OVER THE LOAD CAP: 201 lines of 200, ",
	)
}

// handshakeMemoryGone points the memory at a missing directory and checks that
// the record still has an empty list.
func handshakeMemoryGone(t *testing.T, home *paths, mem string) {
	t.Helper()
	// The memory directory does not exist.
	t.Setenv("KEEL_MEMORY", filepath.Join(mem, "nowhere"))
	report := handshakeRun(
		t, home, "manual", handshakeClock.Add(5*time.Minute),
	)
	handshakeLacks(t, report, "0 files, 0 index lines, 0 index bytes, no index")
	files, _ := filepath.Glob(filepath.Join(hsDir(home), "*.json"))
	raw, err := os.ReadFile(files[len(files)-1])
	if err != nil || !strings.Contains(string(raw), `"memory_files": []`) {
		t.Errorf("an empty list is a list in the record: %v\n%s", err, raw)
	}
}

// TestHandshakeNewRefusals checks that the refusals line counts new refusals:
// the current count less the count at the last handshake. If that is negative,
// or there was no last handshake, all of them are new.
func TestHandshakeNewRefusals(t *testing.T) {
	home := setupHandshake(t)
	first := handshakeRun(t, home, "manual", handshakeClock)
	handshakeLacks(
		t, first,
		"  REFUSALS    1 new since the last handshake (1 in all; "+
			"codes cyber)",
	)
	prior := func(refusals string) {
		handshakeWrite(
			t,
			filepath.Join(hsDir(home), "20261008-120000.json"),
			`{"at":"2026-10-08T12:00:00-07:00","refusals":`+refusals+"}",
		)
	}
	later := handshakeClock.Add(time.Hour)
	os.RemoveAll(hsDir(home))
	prior("0")
	handshakeLacks(
		t, handshakeRun(t, home, "manual", later),
		"  REFUSALS    1 new since the last handshake (1 in all; ",
	)
	os.RemoveAll(hsDir(home))
	prior("5")
	handshakeLacks(
		t, handshakeRun(t, home, "manual", later),
		"  REFUSALS    1 new since the last handshake (1 in all; ",
	)
	os.RemoveAll(hsDir(home))
	prior("1")
	if got := handshakeRun(t, home, "manual", later); strings.Contains(
		got, "REFUSALS",
	) {
		t.Errorf("no refusal is new:\n%s", got)
	}
}

// TestHandshakeWriteFailures checks that a record that cannot be written is an
// error, and that a written one has modes others can read.
func TestHandshakeWriteFailures(t *testing.T) {
	handshakeUmask(t)
	home := setupHandshake(t)
	if err := os.MkdirAll(
		filepath.Join(hsDir(home), handshakeStamp+".tmp"), 0o755,
	); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := handshake(home, &out, "manual", handshakeClock); err == nil {
		t.Error("a record that cannot be written is an error")
	}
	os.RemoveAll(hsDir(home))
	handshakeRun(t, home, "manual", handshakeClock)
	info, err := os.Stat(hsDir(home))
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("the handshakes directory: %v %v", info, err)
	}
	info, err = os.Stat(filepath.Join(hsDir(home), handshakeStamp))
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("the record: %v %v", info, err)
	}
}

// TestHandshakeNeedsATranscript checks that a handshake needs a session and a
// readable transcript for it, and names what is missing.
func TestHandshakeNeedsATranscript(t *testing.T) {
	home := setupHandshake(t)
	var out bytes.Buffer
	home.session = ""
	if err := handshake(home, &out, "manual", handshakeClock); err == nil ||
		!strings.Contains(err.Error(), "no session") {
		t.Errorf("no session: %v", err)
	}
	home.session = "nothere"
	if err := handshake(home, &out, "manual", handshakeClock); err == nil ||
		!strings.Contains(err.Error(), "no nothere.jsonl") {
		t.Errorf("no transcript: %v", err)
	}
	home.session = "hs-1"
	path := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p", "hs-1.jsonl")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0o600)
	if err := handshake(home, &out, "manual", handshakeClock); err == nil {
		t.Error("a transcript that cannot be read is an error")
	}
}

// TestHandshakeReadChecks checks that at most three recall questions are read,
// and that fewer are not padded.
func TestHandshakeReadChecks(t *testing.T) {
	home := setupHandshake(t)
	file := filepath.Join(home.keel, "handshake-checks.json")
	questions := func(count int) string {
		var parts []string
		for i := 0; i < count; i++ {
			parts = append(
				parts,
				`{"q":"question `+string(rune('a'+i))+
					`","must_contain":["x"]}`,
			)
		}
		return "[" + strings.Join(parts, ",") + "]"
	}
	for count, want := range map[int]int{0: 0, 1: 1, 2: 2, 3: 3, 4: 3, 5: 3} {
		handshakeWrite(t, file, questions(count))
		got := readChecks(home)
		if len(got) != want {
			t.Errorf("%d questions: %d read, want %d", count, len(got), want)
		}
		for i, check := range got {
			if check.Question != "question "+string(rune('a'+i)) {
				t.Errorf("%d questions: %d is %q", count, i, check.Question)
			}
		}
	}
	os.Remove(file)
	if got := readChecks(home); got != nil {
		t.Errorf("no file, no questions: %v", got)
	}
}

// TestHandshakeAnswerEdges checks that a missing answer is a miss, that a
// single question is scored, and that a failed write is an error.
func TestHandshakeAnswerEdges(t *testing.T) {
	home := setupHandshake(t)
	var out bytes.Buffer
	file := filepath.Join(home.keel, "handshake-checks.json")
	os.Remove(file)
	if err := handshakeAnswer(home, &out, nil); err == nil ||
		!strings.Contains(err.Error(), "no checks in ") {
		t.Errorf("no checks: %v", err)
	}
	handshakeWrite(
		t, file,
		`[{"q":"one","must_contain":["wake/HANDOFF.md","plant"]}]`,
	)
	if err := handshakeAnswer(home, &out, nil); err == nil ||
		!strings.Contains(err.Error(), "no handshake to score") {
		t.Errorf("no handshake: %v", err)
	}
	handshakeRun(t, home, "manual", handshakeClock)
	out.Reset()
	if err := handshakeAnswer(
		home, &out, []string{"WAKE/handoff.md, she PLANTED it"},
	); err != nil {
		t.Fatal(err)
	}
	want := "recall 1/1\n  (1) ok: expected wake/HANDOFF.md; plant\n"
	if out.String() != want {
		t.Errorf("one question:\n%s", out.String())
	}
	handshakeAnswerFewer(t, home, file)
	_, path := lastRecord(home)
	if err := os.MkdirAll(path+".tmp", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := handshakeAnswer(home, &out, []string{"a"}); err == nil {
		t.Error("a score that cannot be written is an error")
	}
}

// handshakeAnswerFewer scores one answer against three questions and checks
// that the two unanswered ones are misses.
func handshakeAnswerFewer(t *testing.T, home *paths, file string) {
	t.Helper()
	var out bytes.Buffer
	handshakeWrite(
		t, file,
		`[{"q":"one","must_contain":["a"]},`+
			`{"q":"two","must_contain":["b"]},`+
			`{"q":"three","must_contain":["c"]}]`,
	)
	if err := handshakeAnswer(home, &out, []string{"a"}); err != nil {
		t.Fatal(err)
	}
	want := "recall 1/3\n  (1) ok: expected a\n  (2) MISS: expected b\n" +
		"  (3) MISS: expected c\n"
	if out.String() != want {
		t.Errorf("fewer answers than questions:\n%s", out.String())
	}
}

// TestHandshakeLastRecord checks that if the newest record is not valid JSON,
// there is no last record. keel does not fall back to an older one.
func TestHandshakeLastRecord(t *testing.T) {
	home := setupHandshake(t)
	if rec, path := lastRecord(home); rec != nil || path != "" {
		t.Errorf("none yet: %v %q", rec, path)
	}
	handshakeWrite(
		t, filepath.Join(hsDir(home), "20261008-100000.json"),
		`{"at":"then"}`,
	)
	rec, path := lastRecord(home)
	if rec == nil || rec.At != "then" || !strings.HasSuffix(
		path, "20261008-100000.json",
	) {
		t.Errorf("the one record: %v %q", rec, path)
	}
	handshakeWrite(
		t, filepath.Join(hsDir(home), "20261008-110000.json"), `{"at":`,
	)
	if rec, path := lastRecord(home); rec != nil || path != "" {
		t.Errorf("the newest is not json: %v %q", rec, path)
	}
}

// TestHandshakeMemoryDir checks where keel looks for the harness's memory. The
// order is KEEL_MEMORY, the record's config, the working directory's settings
// (local before shared, with ~ expanded), then the default under the projects
// directory.
func TestHandshakeMemoryDir(t *testing.T) {
	root := t.TempDir()
	home := &paths{keel: root}
	cwd := t.TempDir()
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	t.Setenv("KEEL_MEMORY", "")
	settings := filepath.Join(cwd, ".claude")
	fallback := memoryDir(nil, cwd)
	handshakeWrite(
		t, filepath.Join(settings, "settings.json"),
		`{"autoMemoryDirectory":"/shared"}`,
	)
	if got := memoryDir(home, cwd); got != "/shared" {
		t.Errorf("the shared settings: %s", got)
	}
	handshakeWrite(
		t, filepath.Join(settings, "settings.local.json"), `{}`,
	)
	if got := memoryDir(home, cwd); got != "/shared" {
		t.Errorf("settings that name nothing are passed over: %s", got)
	}
	handshakeWrite(
		t, filepath.Join(settings, "settings.local.json"),
		`{"autoMemoryDirectory":"~/mine"}`,
	)
	if got := memoryDir(home, cwd); got != filepath.Join(userHome, "mine") {
		t.Errorf("the home directory spelled out: %s", got)
	}
	handshakeWrite(
		t, filepath.Join(settings, "settings.local.json"), `not json`,
	)
	if got := memoryDir(home, cwd); got != "/shared" {
		t.Errorf("settings that are not json are passed over: %s", got)
	}
	handshakeMemoryDirConfig(t, home, root, cwd, fallback)
}

// handshakeMemoryDirConfig removes the settings and checks the default, then
// the record's config, then the environment over both.
func handshakeMemoryDirConfig(
	t *testing.T,
	home *paths,
	root, cwd, fallback string,
) {
	t.Helper()
	settings := filepath.Join(cwd, ".claude")
	os.Remove(filepath.Join(settings, "settings.json"))
	os.Remove(filepath.Join(settings, "settings.local.json"))
	if got := memoryDir(home, cwd); got != fallback {
		t.Errorf("the default: %s, want %s", got, fallback)
	}
	handshakeWrite(t, filepath.Join(root, "config.yml"), "agent: x\n")
	if got := memoryDir(home, cwd); got != fallback {
		t.Errorf("a config that names no memory: %s", got)
	}
	handshakeWrite(
		t, filepath.Join(root, "config.yml"), "memory: /from/config\n",
	)
	if got := memoryDir(home, cwd); got != "/from/config" {
		t.Errorf("the record's config: %s", got)
	}
	t.Setenv("KEEL_MEMORY", "/from/env")
	if got := memoryDir(home, cwd); got != "/from/env" {
		t.Errorf("the environment: %s", got)
	}
}

// TestHandshakeMemoryShape checks which files count as notes (not the index, a
// README, a directory or another file type), the index's entries, size and
// age, and a missing directory.
func TestHandshakeMemoryShape(t *testing.T) {
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	t.Setenv("KEEL_MEMORY", filepath.Join(t.TempDir(), "nowhere"))
	files, index, size, age := memory(nil, t.TempDir())
	if files != nil || index != 0 || size != 0 || age != -1 {
		t.Errorf("no directory: %v %d %d %v", files, index, size, age)
	}
	mem := t.TempDir()
	t.Setenv("KEEL_MEMORY", mem)
	for _, name := range []string{
		"b.md", "a.md", "MEMORY.md", "README.md", "notes.txt",
	} {
		handshakeWrite(t, filepath.Join(mem, name), "x")
	}
	if err := os.Mkdir(filepath.Join(mem, "sub.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	handshakeWrite(
		t, filepath.Join(mem, "MEMORY.md"),
		"# index\n- [a](a.md)\n- plain\n- [b](b.md)\n",
	)
	past := time.Now().Add(-90 * time.Minute)
	os.Chtimes(filepath.Join(mem, "MEMORY.md"), past, past)
	files, index, size, age = memory(nil, t.TempDir())
	if strings.Join(files, " ") != "a.md b.md" || index != 2 ||
		size != 40 || age < 89*time.Minute || age > 91*time.Minute {
		t.Errorf("the shape: %v %d %d %v", files, index, size, age)
	}
}

// TestHandshakeIndexVerdict checks the index limits. Over either limit is
// reported as OVER. Within ten lines or 1,500 bytes of either is reported as
// near. Otherwise there is no verdict.
func TestHandshakeIndexVerdict(t *testing.T) {
	for _, scenario := range []struct {
		lines, bytes int
		want         string
	}{
		{0, 0, ""},
		{190, 23500, ""},
		{191, 0, "near"},
		{0, 23501, "near"},
		{200, 25000, "near"},
		{201, 0, "OVER"},
		{0, 25001, "OVER"},
		{200, 25001, "OVER"},
		{201, 25000, "OVER"},
	} {
		got := indexVerdict(scenario.lines, scenario.bytes)
		switch scenario.want {
		case "":
			if got != "" {
				t.Errorf("%d lines, %d bytes: %q", scenario.lines, scenario.bytes, got)
			}
		case "near":
			if !strings.HasPrefix(got, "index near the load cap: ") {
				t.Errorf("%d lines, %d bytes: %q", scenario.lines, scenario.bytes, got)
			}
		default:
			if !strings.HasPrefix(got, "INDEX OVER THE LOAD CAP: ") {
				t.Errorf("%d lines, %d bytes: %q", scenario.lines, scenario.bytes, got)
			}
		}
	}
}

// TestHandshakeAgoPhrases checks the wording of ages, including where minutes
// turn into hours and hours into days.
func TestHandshakeAgoPhrases(t *testing.T) {
	for min, want := range map[int]string{
		-1:         "missing",
		0:          "0m ago",
		1:          "1m ago",
		59:         "59m ago",
		60:         "1.0h ago",
		90:         "1.5h ago",
		600:        "10.0h ago",
		2879:       "48.0h ago",
		2880:       "2.0d ago",
		2900:       "2.0d ago",
		144000:     "100.0d ago",
		48*60 - 60: "47.0h ago",
	} {
		if got := ago(min); got != want {
			t.Errorf("%d: %q, want %q", min, got, want)
		}
	}
	if got := fileAge(nil); got != "MISSING" {
		t.Errorf("no file: %q", got)
	}
	if got := fileAge(&hsFile{AgeMin: 5}); got != "5m ago" {
		t.Errorf("five minutes: %q", got)
	}
}
