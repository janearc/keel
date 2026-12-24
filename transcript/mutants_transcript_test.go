package transcript

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// id returns a made-up record id in the harness's format.
func id(number int) string {
	return fmt.Sprintf("%08d-0000-0000-0000-%012d", number, number)
}

// ts returns a timestamp on a fixed day.
func ts(hms string) string {
	return "2026-10-09T" + hms + ".000Z"
}

// turnsOf returns the texts of a scan's turns, joined.
func turnsOf(tr *Transcript) string {
	var out []string
	for _, turn := range tr.turns {
		out = append(out, turn.text)
	}
	return strings.Join(out, "|")
}

// scanText scans body and fails the test on an error.
func scanText(t *testing.T, body string) *Transcript {
	t.Helper()
	tr, err := Scan(write(t, body))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// linked returns a record that is only a link: a uuid, parent, session and
// time. An empty parent, session or time is left out.
func linked(uuid, parent, session, hms string) string {
	fields := []string{`"type":"system","subtype":"informational"`}
	if parent != "" {
		fields = append(fields, `"parentUuid":"`+parent+`"`)
	}
	if session != "" {
		fields = append(fields, `"sessionId":"`+session+`"`)
	}
	if hms != "" {
		fields = append(fields, `"timestamp":"`+ts(hms)+`"`)
	}
	fields = append(fields, `"uuid":"`+uuid+`"`)
	return "{" + strings.Join(fields, ",") + "}"
}

// treeOf scans a transcript made of the given lines.
func treeOf(t *testing.T, lines ...string) *Transcript {
	t.Helper()
	return scanText(t, strings.Join(lines, "\n")+"\n")
}

// A record's uuid, time and session are taken from the record itself, not from
// a record quoted in its message.
func TestALinkIsTheRecordsOwnNotWhatItQuotes(t *testing.T) {
	tr := treeOf(t,
		`{"type":"system","subtype":"informational","message":{"uuid":"`+
			id(8)+`","timestamp":"`+ts("10:00:00")+`","sessionId":"`+
			id(5)+`"},"timestamp":"`+ts("11:00:00")+`","sessionId":"`+
			id(6)+`","uuid":"`+id(9)+`"}`,
		linked(id(10), id(9), id(7), "11:00:00"))
	if cuts := tr.Cuts(); len(cuts) != 0 {
		t.Errorf("the record's own uuid was not taken: %+v", cuts)
	}
	origin, ok := tr.Origin(id(7))
	if !ok || origin.session != id(6) || origin.line != 2 {
		t.Errorf("the record's own session was not taken: %+v %v",
			origin, ok)
	}
	if jumps := tr.Jumps(time.Minute); len(jumps) != 0 {
		t.Errorf("the record's own time was not taken: %+v", jumps)
	}
}

// A record with no parent but a logical parent hangs under the logical one. A
// real parent takes precedence.
func TestALogicalParentAndARealOne(t *testing.T) {
	logical := treeOf(t, linked(id(4), "", "", ""),
		`{"type":"system","subtype":"compact_boundary","parentUuid":null,`+
			`"logicalParentUuid":"`+id(4)+`","uuid":"`+id(5)+`"}`)
	if cuts := logical.Cuts(); len(cuts) != 0 || logical.Live().dead != 0 {
		t.Errorf("logical only: %+v", cuts)
	}
	both := treeOf(t, linked(id(4), "", "", ""),
		`{"type":"system","subtype":"compact_boundary","parentUuid":"`+
			id(3)+`","logicalParentUuid":"`+id(4)+`","uuid":"`+id(5)+`"}`)
	if cuts := both.Cuts(); len(cuts) != 1 || cuts[0].parent != id(3) {
		t.Errorf("both: %+v", cuts)
	}
}

// A jump of exactly the tolerance does not count.
func TestJumpsToleranceEdge(t *testing.T) {
	tr := treeOf(t, linked("a", "", "", "11:00:00"),
		linked("b", "", "", "10:00:00"))
	if jumps := tr.Jumps(time.Hour); len(jumps) != 0 {
		t.Errorf("at the tolerance: %+v", jumps)
	}
	if jumps := tr.Jumps(time.Hour - time.Second); len(jumps) != 1 {
		t.Errorf("past the tolerance: %+v", jumps)
	}
}

// A fork's origin is the session of the record just before this file's first
// own record, if that record has one.
func TestOriginNeighbours(t *testing.T) {
	tr := treeOf(t, linked("a", "", "A", ""), linked("b", "", "C", ""),
		linked("c", "", "B", ""))
	origin, ok := tr.Origin("B")
	if !ok || origin.session != "C" || origin.line != 3 {
		t.Errorf("got %+v %v", origin, ok)
	}
	tr = treeOf(t, linked("a", "", "A", ""), linked("b", "", "", ""),
		linked("c", "", "B", ""))
	if origin, ok := tr.Origin("B"); ok {
		t.Errorf("a record with no session before it: %+v", origin)
	}
	tr = treeOf(t, linked("a", "", "A", ""), linked("b", "", "", ""))
	if origin, ok := tr.Origin(""); ok {
		t.Errorf("an empty own session: %+v", origin)
	}
}

// A transcript with no links is returned unchanged by Live. One with a link is
// rebuilt.
func TestLiveIdentity(t *testing.T) {
	none := &Transcript{turns: []Turn{{line: 1}}}
	if none.Live() != none {
		t.Error("no links: want the same transcript back")
	}
	one := treeOf(t, linked("a", "", "", ""))
	if one.Live() == one {
		t.Error("one link: want a rebuilt transcript")
	}
	unlinked := treeOf(t, `{"type":"queue-operation"}`)
	if unlinked.Live() != unlinked {
		t.Error("a record without a uuid is not a link")
	}
}

// Live filters every kind of record down to those on the branch.
func TestLiveFiltersEveryKind(t *testing.T) {
	tr := treeOf(t, linked("a", "", "", ""), linked("b", "a", "", ""),
		linked("c", "a", "", ""))
	tr.turns = []Turn{{line: 1}, {line: 2}, {line: 3}}
	tr.boundaries = []Boundary{{line: 2}, {line: 3}}
	tr.calls = []Call{{line: 2}, {line: 3}}
	tr.refusals = []Refusal{{line: 2}, {line: 3}}
	tr.results = []Result{{line: 2}, {line: 3}}
	live := tr.Live()
	if len(live.turns) != 2 || live.turns[1].line != 3 {
		t.Errorf("turns: %+v", live.turns)
	}
	if len(live.boundaries) != 1 || live.boundaries[0].line != 3 {
		t.Errorf("boundaries: %+v", live.boundaries)
	}
	if len(live.calls) != 1 || live.calls[0].line != 3 {
		t.Errorf("calls: %+v", live.calls)
	}
	if len(live.refusals) != 1 || live.refusals[0].line != 3 {
		t.Errorf("refusals: %+v", live.refusals)
	}
	if len(live.results) != 1 || live.results[0].line != 3 {
		t.Errorf("results: %+v", live.results)
	}
	if live.dead != 1 {
		t.Errorf("dead: %d", live.dead)
	}
}

// The walk ends at a missing parent, and everything older than the point it
// reaches is alive. With one linked record, it and everything before it are.
func TestAliveReach(t *testing.T) {
	tr := treeOf(t, linked("a", "", "", ""), linked("b", "a", "", ""),
		`{"type":"queue-operation"}`, `{"type":"queue-operation"}`,
		linked("c", "gone", "", ""))
	alive := tr.Alive()
	for line, want := range map[int]bool{
		1: true, 2: true, 3: true, 4: true, 5: true, 6: false,
	} {
		if got := alive(line); got != want {
			t.Errorf("line %d: got %v", line, got)
		}
	}
	one := treeOf(t, `{"type":"queue-operation"}`,
		`{"type":"queue-operation"}`, `{"type":"queue-operation"}`,
		`{"type":"queue-operation"}`, linked("x", "", "", ""))
	alive = one.Alive()
	if !alive(4) || !alive(5) || alive(6) {
		t.Error("one link: 4 and 5 alive, 6 not")
	}
	if !(&Transcript{}).Alive()(7) {
		t.Error("no links: everything is alive")
	}
}

// Find reports a projects directory it cannot read. It follows a symlink to a
// project directory, just as it follows one for the projects directory itself.
func TestFindProjectsDirectory(t *testing.T) {
	t.Setenv("KEEL_PROJECTS", filepath.Join(t.TempDir(), "none"))
	_, err := Find(olderID)
	if err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("missing projects: %v", err)
	}
	projects := t.TempDir()
	t.Setenv("KEEL_PROJECTS", projects)
	real := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(real, olderID+".jsonl"), []byte("{}\n"), 0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(projects, "linked")); err != nil {
		t.Fatal(err)
	}
	if path, err := Find(olderID); err != nil ||
		path != filepath.Join(projects, "linked", olderID+".jsonl") {
		t.Errorf("a linked project directory: %q %v", path, err)
	}
	if _, err := Find("../s"); err == nil ||
		!strings.Contains(err.Error(), "not a path") {
		t.Errorf("an id that names a path: %v", err)
	}
}

