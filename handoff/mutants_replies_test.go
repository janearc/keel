package handoff

import (
	"strings"
	"testing"

	"github.com/janearc/keel/windows"
)

// A short reply right after the window's first turn still gets that assistant
// turn, even at index zero.
func TestRepliesAntecedentAtIndexZero(t *testing.T) {
	turns := []windows.Turn{
		windows.NewTurn("18:00", "assistant", "Shall I go on?"),
		windows.NewTurn("18:01", "OPERATOR", "yes"),
	}
	got := Replies(turns, "w1")
	want := `J ="yes" to P ="Shall I go on?" [w1 18:01]`
	if len(got) != 1 || got[0] != want {
		t.Errorf("got %q", got)
	}
}

// The antecedent is the last 200 characters, cut at a word. A space just
// before them is not part of the cut.
func TestRepliesAntecedentLength(t *testing.T) {
	text := strings.Repeat("z", 300) + " ab " + strings.Repeat("w", 197)
	turns := []windows.Turn{
		windows.NewTurn("18:00", "assistant", text),
		windows.NewTurn("18:01", "OPERATOR", "ok"),
	}
	got := Replies(turns, "w1")
	want := `J ="ok" to P ="...` + strings.Repeat("w", 197) +
		`" [w1 18:01]`
	if len(got) != 1 || got[0] != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
