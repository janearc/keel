package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/keel/transcript"
)

// sessionFixture is a synthetic session with made-up words, one compaction and
// enough turns after it. The summary stamped after the boundary tests the Who
// filter, not the time filter.
const sessionFixture = `{"type":"user","timestamp":"2026-10-08T07:03:00.000Z","message":{"role":"user","content":"before the cut"}}
{"type":"assistant","timestamp":"2026-10-08T07:03:30.000Z","message":{"role":"assistant","content":[{"type":"text","text":"I will remember that."}]}}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T08:00:00.000Z","compactMetadata":{"trigger":"manual"}}
{"type":"user","timestamp":"2026-10-08T08:00:02.000Z","message":{"role":"user","content":"This session is being continued from a previous conversation. Summary."}}
{"type":"user","timestamp":"2026-10-08T08:01:00.000Z","message":{"role":"user","content":"wow, buses, man"}}
{"type":"assistant","timestamp":"2026-10-08T08:01:30.000Z","message":{"role":"assistant","content":[{"type":"text","text":"I'll stay read-only, as you asked."}]}}
{"type":"user","timestamp":"2026-10-08T08:02:00.000Z","message":{"role":"user","content":"thanks, rose bed perfect"}}
{"type":"assistant","timestamp":"2026-10-08T08:02:30.000Z","message":{"role":"assistant","content":[{"type":"text","text":"Build log: twelve packages, lint clean, nothing changed."}]}}
{"type":"user","timestamp":"2026-10-08T08:03:00.000Z","message":{"role":"user","content":"and the parser-tested build, do not forget it"}}
`

func setup(t *testing.T, transcriptBody string) *paths {
	t.Helper()
	root := t.TempDir()
	projects := t.TempDir()
	t.Setenv("KEEL_ROOT", root)
	t.Setenv("KEEL_SID", "syn-2")
	t.Setenv("KEEL_PROJECTS", projects)
	dir := filepath.Join(projects, "-p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "syn-2.jsonl"), []byte(transcriptBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "keel"), 0o755); err != nil {
		t.Fatal(err)
	}
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

var clock = time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)

func readNow(t *testing.T, home *paths) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home.handoffs, "now.md"))
	if err != nil {
		t.Fatal("now.md not written:", err)
	}
	return string(raw)
}

func TestNowWritesTheWindowInProgress(t *testing.T) {
	home := setup(t, sessionFixture)
	var out bytes.Buffer
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	got := readNow(t, home)
	for _, want := range []string{
		"# handoff now (since 10-08 01:00) (mechanical;", // the boundary, in local time
		`J ="wow, buses, man" [now (since 10-08 01:00) 08:01]`,
		`P ="I'll stay read-only, as you asked." [now (since 10-08 01:00) 08:01]`,
		`J→P praise ="thanks, rose bed perfect"`,
		`J→P correct ="and the parser-tested build, do not forget it"`,
		"J vocab(parser-tested)",
		"J turns(3) hours(08)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("now.md lacks %q:\n%s", want, got)
		}
	}
	for _, absent := range []string{"before the cut", "Build log", "being continued"} {
		if strings.Contains(got, absent) {
			t.Errorf(
				"now.md carries %q: a turn from before the boundary, a non-relational one, or the summary:\n%s",
				absent,
				got,
			)
		}
	}
	if _, err := os.Stat(filepath.Join(home.keel, "CURRENT.md")); err != nil {
		t.Error("CURRENT.md not rebuilt")
	}
	if !strings.Contains(
		out.String(),
		`"msg": "handoff written (mechanical)", "label": "now (since 10-08 01:00)", "bytes": `,
	) ||
		!strings.Contains(
			out.String(),
			`"msg": "CURRENT.md rebuilt", "handoffs": 1, "bytes": `,
		) {
		t.Errorf(
			"log lines are not in the python's shape:\n%s",
			out.String(),
		)
	}
}