// Newest considers only session files, not directories or other files. When it
// finds none, the error names the project directory, whether that directory is
// empty or missing.
func TestNewestCandidates(t *testing.T) {
	projects := t.TempDir()
	t.Setenv("KEEL_PROJECTS", projects)
	cwd := "/work/thing"
	dir := filepath.Join(projects, ProjectDir(cwd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Newest(cwd); err == nil ||
		!strings.Contains(err.Error(), "none in -work-thing") {
		t.Errorf("empty directory: %v", err)
	}
	if _, err := Newest("/work/other"); err == nil ||
		!strings.Contains(err.Error(), "none in -work-other") {
		t.Errorf("missing directory: %v", err)
	}
	only := filepath.Join(dir, olderID+".jsonl")
	os.WriteFile(only, []byte("{}\n"), 0o600)
	if got, err := Newest(cwd); err != nil || got != olderID {
		t.Errorf("one session: %q %v", got, err)
	}
	then := time.Now().Add(-time.Hour)
	os.Chtimes(only, then, then)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600)
	os.Mkdir(filepath.Join(dir, newerID+".jsonl"), 0o755)
	if got, err := Newest(cwd); err != nil || got != olderID {
		t.Errorf("with a note and a directory: %q %v", got, err)
	}
}

// Every character that is not a letter, digit or hyphen becomes a hyphen,
// including the characters just outside each range.
func TestProjectDirRangeEdges(t *testing.T) {
	in := "az`{AZ@[09/:-_.é"
	want := "az--AZ--09--" + "-" + "---"
	if got := ProjectDir(in); got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

// Only a record that is the error itself counts as a refusal.
func TestRefusalNeedsTheErrorItself(t *testing.T) {
	phrase := "safeguards flagged this message"
	text := func(body string) string {
		return `"message":{"role":"assistant","content":[{"type":"text",` +
			`"text":"` + body + `"}]}`
	}
	lines := []string{
		// Marked as an error, but a different one.
		`{"type":"assistant","timestamp":"` + ts("10:00:00") +
			`","isApiErrorMessage":true,` + text("API Error: other") + `}`,
		// This error, but with no timestamp.
		`{"type":"assistant","isApiErrorMessage":true,` +
			text("API Error: "+phrase) + `}`,
		// An owner turn that starts like the error.
		`{"type":"user","timestamp":"` + ts("10:02:00") +
			`","message":{"role":"user","content":"API Error: ` +
			phrase + `"}}`,
		// An agent turn that mentions the error.
		`{"type":"assistant","timestamp":"` + ts("10:03:00") + `",` +
			text("Earlier, "+phrase+" came up.") + `}`,
		// The real one.
		`{"type":"assistant","timestamp":"` + ts("10:04:00") + `",` +
			text("API Error: "+phrase) + `}`,
	}
	tr := scanText(t, strings.Join(lines, "\n")+"\n")
	if len(tr.refusals) != 1 || tr.refusals[0].line != 5 {
		t.Errorf("refusals: %+v", tr.refusals)
	}
}

// Records with no message, or a message with no content, are not turns and do
// not stop the scan.
func TestScanRecordsWithoutContent(t *testing.T) {
	body := `{"type":"user","timestamp":"` + ts("10:00:00") + `"}
{"type":"user","timestamp":"` + ts("10:00:01") + `","message":{"role":"user"}}
{"type":"assistant","timestamp":"` + ts("10:00:02") + `"}
{"type":"assistant","timestamp":"` + ts("10:00:03") + `","message":{"role":"assistant"}}
{"type":"user","timestamp":"` + ts("10:00:04") + `","message":{"role":"user","content":"x"}}
`
	if got := turnsOf(scanText(t, body)); got != "x" {
		t.Errorf("turns: %q", got)
	}
}

// A record is read however its JSON is spaced. A user record with no time is
// not a turn.
func TestScanSpacingAndTime(t *testing.T) {
	body := `{"type": "user","timestamp":"` + ts("10:00:00") +
		`","message":{"role":"user","content":"spaced"}}
{"type":"user","message":{"role":"user","content":"no time"}}
{"type":"user","timestamp":"` + ts("10:00:02") +
		`","message":{"role":"user","content":"fine"}}
`
	if got := turnsOf(scanText(t, body)); got != "spaced|fine" {
		t.Errorf("turns: %q", got)
	}
}

// A record is a boundary only if its subtype says so. The word elsewhere, with
// compaction metadata, is not enough.
func TestScanBoundaryBySubtype(t *testing.T) {
	body := `{"type":"system","subtype":"compact_boundary","timestamp":"` +
		ts("10:00:00") + `"}
{"type":"system","subtype":"compact_boundary","timestamp":"` +
		ts("10:01:00") + `","compactMetadata":{"trigger":"auto"}}
{"type":"system","note":"compact_boundary","timestamp":"` + ts("10:02:00") +
		`","compactMetadata":{"trigger":"auto"}}
`
	tr := scanText(t, body)
	if len(tr.boundaries) != 2 || tr.boundaries[0].trigger != "" ||
		tr.boundaries[1].trigger != "auto" {
		t.Errorf("boundaries: %+v", tr.boundaries)
	}
}

// A user record with a tool result is not a turn even if it also has text. A
// call needs both the tool_use type and a name.
func TestScanToolResultsAndCalls(t *testing.T) {
	body := `{"type":"user","timestamp":"` + ts("10:00:00") +
		`","message":{"role":"user","content":[` +
		`{"type":"text","text":"hello"},` +
		`{"type":"tool_result","tool_use_id":"t","content":"x"}]}}
{"type":"assistant","timestamp":"` + ts("10:00:01") +
		`","message":{"role":"assistant","content":[` +
		`{"type":"tool_use","id":"a","input":{"command":"ls"}},` +
		`{"type":"text","text":"hi","name":"nm"}]}}
{"type":"assistant","timestamp":"` + ts("10:00:02") +
		`","message":{"role":"assistant","content":[` +
		`{"type":"tool_use","id":"b","name":"Read","input":` +
		`{"description":"  ","command":"ls  -l"}}]}}
`
	tr := scanText(t, body)
	if got := turnsOf(tr); got != "hi" {
		t.Errorf("turns: %q", got)
	}
	if len(tr.calls) != 1 || tr.calls[0].name != "Read" ||
		tr.calls[0].summary != "ls -l" {
		t.Errorf("calls: %+v", tr.calls)
	}
}

// The last line counts even without a newline. A directory and a missing file
// are errors.
func TestScanLastLineAndDirectory(t *testing.T) {
	body := `{"type":"user","timestamp":"` + ts("10:00:00") +
		`","message":{"role":"user","content":"first"}}
{"type":"user","timestamp":"` + ts("10:00:01") +
		`","message":{"role":"user","content":"last"}}`
	if got := turnsOf(scanText(t, body)); got != "first|last" {
		t.Errorf("turns: %q", got)
	}
	if _, err := Scan(t.TempDir()); err == nil ||
		!strings.Contains(err.Error(), "is a directory") {
		t.Errorf("a directory is an error, not an empty transcript: %v", err)
	}
	if _, err := Scan(filepath.Join(t.TempDir(), "none")); err == nil ||
		!strings.HasPrefix(err.Error(), "transcript: ") ||
		!errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
}

// padding is a record of about a kilobyte that is not an owner turn.
var padding = `{"type":"assistant","message":{"content":[{"type":"text",` +
	`"text":"` + strings.Repeat("p", 900) + `"}]}}` + "\n"

// typed returns a user record typed at hms.
func typed(hms string) string {
	return `{"type":"user","timestamp":"` + ts(hms) +
		`","message":{"role":"user","content":"hi"}}`
}

// Quiet reads only the tail of the file, and counts the last line even without
// a newline.
func TestQuietTailAndLastLine(t *testing.T) {
	now := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	big := strings.Repeat(padding, 2600) // a little over 2.5 MB
	path := write(t, typed("10:00:00")+"\n"+big)
	quiet, err := Quiet(path, now)
	if err != nil || quiet != 9999*time.Minute {
		t.Errorf("hers is out of the tail: %v %v", quiet, err)
	}
	path = write(t, big+typed("11:00:00"))
	quiet, err = Quiet(path, now)
	if err != nil || quiet != time.Hour {
		t.Errorf("unterminated last line: %v %v", quiet, err)
	}
	path = write(t, typed("11:30:00"))
	quiet, err = Quiet(path, now)
	if err != nil || quiet != 30*time.Minute {
		t.Errorf("small unterminated: %v %v", quiet, err)
	}
}

// A user record with an unreadable time is skipped in favor of an earlier one.
func TestQuietSkipsBadTime(t *testing.T) {
	body := typed("11:00:00") + "\n" +
		`{"type":"user","timestamp":"soon","message":{"content":"x"}}` + "\n"
	quiet, err := Quiet(write(t, body), time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC))
	if err != nil || quiet != time.Hour {
		t.Errorf("got %v %v", quiet, err)
	}
}

// Quiet returns an error and a zero duration for a file it cannot read.
func TestQuietUnreadable(t *testing.T) {
	quiet, err := Quiet(filepath.Join(t.TempDir(), "none"), time.Now())
	if err == nil || quiet != 0 || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("missing: %v %v", quiet, err)
	}
	quiet, err = Quiet(t.TempDir(), time.Now())
	if err == nil || quiet != 0 {
		t.Errorf("directory: %v %v", quiet, err)
	}
}

