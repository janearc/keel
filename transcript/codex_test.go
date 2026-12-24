package transcript

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/keel/transcript/iomock"
	"github.com/klauspost/compress/zstd"
	"go.uber.org/mock/gomock"
)

// The Codex fixtures are written by hand from Codex's documented record
// shapes. None was recorded from a real session.
const (
	threadID = "0194f3a2-7b3d-7c5e-8f6a-0b1c2d3e4f5a"
	rollName = "rollout-2026-11-01T10-00-00-" + threadID + ".jsonl"
)

// rolloutLines is a Codex rollout: an owner turn, a shell call with its
// command as a list of words, its output, the reply, a compaction, and another
// owner turn.
var rolloutLines = []string{
	`{"timestamp":"2026-11-01T17:00:00.000Z","type":"session_meta",` +
		`"payload":{"id":"` + threadID + `","cwd":"/work/thing"}}`,
	`{"timestamp":"2026-11-01T17:00:01.000Z","type":"turn_context",` +
		`"payload":{"model":"gpt-5-codex","cwd":"/work/thing"}}`,
	`{"timestamp":"2026-11-01T17:00:02.000Z","type":"event_msg",` +
		`"payload":{"type":"user_message","message":"list the files"}}`,
	`{"timestamp":"2026-11-01T17:00:03.000Z","type":"response_item",` +
		`"payload":{"type":"function_call","name":"shell","arguments":` +
		`"{\"command\":[\"bash\",\"-lc\",\"ls -la\"]}","call_id":"c1"}}`,
	`{"timestamp":"2026-11-01T17:00:04.000Z","type":"response_item",` +
		`"payload":{"type":"function_call_output","call_id":"c1",` +
		`"output":"a b c"}}`,
	`{"timestamp":"2026-11-01T17:00:05.000Z","type":"event_msg",` +
		`"payload":{"type":"agent_message","message":"there are three"}}`,
	`{"timestamp":"2026-11-01T17:30:00.000Z","type":"compacted",` +
		`"payload":{"message":"the summary so far"}}`,
	`{"timestamp":"2026-11-01T17:31:00.000Z","type":"event_msg",` +
		`"payload":{"type":"user_message","message":"go on"}}`,
}

// codexHome creates a Codex home with body as the thread's rollout, sets
// CODEX_HOME to it, and returns the rollout's path.
func codexHome(t *testing.T, body string) string {
	t.Helper()
	home := t.TempDir()
	path := filepath.Join(home, "sessions", "2026", "11", "01", rollName)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", home)
	return path
}

// Find locates a Codex thread by id whether or not Claude Code's projects
// directory exists, and Newest finds it for its working directory. For a
// thread in neither place, the error says where keel looked.
func TestACodexThreadIsFoundAndIsNewest(t *testing.T) {
	path := codexHome(t, strings.Join(rolloutLines, "\n")+"\n")
	for _, projects := range []string{t.TempDir(),
		filepath.Join(t.TempDir(), "none")} {
		t.Setenv("KEEL_PROJECTS", projects)
		found, err := Find(threadID)
		if err != nil || found != path {
			t.Errorf("%s: find: %q, %v", projects, found, err)
		}
		newest, err := Newest("/work/thing")
		if err != nil || newest != threadID {
			t.Errorf("%s: newest: %q, %v", projects, newest, err)
		}
	}
	_, err := Find(olderID)
	if err == nil || !strings.Contains(err.Error(), "nor a rollout of it "+
		"under "+os.Getenv("CODEX_HOME")) {
		t.Errorf("neither: %v", err)
	}
}

