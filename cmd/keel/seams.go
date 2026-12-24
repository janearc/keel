package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/janearc/keel/ledger"
	"github.com/janearc/keel/transcript"
	"github.com/janearc/keel/windows"
)

// seams prints every discontinuity in the transcript and the keel record, with
// the ledger entry that covers it. An uncovered one prints a line saying to ask
// the owner. It never fails or blocks: a source it cannot read produces one
// line, and the other checks still run.

// jumpThreshold is how far a record's timestamp must go back from the previous
// one to count as a jump, meaning copied history or an edit. Smaller steps
// back are timestamps crossing (two processes on one session, or clock skew),
// which are counted on one line and not listed.
const jumpThreshold = time.Hour

// crossThreshold is the smallest step back counted as a crossing. The harness
// stamps a compaction's summary two seconds before its boundary, which should
// not count.
const crossThreshold = 2 * time.Minute

type gap struct {
	at   time.Time
	line int
	kind string
	what string
}

// ledgerDir returns the record's ledger directory.
func ledgerDir(home *paths) string {
	return filepath.Join(home.root, "ledger")
}

// short truncates text to at most limit characters. It is used for ids and
// timestamps, which may be empty.
func short(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit]
}

// scan reads a whole transcript. It is a variable so that a test can count how
// often seam --hook reads it: once, sharing the result with every step.
var scan = transcript.Scan

// readTranscript reads the transcript. On failure it returns the reason as a
// string instead of an error, so callers can carry on.
func readTranscript(home *paths) (*transcript.Transcript, string) {
	if err := home.need(); err != nil {
		return nil, err.Error()
	}
	path, err := home.find()
	if err != nil {
		return nil, err.Error()
	}
	tr, err := scan(path)
	if err != nil {
		return nil, err.Error()
	}
	return tr, ""
}

// transcriptGaps returns the breaks visible in the transcript itself: cuts,
// compactions a rewind left behind, jumps, a fork point, and a rewrite since
// the last handshake.
func transcriptGaps(home *paths, tr *transcript.Transcript) []gap {
	gaps := seamsCutGaps(tr)
	gaps = append(gaps, seamsLeftGaps(tr)...)
	gaps = append(gaps, seamsJumpGaps(tr)...)
	if origin, ok := tr.Origin(home.session); ok {
		gaps = append(
			gaps,
			gap{
				at:   origin.At(),
				line: origin.Line(),
				kind: "fork",
				what: fmt.Sprintf(
					forkLine,
					short(origin.Session(), 8),
				),
			},
		)
	}
	return append(gaps, seamsRewriteGaps(home, tr)...)
}

// seamsCutGaps reports each record whose parent is not in the file.
func seamsCutGaps(tr *transcript.Transcript) []gap {
	var gaps []gap
	for _, cut := range tr.Cuts() {
		gaps = append(
			gaps,
			gap{
				at:   cut.At(),
				line: cut.Line(),
				kind: "cut",
				what: fmt.Sprintf(
					cutLine,
					short(cut.Parent(), 8),
				),
			},
		)
	}
	return gaps
}

// seamsLeftGaps reports each compaction a rewind left off the live branch.
func seamsLeftGaps(tr *transcript.Transcript) []gap {
	var gaps []gap
	for _, boundary := range tr.LeftBehind() {
		trigger := orNone(boundary.Trigger())
		gaps = append(
			gaps,
			gap{
				at:   boundary.At(),
				line: boundary.Line(),
				kind: "left behind",
				what: fmt.Sprintf(
					leftLine,
					trigger,
				),
			},
		)
	}
	return gaps
}

// seamsJumpGaps reports each record stamped far earlier than the one before.
func seamsJumpGaps(tr *transcript.Transcript) []gap {
	var gaps []gap
	for _, jump := range tr.Jumps(jumpThreshold) {
		gaps = append(
			gaps,
			gap{
				at:   jump.At(),
				line: jump.Line(),
				kind: "jump",
				what: fmt.Sprintf(
					jumpLine,
					jump.From().Sub(jump.At()).
						Round(time.Minute),
				),
			},
		)
	}
	return gaps
}

// seamsRewriteGaps reports that the harness rewrote the file, if it is now
// smaller than at the last handshake. Otherwise it returns nothing.
func seamsRewriteGaps(home *paths, tr *transcript.Transcript) []gap {
	previous, _ := lastRecord(home)
	if previous == nil || previous.TranscriptBytes <= 0 ||
		tr.Bytes() >= previous.TranscriptBytes {
		return nil
	}
	at, _ := time.Parse("2006-01-02T15:04:05-07:00", previous.At)
	seen := mainShortOrNone(previous.At, 16)
	return []gap{{
		at:   at,
		kind: "rewrite",
		what: fmt.Sprintf(
			rewriteLine,
			tr.Bytes(),
			seen,
			previous.TranscriptBytes,
		),
	}}
}

