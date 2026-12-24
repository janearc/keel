package digest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// noUmask clears the process umask for a test, so that files get exactly the
// modes the code asks for.
func noUmask(t *testing.T) {
	t.Helper()
	old := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(old) })
}

// notRoot skips a test that depends on permission checks when run as root.
func notRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
}

// wantPerm fails the test unless path has exactly these permissions.
func wantPerm(t *testing.T, path string, want fs.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Errorf("%s: %v", path, err)
		return
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s: mode %o, want %o", path, got, want)
	}
}

// wantOp fails the test unless err is a path error from the operation op.
func wantOp(t *testing.T, err error, op string) {
	t.Helper()
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Op != op {
		t.Errorf("want a %s error, got %v", op, err)
	}
}

// exists reports whether path exists.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// mxTS returns a timestamp at the given minute past 20:00 UTC on the fixtures'
// day, which is 13:00 plus the minute in local time.
func mxTS(minute int) string {
	return fmt.Sprintf("2026-10-09T20:%02d:00.000Z", minute)
}

// mxID returns a short made-up record id of at least eight characters.
func mxID(number int) string { return fmt.Sprintf("id%06d", number) }

// mxUser returns a user record whose content is one string.
func mxUser(minute int, content string) string {
	encoded := mxBlock(content)
	return `{"type":"user","timestamp":"` + mxTS(minute) +
		`","uuid":"` + mxID(minute) +
		`","message":{"role":"user","content":` + string(encoded) + `}}`
}

// mxVoice returns an assistant record with one text block.
func mxVoice(minute int, text string) string {
	encoded := mxBlock(text)
	return `{"type":"assistant","timestamp":"` + mxTS(minute) +
		`","uuid":"` + mxID(minute) + `","message":{"content":` +
		`[{"type":"text","text":` + string(encoded) + `}]}}`
}

// mxTools returns an assistant record with these raw content blocks.
func mxTools(minute int, blocks ...string) string {
	return `{"type":"assistant","timestamp":"` + mxTS(minute) +
		`","message":{"content":[` + strings.Join(blocks, ",") + `]}}`
}

// mxBoundary returns a compaction boundary record.
func mxBoundary(minute int) string {
	return `{"type":"system","subtype":"compact_boundary","timestamp":"` +
		mxTS(minute) + `","compactMetadata":{"trigger":"auto",` +
		`"preTokens":9,"postTokens":3}}`
}

// mxFiller returns a line that every reader ignores.
func mxFiller(number int) string { return fmt.Sprintf(`{"type":"progress","n":%d}`, number) }

