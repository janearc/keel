package digest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeID returns a uuid-shaped id made of one letter, so that its first eight
// characters are easy to read in a test.
func fakeID(letter byte) string {
	return strings.Repeat(string(letter), 8) + "-0000-0000-0000-000000000000"
}

// transcriptLines has one record of every shape the reader handles.
var transcriptLines = []string{
	`{"type":"user","timestamp":"2026-10-09T20:26:00.000Z","uuid":"` +
		fakeID('a') + `","message":{"role":"user","content":"add a block please"}}`,
	`{"type":"assistant","timestamp":"2026-10-09T20:27:00.000Z","uuid":"` +
		fakeID('b') + `","message":{"role":"assistant","content":[{"type":"text",` +
		`"text":"adding it"},{"type":"tool_use","id":"t1","name":"Write",` +
		`"input":{"file_path":"/x/note.md","content":"x"}}]}}`,
	`{"type":"user","timestamp":"2026-10-09T20:27:30.000Z","uuid":"` +
		fakeID('c') + `","message":{"role":"user","content":[{"type":"tool_result",` +
		`"tool_use_id":"t1","content":"ok"}]}}`,
	`{"type":"queue-operation","operation":"enqueue","timestamp":` +
		`"2026-10-09T20:28:00.000Z","content":"wait, not that one"}`,
	`{"type":"queue-operation","operation":"remove","reason":` +
		`"absorbed_mid_turn","timestamp":"2026-10-09T20:29:00.000Z",` +
		`"content":"wait, not that one"}`,
	`{"type":"user","timestamp":"2026-10-09T20:30:00.000Z","uuid":"` +
		fakeID('d') + `","isMeta":true,"message":{"role":"user","content":` +
		`"a skill body"}}`,
	`{"type":"user","timestamp":"2026-10-09T20:31:00.000Z","uuid":"` +
		fakeID('e') + `","message":{"role":"user","content":` +
		`"<system-reminder>noise</system-reminder>"}}`,
	`{"type":"user","timestamp":"2026-10-09T20:32:00.000Z","uuid":"` +
		fakeID('f') + `","message":{"role":"user","content":[{"type":"text",` +
		`"text":"Another Claude session sent a message:\n` +
		`<cross-session-message from=\"x\">hi</cross-session-message>"}]}}`,
	`{"type":"user","timestamp":"2026-10-09T20:33:00.000Z","uuid":"` +
		fakeID('9') + `","message":{"role":"user","content":[{"type":"text",` +
		`"text":"look at this"},{"type":"image","source":{"type":"base64",` +
		`"media_type":"image/png","data":"QQ=="}}]}}`,
	`{"type":"user","timestamp":"2026-10-09T20:34:00.000Z","uuid":"` +
		fakeID('8') + `","message":{"role":"user","content":` +
		`"<command-name>/compact</command-name>\n<command-message>compact` +
		`</command-message>\n<command-args>keep the work</command-args>"}}`,
	`{"type":"system","subtype":"compact_boundary","timestamp":` +
		`"2026-10-09T20:35:00.000Z","uuid":"` + fakeID('7') + `","compactMetadata":` +
		`{"trigger":"manual","preTokens":100000,"postTokens":5000}}`,
	`{"type":"user","timestamp":"2026-10-09T20:35:30.000Z","uuid":"` +
		fakeID('6') + `","message":{"role":"user","content":"This session is ` +
		`being continued from a previous conversation. Summary: x"}}`,
	`{"type":"assistant","timestamp":"2026-10-09T20:36:00.000Z","uuid":"` +
		fakeID('5') + `","message":{"role":"assistant","content":[{"type":"text",` +
		`"text":"back"},{"type":"tool_use","id":"t2","name":"Bash",` +
		`"input":{"command":"rm -rf /tmp/x && ls"}}]}}`,
	`{"type":"user","timestamp":"2026-10-09T20:37:00.000Z","uuid":"` +
		fakeID('4') + `","message":{"role":"user","content":"thanks"}}`,
}

// transcript writes a file with every record shape the reader handles.
func transcript(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	text := strings.Join(transcriptLines, "\n") + "\n"
	os.WriteFile(path, []byte(text), 0o600)
	return path
}

var names = NewNames("marigold", "owner")

var when = time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC)

