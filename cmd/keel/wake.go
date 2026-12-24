package main

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/janearc/keel/homes"
	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/keel/ledger"
	"github.com/janearc/keel/selectors"
	"github.com/janearc/keel/themes"
)

// hookCap is the most hook output the harness delivers whole. Anything longer
// is saved to a file and replaced with a 2,000-character preview, which once
// reduced a 127KB wake to 2KB.
const hookCap = 10000

// wakeDir returns the record's wake directory, which holds the owner's
// HELLO.md and the session's HANDOFF.md, written by hand at a seam. KEEL_WAKE
// overrides it.
func wakeDir(home *paths) string {
	if dir := os.Getenv("KEEL_WAKE"); dir != "" {
		return dir
	}
	if home.wake != "" {
		return home.wake
	}
	return filepath.Join(filepath.Dir(home.root), "wake")
}

// wake prints what a session reads first, and is what a SessionStart hook
// runs. The page starts with HELLO.md and the by-hand handoff. It ends with
// the mechanical handoff for the window in progress if that fits under the
// cap, or else a pointer to it.
//
// Handoffs are never truncated. A cut would drop the end of a sentence, which
// is where the owner's meaning is.
func wake(home *paths, out io.Writer) error {
	page, err := buildWake(home, true)
	if err != nil {
		return err
	}
	if count := selectors.Len(page); count > hookCap {
		fmt.Fprintf(
			os.Stderr,
			"keel wake: %d characters, over the %d the harness "+
				"delivers whole; run keel check\n",
			count,
			hookCap,
		)
	}
	_, err = io.WriteString(out, page)
	return err
}

// wakeHook is wake as the SessionStart hook runs it, given the start's source.
// A resumed session already has its conversation, so on resume it wakes only
// for an imported agent's first session in a home. The import leaves a mark,
// which is removed after the wake prints.
//
// Every other source always wakes. Without the mark, an imported session would
// arrive by resume and read nothing.
func wakeHook(home *paths, source string, out io.Writer) error {
	if source != "resume" {
		return wake(home, out)
	}
	mark := filepath.Join(home.keel, homes.Arriving)
	if _, err := os.Stat(mark); err != nil {
		return nil
	}
	if err := wake(home, out); err != nil {
		return err
	}
	return disk.Remove(mark)
}

// buildWake builds the page that wake prints. With keep, it also writes the
// full live themes to handoffs/themes.md, which the page may point to. Without
// keep it writes nothing, for checking only whether the page builds.
func buildWake(home *paths, keep bool) (string, error) {
	dir := wakeDir(home)
	hello, err := os.ReadFile(filepath.Join(dir, "HELLO.md"))
	if err != nil {
		return "", fmt.Errorf(
			"no wake: %s is missing",
			filepath.Join(dir, "HELLO.md"),
		)
	}
	var parts []string
	parts = append(parts, strings.TrimRight(string(hello), "\n"))
	handoffPath := filepath.Join(dir, "HANDOFF.md")
	if body, err := os.ReadFile(handoffPath); err == nil {
		parts = append(parts, strings.TrimRight(string(body), "\n"))
	} else {
		parts = append(parts, fmt.Sprintf(noHandoff, dir))
	}
	if text := wakeInterventions(home); text != "" {
		parts = append(parts, text)
	}
	head := strings.Join(parts, "\n\n")
	nowPath := filepath.Join(home.handoffs, "now.md")
	nowText, nowErr := os.ReadFile(nowPath)
	tail := wakeTail(nowPath, nowText, nowErr)
	// Musts go after the by-hand pages and before the themes. If they
	// do not fit whole, the page points to a file that has them.
	head += wakeMusts(home, head, tail, keep)
	// Live themes go on the page in full if everything fits under the cap.
	// Otherwise they go in handoffs/themes.md with a pointer. Nothing is
	// cut, and the by-hand pages get the space first.
	//
	// Cutting many themes to fit would leave each too short to be useful.
	middle := wakeThemes(home, head, tail, keep)
	return wakeJoinNow(head+middle, tail, nowText, nowErr), nil
}

// wakeInterventions lists up to three ledger entries for this session, newest
// first, or returns "" if there are none. A break with no explanation invites
// a session to make one up, and the wake page is where it looks first.
func wakeInterventions(home *paths) string {
	entries, _ := ledger.Read(ledgerDir(home))
	if len(entries) == 0 {
		return ""
	}
	mine := ledger.ForSession(entries, home.session)
	if len(mine) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString(
		interventionsHead,
	)
	for i := 0; i < len(mine) && i < 3; i++ {
		wakeEntry(&builder, mine[i])
	}
	return strings.TrimRight(builder.String(), "\n")
}