// A Codex rollout scans like a Claude Code transcript: the owner's turns, the
// reply with its model, the summary (identified by its kind, since its text
// differs from Claude Code's), the call summarized from its command words, the
// result by its line, and the compaction. No records are dead.
func TestACodexRolloutScansAsAClaudeTranscriptDoes(t *testing.T) {
	path := codexHome(t, strings.Join(rolloutLines, "\n")+"\n")
	session, err := Scan(path)
	if err != nil {
		t.Fatal(err)
	}
	var told []string
	for _, turn := range session.Live().Turns() {
		told = append(told, turn.Who().String()+" "+turn.Text()+" "+
			turn.model)
	}
	want := []string{"OPERATOR list the files ",
		"assistant there are three gpt-5-codex",
		"SUMMARY the summary so far ", "OPERATOR go on "}
	if strings.Join(told, "|") != strings.Join(want, "|") {
		t.Errorf("turns:\n%s", strings.Join(told, "\n"))
	}
	calls := session.Calls()
	if len(calls) != 1 || calls[0].Name() != "shell" ||
		calls[0].Summary() != "bash -lc ls -la" || calls[0].Line() != 4 {
		t.Errorf("calls: %+v", calls)
	}
	results := session.Results()
	if len(results) != 1 || results[0].ToolUseID() != "c1" ||
		results[0].Bytes() != len(rolloutLines[4])+1 ||
		results[0].line != 5 {
		t.Errorf("results: %+v", results)
	}
	if bounds := session.Boundaries(); len(bounds) != 1 ||
		bounds[0].Line() != 7 {
		t.Errorf("boundaries: %+v", bounds)
	}
	if session.Dead() != 0 || len(session.LeftBehind()) != 0 {
		t.Errorf("dead %d, left behind %d", session.Dead(),
			len(session.LeftBehind()))
	}
	if got := SessionOf(path); got != threadID {
		t.Errorf("session of: %q", got)
	}
	mentions, err := Mentions(path, []string{"LS -LA"})
	if err != nil || len(mentions) != 1 || mentions[0].Line() != 4 {
		t.Errorf("mentions: %+v, %v", mentions, err)
	}
}

// A path written with a JSON escape in a call's input still counts as a
// mention, because the input is decoded before it is ruled out.
func TestAMentionSpelledWithAnEscapeIsFound(t *testing.T) {
	call := `{"timestamp":"2026-11-01T17:00:03.000Z","type":"response_item",` +
		`"payload":{"type":"function_call","name":"exec_command",` +
		`"arguments":"{\"cmd\":\"cat \\u002fwork\\u002fnotes\"}",` +
		`"call_id":"c2"}}`
	other := `{"timestamp":"2026-11-01T17:00:04.000Z","type":"response_item",` +
		`"payload":{"type":"function_call","name":"exec_command",` +
		`"arguments":"{\"cmd\":\"echo a\\nb\"}","call_id":"c3"}}`
	path := codexHome(t, rolloutLines[0]+"\n"+call+"\n"+other+"\n")
	mentions, err := Mentions(path, []string{"/work/notes"})
	if err != nil || len(mentions) != 1 || mentions[0].Line() != 2 ||
		mentions[0].Snippet() != "cat /work/notes" {
		t.Errorf("%+v, %v", mentions, err)
	}
}

// A call whose input is plain text, such as an apply_patch patch, is
// summarized by the line that names the file it changes, and that path counts
// as a mention.
func TestAPatchGivenAsTextIsSummarisedAndMentioned(t *testing.T) {
	patch := `{"timestamp":"2026-11-01T17:00:03.000Z","type":"response_item",` +
		`"payload":{"type":"custom_tool_call","name":"apply_patch",` +
		`"input":"*** Begin Patch\n*** Update File: /work/notes.go\n` +
		`@@\n-a\n+b\n*** End Patch","call_id":"c3"}}`
	path := codexHome(t, rolloutLines[0]+"\n"+patch+"\n")
	session, err := Scan(path)
	if err != nil {
		t.Fatal(err)
	}
	if calls := session.Calls(); len(calls) != 1 ||
		calls[0].Summary() != "*** Update File: /work/notes.go" {
		t.Errorf("calls: %+v", calls)
	}
	mentions, err := Mentions(path, []string{"/work/notes.go"})
	if err != nil || len(mentions) != 1 || mentions[0].Line() != 2 {
		t.Errorf("mentions: %+v, %v", mentions, err)
	}
}

// Plain text input is summarized by its first meaningful line, skipping blank
// lines and the patch's opening line, with whitespace collapsed.
func TestTextInputIsSummarisedByItsFirstSaying(t *testing.T) {
	for _, each := range []struct{ input, want string }{
		{`"a json string"`, "a json string"},
		{"\n  \n*** Begin Patch\n  edit   this \nnot this", "edit this"},
		{"*** Begin Patch\n\n", ""},
		{"", ""},
	} {
		if got := summaryOf(each.input); got != each.want {
			t.Errorf("%q: %q, want %q", each.input, got, each.want)
		}
	}
}

// An empty form matches every call's input and nothing else, so each call is
// returned once.
func TestAnEmptyFormMentionsEveryCallAndNothingElse(t *testing.T) {
	path := codexHome(t, strings.Join(rolloutLines, "\n")+"\n")
	mentions, err := Mentions(path, []string{""})
	if err != nil || len(mentions) != 1 || mentions[0].Line() != 4 {
		t.Errorf("%+v, %v", mentions, err)
	}
}