// verbsRec is one transcript record for a user or assistant turn at a time.
func verbsRec(ts, who, text string) string {
	if who == "user" {
		return fmt.Sprintf(
			`{"type":"user","timestamp":"%s","message":{"role":"user","content":%q}}`,
			ts,
			text,
		)
	}
	return fmt.Sprintf(
		`{"type":"assistant","timestamp":"%s","message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`,
		ts,
		text,
	)
}

// verbsPraise is "A thanks " padded with letter to count characters. It never
// counts as typed at length.
func verbsPraise(letter string, count int) string {
	return "A thanks " + strings.Repeat(letter, count-9)
}

// verbsLower is count lowercase letters, which counts as typed at length from
// 500.
func verbsLower(count int) string { return strings.Repeat("a", count) }

// verbsNowCutsBody is a window of eleven turns, each on the edge of one of the
// cuts.
func verbsNowCutsBody() string {
	return strings.Join([]string{
		verbsRec("2026-10-08T08:01:00.000Z", "user", verbsPraise("e", 699)),
		verbsRec("2026-10-08T08:02:00.000Z", "user", verbsPraise("f", 700)),
		verbsRec("2026-10-08T08:03:00.000Z", "user", verbsPraise("g", 701)),
		verbsRec("2026-10-08T08:04:00.000Z", "user", verbsPraise("h", 1499)),
		verbsRec("2026-10-08T08:05:00.000Z", "user", verbsPraise("i", 1500)),
		verbsRec("2026-10-08T08:06:00.000Z", "user", verbsLower(499)),
		verbsRec("2026-10-08T08:07:00.000Z", "user", verbsLower(500)),
		verbsRec("2026-10-08T08:08:00.000Z", "user", verbsLower(1200)),
		verbsRec(
			"2026-10-08T08:09:00.000Z",
			"assistant",
			"you "+strings.Repeat("b", 597),
		), // 601 characters, relational, cut to 600
		verbsRec(
			"2026-10-08T08:10:00.000Z",
			"assistant",
			strings.Repeat("c", 1497)+" you",
		), // "you" ends past 1500, so dropped
		verbsRec(
			"2026-10-08T08:11:00.000Z",
			"assistant",
			strings.Repeat("d", 1495)+" you",
		), // "you" is within 1500, so kept and cut
	}, "\n") + "\n"
}

// verbsNowCutsOwner checks how the owner's turns are cut: whole up to 700
// characters, cut to 700 above that, whole when typed at length, and the
// 1500-character turn written out in full only once.
func verbsNowCutsOwner(t *testing.T, got string) {
	t.Helper()
	// Turns with a capital under 1500: whole at 699 and 700, cut to 700 at 701
	// and 1499. At 1500 the turn is whole under TYPED, and under praise it has
	// its first 120 characters and a note, so it is in the file only once.
	for _, want := range []string{
		"J\u2192P praise =\"" + verbsPraise("e", 699) + "\" [",
		"J\u2192P praise =\"" + verbsPraise("f", 700) + "\" [",
		"J\u2192P praise =\"" + verbsPraise("g", 700) + "\" [",
		"J\u2192P praise =\"" + verbsPraise("h", 700) + "\" [",
		"J\u2192P praise =\"" + verbsPraise("i", 120) +
			"...\" (whole under TYPED AT LENGTH) [",
		"J TYPED(1500b) =\"" + verbsPraise("i", 1500) + "\" [",
		"J TYPED(500b) =\"" + verbsLower(500) + "\" [",
		"J TYPED(1200b) =\"" + verbsLower(1200) + "\" [",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q", want[:40])
		}
	}
	for _, absent := range []string{verbsPraise("g", 701), verbsPraise("h", 1499), "J TYPED(499b)", "J TYPED(1499b)", "J TYPED(700b)", "cccc"} {
		if strings.Contains(got, absent) {
			t.Errorf("carries %q", absent[:min(len(absent), 24)])
		}
	}
	if count := strings.Count(got, verbsPraise("i", 1500)); count != 1 {
		t.Errorf("the 1500 is in the file %d times, want once", count)
	}
}