// mxFile writes lines as a transcript and returns its path.
func mxFile(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	text := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// mxBlock returns a string as raw JSON for building content. Angle brackets
// are left unescaped, as the harness writes them.
func mxBlock(text string) json.RawMessage {
	var out strings.Builder
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.Encode(text)
	return json.RawMessage(strings.TrimSpace(out.String()))
}

// userTextMarker is the tag that makes a record a relay if it appears in the
// first 400 bytes of the text.
const userTextMarker = "<cross-session-message"

// padding returns size letters, used to move the marker along the text.
func padding(size int) string { return strings.Repeat("x", size) }

// userTextCases lists what an owner record becomes, for a plain string and for
// the marker on each side of the 400-byte limit.
var userTextCases = []struct {
	name string
	raw  string
	meta bool
	who  string
	text string
	ok   bool
}{
	{"plain", `"plain"`, false, "asker", "plain", true},
	{"marker wholly in the head", string(mxBlock(
		padding(378) + userTextMarker)), false, "relay",
		padding(378) + userTextMarker, true},
	{"marker one byte past the head", string(mxBlock(
		padding(379) + userTextMarker)), false, "asker",
		padding(379) + userTextMarker, true},
	{"marker one byte past, longer", string(mxBlock(
		padding(379) + userTextMarker + padding(100))), false, "asker",
		padding(379) + userTextMarker + padding(100), true},
	{"marker far past the head", string(mxBlock(
		padding(450) + userTextMarker)), false, "asker",
		padding(450) + userTextMarker, true},
}

// TestUserText covers what an owner record becomes, with its content read as
// vulture reads it.
func TestUserText(t *testing.T) {
	for _, shape := range userTextCases {
		var content string
		if err := json.Unmarshal([]byte(shape.raw), &content); err != nil {
			t.Fatal(err)
		}
		who, text, ok := userText(content, 0, shape.meta)
		if who != shape.who || text != shape.text || ok != shape.ok {
			t.Errorf("%s: got %q %q %v, want %q %q %v", shape.name,
				who, text, ok, shape.who, shape.text, shape.ok)
		}
	}
}

// TestEachStopsAndFails checks that each stops when the function returns false
// and reports a file that is missing or cannot be read.
func TestEachStopsAndFails(t *testing.T) {
	path := mxFile(t, mxUser(1, "one"), mxUser(2, "two"),
		mxUser(3, "three"))
	walker := &reader{names: names}
	calls := 0
	err := walker.each(path, func(turn) bool {
		calls++
		return false
	})
	if err != nil || calls != 1 {
		t.Errorf("stop: %d calls, %v", calls, err)
	}
	err = walker.each(filepath.Join(t.TempDir(), "none"),
		func(turn) bool { return true })
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
	err = walker.each(t.TempDir(), func(turn) bool { return true })
	if err == nil {
		t.Error("a directory is not a transcript")
	}
}

// queueRemove returns a queue record that removes a message as absorbed
// mid-turn at this minute, with extra JSON fields after the timestamp.
func queueRemove(minute int, extra string) string {
	return `{"type":"queue-operation","operation":"remove",` +
		`"reason":"absorbed_mid_turn","timestamp":"` + mxTS(minute) +
		`"` + extra + `}`
}

// queueEnqueue returns a queue record that enqueues the text "same" at this
// minute.
func queueEnqueue(minute int) string {
	return `{"type":"queue-operation","operation":"enqueue",` +
		`"timestamp":"` + mxTS(minute) + `","content":"same"}`
}

// readQueued reads these lines as a transcript and returns its turns.
func readQueued(t *testing.T, lines ...string) []turn {
	var out []turn
	walker := &reader{names: names}
	path := mxFile(t, lines...)
	walker.each(path, func(x turn) bool {
		out = append(out, x)
		return true
	})
	return out
}

// queueIgnored is queue records that are not a message typed while the
// assistant was working, keyed by the reason why.
var queueIgnored = map[string]string{
	"another reason": `{"type":"queue-operation","operation":` +
		`"remove","reason":"dequeued","timestamp":"` + mxTS(1) +
		`","content":"hello"}`,
	"another operation": `{"type":"queue-operation","operation":` +
		`"dequeue","reason":"absorbed_mid_turn","timestamp":"` +
		mxTS(1) + `","content":"hello"}`,
	"neither": `{"type":"queue-operation","operation":"dequeue",` +
		`"reason":"dequeued","timestamp":"` + mxTS(1) +
		`","content":"hello"}`,
	"another type": `{"type":"user","operation":"remove","reason":` +
		`"absorbed_mid_turn","timestamp":"` + mxTS(1) +
		`","content":"hello","x":{"type":"queue-operation"}}`,
	"content a list": `{"type":"queue-operation","operation":` +
		`"remove","reason":"absorbed_mid_turn","timestamp":"` +
		mxTS(1) + `","content":[{"type":"text","text":"hello"}]}`,
	"content blank": queueRemove(1, `,"content":"  "`),
	"content noise": queueRemove(1, `,"content":"<system-reminder>x"`),
	"not json":      `{"type":"queue-operation", nope`,
}

// TestQueuedShapes covers which queue records are messages typed while the
// assistant was working.
func TestQueuedShapes(t *testing.T) {
	// A remove with no earlier enqueue uses its own time as the send time.
	got := readQueued(t, queueRemove(29, `,"content":"hello"`))
	if len(got) != 1 || got[0].note != "sent 13:29 while marigold was "+
		"working" || got[0].who != "owner" || got[0].text != "hello" {
		t.Errorf("remove alone: %+v", got)
	}
	// Two enqueues of the same text are used in order.
	got = readQueued(t, queueEnqueue(10), queueEnqueue(11),
		queueRemove(20, `,"content":"same"`),
		queueRemove(21, `,"content":"same"`))
	if len(got) != 2 || !strings.Contains(got[0].note, "13:10") ||
		!strings.Contains(got[1].note, "13:11") {
		t.Errorf("two of a kind: %+v", got)
	}
	for name, line := range queueIgnored {
		if got := readQueued(t, line); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// TestSpokenWithoutText checks that an assistant record with only a tool call
// is left out.
func TestSpokenWithoutText(t *testing.T) {
	path := mxFile(t,
		mxTools(1, `{"type":"tool_use","name":"Write","input":{}}`),
		`{"type":"assistant", broken`,
		mxVoice(2, "words"))
	var got []turn
	walker := &reader{names: names}
	walker.each(path, func(x turn) bool {
		got = append(got, x)
		return true
	})
	if len(got) != 1 || got[0].text != "words" {
		t.Errorf("turns: %+v", got)
	}
}

// cutLines is a transcript with a boundary before any turn, a window of two
// turns, and a window of one turn.
func cutLines() []string {
	return []string{mxBoundary(20), mxUser(26, "one two"),
		mxVoice(27, "three"), mxBoundary(28), mxUser(40, "alone")}
}

// TestCutAllWindows checks that windows are numbered by the boundaries seen,
// and that a window with no turns is left out.
func TestCutAllWindows(t *testing.T) {
	noUmask(t)
	dir := filepath.Join(t.TempDir(), "out")
	rows, err := CutAll(mxFile(t, cutLines()...), dir, names, when)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Window != 1 || rows[1].Window != 2 ||
		rows[0].File != "w01-2026-10-09.md" ||
		rows[1].File != "w02-2026-10-09.md" ||
		rows[0].Turns != 2 || rows[1].Turns != 1 {
		t.Errorf("rows: %+v", rows)
	}
	wantPerm(t, dir, 0o755)
	wantPerm(t, filepath.Join(dir, "w01-2026-10-09.md"), 0o644)
	wantPerm(t, filepath.Join(dir, "windows.json"), 0o644)
	if exists(filepath.Join(dir, "w00-0000-12-31.md")) {
		t.Error("a window with nothing in it was written")
	}
}

// TestCutAllFailures covers a missing transcript, a directory as the
// transcript, an output directory that cannot be created, and window files
// that cannot be written.
func TestCutAllFailures(t *testing.T) {
	notRoot(t)
	_, err := CutAll(filepath.Join(t.TempDir(), "none"),
		t.TempDir(), names, when)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing transcript: %v", err)
	}
	if _, err := CutAll(t.TempDir(), t.TempDir(), names,
		when); err == nil {
		t.Error("a directory as the transcript")
	}
	plain := filepath.Join(t.TempDir(), "plain")
	os.WriteFile(plain, []byte("x"), 0o644)
	rows, err := CutAll(mxFile(t, cutLines()...),
		filepath.Join(plain, "out"), names, when)
	wantOp(t, err, "mkdir")
	if len(rows) != 0 {
		t.Errorf("rows from nowhere: %+v", rows)
	}

	// The first window's file is a directory, so it stops at the boundary.
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "w01-2026-10-09.md"), 0o755)
	rows, err = CutAll(mxFile(t, cutLines()...), dir, names, when)
	if err == nil || len(rows) != 0 {
		t.Errorf("first window: %+v %v", rows, err)
	}
	if exists(filepath.Join(dir, "windows.json")) {
		t.Error("went on to write windows.json")
	}
	// The first of three windows cannot be written. The cut stops there,
	// even though the other two could have been written.
	dir = t.TempDir()
	os.MkdirAll(filepath.Join(dir, "w01-2026-10-09.md"), 0o755)
	three := mxFile(t, mxBoundary(20), mxUser(21, "one"), mxBoundary(22),
		mxUser(23, "two"), mxBoundary(24), mxUser(25, "three"))
	rows, err = CutAll(three, dir, names, when)
	if err == nil || len(rows) != 0 ||
		exists(filepath.Join(dir, "w02-2026-10-09.md")) {
		t.Errorf("first of three: %+v %v", rows, err)
	}
	// The last window's file is a directory.
	dir = t.TempDir()
	os.MkdirAll(filepath.Join(dir, "w00-2026-10-09.md"), 0o755)
	rows, err = CutAll(mxFile(t, mxUser(26, "one")), dir, names, when)
	if err == nil || len(rows) != 0 {
		t.Errorf("last window: %+v %v", rows, err)
	}
	if exists(filepath.Join(dir, "windows.json")) {
		t.Error("went on to write windows.json")
	}
}