// recordGaps returns inconsistencies in the record: a window whose compaction
// is no longer in the file, a window with no handoff, and a handoff with no
// window. tr may be nil.
func recordGaps(home *paths, tr *transcript.Transcript) []gap {
	gaps := seamsWindowGaps(home, tr)
	return append(gaps, seamsHandoffGaps(home)...)
}

// seamsWindowGaps reports the session's windows whose compaction is no longer
// in the file, and every window with no handoff.
func seamsWindowGaps(home *paths, tr *transcript.Transcript) []gap {
	var gaps []gap
	var opened time.Time
	if tr != nil {
		opened = seamsOpened(home, tr)
	}
	for _, file := range windows.Files(home.windows, "-window.md") {
		number := file.Name
		closed, ok := windows.ClosedAt(file.Path)
		mine := !closed.Before(opened)
		if ok && tr != nil && mine && !seamsHasBoundary(tr, closed) {
			gaps = append(
				gaps,
				gap{
					at:   closed,
					kind: "window gone",
					what: fmt.Sprintf(
						goneLine,
						number,
						stampLocal(closed),
					),
				},
			)
		}
		handoff := filepath.Join(home.handoffs, number+".md")
		if _, err := os.Stat(handoff); err != nil {
			gaps = append(
				gaps,
				gap{
					at:   closed,
					kind: "no handoff",
					what: fmt.Sprintf(
						noHandoffLine,
						number,
						strings.TrimLeft(number, "0"),
					),
				},
			)
		}
	}
	return gaps
}

// seamsOpened returns when this session's own windows begin, which is the first
// turn if the file is whole. A window closed before then came from an earlier
// session's compaction and belongs to that file.
//
// A file that was cut, or started as a fork, may have lost the compaction of
// any window. For such a file it returns zero, so every window counts.
func seamsOpened(home *paths, tr *transcript.Transcript) time.Time {
	var opened time.Time
	if _, forked := tr.Origin(home.session); forked || len(tr.Cuts()) > 0 {
		return opened
	}
	for _, turn := range tr.Turns() {
		if opened.IsZero() || turn.At().Before(opened) {
			opened = turn.At()
		}
	}
	return opened
}

// seamsHasBoundary reports whether the transcript has a compaction within two
// seconds of when a window closed.
func seamsHasBoundary(tr *transcript.Transcript, closed time.Time) bool {
	for _, boundary := range tr.Boundaries() {
		delta := boundary.At().Sub(closed)
		if delta < 2*time.Second &&
			delta > -2*time.Second {
			return true
		}
	}
	return false
}

// seamsHandoffGaps reports each handoff that has no window file.
func seamsHandoffGaps(home *paths) []gap {
	var gaps []gap
	for _, handoff := range windows.Files(home.handoffs, ".md") {
		file, number := handoff.Path, handoff.Name
		window := filepath.Join(home.windows, number+"-window.md")
		if _, err := os.Stat(window); err != nil {
			info, _ := os.Stat(file)
			var at time.Time
			if info != nil {
				at = info.ModTime()
			}
			gaps = append(
				gaps,
				gap{
					at:   at,
					kind: "no window",
					what: fmt.Sprintf(
						noWindowLine,
						number,
					),
				},
			)
		}
	}
	return gaps
}

// printGaps prints each gap, oldest first, with the ledger entry covering it.
func printGaps(
	out io.Writer,
	gaps []gap,
	entries []ledger.Entry,
	session, owner string,
) {
	sort.SliceStable(
		gaps,
		func(i, k int) bool { return gaps[i].at.Before(gaps[k].at) },
	)
	for _, item := range gaps {
		when := "time unknown"
		if !item.at.IsZero() {
			when = item.at.In(local()).
				Format("2006-01-02 15:04 MST")
		}
		where := ""
		if item.line > 0 {
			where = fmt.Sprintf("  line %d", item.line)
		}
		fmt.Fprintf(
			out,
			"  %s%s  %s: %s\n",
			when,
			where,
			item.kind,
			item.what,
		)
		if item.kind == "no handoff" || item.kind == "no window" {
			continue // a gap in the record, not an intervention
		}
		if entry, ok := ledger.Covers(entries, session, item.at); ok &&
			!item.at.IsZero() {
			by := orNone(entry.By())
			fmt.Fprintf(
				out,
				"    covered: %s (%s by %s)\n",
				filepath.Base(entry.Path()),
				entry.Kind(),
				by,
			)
		} else {
			fmt.Fprintf(out, "    %s\n", ledger.Ask(owner))
		}
	}
}