// TestNowCuts checks that the owner's turns are cut to 700 characters unless
// typed at length or 1500 or longer. The agent's are cut to 600, and kept
// only if their first 1500 characters are relational. Every turn has a word
// that puts it in a section, so the cut shows in the handoff.
func TestNowCuts(t *testing.T) {
	home := setup(t, verbsNowCutsBody())
	var out bytes.Buffer
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	got := readNow(t, home)
	if !strings.Contains(got, "J turns(8) hours(08)") {
		t.Errorf("stats:\n%s", got)
	}
	verbsNowCutsOwner(t, got)
	// The two assistant turns that are kept, b and d, are cut to 600.
	if !strings.Contains(got, `P ="you `+strings.Repeat("b", 596)+`" [`) ||
		!strings.Contains(got, `P ="`+strings.Repeat("d", 600)+`" [`) {
		t.Errorf(
			"assistant turns not cut to 600:\n%s",
			got[len(got)-800:],
		)
	}
}

func TestNowGuards(t *testing.T) {
	home := setup(t, sessionFixture)
	nowf := filepath.Join(home.handoffs, "now.md")
	os.MkdirAll(home.handoffs, 0o755)
	stale := clock.Add(-3 * time.Hour)
	fresh := clock.Add(-20 * time.Minute)
	verbsGuardByHand(t, home, nowf, stale)
	verbsGuardStale(t, home, nowf, stale)
	verbsGuardFresh(t, home, nowf, fresh)
}

// verbsGuardByHand checks that a hand-written now.md is never overwritten,
// however old.
func verbsGuardByHand(
	t *testing.T,
	home *paths,
	nowf string,
	stale time.Time,
) {
	t.Helper()
	var out bytes.Buffer

	// A hand-written now.md is never overwritten, however old.
	os.WriteFile(
		nowf,
		[]byte(
			"# handoff now, by hand\n\nREGISTER\nthe agent wrote this\n",
		),
		0o644,
	)
	os.Chtimes(nowf, stale, stale)
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(nowf)
	if !strings.Contains(string(raw), "the agent wrote this") ||
		!strings.Contains(out.String(), "by hand; kept") {
		t.Errorf(
			"a hand-written now.md was overwritten:\n%s\n%s",
			raw,
			out.String(),
		)
	}
}

// verbsGuardStale checks that a mechanical now.md older than two hours is
// refreshed, even though its header also says "by hand".
func verbsGuardStale(
	t *testing.T,
	home *paths,
	nowf string,
	stale time.Time,
) {
	t.Helper()
	var out bytes.Buffer

	// A mechanical one older than two hours is refreshed, even though its
	// header also says "by hand".
	os.WriteFile(
		nowf,
		[]byte(
			"# handoff now (since x) (mechanical; the agent refines THREAD and REGISTER by hand)\n\nREGISTER\nstale\n",
		),
		0o644,
	)
	os.Chtimes(nowf, stale, stale)
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(nowf)
	if strings.Contains(string(raw), "stale") {
		t.Errorf(
			"a stale mechanical now.md was kept:\n%s",
			out.String(),
		)
	}
}

// verbsGuardFresh checks that a now.md under two hours old is kept whatever it
// says, and one just past two hours is not.
func verbsGuardFresh(
	t *testing.T,
	home *paths,
	nowf string,
	fresh time.Time,
) {
	t.Helper()
	var out bytes.Buffer

	// One under two hours old is kept whatever it says. The mtime is set
	// against the same fake clock the guard reads.
	os.WriteFile(
		nowf,
		[]byte("# handoff now (mechanical; ...)\n\nREGISTER\nfresh\n"),
		0o644,
	)
	os.Chtimes(nowf, fresh, fresh)
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(nowf)
	if !strings.Contains(string(raw), "fresh") ||
		!strings.Contains(out.String(), `"age_min": 20`) {
		t.Errorf("a fresh now.md was overwritten:\n%s", out.String())
	}
	// One just past two hours is not.
	edge := clock.Add(-freshFor - time.Second)
	os.Chtimes(nowf, edge, edge)
	out.Reset()
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(nowf)
	if strings.Contains(string(raw), "fresh") {
		t.Error("a now.md just past two hours should be refreshed")
	}
}