// TestCutRanges checks that the header names the times of the turns found, or
// the requested range if there are none.
func TestCutRanges(t *testing.T) {
	path := mxFile(t, mxUser(26, "inside"), mxUser(50, "later"))
	at := func(minute int) time.Time {
		return time.Date(2026, 10, 9, 20, minute, 0, 0, time.UTC)
	}
	out := filepath.Join(t.TempDir(), "one.md")
	count, err := Cut(path, out, at(20), at(30), names, when)
	text, _ := os.ReadFile(out)
	if err != nil || count != 1 || !strings.HasPrefix(string(text),
		"# marigold, 2026-10-09 13:26 to 2026-10-09 13:26, local "+
			"time") {
		t.Errorf("one turn: %d %v\n%s", count, err, text)
	}
	count, err = Cut(path, out, at(30), at(40), names, when)
	text, _ = os.ReadFile(out)
	if err != nil || count != 0 || !strings.HasPrefix(string(text),
		"# marigold, 2026-10-09 13:30 to 2026-10-09 13:40, local "+
			"time") {
		t.Errorf("no turns: %d %v\n%s", count, err, text)
	}
	// The range includes a turn at its start but not one at its end.
	count, _ = Cut(path, out, at(26), at(50), names, when)
	if count != 1 {
		t.Errorf("half-open range: %d", count)
	}
}