// wakeEntry writes one ledger entry: its time, kind, author and span, the
// first four lines of what happened, and the owner's reason.
func wakeEntry(builder *strings.Builder, entry ledger.Entry) {
	by := orNone(entry.By())
	fmt.Fprintf(
		builder,
		"\n%s  %s by %s",
		entry.At().In(local()).
			Format("2006-01-02 15:04 MST"),
		entry.Kind(),
		by,
	)
	if !entry.From().IsZero() && !entry.To().IsZero() {
		fmt.Fprintf(
			builder,
			", span %s to %s",
			entry.From().In(local()).
				Format("01-02 15:04"),
			entry.To().In(local()).
				Format("01-02 15:04"),
		)
	}
	builder.WriteString("\n")
	lines := strings.Split(entry.What(), "\n")
	for k, line := range lines {
		if k == 4 {
			fmt.Fprintf(
				builder,
				moreLines,
				len(lines)-4,
				filepath.Base(entry.Path()),
			)
			break
		}
		fmt.Fprintf(builder, "  %s\n", line)
	}
	if entry.Why() != "" {
		fmt.Fprintf(
			builder,
			"  why, in her words: %s\n",
			firstLine(entry.Why()),
		)
	}
}

// wakeTail returns what ends the page when the mechanical handoff is not
// included: a pointer to it, or a note that there is none.
func wakeTail(nowPath string, nowText []byte, nowErr error) string {
	if nowErr != nil {
		return fmt.Sprintf(
			"\n\n(no mechanical handoff at %s)\n",
			nowPath,
		)
	}
	return fmt.Sprintf(
		nowPointer,
		nowPath,
		len(nowText)/1024,
	)
}

// wakeJoinNow completes the page, including the mechanical handoff in full if
// there is room and the pointer otherwise.
func wakeJoinNow(page, tail string, nowText []byte, nowErr error) string {
	nowBody := string(nowText)
	if nowErr == nil &&
		selectors.Len(page)+selectors.Len(nowBody)+2 <= hookCap {
		return page + "\n\n" + strings.TrimRight(nowBody, "\n") + "\n"
	}
	return page + tail
}

// wakeThemes returns the themes section of the wake page. When the page is
// kept, the full live themes are also written to handoffs/themes.md. The page
// gets them in full if they fit, or else their names and a pointer to that
// file, or else only the pointer.
//
// It returns "" if the themes cannot be read or none are live.
func wakeThemes(home *paths, head, tail string, keep bool) string {
	text, _, count, err := themes.Wake(themesDir(home), math.MaxInt)
	if err != nil || count == 0 {
		return ""
	}
	file := filepath.Join(home.handoffs, "themes.md")
	rendered := fmt.Sprintf(themesFileHead, count) +
		strings.TrimRight(text, "\n") + "\n"
	var werr error
	if keep {
		werr = atomic(file, []byte(rendered))
	}
	if werr != nil {
		fmt.Fprintf(os.Stderr, "keel wake: %s not written: %v\n", file,
			werr)
	}
	room := hookCap - selectors.Len(head) - selectors.Len(tail)
	whole := themesHead + strings.TrimRight(text, "\n") + "\n"
	if selectors.Len(whole) <= room {
		return whole
	}
	pointer := fmt.Sprintf(themesPointer, file, len(rendered)/1024)
	if werr != nil {
		pointer = fmt.Sprintf(themesUnwritten, werr)
	}
	var builder strings.Builder
	builder.WriteString(themesHead)
	live, _ := mainLiveThemes(home)
	for _, theme := range live {
		fmt.Fprintf(&builder, "- %s  (touched %s)\n", theme.Name(),
			theme.Touched())
	}
	builder.WriteString(pointer)
	if selectors.Len(builder.String()) <= room {
		return builder.String()
	}
	return themesHead + pointer
}

// The fixed lines of the themes section.
const themesHead = "\n\n# themes, the running threads (whole in " +
	"handoffs/themes.md when they do not fit here)\n\n"

const themesFileHead = "# the live themes, whole: %d of them, rendered by " +
	"keel wake, newest touch first. keel themes show NAME for one.\n\n"

const themesPointer = "\n(the live themes, whole, are at %s, %d KB: read " +
	"it whole, with the Read tool, before answering her.)\n"

const themesUnwritten = "\n(the themes did not fit here and themes.md " +
	"could not be written: %v. keel themes show NAME for one.)\n"

// The sections a by-hand handoff must have, in order. Open threads are not a
// section, because they are kept as themes, one file per thread.
var handoffSections = []string{
	"## now",
	"## parked",
	"## her words",
	"## pointers",
}

var sessionIDRe = regexp.MustCompile(
	`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`,
)