func TestNowTooShort(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(sessionFixture), "\n")
	// After the boundary and the summary, lines 5 to 7 are three turns. With
	// the eighth it is four, since a non-relational assistant turn still
	// counts.
	three := strings.Join(lines[:7], "\n") + "\n"
	home := setup(t, three)
	var out bytes.Buffer
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home.handoffs, "now.md")); err == nil {
		t.Error("a window of three turns should write nothing")
	}
	if !strings.Contains(
		out.String(),
		`"msg": "current window too short", "turns": 3`,
	) {
		t.Errorf("log:\n%s", out.String())
	}
	four := strings.Join(lines[:8], "\n") + "\n"
	home = setup(t, four)
	out.Reset()
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home.handoffs, "now.md")); err != nil {
		t.Error("a window of four turns should write a handoff")
	}
}

func TestNowHonoursClosedPeriods(t *testing.T) {
	home := setup(t, sessionFixture)
	os.WriteFile(
		filepath.Join(home.keel, "config.yml"),
		[]byte(
			"closed:\n  - from: 2026-10-08T08:01:30-00:00\n    to: 2026-10-08T08:02:30-00:00\n",
		),
		0o644,
	)
	var out bytes.Buffer
	if err := now(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	// 08:01:30 to 08:02:30 inclusive holds three of the five turns. The two
	// left are too few.
	if !strings.Contains(out.String(), `"turns": 2`) {
		t.Errorf("closed period not applied:\n%s", out.String())
	}
}

// TestSeamForAnotherSessionWritesNothing checks that a hook's seam for another
// session, such as a fork started in the same directory, writes nothing. One
// for the record's own session works as usual.
func TestSeamForAnotherSessionWritesNothing(t *testing.T) {
	home := setup(t, sessionFixture)
	var out bytes.Buffer
	if err := seamFor(home, &out, clock, "a-fork"); err != nil {
		t.Fatal(err)
	}
	if got := tree(t, home.root); len(got) != 0 {
		t.Errorf("a seam for another session wrote %d files", len(got))
	}
	if !strings.Contains(
		out.String(),
		"seam for another session; nothing written",
	) {
		t.Errorf(
			"the seam did not say why it wrote nothing:\n%s",
			out.String(),
		)
	}
	if err := seamFor(home, &out, clock, home.session); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home.handoffs, "now.md")); err != nil {
		t.Error("a seam for the kept session wrote no now.md")
	}
}

// TestSeam runs seam on a session with one compaction. The closed window is
// written out with a handoff, as is now.md. A second run writes no numbered
// handoff, because one already on disk is never rewritten.
func TestSeam(t *testing.T) {
	home := setup(t, sessionFixture)
	var out bytes.Buffer
	if err := seam(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home.handoffs, "01.md")); err != nil {
		t.Errorf(
			"the closed window has no handoff: %v\n%s",
			err,
			out.String(),
		)
	}
	if got := readNow(t, home); !strings.Contains(
		got,
		`J ="wow, buses, man"`,
	) {
		t.Errorf("now.md is not the window in progress:\n%s", got)
	}
	first := tree(t, home.root)
	out.Reset()
	if err := seam(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), `"label": "w01"`) {
		t.Errorf(
			"a second seam rewrote a handoff already on disk:\n%s",
			out.String(),
		)
	}
	// Running twice changes nothing. keel appends to none of its files, so the
	// data directory is the same after the second run, apart from the built-at
	// line in CURRENT.md.
	second := tree(t, home.root)
	for name, body := range first {
		if second[name] != body {
			t.Errorf("%s changed on the second seam", name)
		}
	}
	for name := range second {
		if _, ok := first[name]; !ok {
			t.Errorf("%s appeared on the second seam", name)
		}
	}
}

