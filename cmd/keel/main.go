// keel keeps an agent on track across compactions and clears. It writes one
// handoff per window of conversation, quotes the owner verbatim, and stays
// small enough for the harness to deliver the whole thing.
//
// `keel help-claude` is written for a session that is not the agent but has to
// restore it. Start there if that is you.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/janearc/keel/themes"
	"github.com/janearc/keel/transcript"
	"github.com/janearc/keel/windows"
)

// paths holds where keel reads and writes. Nothing about a particular session
// is compiled in. The session id can come from the environment, a file or the
// newest transcript for the current directory, so an agent with no id can
// still point keel at the right place.
//
// The session id is deliberately not validated, because validation gets in
// the way of every kind of recovery.
type paths struct {
	root string // the record's directory
	wake string // the record's wake directory, set for a vorrh agent
	// keel is root/keel. It holds the session file, the pinned and
	// significance lists, handoffs/ and the current page.
	keel        string
	handoffs    string
	windows     string
	session     string // the session id
	sessionFrom string // where the id came from, shown by status
	transcript  string // the transcript file, set by KEEL_TRANSCRIPT
}

// find returns the path of the session's transcript: the file named by
// KEEL_TRANSCRIPT, or else the one the harness stores under the session id.
func (home *paths) find() (string, error) {
	if home.transcript == "" {
		return transcript.Find(home.session)
	}
	info, err := os.Stat(home.transcript)
	if err != nil {
		return "", fmt.Errorf("KEEL_TRANSCRIPT: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("KEEL_TRANSCRIPT: %s is not a file",
			home.transcript)
	}
	return home.transcript, nil
}

// home is a directory set at build time with -X main.home. The record is its
// data/ subdirectory, so a copy of the binary anywhere still finds it, and the
// binary does not have to live there. A plain go build leaves home empty, and
// the binary's own location is used instead.
var home = ""

// resolve finds the record and the session that keel works on.
func resolve() (*paths, error) {
	place := &paths{}
	if err := mainFindRoot(place); err != nil {
		return nil, err
	}
	place.keel = filepath.Join(place.root, "keel")
	place.handoffs = filepath.Join(place.keel, "handoffs")
	place.windows = filepath.Join(place.root, "windows")
	mainFindSession(place)
	return place, nil
}

// mainFindRoot sets the record's directory. It tries KEEL_ROOT, then the
// calling agent's record, then the home set at build time, and finally data/
// next to the binary's directory.
func mainFindRoot(place *paths) error {
	place.root = os.Getenv("KEEL_ROOT")
	if place.root == "" {
		// A session in a vorrh home reads and writes that agent's
		// record.
		if agent, ok := callerAgent(); ok {
			place.root = agent.Data()
			place.wake = filepath.Join(agent.Data(), "wake")
		}
	}
	if place.root == "" && home != "" {
		place.root = filepath.Join(home, "data")
	}
	if place.root == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		exe, _ = filepath.EvalSymlinks(exe)
		installRoot := filepath.Dir(filepath.Dir(exe))
		place.root = filepath.Join(installRoot, "data")
	}
	return nil
}

