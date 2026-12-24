package handoff

import (
	"strings"
	"testing"

	"github.com/janearc/keel/windows"
)

func TestReplies(t *testing.T) {
	long := strings.Repeat(
		"the preamble goes on ",
		12,
	) + "so: did you water the pole beans?"
	turns := []windows.Turn{
		windows.NewTurn("18:00", "OPERATOR", "hi"), // no antecedent yet
		windows.NewTurn("18:01", "assistant", "Setting up."),
		windows.NewTurn("18:02", "assistant", long),
		windows.NewTurn("18:04", "OPERATOR", "yes, the parser, run it."),
		windows.NewTurn("18:05", "OPERATOR",
			strings.Repeat("a long typed turn ", 10)), // not short
		windows.NewTurn("18:06", "assistant", "Noted. Shall I go on?"),
		windows.NewTurn("18:07", "OPERATOR", "ok sgtm"),
	}
	got := Replies(turns, "w23")
	if len(got) != 3 {
		t.Fatalf("got %d lines:\n%s", len(got), strings.Join(got, "\n"))
	}
	if got[0] != `J ="hi" [w23 18:00]` {
		t.Errorf("no antecedent: %s", got[0])
	}
	// The antecedent is the end of the last assistant turn, 200 characters,
	// cut at a word with "..." in front, ending in the question.
	if !strings.HasPrefix(got[1], `J ="yes, the parser, run it." to P ="...`) ||
		!strings.HasSuffix(
			got[1],
			`did you water the pole beans?" [w23 18:04]`,
		) ||
		strings.Contains(got[1], "Setting up") {
		t.Errorf("antecedent: %s", got[1])
	}
	if got[2] != `J ="ok sgtm" to P ="Noted. Shall I go on?" [w23 18:07]` {
		t.Errorf("short antecedent kept whole: %s", got[2])
	}
}

func TestRegisterSamples(t *testing.T) {
	mid := strings.Repeat("x", 100)
	turns := []windows.Turn{
		windows.NewTurn("18:00", "OPERATOR", "short"),
		windows.NewTurn("18:01", "OPERATOR", mid),
		windows.NewTurn("18:02", "assistant", mid),
		windows.NewTurn("18:03", "OPERATOR", strings.Repeat("y", 300)),
	}
	got := RegisterSamples(turns, "w23")
	if len(got) != 1 || got[0] != `J ="`+mid+`" [w23 18:01]` {
		t.Errorf("got %v", got)
	}
}
