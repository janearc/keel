package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const seamsSession = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
const forkParent = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"

// setupRecord is a record with no transcript. Window 03 came from a compaction
// that is in no file and has no handoff, handoff 02 has no window, and the
// ledger's one entry spans Friday 11:00 to 13:00.
func setupRecord(t *testing.T) *paths {
	t.Helper()
	data := filepath.Join(t.TempDir(), "data")
	t.Setenv("KEEL_ROOT", data)
	t.Setenv("KEEL_SID", seamsSession)
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	t.Setenv("KEEL_SPOOL", t.TempDir())
	t.Setenv("KEEL_MEMORY", t.TempDir())
	for _, dir := range []string{"keel/handoffs", "ledger", "windows", "summaries", "themes"} {
		os.MkdirAll(filepath.Join(data, dir), 0o755)
	}
	os.WriteFile(
		filepath.Join(data, "windows", "03-window.md"),
		[]byte(
			"<!-- window 3: everything said between compaction 2 and 3 (2026-10-08T00:00:00+00:00 -- 2026-10-08T06:00:00+00:00).\n     Compare against summaries/03-*.md, which is what survived. -->\n\n",
		),
		0o644,
	)
	os.WriteFile(
		filepath.Join(data, "keel", "handoffs", "02.md"),
		[]byte("# handoff w02\n"),
		0o644,
	)
	os.WriteFile(
		filepath.Join(data, "ledger", "20261009-1410-rewind.md"),
		[]byte(
			"---\nat: 2026-10-09T14:10:00-07:00\nkind: rewind\nby: owner\nsession: "+seamsSession+"\nfrom: 2026-10-09T11:00:00-07:00\nto: 2026-10-09T13:00:00-07:00\ntool: rewind\n---\n\n## what\n\nwindow left behind.\n",
		),
		0o644,
	)
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func uuidN(serial int) string {
	return "00000000-0000-0000-0000-0000000000" + string(
		rune('0'+serial/10),
	) + string(
		rune('0'+serial%10),
	)
}

// seamsStamped builds one transcript line from a parent (none if empty), a
// session, a timestamp and a body.
func seamsStamped(serial int, parent, sid, stamp, body string) string {
	parentJSON := "null"
	if parent != "" {
		parentJSON = `"` + parent + `"`
	}
	return `{"parentUuid":` + parentJSON + `,` + body + `,"uuid":"` +
		uuidN(serial) + `","timestamp":"2026-10-09T` + stamp +
		`.000Z","sessionId":"` + sid + `"}`
}

// seamsSaying is the body of a user record with the given text.
func seamsSaying(text string) string {
	return `"type":"user","message":{"role":"user","content":"` + text +
		`"}`
}

// seamsFile returns a transcript with every kind of seam in it.
func seamsFile() []string {
	assistant := `"type":"assistant","message":{"role":"assistant",` +
		`"content":[{"type":"text","text":"ok"}]}`
	boundary := `{"parentUuid":null,"logicalParentUuid":"` + uuidN(4) +
		`","type":"system","subtype":"compact_boundary",` +
		`"timestamp":"2026-10-09T19:00:00.000Z",` +
		`"compactMetadata":{"trigger":"manual"},"uuid":"` + uuidN(5) +
		`","sessionId":"` + seamsSession + `"}`
	return []string{
		seamsStamped(1, "", forkParent, "10:00:00",
			seamsSaying("copied from the parent")),
		seamsStamped(2, uuidN(1), seamsSession, "11:00:00",
			seamsSaying("mine")),
		seamsStamped(3, "99999999-9999-9999-9999-999999999999",
			seamsSession, "12:00:00", seamsSaying("after a cut")),
		seamsStamped(4, uuidN(3), seamsSession, "12:00:30", assistant),
		boundary,
		seamsStamped(6, uuidN(5), seamsSession, "19:01:00",
			seamsSaying("on the branch that dies")),
		seamsStamped(7, uuidN(4), seamsSession, "23:00:00",
			seamsSaying("rewound to before the compaction")),
		seamsStamped(8, uuidN(7), seamsSession, "21:30:00",
			seamsSaying("stamped ninety minutes before the record "+
				"before it")),
	}
}

// setupSeams adds a transcript with every kind of seam: history copied by a
// fork, a cut, a compaction left behind by a rewind, a jump back of ninety
// minutes, and a rewrite, since the last handshake saw a larger file.
func setupSeams(t *testing.T) *paths {
	t.Helper()
	home := setupRecord(t)
	dir := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(
		filepath.Join(dir, seamsSession+".jsonl"),
		[]byte(strings.Join(seamsFile(), "\n")+"\n"),
		0o600,
	)
	os.MkdirAll(hsDir(home), 0o755)
	os.WriteFile(
		filepath.Join(hsDir(home), "20261009-130000.json"),
		[]byte(
			`{"at":"2026-10-09T13:00:00-07:00","transcript_bytes":9999999}`,
		),
		0o600,
	)
	return home
}

func TestSeams(t *testing.T) {
	home := setupSeams(t)
	var out bytes.Buffer
	if err := seams(home, &out, time.Date(2026, 10, 10, 20, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	report := out.String()
	for _, want := range []string{
		"fork: the records before this one carry session aaaaaaaa",
		"cut: its parent 99999999 is not in the file",
		"left behind: a compaction (manual) not on the live branch",
		"jump: stamped 1h30m0s earlier than the record before it",
		"rewrite: the transcript is ",
		"and the handshake at 2026-10-09T13:00 saw 9999999",
		"window gone: window 03 was laid out from a compaction at",
		"no handoff: window 03 is laid out and has no handoff: keel write 3",
		"no window: handoff 02 has no window file",
		"covered: 20261009-1410-rewind.md (rewind by owner)",
		"ask the owner. not remembering is never evidence of anything but not remembering.",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("seams lacks %q:\n%s", want, report)
		}
	}
	// Covered, being within the entry's 11:00 to 13:00: the compaction left
	// behind (12:00 PDT) and the rewrite that the handshake dates to 13:00.
	// Uncovered: the fork (04:00), the cut (05:00), the jump (14:30) and the
	// missing window (10-07). The two gaps in the record ask nothing.
	if count := strings.Count(report, "covered:"); count != 2 {
		t.Errorf("expected two covered seams, got %d:\n%s", count, report)
	}
	if count := strings.Count(report, "ask the owner"); count != 4 {
		t.Errorf(
			"expected four uncovered seams, got %d:\n%s",
			count,
			report,
		)
	}
}

// A handshake record with an empty "at" must not panic the rewrite check.
func TestSeamsHandshakeWithEmptyAt(t *testing.T) {
	home := setupSeams(t)
	os.WriteFile(
		filepath.Join(hsDir(home), "20261009-140000.json"),
		[]byte(`{"at":"","transcript_bytes":9999999}`),
		0o600,
	)
	var out bytes.Buffer
	if err := seams(home, &out, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(
		out.String(),
		"time unknown  rewrite: the transcript is",
	) ||
		!strings.Contains(
			out.String(),
			"the handshake at none saw 9999999",
		) {
		t.Errorf("empty at:\n%s", out.String())
	}
}

// With no transcript, one line says so, the record checks still run and seams
// returns nil, so nothing that calls it is blocked.
func TestSeamsWithoutTranscript(t *testing.T) {
	home := setupRecord(t)
	var out bytes.Buffer
	if err := seams(home, &out, time.Now()); err != nil {
		t.Fatalf("seams must fail open: %v", err)
	}
	report := out.String()
	for _, want := range []string{"transcript not read: ", "the record checks below still ran", "no handoff: window 03", "no window: handoff 02"} {
		if !strings.Contains(report, want) {
			t.Errorf(
				"without a transcript, seams lacks %q:\n%s",
				want,
				report,
			)
		}
	}
	if strings.Contains(report, "fork:") ||
		strings.Contains(report, "window gone") ||
		strings.Contains(report, "the file is one line") {
		t.Errorf(
			"transcript checks ran without a transcript:\n%s",
			report,
		)
	}
}

func TestSeamsWithoutSession(t *testing.T) {
	setupRecord(t)
	t.Setenv("KEEL_SID", "")
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := seams(home, &out, time.Now()); err != nil {
		t.Fatalf("seams must fail open: %v", err)
	}
	if !strings.Contains(out.String(), "session none") ||
		!strings.Contains(
			out.String(),
			"transcript not read: no session",
		) {
		t.Errorf("without a session:\n%s", out.String())
	}
}

func TestSeamsCleanFile(t *testing.T) {
	home := setup(t, sessionFixture)
	var out bytes.Buffer
	if err := seams(home, &out, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "none: the file is one line") {
		t.Errorf("a linear file has no seams:\n%s", out.String())
	}
}

func TestLedgerSkipsAreSaid(t *testing.T) {
	home := setupRecord(t)
	os.WriteFile(
		filepath.Join(home.root, "ledger", "20261010-0900-cut.md"),
		[]byte(
			"---\nat: 2026-10-10T09:00:00-07:00\nkind: cut\nsesion: x\nfrom: 2026-10-10T09:00:00-07:00\nto: 2026-10-10T09:30:00-07:00\n---\n",
		),
		0o644,
	)
	var out bytes.Buffer
	seams(home, &out, time.Now())
	if !strings.Contains(
		out.String(),
		"ledger: skipped 20261010-0900-cut.md: unknown key: sesion",
	) {
		t.Errorf("a mistyped entry must be said:\n%s", out.String())
	}
}