// mainFindSession sets the session id and records where it came from. It
// tries KEEL_TRANSCRIPT (the file name is the id), KEEL_SID, the harness's
// CLAUDE_CODE_SESSION_ID or CODEX_THREAD_ID, the session file, and finally
// the newest transcript.
//
// The harness's id also finds a session whose transcript is stored under a
// different directory, such as an imported one.
func mainFindSession(place *paths) {
	sessionFile := filepath.Join(place.keel, "SESSION")
	file := strings.TrimSpace(os.Getenv("KEEL_TRANSCRIPT"))
	if file != "" {
		place.transcript = file
		place.session = transcript.SessionOf(file)
		place.sessionFrom = "KEEL_TRANSCRIPT"
		return
	}
	for _, name := range []string{"KEEL_SID", "CLAUDE_CODE_SESSION_ID",
		"CODEX_THREAD_ID"} {
		if sid := strings.TrimSpace(os.Getenv(name)); sid != "" {
			place.session, place.sessionFrom = sid, name
			return
		}
	}
	if body, err := os.ReadFile(sessionFile); err == nil {
		if fields := strings.Fields(string(body)); len(fields) > 0 {
			place.session = fields[0]
			place.sessionFrom = sessionFile
			return
		}
	}
	cwd, err := os.Getwd()
	if err == nil {
		if sid, err := transcript.Newest(cwd); err == nil {
			place.session = sid
			place.sessionFrom = "newest transcript for " + cwd
			return
		}
	}
	// Having no id is allowed. wake, check and themes don't need one, and
	// commands that read a transcript report the problem when they run.
	place.sessionFrom = "none found"
}

// need returns an error if there is no session, for commands that cannot run
// without a transcript.
func (home *paths) need() error {
	if home.session == "" {
		return fmt.Errorf(
			"no session: give --session or set KEEL_SID, "+
				"write %s, or run from a directory that has "+
				"a transcript",
			filepath.Join(home.keel, "SESSION"),
		)
	}
	return nil
}

// hookSource returns the source field of the SessionStart payload that Claude
// Code sends a hook on stdin: startup, resume, clear, compact or fork. It
// returns "hook" if the payload cannot be read or has no source.
func hookSource(stdin io.Reader) string {
	var payload struct {
		Source string `json:"source"`
	}
	if json.NewDecoder(stdin).Decode(&payload) == nil &&
		payload.Source != "" {
		return payload.Source
	}
	return "hook"
}

// withPaths resolves the record and runs a command on it.
func withPaths(action func(*paths) error) error {
	home, err := resolve()
	if err != nil {
		return err
	}
	return action(home)
}

// local returns the owner's time zone, or the machine's if that cannot be
// loaded. A named zone is used because a fixed offset is wrong for part of
// the year.
func local() *time.Location {
	if loc, err := time.LoadLocation("America/Los_Angeles"); err == nil {
		return loc
	}
	return time.Local
}

// age describes how long before now a time was.
func age(then time.Time, now time.Time) string {
	elapsed := now.Sub(then).Round(time.Minute)
	switch {
	case elapsed < time.Hour:
		return fmt.Sprintf("%d min ago", int(elapsed.Minutes()))
	case elapsed < 48*time.Hour:
		return fmt.Sprintf("%.1f h ago", elapsed.Hours())
	default:
		return fmt.Sprintf("%d days ago", int(elapsed.Hours()/24))
	}
}

// size formats a byte count for reading.
func size(bytes int64) string {
	switch {
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(bytes)/(1<<10))
	}
	return fmt.Sprintf("%d B", bytes)
}

// status prints what keel can see, and names what is missing.
func status(out io.Writer) error {
	home, perr := resolve()
	if perr != nil {
		return perr
	}
	now := time.Now()
	fmt.Fprintf(out, "keel status\n")
	fmt.Fprintf(out, "  root        %s\n", home.root)
	fmt.Fprintf(
		out,
		"  session     %s  (from %s)\n",
		home.session,
		home.sessionFrom,
	)
	path, err := home.find()
	if err != nil {
		fmt.Fprintf(out, "  transcript  MISSING: %v\n", err)
		return nil
	}
	info, _ := os.Stat(path)
	fmt.Fprintf(out, "  transcript  %s  %s\n", path, size(info.Size()))
	ts, err := transcript.Scan(path)
	if err != nil {
		return err
	}
	// Count only the live branch. The file also keeps what a rewind left.
	live := ts.Live()
	mainStatusTurns(out, home, ts, live)
	mainStatusRanAs(out, live)
	mainStatusCompactions(out, live, now)
	mainStatusLastTyped(out, live, now)
	mainStatusWindows(out, home)
	mainStatusThemes(out, home, now)
	mainStatusHandoffs(out, home, now)
	mainStatusCurrent(out, home, now)
	return nil
}

