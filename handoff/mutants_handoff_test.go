package handoff

import (
	"fmt"
	"strings"
	"testing"

	"github.com/janearc/keel/windows"
)

// her returns an owner turn at hm.
func her(hm, text string) windows.Turn {
	return windows.NewTurn(hm, "OPERATOR", text)
}

// the returns an agent turn at hm.
func the(hm, text string) windows.Turn {
	return windows.NewTurn(hm, "assistant", text)
}

// section returns the lines of one section of a handoff, up to the blank line.
func section(out, name string) []string {
	var got []string
	in := false
	for _, line := range strings.Split(out, "\n") {
		if line == name {
			in = true
			continue
		}
		if in && line == "" {
			break
		}
		if in {
			got = append(got, line)
		}
	}
	return got
}

// VOCAB lists at most twelve words.
func TestMechanicalVocabIsCapped(t *testing.T) {
	var words []string
	for i := 0; i < 14; i++ {
		words = append(words, fmt.Sprintf("word-%c%c%c", 'a'+i, 'a', 'a'))
	}
	turns := []windows.Turn{her("07:00", strings.Join(words, " "))}
	out := Mechanical(turns, "w1")
	vocab := section(out, "VOCAB")
	if len(vocab) != 1 {
		t.Fatalf("vocab: %q", vocab)
	}
	if words := strings.Count(vocab[0], ", ") + 1; words != 12 {
		t.Errorf("%d words listed: %s", words, vocab[0])
	}
}

// VOCAB lists a single word, and shows a dash when there is none.
func TestMechanicalVocabOneOrNone(t *testing.T) {
	vocab := section(
		Mechanical([]windows.Turn{her("07:00", "a long-lived thing")}, "w1"),
		"VOCAB",
	)
	if len(vocab) != 1 || vocab[0] != "J vocab(long-lived) [w1]" {
		t.Errorf("one word: %q", vocab)
	}
	vocab = section(
		Mechanical([]windows.Turn{her("07:00", "nothing here")}, "w1"),
		"VOCAB",
	)
	if len(vocab) != 1 || vocab[0] != "-" {
		t.Errorf("no words: %q", vocab)
	}
}

// The agent's long lowercase turns do not count as typed at length, and without
// any from the owner the heading is not printed.
func TestMechanicalTypedIsHersOnly(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("and the bus was late ", 40))
	out := Mechanical([]windows.Turn{the("07:00", long)}, "w1")
	if strings.Contains(out, "TYPED") {
		t.Errorf("the agent's turn was kept as hers:\n%s", out)
	}
	out = Mechanical([]windows.Turn{her("07:00", long)}, "w1")
	if !strings.Contains(out, "TYPED AT LENGTH") {
		t.Errorf("her long turn was not kept:\n%s", out)
	}
}

// The last exchange names each speaker.
func TestMechanicalLastNamesTheSpeaker(t *testing.T) {
	out := Mechanical(
		[]windows.Turn{the("07:00", "Hello."), her("07:01", "hi there")},
		"w1",
	)
	last := section(out, "LAST")
	if len(last) != 2 || last[0] != `P ="Hello." [w1 07:00]` ||
		last[1] != `J ="hi there" [w1 07:01]` {
		t.Errorf("last: %q", last)
	}
}

// A register marker counts for REGISTER only in a turn shorter than 160
// characters.
func TestMechanicalRegisterLength(t *testing.T) {
	pad := func(size int) string {
		return "dude " + strings.Repeat("x", size-5)
	}
	turns := []windows.Turn{
		her("07:00", pad(159)),
		her("07:01", pad(160)),
		her("07:02", "a plain sentence"),
		her("07:03", pad(10)),
	}
	register := section(Mechanical(turns, "w1"), "REGISTER")
	var times []string
	for _, line := range register[1:] {
		times = append(times, line[len(line)-6:len(line)-1])
	}
	if strings.Join(times, ",") != "07:00,07:03" {
		t.Errorf("register: %q", register)
	}
}
