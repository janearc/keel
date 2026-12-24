package windows

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/keel/selectors"
	"github.com/janearc/keel/transcript"
)

// Period is a closed span of time that is never written out. A window that
// overlaps one gets a stub saying so, and its summary is not kept. There are
// no closed periods by default; config.yml can list them.
type Period struct {
	from, to time.Time
}

// NewPeriod returns a closed period. It must not end before it starts.
func NewPeriod(from, to time.Time) (Period, error) {
	if to.Before(from) {
		return Period{}, fmt.Errorf("ends before it starts")
	}
	return Period{from: from, to: to}, nil
}

// InClosed reports whether a time falls within a closed period, including its
// endpoints.
func InClosed(moment time.Time, closed []Period) bool {
	for _, period := range closed {
		if !moment.Before(period.from) && !moment.After(period.to) {
			return true
		}
	}
	return false
}

// windowClosed reports whether the window from start to bt is closed: a period
// starts or ends inside it, or contains all of it.
func windowClosed(start, bt time.Time, closed []Period) bool {
	for _, period := range closed {
		if (start.Before(period.from) && period.from.Before(bt)) ||
			(start.Before(period.to) && period.to.Before(bt)) ||
			(!start.Before(period.from) && !bt.After(period.to)) {
			return true
		}
	}
	return false
}

// iso formats a UTC time like Python's datetime.isoformat(): no fraction when
// the microseconds are zero, and six digits otherwise.
func iso(moment time.Time) string {
	moment = moment.UTC()
	if moment.Nanosecond() == 0 {
		return moment.Format("2006-01-02T15:04:05-07:00")
	}
	return moment.Format("2006-01-02T15:04:05.000000-07:00")
}

// windowSuffix follows the window number in a window file's name, as in
// 07-window.md.
const windowSuffix = "-window.md"

// Have returns the window numbers that already have a file in windowsDir. Only
// files named NN-window.md count, so a stray 2026-notes.md or 07-window.md.bak
// is not mistaken for a window.
func Have(windowsDir string) map[int]bool {
	have := map[int]bool{}
	for _, file := range Files(windowsDir, windowSuffix) {
		have[file.Number] = true
	}
	return have
}

// leading returns the number at the start of a name, if it starts with at
// least two digits. Windows are named with %02d, so from window 100 on they
// start with three.
func leading(name string) (int, bool) {
	digits := 0
	for digits < len(name) && name[digits] >= '0' && name[digits] <= '9' {
		digits++
	}
	if digits < fewestDigits {
		return 0, false
	}
	number, err := strconv.Atoi(name[:digits])
	return number, err == nil
}

// fewestDigits is the minimum number of digits at the start of a window file's
// name, matching the 2 in %02d.
const fewestDigits = 2

const filteredComment = "<!-- window %d, filtered for one reader: her turns " +
	"whole (to 700 chars), the assistant's only where they concern the " +
	"relationship (to 600). -->\n\n"

// filtered returns a shorter copy of a window for a local model to read. It
// keeps the owner's turns up to 700 characters, and the agent's turns only
// where they are about how the two work together, up to 600.
func filtered(
	number int,
	header string,
	body func(func(hdr, who, text string)),
) string {
	var out strings.Builder
	fmt.Fprintf(&out, filteredComment, number)
	body(func(hdr, who, text string) {
		switch {
		case who == "OPERATOR":
			fmt.Fprintf(
				&out,
				"%s\n\n%s\n\n",
				hdr,
				selectors.Truncate(text, 700),
			)
		case selectors.Meta().MatchString(
			selectors.Truncate(text, 1500)):
			fmt.Fprintf(
				&out,
				"%s\n\n%s\n\n",
				hdr,
				selectors.Truncate(text, 600),
			)
		}
	})
	_ = header
	return out.String()
}

// writeText writes text to path with mode 0644.
func writeText(path, text string) error {
	return disk.WriteFile(path, []byte(text), 0o644)
}

// layoutDirs holds the directories Layout writes to, under one root.
type layoutDirs struct {
	summaries, windows, filtered string
}

// summary returns the path of a compaction's summary file, named with its
// number and the compaction time in UTC.
func (dirs layoutDirs) summary(number int, at time.Time) string {
	return filepath.Join(
		dirs.summaries,
		fmt.Sprintf(
			"%02d-%s.md",
			number,
			at.UTC().Format("20060102-150405"),
		),
	)
}

// window returns the path of a window file.
func (dirs layoutDirs) window(number int) string {
	name := fmt.Sprintf("%02d-window.md", number)
	return filepath.Join(dirs.windows, name)
}