// TestCutFailures covers a missing transcript and an output that cannot be
// created, and checks the file modes.
func TestCutFailures(t *testing.T) {
	noUmask(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "none.md")
	from := time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)
	to := from.Add(48 * time.Hour)
	count, err := Cut(filepath.Join(dir, "missing"), out, from, to, names, when)
	if !errors.Is(err, fs.ErrNotExist) || count != 0 || exists(out) {
		t.Errorf("a missing transcript: %d %v", count, err)
	}
	path := mxFile(t, mxUser(26, "inside"))
	plain := filepath.Join(dir, "plain")
	os.WriteFile(plain, []byte("x"), 0o644)
	count, err = Cut(path, filepath.Join(plain, "sub", "o.md"), from, to,
		names, when)
	wantOp(t, err, "mkdir")
	if count != 0 {
		t.Errorf("a count with nothing written: %d", count)
	}
	nested := filepath.Join(dir, "a", "b.md")
	if count, err = Cut(path, nested, from, to, names, when); err != nil ||
		count != 1 {
		t.Fatalf("%d %v", count, err)
	}
	wantPerm(t, filepath.Dir(nested), 0o755)
	wantPerm(t, nested, 0o644)
}

// TestCutHeaderNamesVoiceOnce checks that the voice's name is added to the
// header once, even if the transcript's file name contains "both voices".
func TestCutHeaderNamesVoiceOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "both voices both voices.jsonl")
	os.WriteFile(path, []byte(mxUser(26, "x")+"\n"), 0o600)
	out := filepath.Join(t.TempDir(), "o.md")
	from := time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)
	if _, err := Cut(path, out, from, from.Add(48*time.Hour), names,
		when); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(out)
	if got := strings.Count(string(text), "the assistant here is"); got != 1 {
		t.Errorf("the voice is named %d times:\n%s", got, text)
	}
}

