package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fixture is a synthetic transcript: the record shapes the harness writes,
// with made-up text.
const fixture = `{"type":"user","timestamp":"2026-10-08T07:03:00.000Z","message":{"role":"user","content":"please run the parser on the sample file"}}
{"type":"assistant","timestamp":"2026-10-08T07:03:30.000Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"Looking."},{"type":"tool_use","id":"x","name":"Bash","input":{"command":"ls -la","description":"List the  files"}}]}}
{"type":"assistant","timestamp":"2026-10-08T07:03:35.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"y","name":"Read","input":{"file_path":"/tmp/a.md"}}]}}
{"type":"user","timestamp":"2026-10-08T07:03:40.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"ls output"}]}}
{"type":"assistant","timestamp":"2026-10-08T07:04:00.000Z","message":{"role":"assistant","content":[{"type":"text","text":"Two files."},7,{"type":"text","text":"Both small."}]}}
{"type":"user","timestamp":"2026-10-08T07:05:00.000Z","isMeta":true,"message":{"role":"user","content":"<system-reminder>meta</system-reminder>"}}
{"type":"user","timestamp":"2026-10-08T07:05:10.000Z","isSidechain":true,"message":{"role":"user","content":"a subagent prompt"}}
{"type":"user","timestamp":"2026-10-08T07:05:20.000Z","message":{"role":"user","content":"<local-command-stdout>set effort</local-command-stdout>"}}
{"type":"user","timestamp":"2026-10-08T07:05:30.000Z","message":{"role":"user","content":[{"type":"text","text":"the model said \"compact_boundary\" in a paste"}]}}
{"type":"user","timestamp":"2026-10-08T07:05:40.000Z","note":"compact_boundary","message":{"role":"user","content":"a record that only mentions compaction"}}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T08:00:00.000Z","compactMetadata":{"trigger":"manual","preTokens":100}}
{"type":"user","timestamp":"2026-10-08T07:59:58.000Z","message":{"role":"user","content":"This session is being continued from a previous conversation. Summary: things."}}
{"type":"user","timestamp":"2026-10-08T08:01:00.000Z","message":{"role":"user","content":"  run it again  "}}
not json at all
{"type":"assistant","timestamp":"2026-10-08T08:01:30.000Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"only"}]}}
{"type":"user","timestamp":"2026-10-08T08:02:00.000Z","message":{"role":"user","content":"torn last line`

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// scanWant is the turns in fixture, in order.
var scanWant = []struct {
	who  Who
	text string
	line int
}{
	{Operator, "please run the parser on the sample file", 1},
	{Assistant, "Looking.", 2},
	{Assistant, "Two files. Both small.", 5},
	{Operator, `the model said "compact_boundary" in a paste`, 9},
	{Operator, "a record that only mentions compaction", 10},
	{
		Summary,
		"This session is being continued from a previous conversation. Summary: things.",
		12,
	},
	{Operator, "run it again", 13},
}

// checkScanTurns fails the test unless the turns match scanWant.
func checkScanTurns(t *testing.T, tr *Transcript) {
	if len(tr.turns) != len(scanWant) {
		for _, turn := range tr.turns {
			t.Logf("got %s line %d: %q", turn.who, turn.line, turn.text)
		}
		t.Fatalf("turns: got %d want %d", len(tr.turns), len(scanWant))
	}
	for i, wantTurn := range scanWant {
		gotTurn := tr.turns[i]
		if gotTurn.who != wantTurn.who || gotTurn.text != wantTurn.text || gotTurn.line != wantTurn.line {
			t.Errorf(
				"turn %d: got (%s, %q, line %d) want (%s, %q, line %d)",
				i,
				gotTurn.who,
				gotTurn.text,
				gotTurn.line,
				wantTurn.who,
				wantTurn.text,
				wantTurn.line,
			)
		}
	}
}