// TestSeamReplacesAFreshNow checks that before a compaction, a fresh
// mechanical now.md that differs from the window is moved aside, so it is
// neither kept nor lost. One marked by hand is never touched.
func TestSeamReplacesAFreshNow(t *testing.T) {
	home := setup(t, sessionFixture)
	nowf := filepath.Join(home.handoffs, "now.md")
	os.MkdirAll(home.handoffs, 0o755)
	stale := "# handoff now (since 10-08 01:00) (mechanical; the agent refines THREAD and REGISTER by hand)\n\nTHREAD\n- typed into the mechanical file\n"
	os.WriteFile(nowf, []byte(stale), 0o644)
	os.Chtimes(nowf, clock.Add(-time.Minute), clock.Add(-time.Minute))
	var out bytes.Buffer
	if err := seam(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	if got := readNow(t, home); !strings.Contains(
		got,
		`J ="wow, buses, man"`,
	) {
		t.Errorf(
			"a fresh now.md was kept before a compaction:\n%s",
			got,
		)
	}
	if raw, err := os.ReadFile(filepath.Join(home.handoffs, "now.replaced.md")); err != nil ||
		string(raw) != stale {
		t.Errorf(
			"the replaced now.md was not kept aside whole: %v",
			err,
		)
	}
	mine := "# now, by hand\n\nTHREAD\n- the agent's own\n"
	os.WriteFile(nowf, []byte(mine), 0o644)
	if err := seam(home, &out, clock); err != nil {
		t.Fatal(err)
	}
	if got := readNow(t, home); got != mine {
		t.Errorf("seam touched a now.md marked by hand:\n%s", got)
	}
}

// tree returns every file under root by path, leaving out CURRENT.md's first
// line, which gives the time it was built.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(
		root,
		func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			name, _ := filepath.Rel(root, path)
			body := string(raw)
			if entry.Name() == "CURRENT.md" {
				_, body, _ = strings.Cut(body, "\n")
			}
			files[name] = body
			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// verbsSeedWindows writes window 3 whole, window 4 as a stub with a stale
// filtered copy, and window 5 with only a filtered copy.
func verbsSeedWindows(home *paths) {
	os.MkdirAll(filepath.Join(home.windows, "filtered"), 0o755)
	win := "<!-- window 3 -->\n\n### 2026-10-08T07:03:00  OPERATOR\n\nthanks, man\n\n### 2026-10-08T07:04:00  assistant\n\nI'll do it.\n\n"
	os.WriteFile(
		filepath.Join(home.windows, "03-window.md"),
		[]byte(win),
		0o644,
	)
	// Window 4 is a stub and also has a filtered copy from before it was
	// closed. It gets no handoff despite the copy.
	os.WriteFile(
		filepath.Join(home.windows, "04-window.md"),
		[]byte("<!-- window 4: NOT KEPT -->\n"),
		0o644,
	)
	os.WriteFile(
		filepath.Join(home.windows, "filtered", "04-window.filtered.md"),
		[]byte(
			"<!-- filtered -->\n\n### 2026-10-08T07:03:00  OPERATOR\n\nwords from a closed period\n\n",
		),
		0o644,
	)
	// Window 5 has only a filtered copy.
	os.WriteFile(
		filepath.Join(home.windows, "filtered", "05-window.filtered.md"),
		[]byte(
			"<!-- filtered -->\n\n### 2026-10-08T07:03:00  OPERATOR\n\nonly filtered\n\n",
		),
		0o644,
	)
}

func TestWriteWindow(t *testing.T) {
	home := setup(t, sessionFixture)
	verbsSeedWindows(home)
	var out bytes.Buffer
	if err := write(home, &out, 3); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(home.handoffs, "03.md"))
	if err != nil ||
		!strings.HasPrefix(string(raw), "# handoff w03 (mechanical;") ||
		!strings.Contains(
			string(raw),
			`J→P praise ="thanks, man" [w03 07:03]`,
		) {
		t.Errorf("03.md: %v\n%s", err, raw)
	}
	out.Reset()
	if err := write(home, &out, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home.handoffs, "04.md")); err == nil ||
		!strings.Contains(out.String(), "closed window") {
		t.Errorf(
			"a closed window should write nothing even with a filtered copy on disk:\n%s",
			out.String(),
		)
	}
	out.Reset()
	if err := write(home, &out, 5); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(home.handoffs, "05.md")); err != nil ||
		!strings.Contains(string(raw), "only filtered") {
		t.Errorf(
			"the filtered copy should be used when the window file is missing: %v",
			err,
		)
	}
	if err := write(home, &out, 9); err == nil ||
		!strings.Contains(err.Error(), "no window 9") {
		t.Errorf("a missing window should error by number, got %v", err)
	}
}