// TestWeighShare checks the cut as a percentage of a million tokens.
func TestWeighShare(t *testing.T) {
	file := filepath.Join(t.TempDir(), "cut.md")
	text := "## owner 10-09 13:26 {#id}\n" + strings.Repeat("word ", 7495)
	os.WriteFile(file, []byte(text), 0o644)
	stats, err := Weigh(file, names)
	if err != nil || stats.words != 7500 || stats.tokens != 10000 ||
		stats.hers != 7495 {
		t.Fatalf("%+v %v", stats, err)
	}
	if stats.share < 0.9999999 || stats.share > 1.0000001 {
		t.Errorf("share: %v", stats.share)
	}
	if _, err := Weigh(filepath.Join(t.TempDir(), "none"),
		names); err == nil {
		t.Error("a missing cut")
	}
}

// TestIndexFailures covers a missing or invalid windows.json, and checks the
// mode of the index.
func TestIndexFailures(t *testing.T) {
	noUmask(t)
	dir := t.TempDir()
	if err := Index(dir, when); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no windows.json: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "windows.json"), []byte("{{"), 0o644)
	if err := Index(dir, when); err == nil {
		t.Error("a windows.json that is not json")
	}
	if exists(filepath.Join(dir, "index.md")) {
		t.Error("an index from nothing")
	}
	os.WriteFile(filepath.Join(dir, "windows.json"), []byte("[]"), 0o644)
	if err := Index(dir, when); err != nil {
		t.Fatal(err)
	}
	wantPerm(t, filepath.Join(dir, "index.md"), 0o644)
}

// TestCommasGroups covers numbers whose leading group has three digits.
func TestCommasGroups(t *testing.T) {
	for count, want := range map[int]string{123456: "123,456",
		100000: "100,000", 1000: "1,000", 12345678: "12,345,678"} {
		if got := commas(count); got != want {
			t.Errorf("%d: %q", count, got)
		}
	}
}

// outlineOf runs Outline on a transcript and returns the output.
func outlineOf(t *testing.T, chars int, lines ...string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "o.md")
	if _, _, err := Outline(mxFile(t, lines...), out, names, chars,
		when); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(out)
	return string(raw)
}

// TestOutlineShapes covers the time span, truncation of each turn's opening,
// and the line for a session with no disk changes.
func TestOutlineShapes(t *testing.T) {
	text := outlineOf(t, 12, mxUser(26, "first"), mxVoice(27, "ok"),
		mxUser(30, "twelve chars"), mxUser(31, "thirteen char"))
	for _, want := range []string{
		"2026-10-09 13:26 to 2026-10-09 13:31; 3 turns of the " +
			"asker's, 1 of the assistant's.",
		"- **10-09 13:30** twelve chars\n",
		"- **10-09 13:31** thirteen cha [...]\n",
		"- nothing recorded\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("outline lacks %q:\n%s", want, text)
		}
	}
	// With one or two actions, "nothing recorded" does not appear.
	write := `{"type":"tool_use","name":"Write","input":` +
		`{"file_path":"/x"}}`
	one := outlineOf(t, 12, mxUser(26, "a"), mxTools(27, write))
	two := outlineOf(t, 12, mxUser(26, "a"), mxTools(27, write, write))
	for _, text := range []string{one, two} {
		if strings.Contains(text, "nothing recorded") ||
			!strings.Contains(text, "- 10-09 13:27  write /x\n") {
			t.Errorf("with actions:\n%s", text)
		}
	}
}

