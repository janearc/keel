package digest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/janearc/vulture"
	vulturev1 "github.com/janearc/vulture/api/vulture/v1"
)

// The Codex fixtures are written by hand from Codex's documented record
// shapes. None was recorded from a real session.
const thread = "0194f3a2-7b3d-7c5e-8f6a-0b1c2d3e4f5a"

// rollout is a Codex session: an owner turn, a shell call with a list of
// words, an exec_command, a patch, the reply, a compaction and another owner
// turn.
var rollout = []string{
	`{"timestamp":"2026-11-01T17:00:00.000Z","type":"session_meta",` +
		`"payload":{"id":"` + thread + `","cwd":"/work"}}`,
	`{"timestamp":"2026-11-01T17:01:00.000Z","type":"event_msg",` +
		`"payload":{"type":"user_message","message":"fix the notes"}}`,
	`{"timestamp":"2026-11-01T17:02:00.000Z","type":"response_item",` +
		`"payload":{"type":"function_call","name":"shell","arguments":` +
		`"{\"command\":[\"bash\",\"-lc\",\"rm -rf /tmp/x\"]}",` +
		`"call_id":"c1"}}`,
	`{"timestamp":"2026-11-01T17:03:00.000Z","type":"response_item",` +
		`"payload":{"type":"function_call","name":"exec_command",` +
		`"arguments":"{\"cmd\":\"git push\"}","call_id":"c2"}}`,
	`{"timestamp":"2026-11-01T17:04:00.000Z","type":"response_item",` +
		`"payload":{"type":"custom_tool_call","name":"apply_patch",` +
		`"input":"*** Begin Patch\n*** Update File: /work/notes.go\n@@\n` +
		`*** Add File: /work/new.go\n*** Delete File: /work/old.go\n` +
		`*** End Patch","call_id":"c3"}}`,
	`{"timestamp":"2026-11-01T17:04:30.000Z","type":"response_item",` +
		`"payload":{"type":"local_shell_call","call_id":"c4","action":` +
		`{"type":"exec","command":["mv","a","b"]}}}`,
	`{"timestamp":"2026-11-01T17:05:00.000Z","type":"event_msg",` +
		`"payload":{"type":"agent_message","message":"done"}}`,
	`{"timestamp":"2026-11-01T17:30:00.000Z","type":"compacted",` +
		`"payload":{"message":"the summary"}}`,
	`{"timestamp":"2026-11-01T17:31:00.000Z","type":"event_msg",` +
		`"payload":{"type":"user_message","message":"go on"}}`,
}

// rolloutFile writes the rollout to a file named as Codex names one.
func rolloutFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rollout-2026-11-01T10-00-00-"+
		thread+".jsonl")
	body := strings.Join(rollout, "\n") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A Codex rollout is cut at its compaction into two windows: the owner's turn
// and the reply, then the owner's next turn. The summary is in neither. Each
// turn has an eight-character id derived from its time and text, so it is the
// same on every cut and every build.
func TestACodexRolloutIsCutAtItsCompaction(t *testing.T) {
	path := rolloutFile(t)
	now := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	dir := filepath.Join(t.TempDir(), "windows")
	rows, err := CutAll(path, dir, names, now)
	if err != nil || len(rows) != 2 || rows[0].Turns != 2 ||
		rows[1].Turns != 1 {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	first, err := os.ReadFile(filepath.Join(dir, rows[0].File))
	if err != nil {
		t.Fatal(err)
	}
	ids := regexp.MustCompile(`## (\w+)  [^\n]*\{#([0-9a-f]{8})\}`).
		FindAllStringSubmatch(string(first), -1)
	// The ids must stay fixed. Each is the start of the SHA-1 of the time
	// as Go writes it in UTC, a NUL byte and the text, and can be checked
	// with shasum.
	if len(ids) != 2 || ids[0][1] != names.Asker() ||
		ids[1][1] != names.Voice() || ids[0][2] != "1f8ddb8d" ||
		ids[1][2] != "3fe4c01a" || strings.Contains(string(first),
		"the summary") {
		t.Errorf("window 0:\n%s", first)
	}
	again := filepath.Join(t.TempDir(), "windows")
	if _, err := CutAll(path, again, names, now); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(filepath.Join(again, rows[0].File))
	if err != nil || string(second) != string(first) {
		t.Errorf("a second cut differs: %v", err)
	}
}

// A Codex rollout's seam is its compaction, with its time and summary. Codex
// records no trigger and no token counts.
func TestACodexSeamIsItsCompaction(t *testing.T) {
	seams, err := Seams(rolloutFile(t))
	if err != nil || len(seams) != 1 {
		t.Fatalf("%+v, %v", seams, err)
	}
	seam := seams[0]
	if seam.At != "2026-11-01T17:30:00.000Z" || seam.Trigger != "" ||
		seam.Summary != "the summary" || seam.HerLine != "" {
		t.Errorf("%+v", seam)
	}
}

// The disk actions of a Codex session: a risky command given as a list of
// words, as cmd, or as a local_shell action, and each file a patch adds,
// updates or deletes.
func TestACodexSessionsActionsAreItsShellAndPatches(t *testing.T) {
	acts, err := sessionActions(rolloutFile(t))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, entry := range acts {
		got = append(got, entry.what)
	}
	want := []string{"bash: bash -lc rm -rf /tmp/x", "bash: git push",
		"patch update /work/notes.go", "patch add /work/new.go",
		"patch delete /work/old.go", "bash: mv a b"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("actions:\n%s", strings.Join(got, "\n"))
	}
	out := filepath.Join(t.TempDir(), "outline.md")
	hers, did, err := Outline(rolloutFile(t), out, names, 60,
		time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC))
	if err != nil || hers != 2 || did != 6 {
		t.Errorf("outline: %d of hers, %d done, %v", hers, did, err)
	}
}