// mainStatusTurns prints how many turns each side took on the live branch, and
// how many records a rewind left behind.
func mainStatusTurns(out io.Writer, home *paths,
	all, live *transcript.Transcript) {
	hers, his, sums := live.Count()
	fmt.Fprintf(
		out,
		"  turns       hers %d   %s %d   summaries %d\n",
		hers,
		agentOf(home),
		his,
		sums,
	)
	if live.Dead() > 0 {
		fmt.Fprintf(
			out,
			rewoundLine,
			live.Dead(),
			len(all.Boundaries()),
			len(live.Boundaries()),
		)
	}
}

// mainStatusRanAs prints which models and effort levels answered. The windows
// the owner ranked highest all ran on one model at one effort level, so a
// session should always be able to tell what it is running as.
func mainStatusRanAs(out io.Writer, live *transcript.Transcript) {
	if models, efforts := live.RanAs(); len(models) > 0 {
		fmt.Fprintf(
			out,
			"  ran as      %s; effort %s\n",
			strings.Join(models, ", "),
			strings.Join(efforts, ", "),
		)
	}
}

// mainStatusCompactions prints how many compactions the session has had and
// when the last one happened.
func mainStatusCompactions(out io.Writer, live *transcript.Transcript,
	now time.Time) {
	count := len(live.Boundaries())
	if count == 0 {
		fmt.Fprintf(out, "  compactions none yet\n")
		return
	}
	boundary := live.Boundaries()[count-1]
	trigger := boundary.Trigger()
	if trigger == "" {
		trigger = "trigger not recorded"
	}
	fmt.Fprintf(out, "  compactions %d, last %s %s (%s)\n", count,
		boundary.At().In(local()).Format("2006-01-02 15:04 MST"),
		age(boundary.At(), now), trigger)
}

// mainStatusLastTyped prints when the owner last typed.
func mainStatusLastTyped(out io.Writer, live *transcript.Transcript,
	now time.Time) {
	last, ok := live.LastTyped()
	if !ok {
		fmt.Fprintf(out, "  her last    none\n")
		return
	}
	fmt.Fprintf(
		out,
		"  her last    %s, %s\n",
		last.At().In(local()).Format("2006-01-02 15:04 MST"),
		age(last.At(), now),
	)
}

// mainStatusWindows prints how many window files exist.
func mainStatusWindows(out io.Writer, home *paths) {
	wins := windows.Files(home.windows, "-window.md")
	fmt.Fprintf(
		out,
		"  windows     %d laid out  (%s)\n",
		len(wins),
		home.windows,
	)
}

// mainStatusThemes prints how many themes are live and how many are stale.
// Themes are the part of the record kept by hand, so a session has to be told
// when they are out of date.
func mainStatusThemes(out io.Writer, home *paths, now time.Time) {
	live, err := mainLiveThemes(home)
	if err != nil || len(live) == 0 {
		return
	}
	loc := local()
	today := now.In(loc).Format("2006-01-02")
	week := now.AddDate(0, 0, -7).In(loc).Format("2006-01-02")
	touchedToday, stale := 0, 0
	for _, theme := range live {
		if theme.Touched() == today {
			touchedToday++
		}
		if theme.Touched() < week {
			stale++
		}
	}
	fmt.Fprintf(
		out,
		themesLine,
		len(live),
		touchedToday,
		stale,
	)
}

// mainStatusHandoffs prints the size and age of now.md and how many numbered
// handoffs are next to it.
func mainStatusHandoffs(out io.Writer, home *paths, now time.Time) {
	numbered := windows.Files(home.handoffs, ".md")
	nowf := filepath.Join(home.handoffs, "now.md")
	info, err := os.Stat(nowf)
	if err != nil {
		fmt.Fprintf(out,
			"  handoffs    now.md MISSING; %d numbered  (%s)\n",
			len(numbered), home.handoffs)
		return
	}
	fmt.Fprintf(
		out,
		"  handoffs    now.md %s, %s; %d numbered  (%s)\n",
		size(info.Size()),
		age(info.ModTime(), now),
		len(numbered),
		home.handoffs,
	)
}