// TestOutlineFailures covers an unreadable transcript and an output that
// cannot be created, where nothing is counted, and checks the file modes.
func TestOutlineFailures(t *testing.T) {
	noUmask(t)
	dir := t.TempDir()
	hers, acts, err := Outline(filepath.Join(dir, "none"),
		filepath.Join(dir, "o.md"), names, 10, when)
	if err == nil || hers != 0 || acts != 0 {
		t.Errorf("missing: %d %d %v", hers, acts, err)
	}
	path := mxFile(t, mxUser(26, "a"), mxTools(27,
		`{"type":"tool_use","name":"Write","input":{"file_path":"/x"}}`))
	plain := filepath.Join(dir, "plain")
	os.WriteFile(plain, []byte("x"), 0o644)
	hers, acts, err = Outline(path, filepath.Join(plain, "sub", "o.md"),
		names, 10, when)
	wantOp(t, err, "mkdir")
	if hers != 0 || acts != 0 {
		t.Errorf("counts with nothing written: %d %d", hers, acts)
	}
	nested := filepath.Join(dir, "a", "o.md")
	hers, acts, err = Outline(path, nested, names, 10, when)
	if err != nil || hers != 1 || acts != 1 {
		t.Fatalf("%d %d %v", hers, acts, err)
	}
	wantPerm(t, filepath.Dir(nested), 0o755)
	wantPerm(t, nested, 0o644)
}

// TestActionsShapes covers which records count as disk changes, and where a
// command is cut off.
func TestActionsShapes(t *testing.T) {
	bash := func(size int) string {
		cmd := "rm " + strings.Repeat("a", size-3)
		return `{"type":"tool_use","name":"Bash","input":` +
			`{"command":"` + cmd + `"}}`
	}
	path := mxFile(t,
		mxTools(1, `{"type":"text","text":"tool_use","name":"Write",`+
			`"input":{"file_path":"/not"}}`,
			`{"type":"tool_use","name":"Write","input":`+
				`{"file_path":"/yes"}}`),
		mxTools(2, `{"type":"tool_use","name":"Write","input":"oops"}`),
		mxTools(3, bash(160)), mxTools(4, bash(161)), mxTools(5, bash(200)),
		mxTools(6, `{"type":"tool_use","name":"Bash","input":`+
			`{"command":"ls -l"}}`),
		mxTools(7, `{"type":"tool_use","name":"NotebookEdit","input":`+
			`{"notebook_path":"/n.ipynb"}}`),
		mxTools(8, `{"type":"tool_use","name":"MultiEdit","input":`+
			`{"file_path":"/m"}}`,
			`{"type":"tool_use","name":"Read","input":`+
				`{"file_path":"/only/read"}}`),
		`{"type":"assistant","message":{"content":"tool_use"} nope`)
	acts, err := sessionActions(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, entry := range acts {
		got = append(got, entry.what)
	}
	want := []string{"write /yes", "bash: " + "rm " +
		strings.Repeat("a", 157), "bash: rm " + strings.Repeat("a", 157),
		"bash: rm " + strings.Repeat("a", 157), "notebookedit /n.ipynb",
		"multiedit /m"}
	// The first long command is exactly 160 bytes and kept whole. The next
	// two are cut to 160.
	want[1] = "bash: rm " + strings.Repeat("a", 157)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("actions:\n%s\nwant:\n%s", strings.Join(got, "\n"),
			strings.Join(want, "\n"))
	}
	for _, entry := range acts[1:4] {
		if len(entry.what) != len("bash: ")+160 {
			t.Errorf("%d long: %q", len(entry.what), entry.what)
		}
	}
}