func TestReader(t *testing.T) {
	var turns []turn
	walker := &reader{names: names}
	if err := walker.each(transcript(t), func(x turn) bool {
		turns = append(turns, x)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(turns) != 7 {
		t.Fatalf("turns: %d\n%+v", len(turns), turns)
	}
	want := []struct{ who, text, id string }{
		{"owner", "add a block please", "aaaaaaaa"},
		{"marigold", "adding it", "bbbbbbbb"},
		{"owner", "wait, not that one", ""},
		{"relay", "Another Claude session sent a message:", ""},
		{"owner", "look at this\n[1 image]", "99999999"},
		{"marigold", "back", "55555555"},
		{"owner", "thanks", "44444444"},
	}
	for i, wanted := range want {
		got := turns[i]
		if got.who != wanted.who || !strings.HasPrefix(got.text, wanted.text) ||
			(wanted.id != "" && got.id != wanted.id) {
			t.Errorf("turn %d: %+v, want %+v", i, got, wanted)
		}
	}
	// The id must stay fixed: the first eight characters of the SHA-1 of
	// the remove record's timestamp as written, a NUL byte and the text.
	// It can be checked with shasum.
	queued := turns[2]
	if queued.note != "sent 13:28 while marigold was working" ||
		queued.id != "2511ecff" {
		t.Errorf("queued turn: %+v", queued)
	}
	if line := heading(queued); !strings.HasPrefix(
		line,
		"## owner  10-09 13:29  "+
			"(sent 13:28 while marigold was working)  {#",
	) {
		t.Errorf("heading: %q", line)
	}
}

func TestCutAllIndexWeigh(t *testing.T) {
	path := transcript(t)
	dir := filepath.Join(t.TempDir(), "windows")
	rows, err := CutAll(path, dir, names, when)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Turns != 5 || rows[0].HersWords != 13 ||
		rows[0].VoiceWords != 2 || rows[1].Turns != 2 ||
		rows[0].File != "w00-2026-10-09.md" || rows[0].Tokens != 20 {
		t.Errorf("rows: %+v", rows)
	}
	first, _ := os.ReadFile(filepath.Join(dir, rows[0].File))
	for _, want := range []string{
		"# window 0, 2026-10-09 13:26 to 2026-10-09 13:33, local time",
		"cut 2026-10-12 by keel digest from s.jsonl.", "no word is altered.",
		"## owner  10-09 13:26  {#aaaaaaaa}\n\nadd a block please\n",
		"## relay  10-09 13:32  {#ffffffff}",
		"## owner  10-09 13:33  {#99999999}\n\nlook at this\n[1 image]\n",
	} {
		if !strings.Contains(string(first), want) {
			t.Errorf("window 0 lacks %q:\n%s", want, first)
		}
	}
	var back []Window
	raw, _ := os.ReadFile(filepath.Join(dir, "windows.json"))
	if json.Unmarshal(raw, &back) != nil || len(back) != 2 {
		t.Errorf("windows.json: %s", raw)
	}
	if err := Index(dir, when); err != nil {
		t.Fatal(err)
	}
	index, _ := os.ReadFile(filepath.Join(dir, "index.md"))
	if !strings.Contains(string(index), "| 0 | 2026-10-09 13:26 | ") ||
		!strings.Contains(string(index), "2 windows, about 23 tokens") {
		t.Errorf("index:\n%s", index)
	}
	stats, err := Weigh(filepath.Join(dir, rows[0].File), names)
	if err != nil || stats.hers != 13 || stats.voice != 2 || stats.tokens == 0 {
		t.Errorf("weigh: %+v %v", stats, err)
	}
}

func TestCut(t *testing.T) {
	path := transcript(t)
	out := filepath.Join(t.TempDir(), "cuts", "one.md")
	from := time.Date(2026, 10, 9, 20, 26, 0, 0, time.UTC)
	to := time.Date(2026, 10, 9, 20, 30, 0, 0, time.UTC)
	count, err := Cut(path, out, from, to, names, when)
	if err != nil || count != 3 {
		t.Fatalf("cut: %d %v", count, err)
	}
	text, _ := os.ReadFile(out)
	if !strings.HasPrefix(string(text), "# marigold, 2026-10-09 13:26 to "+
		"2026-10-09 13:29, local time") ||
		!strings.Contains(
			string(text),
			"the assistant here is marigold",
		) ||
		strings.Contains(string(text), "look at this") {
		t.Errorf("cut:\n%s", text)
	}
}

func TestOutlineAndSeams(t *testing.T) {
	path := transcript(t)
	out := filepath.Join(t.TempDir(), "outline.md")
	hers, acts, err := Outline(path, out, names, 12, when)
	if err != nil || hers != 4 || acts != 2 {
		t.Fatalf("outline: %d %d %v", hers, acts, err)
	}
	text, _ := os.ReadFile(out)
	for _, want := range []string{"# marigold, an outline",
		"4 turns of the asker's, 2 of the assistant's",
		"- **10-09 13:26** add a block [...]",
		"- **10-09 13:29** (sent 13:28 while marigold was working) wait, not th",
		"- 10-09 13:27  write /x/note.md", "- 10-09 13:36  bash: rm -rf /tmp/x"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("outline lacks %q:\n%s", want, text)
		}
	}
	seams, err := Seams(path)
	if err != nil || len(seams) != 1 {
		t.Fatalf("seams: %+v %v", seams, err)
	}
	seam := seams[0]
	if seam.Trigger != "manual" || seam.PreTokens != 100000 ||
		seam.HerLine != "keep the work" || seam.HerLineAt != "2026-10-09 13:34" ||
		!strings.HasPrefix(
			seam.Summary,
			"This session is being continued",
		) ||
		seam.AtLocal != "2026-10-09 13:35" {
		t.Errorf("seam: %+v", seam)
	}
	seamsOut := filepath.Join(t.TempDir(), "seams.json")
	if err := WriteSeams(seams, seamsOut); err != nil {
		t.Fatal(err)
	}
}

func TestCommas(t *testing.T) {
	for count, want := range map[int]string{0: "0", 999: "999", 1000: "1,000",
		1234567: "1,234,567"} {
		if got := commas(count); got != want {
			t.Errorf("%d: %q", count, got)
		}
	}
}