// A summary can come from a command given as a list of words or from Codex's
// cmd field. A list that is not all strings is skipped for the next field.
func TestACallIsSummarisedByItsCommandsWords(t *testing.T) {
	for _, each := range []struct{ input, want string }{
		{`{"cmd":"go test ./..."}`, "go test ./..."},
		{`{"command":["git","status"]}`, "git status"},
		{`{"command":["a",1],"file_path":"/x/y"}`, "/x/y"},
		{`{"command":[],"pattern":"func main"}`, "func main"},
		{`{"command":"plain","cmd":"not this"}`, "plain"},
	} {
		if got := summaryOf(each.input); got != each.want {
			t.Errorf("%s: %q, want %q", each.input, got, each.want)
		}
	}
}

// readNothing is the byte count of a failed read, and startAt is the offset of
// a transcript's first byte.
const (
	readNothing       = 0
	startAt     int64 = 0
)

// brief is the size of a transcript shorter than the tail Quiet reads.
const brief = 10

// beforeTail is the number of bytes before the tail in a transcript longer
// than the tail.
const beforeTail = 1 << 20

// unreadable returns a transcript of size bytes whose one read, of the whole
// file from the start, fails. Any read after that, or no read at all, fails
// the test.
func unreadable(t *testing.T, size int) *iomock.MockReaderAt {
	source := iomock.NewMockReaderAt(gomock.NewController(t))
	source.EXPECT().ReadAt(gomock.Len(size), startAt).Return(readNothing,
		os.ErrPermission)
	return source
}

// headless returns a transcript whose tail reads as zeros and whose first line
// then fails to read. It expects those two reads, in that order.
func headless(t *testing.T) *iomock.MockReaderAt {
	source := iomock.NewMockReaderAt(gomock.NewController(t))
	zeros := bytes.NewReader(make([]byte, beforeTail+quietTail))
	gomock.InOrder(
		source.EXPECT().ReadAt(gomock.Len(quietTail),
			int64(beforeTail)).DoAndReturn(zeros.ReadAt),
		source.EXPECT().ReadAt(gomock.Any(), startAt).Return(readNothing,
			os.ErrPermission),
	)
	return source
}

