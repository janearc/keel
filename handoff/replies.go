package handoff

import (
	"fmt"

	"github.com/janearc/keel/selectors"
	"github.com/janearc/keel/windows"
)

// antecedent is how much of the preceding turn is kept with a short reply.
const antecedent = 200

// Replies returns the owner's short turns, each paired with the end of the
// assistant turn before it, so that a bare "yes" shows what it agreed to. It
// is an experiment and not yet a section of the handoff. A line looks like
//
//	J ="yes, do that" to P ="...shall I delete it?" [w23 18:04]
func Replies(turns []windows.Turn, label string) []string {
	var out []string
	last := -1 // index of the most recent assistant turn
	for i, turn := range turns {
		if turn.Who() != "OPERATOR" {
			last = i
			continue
		}
		if !selectors.IsShort(turn.Text()) {
			continue
		}
		src := fmt.Sprintf("[%s %s]", label, turn.HM())
		if last < 0 {
			out = append(
				out,
				fmt.Sprintf(
					"J %s %s",
					selectors.Quote(turn.Text()),
					src,
				),
			)
			continue
		}
		tail := selectors.Tail(turns[last].Text(), antecedent)
		out = append(
			out,
			fmt.Sprintf(
				"J %s to P %s %s",
				selectors.Quote(turn.Text()),
				selectors.Quote(tail),
				src,
			),
		)
	}
	return out
}

// RegisterSamples returns the owner's turns of 80 to 160 characters, which are
// conversational and show tone more than facts. It is part of the same
// experiment.
func RegisterSamples(turns []windows.Turn, label string) []string {
	var out []string
	for _, turn := range turns {
		if turn.Who() == "OPERATOR" &&
			selectors.IsRegister(turn.Text()) {
			out = append(
				out,
				fmt.Sprintf(
					"J %s [%s %s]",
					selectors.Quote(turn.Text()),
					label,
					turn.HM(),
				),
			)
		}
	}
	return out
}