// filteredCopy returns the path of a window's filtered copy.
func (dirs layoutDirs) filteredCopy(number int) string {
	return filepath.Join(
		dirs.filtered,
		fmt.Sprintf("%02d-window.filtered.md", number),
	)
}

// Layout writes the window and summary files under root for every compaction
// in session that does not have them yet, and a filtered copy for any window
// that lacks one. It returns how many it wrote.
//
// The session's compactions are numbered from first, which First works out
// from the windows on disk. With first set to 1, the output matches the
// earlier Python tool (omit-prep) byte for byte.
func Layout(
	session *transcript.Transcript,
	root string,
	closed []Period,
	first int,
) (int, error) {
	dirs := layoutDirs{
		summaries: filepath.Join(root, "summaries"),
		windows:   filepath.Join(root, "windows"),
		filtered:  filepath.Join(root, "windows", "filtered"),
	}
	all := []string{dirs.summaries, dirs.windows, dirs.filtered}
	for _, dir := range all {
		if err := disk.MkdirAll(dir, 0o755); err != nil {
			return 0, err
		}
	}
	have := Have(dirs.windows)
	made, err := backfillFiltered(dirs, have)
	if err != nil {
		return made, err
	}
	for index, boundary := range session.Boundaries() {
		number := first + index
		if have[number] {
			continue
		}
		var from time.Time // year 1, like Python's datetime.min
		if index >= 1 {
			from = session.Boundaries()[index-1].At()
		}
		at := cut{index: index, number: number, from: from,
			of: first - 1 + len(session.Boundaries())}
		if windowClosed(from, boundary.At(), closed) {
			err = writeClosed(dirs, session, at)
		} else {
			err = writeWindow(dirs, session, at, closed)
		}
		if err != nil {
			return made, err
		}
		made++
	}
	return made, nil
}

// cut is one window to write: the index of the session compaction that closes
// it, its number in the record, its start time, and the number of compactions
// the record will hold once this session's are written.
type cut struct {
	index  int
	number int
	from   time.Time
	of     int
}

// First returns the record number of a session's first compaction, worked out
// from the windows on disk. A window that closed at one of the session's
// compactions shows where the session fits.
//
// If no compaction in the session has a window yet, as with the agent's next
// session, numbering follows the last window. With no windows it starts at 1.
func First(windowsDir string, session *transcript.Transcript) int {
	last := 0
	closes := map[int]time.Time{}
	for number := range Have(windowsDir) {
		last = max(last, number)
		file := filepath.Join(windowsDir,
			fmt.Sprintf("%02d-window.md", number))
		if at, ok := ClosedAt(file); ok {
			closes[number] = at
		}
	}
	for index, boundary := range session.Boundaries() {
		for number, at := range closes {
			if near(boundary.At(), at) {
				return number - index
			}
		}
	}
	return last + 1
}

// near reports whether two times are less than two seconds apart, to allow for
// rounding of the closing time in a window's header.
func near(one, other time.Time) bool {
	delta := one.Sub(other)
	return delta < 2*time.Second && delta > -2*time.Second
}

// windowSpan matches the "(from -- until)" in a window file's header.
var windowSpan = regexp.MustCompile(`\((\S+) -- (\S+)\)`)

// ClosedAt reads the closing time from a window file's header.
func ClosedAt(file string) (time.Time, bool) {
	head := make([]byte, 400)
	handle, err := os.Open(file)
	if err != nil {
		return time.Time{}, false
	}
	count, _ := handle.Read(head)
	handle.Close()
	match := windowSpan.FindSubmatch(head[:count])
	if match == nil {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		closed, err := time.Parse(layout, string(match[2]))
		if err == nil {
			return closed, true
		}
	}
	return time.Time{}, false
}

// emitParsed passes each parsed turn to a filtered copy: its header line,
// speaker and text as written.
func emitParsed(turns []Turn) func(func(hdr, who, text string)) {
	return func(emit func(hdr, who, text string)) {
		for _, turn := range turns {
			emit(turn.header, turn.who, turn.raw)
		}
	}
}

// backfillFiltered writes the filtered copy for each existing window that does
// not have one. It returns how many it wrote.
func backfillFiltered(dirs layoutDirs, have map[int]bool) (int, error) {
	made := 0
	var numbers []int
	for number := range have {
		numbers = append(numbers, number)
	}
	sort.Ints(numbers)
	for _, number := range numbers {
		copyPath := dirs.filteredCopy(number)
		if _, err := os.Stat(copyPath); err == nil {
			continue
		}
		body, err := os.ReadFile(dirs.window(number))
		if err != nil || IsClosed(string(body)) {
			continue
		}
		turns := Parse(string(body))
		text := filtered(number, "", emitParsed(turns))
		if err := writeText(copyPath, text); err != nil {
			return made, err
		}
		made++
	}
	return made, nil
}