// Quiet returns an error for a transcript that does not exist, one it may not
// open, one whose tail fails to read, one whose first line fails to read, and
// one that only starts like zstd. A read failure is returned as the reader's
// error, and no duration comes with an error.
func TestQuietSaysWhyItCannotRead(t *testing.T) {
	now := time.Date(2026, 11, 1, 18, 0, 0, 0, time.UTC)
	if _, err := Quiet(filepath.Join(t.TempDir(), "none"), now); err == nil {
		t.Error("a missing transcript has a quiet")
	}
	shut := filepath.Join(t.TempDir(), olderID+".jsonl")
	if err := os.WriteFile(shut, []byte("{}\n"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Quiet(shut, now); err == nil {
		t.Error("a transcript that will not open has a quiet")
	}
	broken := []byte{0x28, 0xb5, 0x2f, 0xfd, 1, 2, 3}
	for name, each := range map[string]struct {
		source io.ReaderAt
		size   int64
		want   error
	}{
		"tail":       {unreadable(t, brief), brief, os.ErrPermission},
		"first line": {headless(t), beforeTail + quietTail, os.ErrPermission},
		// After the magic number, the bytes ask for a dictionary keel
		// does not have.
		"zstd": {bytes.NewReader(broken), int64(len(broken)),
			zstd.ErrUnknownDictionary},
	} {
		quiet, err := quietIn(each.source, each.size, now)
		if err == nil || each.want != nil && !errors.Is(err, each.want) {
			t.Errorf("%s: %v, want %v", name, err, each.want)
		}
		if quiet != 0 {
			t.Errorf("%s: a quiet of %v with its error", name, quiet)
		}
	}
}

// A speaker other than the three keel knows is named by its number.
func TestAnUnknownSpeakerIsItsNumber(t *testing.T) {
	if got := Who(7).String(); got != "Who(7)" {
		t.Errorf("%q", got)
	}
}

// Failing to read a tail's first line is returned as that error. An empty
// first line is not the start of a rollout.
func TestATailWhoseHeadFailsSaysSo(t *testing.T) {
	if _, err := tailOf(unreadable(t, brief), brief,
		nil); err != os.ErrPermission {
		t.Errorf("tail: %v", err)
	}
	if rollout(nil) || rollout([]byte("\n")) {
		t.Error("nothing opens a rollout")
	}
}

// For Claude Code, any user record that is not a tool result and not meta
// counts as the owner at the keyboard, including a slash command. The agent's
// reply after it does not.
func TestQuietKeepsThePythonsRuleForClaudeCode(t *testing.T) {
	at := func(minute string) string {
		return `"timestamp":"2026-11-01T17:` + minute + `:00.000Z"`
	}
	lines := []string{
		`{"type":"user",` + at("00") + `,"uuid":"u1","message":` +
			`{"role":"user","content":"hello"}}`,
		`{"type":"user",` + at("10") + `,"uuid":"u2","message":` +
			`{"role":"user","content":"<command-name>/clear</command-name>"}}`,
		`{"type":"user",` + at("20") + `,"uuid":"u3","message":` +
			`{"role":"user","content":[{"type":"tool_result",` +
			`"tool_use_id":"t1","content":"ok"}]}}`,
		`{"type":"user","isMeta":true,` + at("30") + `,"uuid":"u4",` +
			`"message":{"role":"user","content":"a skill body"}}`,
		`{"type":"assistant",` + at("40") + `,"uuid":"a1","message":` +
			`{"role":"assistant","content":[{"type":"text","text":"done"}]}}`,
	}
	path := filepath.Join(t.TempDir(), olderID+".jsonl")
	body := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 1, 18, 10, 0, 0, time.UTC)
	if quiet, err := Quiet(path, now); err != nil || quiet != time.Hour {
		t.Errorf("%v, %v", quiet, err)
	}
}

// In a long rollout, Quiet measures from the owner's last typed turn, not from
// a later compaction. A rollout whose first line is several megabytes is still
// recognized from its tail.
func TestQuietOverALongRolloutIsHerTurnAlone(t *testing.T) {
	now := time.Date(2026, 11, 1, 18, 31, 0, 0, time.UTC)
	reply := `{"timestamp":"2026-11-01T17:00:05.000Z","type":"event_msg",` +
		`"payload":{"type":"agent_message","message":"` +
		strings.Repeat("x", 1000) + `"}}` + "\n"
	padding := strings.Repeat(reply, 3000)
	later := `{"timestamp":"2026-11-01T17:45:00.000Z","type":"compacted",` +
		`"payload":{"message":"after her turn"}}` + "\n"
	path := codexHome(t, rolloutLines[0]+"\n"+padding+rolloutLines[7]+
		"\n"+later)
	if quiet, err := Quiet(path, now); err != nil || quiet != time.Hour {
		t.Errorf("a compaction after her: %v, %v", quiet, err)
	}
	wide := `{"timestamp":"2026-11-01T17:00:00.000Z","type":"session_meta",` +
		`"payload":{"id":"` + threadID + `","cwd":"/work/thing","pad":"` +
		strings.Repeat("p", 9<<19) + `"}}` + "\n"
	path = codexHome(t, wide+padding+rolloutLines[7]+"\n")
	if quiet, err := Quiet(path, now); err != nil || quiet != time.Hour {
		t.Errorf("a first line of megabytes: %v, %v", quiet, err)
	}
}

// Quiet reads only the tail of a long transcript. A Codex rollout's tail is
// still read as Codex's, so an owner turn near its end is found. An owner turn
// at the start of a Claude Code transcript, outside the tail, is not.
func TestQuietReadsALongTranscriptsTailAsItsHarnessWroteIt(t *testing.T) {
	now := time.Date(2026, 11, 1, 18, 31, 0, 0, time.UTC)
	reply := `{"timestamp":"2026-11-01T17:00:05.000Z","type":"event_msg",` +
		`"payload":{"type":"agent_message","message":"` +
		strings.Repeat("x", 1000) + `"}}`
	padding := strings.Repeat(reply+"\n", 3000)
	long := rolloutLines[0] + "\n" + padding + rolloutLines[7] + "\n"
	path := codexHome(t, long)
	quiet, err := Quiet(path, now)
	if err != nil || quiet != time.Hour {
		t.Errorf("codex: %v, %v", quiet, err)
	}
	said := `{"type":"assistant","timestamp":"2026-11-01T17:00:05.000Z",` +
		`"uuid":"a","message":{"role":"assistant","content":"` +
		strings.Repeat("y", 1000) + `"}}`
	typed := `{"type":"user","timestamp":"2026-11-01T17:00:00.000Z",` +
		`"uuid":"u","message":{"role":"user","content":"hello"}}`
	claude := filepath.Join(t.TempDir(), olderID+".jsonl")
	body := typed + "\n" + strings.Repeat(said+"\n", 3000)
	if err := os.WriteFile(claude, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	quiet, err = Quiet(claude, now)
	if err != nil || quiet != 9999*time.Minute {
		t.Errorf("claude: %v, %v", quiet, err)
	}
}
