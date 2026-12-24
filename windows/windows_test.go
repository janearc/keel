package windows

import "testing"

const window = `<!-- window 3: everything said between compaction 2 and 3 (a -- b).
     Compare against summaries/03-*.md, which is what survived. -->

### 2026-10-08T07:03:00  OPERATOR

fix the parser,   then run
the tests?

### 2026-10-08T07:03:30  assistant

Looking.
### 2026-10-08T07:04:00  OPERATOR

a line that mentions ### 2026-10-08T00:00:00 inline, not at a line start

### not-a-header

### 2026-10-08T07:05:00  assistant

Two files.

`

func TestParse(t *testing.T) {
	got := Parse(window)
	want := []Turn{
		{
			date: "2026-10-08",
			hm:   "07:03",
			who:  "OPERATOR",
			text: "fix the parser, then run the tests?",
		},
		{
			date: "2026-10-08",
			hm:   "07:03",
			who:  "assistant",
			text: "Looking.",
		},
		{
			date: "2026-10-08",
			hm:   "07:04",
			who:  "OPERATOR",
			text: "a line that mentions ### 2026-10-08T00:00:00 inline, not at a line start ### not-a-header",
		},
		{
			date: "2026-10-08",
			hm:   "07:05",
			who:  "assistant",
			text: "Two files.",
		},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d turns, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		gotTurn, wantTurn := got[i], want[i]
		if gotTurn.date != wantTurn.date || gotTurn.hm != wantTurn.hm || gotTurn.who != wantTurn.who ||
			gotTurn.text != wantTurn.text {
			t.Errorf("turn %d: got %+v want %+v", i, gotTurn, wantTurn)
		}
	}
	// Raw keeps the line breaks that Text removes.
	if got[0].raw != "fix the parser,   then run\nthe tests?" {
		t.Errorf("raw: %q", got[0].raw)
	}
}

func TestParseFirstLineIsNotACut(t *testing.T) {
	// A window whose first line is a header still parses: the whole body
	// is one block, matched from its start.
	got := Parse("### 2026-10-08T07:03:00  OPERATOR\n\nhello\n")
	if len(got) != 1 || got[0].text != "hello" {
		t.Errorf("got %+v", got)
	}
}

func TestIsClosed(t *testing.T) {
	if !IsClosed(
		"<!-- window 18 (x -- y): NOT KEPT. it contains a closed period. -->\n",
	) {
		t.Error("stub should read as closed")
	}
	if IsClosed(window) {
		t.Error("a real window is not closed")
	}
}