// seams implements the seams command.
func seams(home *paths, out io.Writer, clock time.Time) error {
	entries, skipped := ledger.Read(ledgerDir(home))
	session := mainShortOrNone(home.session, 8)
	fmt.Fprintf(
		out,
		"seams  %s  session %s  (%d ledger entries)\n",
		clock.In(local()).Format("2006-01-02 15:04 MST"),
		session,
		len(entries),
	)
	for _, skip := range skipped {
		fmt.Fprintf(
			out,
			"  ledger: skipped %s: %s\n",
			skip.File(),
			skip.Reason(),
		)
	}
	tr, problem := readTranscript(home)
	var gaps []gap
	if problem != "" {
		fmt.Fprintf(
			out,
			notReadLine,
			problem,
		)
	} else {
		fmt.Fprintf(out, transcriptLine, len(tr.Turns()),
			len(tr.Boundaries()), len(tr.Live().Boundaries()))
		gaps = append(gaps, transcriptGaps(home, tr)...)
	}
	gaps = append(gaps, recordGaps(home, tr)...)
	switch {
	case len(gaps) == 0 && tr != nil:
		fmt.Fprint(out, noneLine)
	case len(gaps) == 0:
		fmt.Fprint(out, noneRecordLine)
	}
	printGaps(out, gaps, entries, home.session, ownerOf(home))
	if tr != nil {
		seamsCrossNote(out, tr)
	}
	return nil
}

// seamsCrossNote prints one line counting the records stamped slightly earlier
// than the previous record, if there are any.
func seamsCrossNote(out io.Writer, tr *transcript.Transcript) {
	crosses := len(tr.Jumps(crossThreshold)) -
		len(tr.Jumps(jumpThreshold))
	if crosses > 0 {
		fmt.Fprintf(
			out,
			crossLine,
			crosses,
			crossThreshold,
			jumpThreshold,
		)
	}
}

// stampOf parses a time argument. A time without a zone is in the owner's.
func stampOf(text string) (time.Time, error) {
	for _, layout := range zonedLayouts {
		if parsed, err := time.Parse(layout, text); err == nil {
			return parsed, nil
		}
	}
	for _, layout := range bareLayouts {
		parsed, err := mainParseLocal(layout, text)
		if err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf(
		"not a time: %q (want 2026-10-09 14:10, or RFC 3339)",
		text,
	)
}

// ownerOf returns the owner's name from the record's config.yml.
func ownerOf(home *paths) string {
	cfg, err := loadConfig(home)
	if err != nil {
		return "the owner"
	}
	return cfg.Owner()
}

// agentOf returns the agent's name from the record's config.yml.
func agentOf(home *paths) string {
	cfg, err := loadConfig(home)
	if err != nil {
		return "the agent"
	}
	return cfg.Agent()
}

// zonedLayouts are time layouts that include a zone. bareLayouts are read in
// the owner's time zone.
var (
	zonedLayouts = []string{time.RFC3339, "2006-01-02T15:04-07:00",
		"2006-01-02 15:04 -0700"}
	bareLayouts = []string{"2006-01-02 15:04", "2006-01-02T15:04",
		"2006-01-02"}
)

// stampLocal formats a time in the owner's time zone, with the zone.
func stampLocal(at time.Time) string {
	return at.In(local()).Format("2006-01-02 15:04 MST")
}

// The lines that seams prints.
const cutLine = "its parent %s is not in the file: rows were removed before it"

const leftLine = "a compaction (%s) not on the live branch: a rewind walked " +
	"away from the window it closed"

const jumpLine = "stamped %s earlier than the record before it: copied " +
	"history or an edit"

const forkLine = "the records before this one carry session %s: this file " +
	"began as a fork"

const rewriteLine = "the transcript is %d bytes and the handshake at %s saw " +
	"%d: the harness rewrote it since"

const goneLine = "window %s was laid out from a compaction at %s and no " +
	"compaction in the file ends there"

const noHandoffLine = "window %s is laid out and has no handoff: keel write %s"

const noWindowLine = "handoff %s has no window file: keel windows lays it " +
	"out again if the compaction is still in the file"

const notReadLine = "  transcript not read: %s. the record checks below " +
	"still ran.\n"

const noneLine = "  none: the file is one line from its first record to its " +
	"last, and every window laid out still ends at a compaction in it " +
	"and has its handoff.\n"

const noneRecordLine = "  none in the record: every window laid out has its " +
	"handoff and every handoff its window. the transcript was not " +
	"checked.\n"

const crossLine = "  (%d records stamped between %s and %s before the one " +
	"before them: timestamps cross. two processes on one session, or " +
	"clock skew; noted, not counted.)\n"

const transcriptLine = "  transcript: %d turns, %d compactions in the file, " +
	"%d behind the present\n"
