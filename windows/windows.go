// Package windows defines the window file format: a transcript split at its
// compaction boundaries, one file per window, with each turn under a header
// like
//
//	### 2026-09-15T17:14:12  the operator
//
// Timestamps are in UTC. Parse reads a window file back, and Layout writes the
// files.
package windows

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/janearc/keel/selectors"
)

// Turn is one turn parsed from a window file.
type Turn struct {
	date   string // 2026-09-15
	hm     string // 17:14, UTC
	who    string // the operator or the assistant
	text   string // whitespace-normalised
	raw    string // as written, trimmed; for ranking
	header string // the header line, used to write a filtered copy
}

// HM returns the turn's time of day in UTC, such as 17:14.
func (turn Turn) HM() string { return turn.hm }

// Who returns the speaker: the operator or the assistant.
func (turn Turn) Who() string { return turn.who }

// Text returns the text with whitespace normalised.
func (turn Turn) Text() string { return turn.text }

// Raw returns the text as written, with the ends trimmed.
func (turn Turn) Raw() string { return turn.raw }

// NewTurn returns a turn with the time, speaker and text, which is what the
// command and the handoff need. Parse fills in the other fields.
func NewTurn(hm, who, text string) Turn {
	return Turn{hm: hm, who: who, text: text}
}

// Block formats one turn as it appears in a window file and in `keel now`: the
// header, a blank line, the body and a newline.
func Block(at time.Time, who, body string) string {
	return fmt.Sprintf(
		"### %s  %s\n\n%s\n",
		at.UTC().Format("2006-01-02T15:04:05"),
		who,
		body,
	)
}

var header = regexp.MustCompile(`^### \d{4}-\d\d-\d\dT`)

// turnBlock matches a block that starts with a turn header.
var turnBlock = regexp.MustCompile(
	`(?s)^### (\d{4}-\d\d-\d\d)T(\d\d:\d\d):\d\d  (OPERATOR|` +
		`assistant)\n\n(.*)`,
)

// Parse splits body before each line that starts with "### <date>T" and reads
// each block as a turn. A block that does not match a turn header, such as the
// window file's opening comment, is dropped. Text is whitespace-normalised.
func Parse(body string) []Turn {
	var out []Turn
	for _, block := range split(body) {
		found := turnBlock.FindStringSubmatch(block)
		if found == nil {
			continue
		}
		out = append(
			out,
			Turn{
				date:   found[1],
				hm:     found[2],
				who:    found[3],
				text:   selectors.Normalise(found[4]),
				raw:    strings.TrimSpace(found[4]),
				header: strings.SplitN(block, "\n", 2)[0],
			},
		)
	}
	return out
}

// split cuts body before every turn header line and drops the newline before
// it. A header on the first line of the file is not a cut point, since there
// is no newline before it.
func split(body string) []string {
	var blocks []string
	start := 0
	for i := 0; i < len(body); i++ {
		if body[i] != '\n' || i+1 >= len(body) {
			continue
		}
		if header.MatchString(body[i+1:]) {
			blocks = append(blocks, body[start:i])
			start = i + 1
		}
	}
	blocks = append(blocks, body[start:])
	return blocks
}

// IsClosed reports whether body is the stub written for a window that holds a
// closed period, which is marked NOT KEPT in the first 400 bytes.
func IsClosed(body string) bool {
	if len(body) > 400 {
		body = body[:400]
	}
	return strings.Contains(body, "NOT KEPT")
}