// writeClosed writes the stubs for a window that overlaps a closed period: a
// summary file and a window file that say the content was not kept.
func writeClosed(
	dirs layoutDirs,
	session *transcript.Transcript,
	at cut,
) error {
	number, from := at.number, at.from
	boundary := session.Boundaries()[at.index]
	summary := fmt.Sprintf(
		"<!-- compaction summary %d of %d, written "+
			"%s: NOT KEPT. it summarises a closed "+
			"period. under the tombstone. -->\n",
		number,
		at.of,
		iso(boundary.At()),
	)
	window := fmt.Sprintf(
		"<!-- window %d (%s -- %s): NOT KEPT. it "+
			"contains a closed period. under the "+
			"tombstone. -->\n",
		number,
		iso(from),
		iso(boundary.At()),
	)
	err := writeText(dirs.summary(number, boundary.At()), summary)
	if err != nil {
		return err
	}
	return writeText(dirs.window(number), window)
}

// summaryText returns the contents of a compaction's summary file: the first
// summary turn after the boundary, under a comment giving its source.
func summaryText(
	session *transcript.Transcript,
	at cut,
	boundary transcript.Boundary,
) string {
	summary := "(summary not found)"
	for _, turn := range session.Turns() {
		if turn.Who() == transcript.Summary &&
			turn.Line() > boundary.Line() {
			summary = turn.Text()
			break
		}
	}
	trigger := boundary.Trigger()
	if trigger == "" {
		trigger = "None" // Python printed its None here
	}
	return fmt.Sprintf(
		"<!-- compaction summary %d of %d, written %s, "+
			"transcript line %d, trigger %s -->\n\n%s\n",
		at.number,
		at.of,
		iso(boundary.At()),
		boundary.Line(),
		trigger,
		summary,
	)
}

// windowTurns returns the turns between from and until that are outside every
// closed period and are not harness summaries.
func windowTurns(
	session *transcript.Transcript,
	from, until time.Time,
	closed []Period,
) []transcript.Turn {
	var turns []transcript.Turn
	for _, turn := range session.Turns() {
		if from.Before(turn.At()) && turn.At().Before(until) &&
			turn.Who() != transcript.Summary &&
			!InClosed(turn.At(), closed) {
			turns = append(turns, turn)
		}
	}
	return turns
}

// windowText returns a window file's contents: the opening comment, then each
// turn as a block.
func windowText(
	number int,
	from, until time.Time,
	turns []transcript.Turn,
) string {
	var window strings.Builder
	fmt.Fprintf(
		&window,
		windowComment,
		number,
		number-1,
		number,
		iso(from),
		iso(until),
		number,
	)
	for _, turn := range turns {
		fmt.Fprintf(
			&window,
			"%s\n",
			Block(turn.At(), turn.Who().String(), turn.Text()),
		)
	}
	return window.String()
}

// writeWindow writes a compaction's summary file, window file and filtered
// copy. The window holds the turns between from and the compaction that are
// outside every closed period.
func writeWindow(
	dirs layoutDirs,
	session *transcript.Transcript,
	at cut,
	closed []Period,
) error {
	number, from := at.number, at.from
	boundary := session.Boundaries()[at.index]
	summary := summaryText(session, at, boundary)
	err := writeText(dirs.summary(number, boundary.At()), summary)
	if err != nil {
		return err
	}
	turns := windowTurns(session, from, boundary.At(), closed)
	window := windowText(number, from, boundary.At(), turns)
	err = writeText(dirs.window(number), window)
	if err != nil {
		return err
	}
	text := filtered(number, "", func(emit func(hdr, who, text string)) {
		for _, turn := range turns {
			emit(
				firstOf(Block(turn.At(), turn.Who().String(),
					"")),
				turn.Who().String(),
				turn.Text(),
			)
		}
	})
	return writeText(dirs.filteredCopy(number), text)
}

// Missing returns the window numbers that are not written yet for a session
// whose compactions are numbered from first. `keel windows --list` uses it.
func Missing(windowsDir string, first, compactions int) []int {
	have := Have(windowsDir)
	var out []int
	for number := first; number < first+compactions; number++ {
		if !have[number] {
			out = append(out, number)
		}
	}
	return out
}

// firstOf returns the first line of text.
func firstOf(text string) string {
	return strings.SplitN(text, "\n", 2)[0]
}

// windowComment is the opening comment of a window file.
const windowComment = "<!-- window %d: everything said between compaction %d " +
	"and %d (%s -- %s).\n     Compare against summaries/%02d-*.md, which " +
	"is what survived. -->\n\n"
