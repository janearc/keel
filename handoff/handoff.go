// Package handoff defines the handoff format and builds a handoff from a
// window using fixed rules, with no model involved. It has the seven sections
// in sectionNames, preceded by a typed-at-length block if there are long typed
// turns.
//
// It is a port of an earlier Python writer, matched byte for byte so that the
// two outputs can be compared. Known problems (see the readme) are to be fixed
// separately, after parity.
package handoff

import (
	"fmt"
	"sort"
	"strings"

	"github.com/janearc/keel/selectors"
	"github.com/janearc/keel/windows"
)

// sectionNames lists the sections every handoff has, in order.
var sectionNames = []string{
	"REGISTER",
	"COMMIT",
	"CORRECT",
	"PRAISE",
	"VOCAB",
	"THREAD",
	"LAST",
}

// A turn kept whole under typed-at-length is quoted elsewhere by its start.
const (
	headLen   = 120
	wholeNote = "(whole under TYPED AT LENGTH)"
)

// Line limits per section, taken from the Python writer. The stats line counts
// toward the register's limit.
const (
	capRegister = 14
	capCommit   = 12
	capCorrect  = 16
	capVocab    = 12
)

// Mechanical writes the handoff for one window using fixed rules. It quotes
// the owner's turns verbatim, sorted by rule, keeps the agent's turns that
// commit to something, and includes the last exchange in full.
//
// Long typed turns come first and are never cut, since they are the scarcest
// material. The thread section is left for the agent, since rules cannot tell
// what is still open.
func Mechanical(turns []windows.Turn, label string) string {
	picked := &sections{
		wholeAbove: map[int]bool{}, hours: map[string]bool{},
	}
	picked.typedAtLength(turns, label)
	picked.gather(turns, label)
	return picked.render(turns, label)
}

// sections holds the lines selected from a window, by section, before they are
// rendered.
type sections struct {
	typed, reg, com, cor, pra, voc []string
	// wholeAbove marks, by index, the turns kept whole in the
	// typed-at-length block. Other sections quote only their start and
	// refer to that block, so that a long paste appears in the handoff
	// once. Without this, long pastes made up most of a large now.md.
	wholeAbove map[int]bool
	hours      map[string]bool
	hers       int
}

// typedAtLength selects the owner's turns to keep whole under typed-at-length.
func (picked *sections) typedAtLength(turns []windows.Turn, label string) {
	for i, turn := range turns {
		if turn.Who() != "OPERATOR" {
			continue
		}
		// TypedAtLength rejects text with capitals. Turns where the
		// owner quotes the agent have capitals and are long, so also
		// keep any turn of 1500 characters or more.
		if selectors.TypedAtLength(turn.Text()) ||
			selectors.Len(turn.Text()) >= 1500 {
			picked.wholeAbove[i] = true
			picked.typed = append(picked.typed, fmt.Sprintf(
				"J TYPED(%db) %s [%s %s]",
				selectors.Len(turn.Text()),
				selectors.Quote(turn.Text()), label, turn.HM()))
		}
	}
}

// gather selects the register, commit, correct, praise and vocab lines, and
// counts the owner's turns and the hours they fall in.
func (picked *sections) gather(turns []windows.Turn, label string) {
	for i, turn := range turns {
		src := fmt.Sprintf("[%s %s]", label, turn.HM())
		if turn.Who() != "OPERATOR" {
			if selectors.Commit().MatchString(turn.Text()) {
				picked.com = append(
					picked.com,
					"P "+selectors.Quote(turn.Text())+
						" "+src,
				)
			}
			continue
		}
		picked.hers++
		picked.hours[turn.HM()[:2]] = true
		quoted := selectors.Quote(turn.Text())
		if picked.wholeAbove[i] {
			head := selectors.Truncate(turn.Text(), headLen)
			quoted = selectors.Quote(head+"...") + " " + wholeNote
		}
		switch {
		case selectors.Praise().MatchString(turn.Text()):
			picked.pra = append(picked.pra,
				"J→P praise "+quoted+" "+src)
		case selectors.Correct().MatchString(turn.Text()):
			picked.cor = append(picked.cor,
				"J→P correct "+quoted+" "+src)
		case selectors.Mark().MatchString(turn.Text()) &&
			selectors.Len(turn.Text()) < 160:
			picked.reg = append(picked.reg,
				"J "+selectors.Quote(turn.Text())+" "+src)
		}
		picked.voc = append(picked.voc,
			selectors.Vocab(turn.Text(), seenVocab(picked.voc))...)
	}
}