// check verifies the record before a compaction or clear. It prints every
// failure and returns an error if there is one. It prints nothing on success.
func check(home *paths, out io.Writer) error {
	dir := wakeDir(home)
	var fails []string
	hello, err := os.ReadFile(filepath.Join(dir, "HELLO.md"))
	if err != nil {
		fails = append(fails, "HELLO.md missing from "+dir)
	}
	handoffPath := filepath.Join(dir, "HANDOFF.md")
	handoff, err := os.ReadFile(handoffPath)
	if err != nil {
		fails = append(
			fails,
			"HANDOFF.md missing from "+dir+
				" (write it by hand at the seam)",
		)
	} else {
		more := wakeHandoffFails(home, string(hello), string(handoff))
		fails = append(fails, more...)
	}
	// The handoff and live themes must also be newer than the last
	// compaction (see stale.go).
	reasons, note := stale(home)
	fails = append(fails, reasons...)
	if note != "" {
		fmt.Fprintln(out, "note:", note)
	}
	if len(fails) == 0 {
		return nil
	}
	for _, fail := range fails {
		fmt.Fprintln(out, "NO-GO:", fail)
	}
	return fmt.Errorf("%d check(s) failed; do not clear", len(fails))
}

// wakeHandoffFails returns every way a by-hand handoff fails: too long with
// HELLO.md, no session id line, a missing or misplaced section, a path that
// does not exist, an identity stance or a forbidden dash.
func wakeHandoffFails(home *paths, hello, text string) []string {
	var fails []string
	count := selectors.Len(hello) + selectors.Len(text) + 2
	if count > hookCap {
		fails = append(fails, fmt.Sprintf(tooBig, count, hookCap))
	}
	first := strings.SplitN(text, "\n", 2)[0]
	if !sessionIDRe.MatchString(first) {
		fails = append(fails, noSessionLine)
	}
	fails = append(fails, wakeSectionFails(text)...)
	fails = append(fails, wakeNamedFails(filepath.Dir(home.root), text)...)
	stances := []string{"not " + agentOf(home), "prove who you are"}
	for _, bad := range stances {
		if strings.Contains(strings.ToLower(text), bad) {
			fails = append(fails,
				"HANDOFF.md contains an identity "+
					"stance: "+bad)
		}
	}
	for _, char := range text {
		if char == '—' || char == '–' {
			fails = append(fails,
				"HANDOFF.md contains a dash her "+
					"rules forbid")
			break
		}
	}
	return fails
}

// wakeSectionFails reports sections that are missing or out of order.
func wakeSectionFails(text string) []string {
	var fails []string
	last := -1
	for _, section := range handoffSections {
		i := strings.Index(strings.ToLower(text), section)
		switch {
		case i < 0:
			fails = append(fails,
				"HANDOFF.md has no section "+section)
		case i < last:
			fails = append(fails,
				"HANDOFF.md section "+section+
					" is out of order")
		default:
			last = i
		}
	}
	return fails
}

// wakeNamedFails reports paths named in a handoff that do not exist. A path is
// a word starting with a slash or with one of the record's directories, the
// latter resolved against root.
func wakeNamedFails(root, text string) []string {
	var fails []string
	for _, tok := range strings.Fields(text) {
		tok = strings.Trim(tok, ".,;:()`'\"")
		if strings.ContainsAny(tok, "*<>$~") || tok == "" {
			continue
		}
		var abs string
		switch {
		case strings.HasPrefix(tok, "/") &&
			strings.Count(tok, "/") == 1:
			continue // a slash command, not a path
		case strings.HasPrefix(tok, "/"):
			abs = tok
		case hasPrefixAny(tok, recordDirs):
			abs = filepath.Join(root, tok)
		default:
			continue
		}
		if _, err := os.Stat(abs); err != nil {
			fails = append(fails,
				"HANDOFF.md names "+tok+
					" and it does not exist")
		}
	}
	return fails
}

// The fixed lines of the wake page.
const noHandoff = "(no HANDOFF.md in %s: the session before this one did not " +
	"write one. the mechanical handoff below is all there is.)"

const interventionsHead = "# interventions on this session, from data/ledger " +
	"(newest first; keel seams for every seam and what covers it)\n"

const moreLines = "  (and %d more lines in %s)\n"

const nowPointer = "\n\n(the mechanical handoff for the window in progress " +
	"is at %s, %d KB: her words verbatim, the last exchange. read it " +
	"whole, with the Read tool, before answering her.)\n"

const tooBig = "HELLO.md and HANDOFF.md together are %d characters; the hook " +
	"delivers %d whole"

const noSessionLine = "HANDOFF.md's first line does not name the session id " +
	"it was written from"

// recordDirs lists the directories a handoff may name relative to the
// directory that contains the record.
var recordDirs = []string{"wake/", "data/", "keel/", "bin/", "august/"}

// firstLine returns the first line of text.
func firstLine(text string) string {
	return strings.SplitN(text, "\n", 2)[0]
}

// hasPrefixAny reports whether a token starts with any of the prefixes.
func hasPrefixAny(tok string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(tok, prefix) {
			return true
		}
	}
	return false
}