// vulture does not read a line longer than its limit of 16 MiB, so every cut
// reports how many there were. A window counts its own, and a window made only
// of such lines is still written. The outline and a span count them across the
// whole transcript.
func TestLinesOverTheCapAreCountedNotLost(t *testing.T) {
	huge := mxUser(2, strings.Repeat("x", 16<<20+10))
	path := mxFile(t, mxUser(1, "before"), huge, mxUser(3, "after"),
		mxBoundary(4), huge, mxBoundary(5), mxUser(6, "last"))
	dir := filepath.Join(t.TempDir(), "windows")
	rows, err := CutAll(path, dir, names, when)
	if err != nil || len(rows) != 3 || rows[0].Unread != 1 ||
		rows[1].Unread != 1 || rows[1].Turns != 0 ||
		rows[1].File != "w01-unread.md" || rows[2].Unread != 0 {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	for file, note := range map[string]string{
		rows[0].File: "one line here ran over vulture's line cap",
		rows[1].File: "no line of it could be read",
	} {
		body, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || !strings.Contains(string(body), note) {
			t.Errorf("%s lacks %q: %v", file, note, err)
		}
	}
	out := filepath.Join(t.TempDir(), "outline.md")
	if _, _, err := Outline(path, out, names, 60, when); err != nil {
		t.Fatal(err)
	}
	span := filepath.Join(t.TempDir(), "span.md")
	if _, err := Cut(path, span, time.Time{}, when, names, when); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{out, span} {
		body, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(body),
			"\n2 lines of the transcript") {
			t.Errorf("%s does not count them: %v", file, err)
		}
	}
}

// A command is a string, a list of words, or Codex's cmd field. List items
// that are not strings are dropped.
func TestACommandIsAStringItsWordsOrCmd(t *testing.T) {
	for _, each := range []struct {
		input callInput
		want  string
	}{
		{callInput{Command: "ls"}, "ls"},
		{callInput{Command: []any{"rm", 7, "x"}}, "rm x"},
		{callInput{Cmd: "git push"}, "git push"},
		{callInput{}, ""},
	} {
		if got := commandOf(each.input); got != each.want {
			t.Errorf("%+v: %q, want %q", each.input, got, each.want)
		}
	}
}

// A turn that is from neither side is skipped. An unset time is written as an
// empty string, and a line with no record has no time.
func TestWhatHasNoSideOrTimeSaysSo(t *testing.T) {
	walker := &reader{names: names}
	other := &vulturev1.Turn{}
	other.SetTexts([]string{"words"})
	if said, ok := walker.spoken(other, nil, 0); ok {
		t.Errorf("a turn of no side: %+v", said)
	}
	if got := written(time.Time{}); got != "" {
		t.Errorf("no time: %q", got)
	}
	if got := timeOf(vulture.Seen{}); !got.IsZero() {
		t.Errorf("a line with no time: %v", got)
	}
	if got := zoneOr("Nowhere/At_All"); got != time.UTC {
		t.Errorf("a zone that is not there: %v", got)
	}
}
