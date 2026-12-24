// Package ledger reads the intervention ledger: one file per cut, rewind,
// edit, compaction with a cut, or fork, written by the agent or the owner. It
// lets a later session find an explanation at every seam.
//
// This package reads entries and decides which breaks they cover. The agent
// defines the format (see data/ledger/readme).
package ledger

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Entry is one intervention.
type Entry struct {
	path     string
	at       time.Time // when it took effect, in the session's time
	kind     string    // rewind | cut | edit | compaction | fork
	by       string    // who did it
	session  string    // full uuid of the session it was done to
	from, to time.Time // the span it removed or discarded
	tool     string
	recorded time.Time
	recorder string
	what     string // the "## what" section, a factual record
	why      string // the "## why" section; only the owner writes one
}

// Path returns the file the entry was read from.
func (entry Entry) Path() string { return entry.path }

// At returns when the intervention took effect, in the session's time.
func (entry Entry) At() time.Time { return entry.at }

// Kind returns rewind, cut, edit, compaction or fork.
func (entry Entry) Kind() string { return entry.kind }

// By returns who did it.
func (entry Entry) By() string { return entry.by }

// From returns the start of the span the intervention removed or discarded.
func (entry Entry) From() time.Time { return entry.from }

// To returns the end of the span the intervention removed or discarded.
func (entry Entry) To() time.Time { return entry.to }

// What returns the "## what" section, a factual record.
func (entry Entry) What() string { return entry.what }

// Why returns the "## why" section, which only the owner writes.
func (entry Entry) Why() string { return entry.why }

// Skipped is a file in the ledger directory that keel cannot read as an entry,
// with the reason. The caller prints it. Entries are written by hand and can
// have typos, and skipping one silently would leave the gap the ledger exists
// to fill.
type Skipped struct {
	file   string
	reason string
}

// File returns the name of the file that could not be read as an entry.
func (skip Skipped) File() string { return skip.file }

// Reason returns the first thing wrong with it.
func (skip Skipped) Reason() string { return skip.reason }

// Slack is how far outside an entry's span a break may fall and still be
// covered. A cut's timestamps come from the harness, but an entry's are typed
// by a person.
const Slack = 15 * time.Minute

// Read loads every entry in dir, oldest first, and reports the files it could
// not read as entries. A missing directory means no entries.
func Read(dir string) ([]Entry, []Skipped) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	var entries []Entry
	var skipped []Skipped
	for _, file := range files {
		if filepath.Base(file) == "README.md" {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			skipped = append(
				skipped,
				Skipped{
					file:   filepath.Base(file),
					reason: err.Error(),
				},
			)
			continue
		}
		entry, reason := parse(string(raw))
		if reason != "" {
			skipped = append(
				skipped,
				Skipped{
					file:   filepath.Base(file),
					reason: reason,
				},
			)
			continue
		}
		entry.path = file
		entries = append(entries, entry)
	}
	sort.Slice(
		entries,
		func(left, right int) bool {
			return entries[left].at.Before(entries[right].at)
		},
	)
	return entries, skipped
}

// parse reads one file. The reason is empty if the entry is complete, and
// otherwise names the first problem.
func parse(text string) (Entry, string) {
	var entry Entry
	if !strings.HasPrefix(text, "---\n") {
		return entry, "no frontmatter: the file must begin with ---"
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return entry, "no closing ---"
	}
	head := rest[:end]
	body := strings.TrimPrefix(rest[end+4:], "\n")
	unknown := readHead(&entry, head)
	if reason := firstProblem(entry, unknown); reason != "" {
		return entry, reason
	}
	entry.what, entry.why = sections(body)
	return entry, ""
}

// readHead fills entry from the frontmatter lines and returns any unknown
// keys, in order.
func readHead(entry *Entry, head string) []string {
	var unknown []string
	for _, line := range strings.Split(head, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "at":
			entry.at = stamp(value)
		case "kind":
			entry.kind = value
		case "by":
			entry.by = value
		case "session":
			entry.session = value
		case "from":
			entry.from = stamp(value)
		case "to":
			entry.to = stamp(value)
		case "tool":
			entry.tool = value
		case "recorded":
			entry.recorded = stamp(value)
		case "recorder":
			entry.recorder = value
		default:
			unknown = append(unknown, key)
		}
	}
	return unknown
}

// firstProblem returns the first problem with an entry, or "" if it is
// complete.
func firstProblem(entry Entry, unknown []string) string {
	// A mistyped key is the likeliest mistake and the most useful to
	// report, so check it first.
	switch {
	case len(unknown) > 0:
		return "unknown key: " + strings.Join(unknown, ", ")
	case entry.at.IsZero():
		return "at is missing or not a time"
	case entry.kind == "":
		return "kind is missing"
	case entry.session == "":
		return "session is missing"
	case entry.from.IsZero() || entry.to.IsZero():
		return "from or to is missing or not a time"
	case entry.to.Before(entry.from):
		return "to is before from"
	}
	return ""
}

// stamp parses an entry's time in any of the accepted layouts.
func stamp(value string) time.Time {
	for _, layout := range stampLayouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

// sections splits the body into what and why by their headings.
func sections(body string) (what, why string) {
	current := ""
	var whatLines, whyLines []string
	for _, line := range strings.Split(body, "\n") {
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "## what":
			current = "what"
			continue
		case "## why":
			current = "why"
			continue
		}
		switch current {
		case "what":
			whatLines = append(whatLines, line)
		case "why":
			whyLines = append(whyLines, line)
		}
	}
	return strings.TrimSpace(
			strings.Join(whatLines, "\n"),
		), strings.TrimSpace(
			strings.Join(whyLines, "\n"),
		)
}

// Covers returns the entry that explains a break at a moment in a session. The
// entry must be for that session, and the moment must be within its span,
// widened by Slack on each side. There is no wildcard session.
func Covers(entries []Entry, session string, moment time.Time) (*Entry, bool) {
	for index := range entries {
		entry := &entries[index]
		if entry.session != session {
			continue
		}
		if !moment.Before(entry.from.Add(-Slack)) &&
			!moment.After(entry.to.Add(Slack)) {
			return entry, true
		}
	}
	return nil, false
}

// Ask returns the only thing printed for an uncovered break: the instruction
// to ask the owner, by name, and the rule.
func Ask(owner string) string {
	return "ask " + owner + ". not remembering is never evidence of " +
		"anything but not remembering."
}

// ForSession returns one session's entries, newest first. A wake prints them
// for the current session.
func ForSession(entries []Entry, session string) []Entry {
	var mine []Entry
	for _, entry := range entries {
		if entry.session == session {
			mine = append(mine, entry)
		}
	}
	sort.Slice(
		mine,
		func(left, right int) bool {
			return mine[left].at.After(mine[right].at)
		},
	)
	return mine
}

// stampLayouts are the time formats an entry may use.
var stampLayouts = []string{time.RFC3339, "2006-01-02T15:04-07:00",
	"2006-01-02 15:04 -0700"}