// seenVocab returns the words already in vocab, so that they are not added
// again.
func seenVocab(voc []string) map[string]bool {
	seen := map[string]bool{}
	for _, word := range voc {
		seen[word] = true
	}
	return seen
}

// statsLine is the first register line: the owner's turn count and hours.
func (picked *sections) statsLine(label string) string {
	var hours []string
	for hour := range picked.hours {
		hours = append(hours, hour)
	}
	sort.Strings(hours)
	return fmt.Sprintf("J turns(%d) hours(%s) [%s]", picked.hers,
		strings.Join(hours, ","), label)
}

// render formats the handoff: every section in order, ending with the last
// exchange.
func (picked *sections) render(turns []windows.Turn, label string) string {
	lines := []string{"# handoff " + label +
		" (mechanical; the agent refines THREAD and REGISTER by hand)"}
	if len(picked.typed) > 0 {
		lines = append(lines, "",
			"TYPED AT LENGTH (hand-written, kept whole, never "+
				"clipped)")
		lines = append(lines, picked.typed...)
	}
	reg := append([]string{picked.statsLine(label)}, picked.reg...)
	lines = append(lines, "", "REGISTER")
	lines = append(lines, orDash(head(reg, capRegister))...)
	lines = append(lines, "", "COMMIT")
	lines = append(lines, orDash(head(picked.com, capCommit))...)
	lines = append(lines, "", "CORRECT")
	lines = append(lines, orDash(head(picked.cor, capCorrect))...)
	lines = append(lines, "", "PRAISE")
	lines = append(lines, orDash(picked.pra)...)
	lines = append(lines, "", "VOCAB", picked.vocabLine(label))
	lines = append(lines, "", "THREAD",
		"- (the agent writes this section by hand)")
	lines = append(lines, "", "LAST")
	lines = append(lines, picked.lastLines(turns, label)...)
	return strings.Join(lines, "\n") + "\n"
}

// vocabLine returns the vocab line, or "-" if there are no words.
func (picked *sections) vocabLine(label string) string {
	if len(picked.voc) == 0 {
		return "-"
	}
	return fmt.Sprintf("J vocab(%s) [%s]",
		strings.Join(head(picked.voc, capVocab), ", "), label)
}

// lastLines returns the last exchange, the final two turns, in full. A turn
// already kept whole under typed-at-length is quoted by its start with a note,
// so that a long paste appears only once.
func (picked *sections) lastLines(turns []windows.Turn, label string) []string {
	first := 0
	if len(turns) >= 2 {
		first = len(turns) - 2
	}
	var lines []string
	for i := first; i < len(turns); i++ {
		turn := turns[i]
		who := "P"
		if turn.Who() == "OPERATOR" {
			who = "J"
		}
		quoted := selectors.Quote(turn.Text())
		if picked.wholeAbove[i] {
			head := selectors.Truncate(turn.Text(), headLen)
			quoted = selectors.Quote(head+"...") + " " + wholeNote
		}
		lines = append(lines, fmt.Sprintf("%s %s [%s %s]", who, quoted,
			label, turn.HM()))
	}
	return lines
}

// head returns at most the first count lines.
func head(lines []string, count int) []string {
	if len(lines) > count {
		return lines[:count]
	}
	return lines
}

// orDash returns lines, or a single "-" if there are none.
func orDash(lines []string) []string {
	if len(lines) == 0 {
		return []string{"-"}
	}
	return lines
}