// TestSeamReadsTheTranscriptOnce checks that a seam reads the transcript once
// and passes it to every step. One read of 1.6 GB takes about eighteen
// seconds, and a hook is cancelled at sixty by default. Commands run by hand
// still read for themselves.
func TestSeamReadsTheTranscriptOnce(t *testing.T) {
	reads := 0
	scan = func(path string) (*transcript.Transcript, error) {
		reads++
		return transcript.Scan(path)
	}
	t.Cleanup(func() { scan = transcript.Scan })
	home := setup(t, sessionFixture)
	var out bytes.Buffer
	if err := seamFor(home, &out, clock, home.session); err != nil {
		t.Fatal(err)
	}
	if reads != 1 {
		t.Errorf("seam --hook read the transcript %d times", reads)
	}
	if _, err := os.Stat(filepath.Join(home.handoffs, "01.md")); err != nil {
		t.Errorf("the closed window has no handoff: %v", err)
	}
	if got := readNow(t, home); !strings.Contains(got,
		`J ="wow, buses, man"`) {
		t.Errorf("now.md is not the window in progress:\n%s", got)
	}
	reads = 0
	if err := layout(home, &out, false); err != nil {
		t.Fatal(err)
	}
	if reads != 1 {
		t.Errorf("layout by hand read the transcript %d times", reads)
	}
}

// TestSeamOverAnUnreadableTranscript checks that a seam with an unreadable
// transcript fails at the layout, before any handoff is written, as it did when
// each step read for itself. If only the first read fails and the layout's
// read succeeds, now.md is still written by reading again.
func TestSeamOverAnUnreadableTranscript(t *testing.T) {
	home := setup(t, sessionFixture)
	verbsWrite(
		t, filepath.Join(home.windows, "01-window.md"),
		"<!-- window 1 -->\n\n### 2026-10-08T07:03:00  OPERATOR\n\n"+
			"words\n\n",
	)
	saved := home.session
	home.session = "nothere"
	var out bytes.Buffer
	err := seamFor(home, &out, clock, "")
	if err == nil || !strings.Contains(err.Error(), "no nothere.jsonl") {
		t.Errorf("a seam with no transcript: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home.handoffs, "01.md")); err == nil {
		t.Error("a handoff was written after the layout failed")
	}
	home.session = saved
	if err := os.Remove(filepath.Join(home.windows,
		"01-window.md")); err != nil {
		t.Fatal(err)
	}
	reads := 0
	scan = func(path string) (*transcript.Transcript, error) {
		reads++
		if reads == 1 {
			return nil, fmt.Errorf("not yet")
		}
		return transcript.Scan(path)
	}
	t.Cleanup(func() { scan = transcript.Scan })
	if err := seamFor(home, &out, clock, home.session); err != nil {
		t.Fatal(err)
	}
	if got := readNow(t, home); !strings.Contains(got,
		`J ="wow, buses, man"`) {
		t.Errorf("now.md after a failed first read:\n%s", got)
	}
}