// RanAs orders models and efforts by number of turns, most first and then by
// name, and counts only the agent's turns.
func TestRanAsOrder(t *testing.T) {
	assistant := func(model, effort string) Turn {
		return Turn{who: Assistant, model: model, effort: effort}
	}
	tr := &Transcript{turns: []Turn{
		assistant("sonnet", "high"), assistant("opus", "high"), assistant("sonnet", "low"),
		assistant("haiku", ""), assistant("opus", ""), assistant("sonnet", "high"),
		assistant("", ""),
		{who: Operator, model: "human", effort: "max"},
		{who: Summary, model: "human", effort: "max"},
	}}
	models, efforts := tr.RanAs()
	if strings.Join(models, ",") != "sonnet x3,opus x2,haiku x1" {
		t.Errorf("models: %v", models)
	}
	if strings.Join(efforts, ",") != "high x3,low x1" {
		t.Errorf("efforts: %v", efforts)
	}
	tie := &Transcript{turns: []Turn{assistant("b", ""), assistant("a", ""), assistant("c", "")}}
	if models, _ := tie.RanAs(); strings.Join(models, ",") != "a x1,b x1,c x1" {
		t.Errorf("ties: %v", models)
	}
}

// LastTyped finds the owner's turn when it is the first or only one.
func TestLastTypedEarlier(t *testing.T) {
	tr := &Transcript{turns: []Turn{
		{who: Operator, text: "only"},
		{who: Assistant, text: "reply"},
	}}
	if turn, ok := tr.LastTyped(); !ok || turn.text != "only" {
		t.Errorf("got %+v %v", turn, ok)
	}
	tr = &Transcript{turns: []Turn{{who: Operator, text: "alone"}}}
	if turn, ok := tr.LastTyped(); !ok || turn.text != "alone" {
		t.Errorf("alone: %+v %v", turn, ok)
	}
	if _, ok := (&Transcript{}).LastTyped(); ok {
		t.Error("no turns")
	}
}