func TestScan(t *testing.T) {
	tr, err := Scan(write(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	checkScanTurns(t, tr)
	if len(tr.boundaries) != 1 {
		t.Fatalf("boundaries: got %d want 1", len(tr.boundaries))
	}
	boundary := tr.boundaries[0]
	if boundary.line != 11 || boundary.trigger != "manual" ||
		!boundary.at.Equal(time.Date(2026, 10, 8, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("boundary: got %+v", boundary)
	}
	// The truncated last line (partial JSON, no newline) is skipped, not
	// fatal.
	if tr.turns[len(tr.turns)-1].line != 13 {
		t.Errorf("torn last line should be skipped")
	}
}

func TestCountAndLastTyped(t *testing.T) {
	tr, err := Scan(write(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	hers, his, sums := tr.Count()
	if hers != 4 || his != 2 || sums != 1 {
		t.Errorf(
			"count: got hers=%d his=%d summaries=%d",
			hers,
			his,
			sums,
		)
	}
	last, ok := tr.LastTyped()
	if !ok || last.text != "run it again" {
		t.Errorf("last typed: got %+v %v", last, ok)
	}
}

func TestQuiet(t *testing.T) {
	path := write(t, fixture)
	now := time.Date(2026, 10, 8, 8, 31, 0, 0, time.UTC)
	quiet, err := Quiet(path, now)
	if err != nil {
		t.Fatal(err)
	}
	// The owner's last complete turn is at 08:01:00. The truncated line
	// does not count.
	if quiet != 30*time.Minute {
		t.Errorf("quiet: got %v want 30m", quiet)
	}
}

// A slash command counts as the owner being at the keyboard.
func TestQuietCountsSlashCommands(t *testing.T) {
	path := write(
		t,
		`{"type":"user","timestamp":"2026-10-08T08:00:00.000Z","message":{"role":"user","content":"<local-command-stdout>set model</local-command-stdout>"}}
{"type":"assistant","timestamp":"2026-10-08T08:20:00.000Z","message":{"role":"assistant","content":[{"type":"text","text":"x"}]}}
`,
	)
	quiet, err := Quiet(path, time.Date(2026, 10, 8, 8, 30, 0, 0, time.UTC))
	if err != nil || quiet != 30*time.Minute {
		t.Errorf("got %v %v, want 30m", quiet, err)
	}
}

func TestQuietNoTypedIsQuiet(t *testing.T) {
	path := write(
		t,
		`{"type":"assistant","timestamp":"2026-10-08T08:01:30.000Z","message":{"content":[{"type":"text","text":"x"}]}}`+"\n",
	)
	quiet, err := Quiet(path, time.Now())
	if err != nil || quiet != 9999*time.Minute {
		t.Errorf("got %v %v; the python answered 9999 minutes", quiet, err)
	}
}

func TestProjectDir(t *testing.T) {
	for in, want := range map[string]string{
		"/srv/owner/yard/plot/a-bed/march":                       "-srv-owner-yard-plot-a-bed-march",
		"/srv/owner/.claude":                                     "-srv-owner--claude",
		"/srv/owner/yard/dev/parser/.claude/worktrees/line-wrap": "-srv-owner-yard-dev-parser--claude-worktrees-line-wrap",
	} {
		if got := ProjectDir(in); got != want {
			t.Errorf("%s: got %q want %q", in, got, want)
		}
	}
}

// Two session ids in the harness's format. vulture accepts only a lowercase
// uuid as an id before it uses it in a path.
const (
	olderID = "aaaaaaaa-0000-4000-8000-000000000001"
	newerID = "bbbbbbbb-0000-4000-8000-000000000002"
)

// Find and Newest, against a fake projects directory.
func TestFindAndNewest(t *testing.T) {
	projects := t.TempDir()
	t.Setenv("KEEL_PROJECTS", projects)
	cwd := "/srv/someone/work/thing"
	dir := filepath.Join(projects, ProjectDir(cwd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, olderID+".jsonl")
	newer := filepath.Join(dir, newerID+".jsonl")
	for _, path := range []string{old, newer} {
		if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	then := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, then, then); err != nil {
		t.Fatal(err)
	}
	if got, err := Find(olderID); err != nil || got != old {
		t.Errorf("Find: got %q %v", got, err)
	}
	if got, err := Newest(cwd); err != nil || got != newerID {
		t.Errorf("Newest: got %q %v", got, err)
	}
	if _, err := Newest("/no/such/dir"); err == nil {
		t.Error("Newest of a directory with no sessions should error")
	}
}

func TestFindMissing(t *testing.T) {
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	if _, err := Find("no-such-session"); err == nil ||
		!strings.Contains(err.Error(), "no-such-session") {
		t.Errorf(
			"expected a not-found error naming the id, got %v",
			err,
		)
	}
	if _, err := Find(""); err == nil {
		t.Error("expected an error for an empty id")
	}
}

// Tool calls are returned alongside turns, both from a record that also has
// text and from a record that has only the call.
func TestCalls(t *testing.T) {
	tr, err := Scan(write(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.calls) != 2 {
		t.Fatalf("calls: %+v", tr.calls)
	}
	if call := tr.calls[0]; call.name != "Bash" || call.line != 2 ||
		call.summary != "List the files" {
		t.Errorf(
			"call 0: %+v (description wins over command, whitespace normalised)",
			call,
		)
	}
	if call := tr.calls[1]; call.name != "Read" || call.line != 3 ||
		call.summary != "/tmp/a.md" {
		t.Errorf("call 1: %+v", call)
	}
	// The record with no text is a call, not a turn.
	for _, turn := range tr.turns {
		if turn.line == 3 {
			t.Error("a record with only a tool call is not a turn")
		}
	}
}

// A boundary carries the harness's token counts. A refusal is only a record
// that is the error itself, not one that quotes its text.
func TestBoundaryTokensAndRefusals(t *testing.T) {
	body := `{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T08:00:00.000Z","compactMetadata":{"trigger":"auto","preTokens":900000,"postTokens":12000}}
{"type":"assistant","timestamp":"2026-10-08T08:01:00.000Z","isApiErrorMessage":true,"message":{"role":"assistant","content":[{"type":"text","text":"API Error: safeguards flagged this message. Details: ` + "`[demo]`" + `"}]}}
{"type":"user","timestamp":"2026-10-08T08:02:00.000Z","message":{"role":"user","content":"the log says: safeguards flagged this message, in row two"}}
{"type":"assistant","timestamp":"2026-10-08T08:03:00.000Z","message":{"role":"assistant","content":[{"type":"text","text":"API Error: safeguards flagged this message"}]}}
`
	tr, err := Scan(write(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.boundaries) != 1 || tr.boundaries[0].preTokens != 900000 ||
		tr.boundaries[0].postTokens != 12000 {
		t.Errorf("boundary: %+v", tr.boundaries)
	}
	if len(tr.refusals) != 2 {
		t.Fatalf(
			"refusals: %+v (her quote of the phrase must not count)",
			tr.refusals,
		)
	}
	if tr.refusals[0].code != "demo" || tr.refusals[0].line != 2 ||
		tr.refusals[1].code != "?" ||
		tr.refusals[1].line != 4 {
		t.Errorf("refusals: %+v", tr.refusals)
	}
}

// treeUUID returns the uuid of record number in a made-up tree.
func treeUUID(number int) string {
	return "00000000-0000-0000-0000-0000000000" + string(
		rune('0'+number/10),
	) + string(
		rune('0'+number%10),
	)
}

// treeStamp returns a timestamp field on the made-up day.
func treeStamp(clock string) string {
	return `"timestamp":"2026-10-09T` + clock + `.000Z"`
}

// treeRecord returns record number of a made-up tree, with the given parent,
// or with no parent if parent is negative.
func treeRecord(number, parent int, body string) string {
	parentField := "null"
	if parent >= 0 {
		parentField = `"` + treeUUID(parent) + `"`
	}
	return `{"parentUuid":` + parentField + `,` + body + `,"uuid":"` + treeUUID(
		number,
	) + `"}`
}

// treeUser returns a user record of a made-up tree, typed at clock.
func treeUser(number, parent int, clock, text string) string {
	return treeRecord(number, parent, `"type":"user",`+treeStamp(
		clock,
	)+`,"message":{"role":"user","content":"`+text+`"}`)
}

// treeAssistant returns an assistant record of a made-up tree, with one text
// block, at clock.
func treeAssistant(number, parent int, clock, text string) string {
	return treeRecord(number, parent, `"type":"assistant",`+treeStamp(
		clock,
	)+`,"message":{"role":"assistant","content":[{"type":"text","text":"`+text+`"}]}`)
}

// treeBoundary returns a compaction record as the harness writes one, with a
// logical parent and no parent.
func treeBoundary(number, logical int, clock string) string {
	return `{"parentUuid":null,"logicalParentUuid":"` + treeUUID(
		logical,
	) + `","type":"system","subtype":"compact_boundary",` + treeStamp(
		clock,
	) + `,"compactMetadata":{"trigger":"manual"},"uuid":"` + treeUUID(
		number,
	) + `"}`
}

// rewindLines returns a session with a compaction on a branch that a rewind
// then abandons.
func rewindLines() []string {
	return []string{
		treeUser(1, -1, "10:00:00", "open the parser file"),
		treeAssistant(2, 1, "10:00:30", "Yes."),
		treeUser(3, 2, "12:00:00", "now fix the date parser, the tricky part"),
		treeAssistant(4, 3, "12:00:30", "I see it."),
		// A compaction on the branch that will die, with no parentUuid
		// and a logical parent.
		treeBoundary(5, 4, "19:00:00"),
		treeUser(6, 5, "19:00:02", "This session is being continued from a previous conversation. Summary."),
		treeUser(7, 6, "19:01:00", "check the tests"),
		treeAssistant(8, 7, "19:01:30", "Tests pass."),
		// The rewind goes back to record 2.
		treeUser(9, 2, "23:00:00", "start the parser again, from the top"),
		treeAssistant(10, 9, "23:00:30", "Here."),
	}
}

// After a rewind, the new conversation attaches under an earlier prompt. The
// abandoned records stay in the file, and Live leaves them out, including
// their boundaries.
func TestLiveAfterRewind(t *testing.T) {
	tr, err := Scan(write(t, strings.Join(rewindLines(), "\n")+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.turns) != 9 ||
		len(tr.boundaries) != 1 { // eight turns and the summary
		t.Fatalf(
			"whole file: %d turns, %d boundaries",
			len(tr.turns),
			len(tr.boundaries),
		)
	}
	live := tr.Live()
	var texts []string
	for _, turn := range live.turns {
		texts = append(texts, turn.text)
	}
	want := "open the parser file|Yes.|start the parser again, from the top|Here."
	if strings.Join(texts, "|") != want {
		t.Errorf(
			"live turns:\n%s\nwant\n%s",
			strings.Join(texts, "|"),
			want,
		)
	}
	if len(live.boundaries) != 0 {
		t.Errorf(
			"the compaction on the dead branch should not be live: %+v",
			live.boundaries,
		)
	}
	if live.dead != 6 {
		t.Errorf("dead records: %d, want 6", live.dead)
	}
	// Live does not change a file that was never rewound.
	straight, _ := Scan(write(t, fixture))
	if count := len(straight.Live().turns); count != len(straight.turns) {
		t.Errorf(
			"a linear transcript lost turns: %d of %d",
			count,
			len(straight.turns),
		)
	}
}

// A uuid quoted inside a message is not the record's uuid. The next record's
// parent is the real one, so there is no cut.
func TestALinkIsTheRecordsOwnUUID(t *testing.T) {
	tr, err := Scan(write(t, strings.Join([]string{
		`{"type":"user","message":{"content":"x"},"uuid":"11111111-1111-1111-1111-111111111111"}`,
		`{"parentUuid":"11111111-1111-1111-1111-111111111111","type":"user","message":{"content":"the log has {\"uuid\":\"22222222-2222-2222-2222-222222222222\"}"},"uuid":"33333333-3333-3333-3333-333333333333"}`,
		`{"parentUuid":"33333333-3333-3333-3333-333333333333","type":"user","message":{"content":"y"},"uuid":"44444444-4444-4444-4444-444444444444"}`,
	}, "\n")+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cuts := tr.Cuts(); len(cuts) != 0 {
		t.Errorf("cuts: %+v", cuts)
	}
	if tr.Live().dead != 0 {
		t.Errorf("dead: %d", tr.Live().dead)
	}
}

// forkRecord returns a record of a made-up fork, in session sid, with parent
// uuid parent, or none if parent is empty.
func forkRecord(number int, parent, sid, clock, body string) string {
	parentField := "null"
	if parent != "" {
		parentField = `"` + parent + `"`
	}
	return `{"parentUuid":` + parentField + `,` + body + `,"uuid":"` + treeUUID(
		number,
	) + `","timestamp":"2026-10-09T` + clock + `.000Z","sessionId":"` + sid + `"}`
}

const (
	forkSessionA = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	forkSessionB = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
)

// forkUser returns a user record of a made-up fork that says text.
func forkUser(number int, parent, sid, clock, text string) string {
	return forkRecord(
		number,
		parent,
		sid,
		clock,
		`"type":"user","message":{"role":"user","content":"`+text+`"}`,
	)
}

// forkLines returns history copied from session A, followed by session B's own
// records, including a cut and a backwards jump.
func forkLines() []string {
	sidA, sidB := forkSessionA, forkSessionB
	return []string{
		// History copied from session A comes first, then session B's
		// own records.
		forkUser(1, "", sidA, "10:00:00", "from the parent session"),
		forkRecord(
			2,
			treeUUID(1),
			sidA,
			"10:00:30",
			`"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Yes."},{"type":"tool_use","id":"toolu_01","name":"Bash","input":{"command":"ls"}}]}`,
		),
		forkRecord(
			3,
			treeUUID(2),
			sidA,
			"10:00:40",
			`"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01","content":"`+strings.Repeat(
				"x",
				500,
			)+`"}]}`,
		),
		forkUser(4, treeUUID(3), sidB, "11:00:00", "first of my own"),
		// A cut: this record's parent is not in the file.
		forkUser(
			5,
			"99999999-9999-9999-9999-999999999999",
			sidB,
			"11:30:00",
			"after a cut",
		),
		// A backwards jump larger than the tolerance.
		forkUser(
			6,
			treeUUID(5),
			sidB,
			"09:00:00",
			"stamped earlier than what came before",
		),
	}
}

// Cuts, backwards jumps, a fork's origin, and the size of tool results.
func TestDiscontinuities(t *testing.T) {
	sidA, sidB := forkSessionA, forkSessionB
	tr, err := Scan(write(t, strings.Join(forkLines(), "\n")+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	cuts := tr.Cuts()
	if len(cuts) != 1 || cuts[0].line != 5 ||
		cuts[0].parent != "99999999-9999-9999-9999-999999999999" {
		t.Errorf("cuts: %+v", cuts)
	}
	jumps := tr.Jumps(5 * time.Minute)
	if len(jumps) != 1 || jumps[0].line != 6 || jumps[0].from.Hour() != 11 {
		t.Errorf("jumps: %+v", jumps)
	}
	if len(tr.Jumps(3*time.Hour)) != 0 {
		t.Error(
			"a two and a half hour jump is within a three hour tolerance",
		)
	}
	origin, ok := tr.Origin(sidB)
	if !ok || origin.session != sidA || origin.line != 4 {
		t.Errorf("origin: %+v %v", origin, ok)
	}
	if _, ok := tr.Origin(sidA); ok {
		t.Error("the parent session is not a fork of anything here")
	}
	if len(tr.results) != 1 || tr.results[0].toolUseID != "toolu_01" ||
		tr.results[0].bytes < 500 ||
		tr.results[0].line != 3 {
		t.Errorf("results: %+v", tr.results)
	}
	if len(tr.calls) != 1 || tr.calls[0].id != "toolu_01" {
		t.Errorf("call id: %+v", tr.calls)
	}
	if tr.bytes == 0 {
		t.Error("the file size is recorded")
	}
}

func TestLeftBehind(t *testing.T) {
	// After a rewind, the only compaction is on the dead branch.
	lines := []string{
		treeUser(1, -1, "10:00:00", "a"),
		treeAssistant(2, 1, "10:00:30", "b"),
		treeBoundary(3, 2, "19:00:00"),
		treeUser(4, 3, "19:01:00", "c"),
		treeUser(5, 2, "23:00:00", "rewound"),
	}
	tr, _ := Scan(write(t, strings.Join(lines, "\n")+"\n"))
	lb := tr.LeftBehind()
	if len(lb) != 1 || lb[0].line != 3 {
		t.Errorf("left behind: %+v", lb)
	}
}

// A tool result's size is its line including the newline. A truncated last
// line has no newline to count.
func TestAResultsSizeIsItsLineAsWritten(t *testing.T) {
	result := `{"type":"user","timestamp":"2026-10-09T10:00:00.000Z",` +
		`"message":{"role":"user","content":[{"type":"tool_result",` +
		`"tool_use_id":"toolu_01","content":"x"}]},"uuid":"` +
		treeUUID(1) + `"}`
	whole, err := Scan(write(t, result+"\n"))
	if err != nil || len(whole.results) != 1 ||
		whole.results[0].bytes != len(result)+1 {
		t.Errorf("a whole line: %+v %v", whole.results, err)
	}
	torn, err := Scan(write(t, result))
	if err != nil || len(torn.results) != 1 ||
		torn.results[0].bytes != len(result) {
		t.Errorf("a torn last line: %+v %v", torn.results, err)
	}
}

// Without KEEL_PROJECTS, keel uses the harness's projects directory, under
// CLAUDE_CONFIG_DIR or ~/.claude.
func TestProjectsIsTheHarnesssWhenKeelSaysNone(t *testing.T) {
	t.Setenv("KEEL_PROJECTS", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := Projects(); got != filepath.Join(home, ".claude", "projects") {
		t.Errorf("projects: %q", got)
	}
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	if got := Projects(); got != filepath.Join(config, "projects") {
		t.Errorf("projects with a config: %q", got)
	}
}

// Newest reports a projects directory that does not exist.
func TestNewestWithNoProjectsDirectory(t *testing.T) {
	t.Setenv("KEEL_PROJECTS", filepath.Join(t.TempDir(), "none"))
	if _, err := Newest("/work/thing"); err == nil ||
		!strings.Contains(err.Error(), "no such file") {
		t.Errorf("newest: %v", err)
	}
}