// TestActionsFailures covers a missing transcript and a directory.
func TestActionsFailures(t *testing.T) {
	_, err := sessionActions(filepath.Join(t.TempDir(), "none"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	if _, err := sessionActions(t.TempDir()); err == nil {
		t.Error("a directory as the transcript")
	}
}

// compactLine returns a /compact line with args.
func compactLine(minute int, args string) string {
	return mxUser(minute, "<command-name>/compact</command-name>\n"+
		"<command-args>"+args+"</command-args>")
}

// summaryLine returns the harness's summary of the session so far.
func summaryLine(minute int, text string) string {
	return mxUser(minute, "This session is being continued: "+text)
}

// seamsWith builds a transcript with one boundary, the /compact line behind
// lines before it and the summary ahead lines after it (zero means none), and
// returns its seam.
func seamsWith(t *testing.T, behind, ahead int) Seam {
	t.Helper()
	var lines []string
	for i := 0; i < 15; i++ {
		lines = append(lines, mxFiller(i))
	}
	if behind > 0 {
		lines = append(lines, compactLine(20, "keep it"))
		for i := 1; i < behind; i++ {
			lines = append(lines, mxFiller(100+i))
		}
	}
	lines = append(lines, mxBoundary(30))
	if ahead > 0 {
		for i := 1; i < ahead; i++ {
			lines = append(lines, mxFiller(200+i))
		}
		lines = append(lines, summaryLine(40, "the story"))
	}
	for i := 0; i < 15; i++ {
		lines = append(lines, mxFiller(300+i))
	}
	seams, err := Seams(mxFile(t, lines...))
	if err != nil || len(seams) != 1 {
		t.Fatalf("seams: %+v %v", seams, err)
	}
	return seams[0]
}

// TestSeamSpan checks that the search reaches twelve lines on each side of a
// boundary and no further.
func TestSeamSpan(t *testing.T) {
	for _, distance := range []int{1, 2, 11, 12} {
		seam := seamsWith(t, distance, distance)
		if seam.HerLine != "keep it" || seam.HerLineAt != "2026-10-09 13:20" ||
			seam.Summary != "This session is being continued: the story" {
			t.Errorf("%d lines away: %+v", distance, seam)
		}
	}
	seam := seamsWith(t, 13, 13)
	if seam.HerLine != "" || seam.HerLineAt != "" || seam.Summary != "" {
		t.Errorf("13 lines away: %+v", seam)
	}
	seam = seamsWith(t, 0, 0)
	if seam.HerLine != "" || seam.HerLineAt != "" || seam.Summary != "" {
		t.Errorf("nothing near: %+v", seam)
	}
}

// TestSeamBlankLines checks that blank lines count as lines.
func TestSeamBlankLines(t *testing.T) {
	lines := []string{mxBoundary(30)}
	for i := 0; i < 12; i++ {
		lines = append(lines, "")
	}
	lines = append(lines, summaryLine(40, "late"))
	seams, err := Seams(mxFile(t, lines...))
	if err != nil || len(seams) != 1 || seams[0].Summary != "" {
		t.Errorf("a summary after 12 blank lines: %+v %v", seams, err)
	}
}

// TestSeamFields checks seam numbering and that the first lines found are
// kept.
func TestSeamFields(t *testing.T) {
	path := mxFile(t,
		compactLine(10, "first"), mxUser(11, "unrelated"),
		mxBoundary(12), summaryLine(13, "one"), mxUser(14, "after"),
		compactLine(15, "ignored"), mxVoice(16, "reply"),
		mxBoundary(17), mxUser(18, "hello"))
	seams, err := Seams(path)
	if err != nil || len(seams) != 2 {
		t.Fatalf("%+v %v", seams, err)
	}
	first, second := seams[0], seams[1]
	if first.Number != 1 || second.Number != 2 || first.Trigger != "auto" || first.PreTokens != 9 ||
		first.PostToken != 3 || first.At != mxTS(12) ||
		first.AtLocal != "2026-10-09 13:12" {
		t.Errorf("fields: %+v %+v", first, second)
	}
	// The first /compact line and summary found are kept.
	if first.HerLine != "first" || first.HerLineAt != "2026-10-09 13:10" ||
		first.Summary != "This session is being continued: one" {
		t.Errorf("first seam: %+v", first)
	}
	// The second seam gets the later /compact line and the earlier summary.
	if second.HerLine != "ignored" || second.HerLineAt != "2026-10-09 13:15" ||
		second.Summary != "This session is being continued: one" {
		t.Errorf("second seam: %+v", second)
	}
}

// TestSeamNoSummary checks that an ordinary line near a boundary is not taken
// as the summary.
func TestSeamNoSummary(t *testing.T) {
	seams, err := Seams(mxFile(t, mxUser(1, "before"), mxBoundary(2),
		mxUser(3, "after"), mxVoice(4, "reply")))
	if err != nil || len(seams) != 1 || seams[0].Summary != "" {
		t.Errorf("%+v %v", seams, err)
	}
}

// TestSeamSummaryIsHers checks that the summary is taken only from the owner's
// side. Assistant text that starts like a summary is not one.
func TestSeamSummaryIsHers(t *testing.T) {
	seams, err := Seams(mxFile(t,
		mxVoice(1, "This session is being continued, he quoted"),
		mxBoundary(2), mxUser(3, "This session is being continued: x")))
	if err != nil || len(seams) != 1 ||
		seams[0].Summary != "This session is being continued: x" {
		t.Errorf("%+v %v", seams, err)
	}
}

// TestSeamBrokenLines checks that a boundary or compact line that is not valid
// JSON is skipped.
func TestSeamBrokenLines(t *testing.T) {
	seams, err := Seams(mxFile(t,
		`{"subtype":"compact_boundary", nope`, mxUser(1, "x")))
	if err != nil || len(seams) != 0 {
		t.Errorf("a broken boundary: %+v %v", seams, err)
	}
	seams, err = Seams(mxFile(t,
		`<command-name>/compact broken`, mxBoundary(2)))
	if err != nil || len(seams) != 1 || seams[0].HerLineAt != "" {
		t.Errorf("a broken compact line: %+v %v", seams, err)
	}
}

// TestSeamsFailures covers a missing transcript and a directory.
func TestSeamsFailures(t *testing.T) {
	seams, err := Seams(filepath.Join(t.TempDir(), "none"))
	if !errors.Is(err, fs.ErrNotExist) || len(seams) != 0 {
		t.Errorf("missing: %+v %v", seams, err)
	}
	if _, err := Seams(t.TempDir()); err == nil {
		t.Error("a directory as the transcript")
	}
}

// TestWriteSeamsFile checks that seams are written as JSON into a created
// directory with the right modes, and that a directory that cannot be created
// is reported.
func TestWriteSeamsFile(t *testing.T) {
	noUmask(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "a", "seams.json")
	seams := []Seam{{Number: 1, Trigger: "auto", Summary: "s"}}
	if err := WriteSeams(seams, out); err != nil {
		t.Fatal(err)
	}
	var back []Seam
	raw, _ := os.ReadFile(out)
	if json.Unmarshal(raw, &back) != nil || len(back) != 1 ||
		back[0].Trigger != "auto" || !strings.HasSuffix(string(raw),
		"\n") {
		t.Errorf("seams.json: %s", raw)
	}
	wantPerm(t, filepath.Dir(out), 0o755)
	wantPerm(t, out, 0o644)
	plain := filepath.Join(dir, "plain")
	os.WriteFile(plain, []byte("x"), 0o644)
	wantOp(t, WriteSeams(seams, filepath.Join(plain, "x", "s.json")),
		"mkdir")
}