// mentionFile writes calls that name a path, a call that does not, a text
// block that carries an input, and a last line with no newline. Every call is
// in an assistant record, as the harness writes them, since vulture reads
// calls only from those.
func mentionFile(t *testing.T) string {
	call := func(hms, in string) string {
		return `{"type":"assistant","timestamp":"` + ts(hms) +
			`","message":{"content":[{"type":"tool_use","id":"i",` +
			`"name":"Bash","input":` + in + `}]}}`
	}
	body := call("10:00:00", `{"command":"/tmp/thing/a"}`) + "\n" +
		`{"type":"assistant","message":{"content":[{"type":"tool_use",` +
		`"id":"j","name":"Bash","input":{"command":"echo"}},` +
		`{"type":"text","input":{"x":"/tmp/thing"}}]}}` + "\n" +
		call("10:00:02", `{"file_path":"/TMP/Thing/b"}`)
	return write(t, body)
}

// Mentions finds the calls that name the path, by line, ignoring case.
func TestMentionsFindsCalls(t *testing.T) {
	got, err := Mentions(mentionFile(t), []string{"/tmp/thing"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].line != 1 || got[1].line != 3 {
		t.Fatalf("mentions: %+v", got)
	}
	if got[0].form != "/tmp/thing" || got[0].snippet != "/tmp/thing/a" ||
		got[0].tool != "Bash" || got[0].id != "i" ||
		got[0].at.Second() != 0 || got[1].at.Second() != 2 {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].snippet != "/TMP/Thing/b" {
		t.Errorf("second: %+v", got[1])
	}
}

// Mentions on a missing file or a directory.
func TestMentionsUnreadable(t *testing.T) {
	_, err := Mentions(filepath.Join(t.TempDir(), "none"), []string{"x"})
	if err == nil || !strings.HasPrefix(err.Error(), "transcript: ") ||
		!errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	if _, err := Mentions(t.TempDir(), []string{"x"}); err == nil ||
		!strings.Contains(err.Error(), "is a directory") {
		t.Errorf("a directory is an error, not no mentions: %v", err)
	}
}

// jsonStrings returns a JSON value's keys and values, in key order.
func TestJSONStringsKeys(t *testing.T) {
	got := jsonStrings(map[string]any{"b": "x", "a": []any{"y", 3.0}})
	if strings.Join(got, ",") != "a,y,b,x" {
		t.Errorf("got %q", got)
	}
	if jsonStrings(3.0) != nil || jsonStrings(nil) != nil {
		t.Error("a number or null has no strings")
	}
}

// Only A to Z are lowercased, including next to the edges of that range.
func TestASCIILower(t *testing.T) {
	got := asciiLower("AZaz@[`{ÀBc")
	if got != "azaz@[`{Àbc" {
		t.Errorf("got %q", got)
	}
}

// around keeps 70 bytes on each side of a match, collapses whitespace, and
// marks each cut with dots.
func TestAroundEdges(t *testing.T) {
	before := strings.Repeat("a", 100)
	after := strings.Repeat("b", 100)
	text := before + "FORM" + after
	cases := []struct {
		name       string
		text       string
		at, length int
		want       string
	}{
		{
			"cut both sides", text, 100, 4,
			"..." + strings.Repeat("a", 70) + "FORM" +
				strings.Repeat("b", 70) + "...",
		},
		{"hit near the start", "xxFORMyy", 2, 4, "xxFORMyy"},
		{
			"one byte of room", strings.Repeat("a", 71) + "FORM", 71, 4,
			"..." + strings.Repeat("a", 70) + "FORM",
		},
		{
			"start is the start", strings.Repeat("a", 70) + "FORM", 70, 4,
			strings.Repeat("a", 70) + "FORM",
		},
		{
			"end is the end", "FORM" + strings.Repeat("b", 70), 0, 4,
			"FORM" + strings.Repeat("b", 70),
		},
		{
			"one past the end", "FORM" + strings.Repeat("b", 71), 0, 4,
			"FORM" + strings.Repeat("b", 70) + "...",
		},
		{"whitespace flattened", "a  b\n\tFORM c", 6, 4, "a b FORM c"},
		{"far past the text", "abc", 500, 3, "..."},
		{"negative length", "abcdef", 3, -100, "..."},
	}
	for _, scenario := range cases {
		if got := around(scenario.text, scenario.at, scenario.length); got != scenario.want {
			t.Errorf("%s:\n got %q\nwant %q", scenario.name, got, scenario.want)
		}
	}
}

// A match at the very start of a string counts.
func TestFirstMentionAtZero(t *testing.T) {
	found, ok := firstMention([]string{"/x/y"}, []string{"/x"})
	if !ok || found.form != "/x" || found.snippet != "/x/y" {
		t.Errorf("got %+v %v", found, ok)
	}
}

// A summary key that is blank or not a string falls through to the next one.
// Input that is not JSON, such as an apply_patch patch, is its own summary.
// Claude Code's inputs are JSON objects.
func TestSummaryKeys(t *testing.T) {
	if got := summaryOf(`{"description":"  ","command":"ls  -l"}`); got != "ls -l" {
		t.Errorf("blank first: %q", got)
	}
	if got := summaryOf(`not json`); got != "not json" {
		t.Errorf("not json: %q", got)
	}
	if got := summaryOf(`{"other":"words","command":7}`); got != "" {
		t.Errorf("none of the keys, or one not a string: %q", got)
	}
}

// A field of the wrong type that vulture reads is treated as empty. The rest
// of the record is still read, and vulture reports a finding that names the
// field.
//
// So "isMeta":"yes" reads as not meta: an owner turn, and a sign that the
// owner is typing. "isApiErrorMessage":"yes" never read as true, so that
// record is an agent turn, which keel's rule counts as a refusal. A call with
// a numeric timestamp is still a call, with no time.
func TestWrongTypedFieldKeepsTheRecordWithTheFieldEmpty(t *testing.T) {
	phrase := "API Error: safeguards flagged this message"
	body := `{"type":"user","timestamp":"` + ts("10:00:00") +
		`","isMeta":"yes","message":{"role":"user","content":"typed"}}
{"type":"assistant","timestamp":"` + ts("10:00:01") +
		`","isApiErrorMessage":"yes","message":{"role":"assistant",` +
		`"content":[{"type":"text","text":"` + phrase + `"}]}}
`
	tr := scanText(t, body)
	if turnsOf(tr) != "typed|"+phrase || len(tr.refusals) != 1 ||
		tr.refusals[0].line != 2 || tr.refusals[0].code != "?" {
		t.Errorf("turns %+v refusals %+v", tr.turns, tr.refusals)
	}
	quiet, err := Quiet(
		write(t, typed("11:00:00")+"\n"+
			`{"type":"user","timestamp":"`+ts("11:30:00")+
			`","isMeta":"yes","message":{"content":"x"}}`+"\n"),
		time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC),
	)
	if err != nil || quiet != 30*time.Minute {
		t.Errorf("quiet: %v %v", quiet, err)
	}
	path := write(t, `{"type":"assistant","timestamp":5,"message":`+
		`{"content":[{"type":"tool_use","id":"i","name":"Bash","input":`+
		`{"command":"/tmp/thing"}}]}}`+"\n")
	got, err := Mentions(path, []string{"/tmp/thing"})
	if err != nil || len(got) != 1 || got[0].line != 1 ||
		!got[0].at.IsZero() {
		t.Errorf("mentions: %+v %v", got, err)
	}
}
