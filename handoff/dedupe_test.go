package handoff

import (
	"strings"
	"testing"

	"github.com/janearc/keel/windows"
)

// A long owner turn that is also praise is kept whole under TYPED AT LENGTH,
// and PRAISE quotes only its start, with a note saying where the whole is.
func TestTypedTurnIsNotQuotedTwice(t *testing.T) {
	long := "thank you, the parser runs. " + strings.Repeat("and the next row ", 120)
	turns := []windows.Turn{
		windows.NewTurn("10:00", "OPERATOR", long),
		windows.NewTurn("10:01", "assistant", "I will commit to that."),
		windows.NewTurn("10:02", "OPERATOR", "thanks, that is right"),
	}
	got := Mechanical(turns, "now")
	// Quoting normalises whitespace, so the whole turn has no trailing
	// space.
	if copies := strings.Count(got, strings.TrimSpace(long)); copies != 1 {
		t.Errorf("the long turn appears %d times, want once:\n%s", copies, got)
	}
	head := `J→P praise ="` + long[:120] + `..." (whole under TYPED AT LENGTH) [now 10:00]`
	if !strings.Contains(got, head) {
		t.Errorf("praise quotes the head and says where the whole is:\n%s", got)
	}
	if !strings.Contains(got, `J→P praise ="thanks, that is right" [now 10:02]`) {
		t.Errorf("a short praise is quoted whole as before:\n%s", got)
	}
}

// A long turn that is also in the last exchange is kept whole once, under
// TYPED AT LENGTH, and LAST quotes only its start.
func TestLongLastTurnIsWholeOnce(t *testing.T) {
	long := "and the next row, " + strings.Repeat("on and on ", 180)
	turns := []windows.Turn{
		windows.NewTurn("10:00", "assistant", "I will commit to that."),
		windows.NewTurn("10:01", "OPERATOR", long),
	}
	got := Mechanical(turns, "now")
	if count := strings.Count(got, strings.TrimSpace(long)); count != 1 {
		t.Errorf("the long last turn appears %d times, want once", count)
	}
	last := got[strings.Index(got, "\nLAST\n"):]
	if !strings.Contains(last, "(whole under TYPED AT LENGTH) [now 10:01]") ||
		!strings.Contains(last, `P ="I will commit to that." [now 10:00]`) {
		t.Errorf("last quotes the long turn by its head, the short whole:\n%s",
			last)
	}
}

// In a window with one turn, that turn is the last exchange.
func TestLastOfOneTurn(t *testing.T) {
	got := Mechanical([]windows.Turn{
		windows.NewTurn("10:00", "OPERATOR", "just this"),
	}, "now")
	last := got[strings.Index(got, "\nLAST\n"):]
	if !strings.Contains(last, `J ="just this" [now 10:00]`) {
		t.Errorf("one turn, last:\n%s", last)
	}
}