// mainStatusCurrent prints the size and age of the current page.
func mainStatusCurrent(out io.Writer, home *paths, now time.Time) {
	cur := filepath.Join(home.keel, "CURRENT.md")
	info, err := os.Stat(cur)
	if err != nil {
		fmt.Fprintf(out, "  CURRENT.md  MISSING\n")
		return
	}
	fmt.Fprintf(
		out,
		"  CURRENT.md  %s, %s\n",
		size(info.Size()),
		age(info.ModTime(), now),
	)
}

// mainLiveThemes returns the live themes in the record's themes directory.
func mainLiveThemes(home *paths) ([]*themes.Theme, error) {
	return themes.Live(themesDir(home))
}

// mainParseLocal parses a time written in the owner's time zone.
func mainParseLocal(layout, text string) (time.Time, error) {
	return time.ParseInLocation(layout, text, local())
}

// build, built, who and sids are set by game build with -X main.build and so
// on: the commit, its time, who built it and the sessions behind it. A plain
// go build leaves the defaults.
var (
	build = "dev"
	built = ""
	who   = ""
	sids  = ""
)

// Two status lines that are too long to write inline.
const rewoundLine = "  rewound     %d records on branches the session left " +
	"behind; the present is the chain from the last record (%d " +
	"compactions in the file, %d behind the present)\n"

const themesLine = "  themes      %d live, %d touched today, %d untouched " +
	"for a week or more  (keel themes list)\n"

// mainShortOrNone returns at most limit characters from the start of text, or
// "none" if text is empty.
func mainShortOrNone(text string, limit int) string {
	return orNone(short(text, limit))
}

// main runs keel on its command line.
func main() {
	args := os.Args[1:]
	if answered(args, os.Stdout) {
		return
	}
	os.Exit(keelTool(usual()).Run(args, os.Stdout, os.Stderr))
}

// run runs keel with args, the words after "keel", and returns the exit code:
// 0 if it ran, 1 if the command failed, 2 if nothing ran. Tests call it.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if answered(args, stdout) {
		return 0
	}
	return keelTool(usual()).RunWith(args, stdin, stdout, stderr)
}

// answered handles help-claude and reports whether it did. puzzlemouth
// reserves that name, so the command is not declared there. Every agent's
// keel.md says to run it.
func answered(args []string, out io.Writer) bool {
	if len(args) == 0 || args[0] != "help-claude" &&
		args[0] != "--help-claude" {
		return false
	}
	fmt.Fprint(out, helpClaude)
	return true
}

// show prints the current page unchanged.
func show(home *paths, out io.Writer) error {
	body, err := os.ReadFile(filepath.Join(home.keel, "CURRENT.md"))
	if err != nil {
		return err
	}
	_, err = out.Write(body)
	return err
}

// hookSession returns the id of the session about to compact, read from the
// payload that Claude Code sends a PreCompact hook on stdin.
func hookSession(stdin io.Reader) (string, error) {
	var payload struct {
		Session string `json:"session_id"`
	}
	if json.NewDecoder(stdin).Decode(&payload) != nil ||
		payload.Session == "" {
		return "", fmt.Errorf("seam --hook: no session_id on stdin")
	}
	return payload.Session, nil
}

// receiptWords implements the receipt command. It parses the dates from its
// arguments before the receipt is built.
func receiptWords(home *paths, out io.Writer, words []string,
	clock time.Time) error {
	from, to, err := receiptArgs(words)
	if err != nil {
		return err
	}
	return receipt(home, out, from, to, clock)
}
