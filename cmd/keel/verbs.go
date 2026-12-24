package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/janearc/keel/config"
	"github.com/janearc/keel/handoff"
	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/keel/selectors"
	"github.com/janearc/keel/themes"
	"github.com/janearc/keel/transcript"
	"github.com/janearc/keel/windows"
)

// logf writes one JSON log line in the same format as the earlier Python tool
// (json.dumps default separators, keys in insertion order). The format matters
// because the PreCompact hook takes the last line of stdout as keel's note.
func logf(out io.Writer, msg string, kv ...any) {
	var line strings.Builder
	line.WriteString(`{"at": `)
	line.WriteString(
		jsonValue(
			time.Now().
				In(local()).
				Format("2006-01-02T15:04:05-07:00"),
		),
	)
	line.WriteString(`, "msg": `)
	line.WriteString(jsonValue(msg))
	for i := 0; i+1 < len(kv); i += 2 {
		line.WriteString(", ")
		line.WriteString(jsonValue(fmt.Sprint(kv[i])))
		line.WriteString(": ")
		line.WriteString(jsonValue(kv[i+1]))
	}
	line.WriteString("}")
	fmt.Fprintln(out, line.String())
}

// jsonValue encodes a log field as JSON.
func jsonValue(value any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(value)
	return strings.TrimRight(buf.String(), "\n")
}

// atomic writes a file via a temporary file and a rename, so a reader never
// sees half a handoff.
func atomic(path string, data []byte) error {
	if err := disk.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := disk.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return disk.Rename(tmp, path)
}

// loadConfig reads the record's config.yml.
func loadConfig(home *paths) (config.Config, error) {
	return config.Load(filepath.Join(home.keel, "config.yml"))
}

// current rebuilds the current page from the handoffs.
func current(home *paths, out io.Writer) error {
	sig, err := handoff.Signals(
		home.windows,
		filepath.Join(home.keel, "scores.json"),
	)
	if err != nil {
		return err
	}
	weights := handoff.ReadWeights(filepath.Join(home.keel, "SIGNIFICANCE"))
	score := handoff.Significance(sig, weights)
	pins := handoff.ReadPins(filepath.Join(home.keel, "PINNED"))
	text, count, size, err := handoff.Current(
		home.handoffs,
		pins,
		score,
		weights.KeepNewest(),
		handoff.Budget,
		time.Now().In(local()),
	)
	if err != nil {
		return err
	}
	current := filepath.Join(home.keel, "CURRENT.md")
	if err := atomic(current, []byte(text)); err != nil {
		return err
	}
	logf(out, "CURRENT.md rebuilt", "handoffs", count, "bytes", size)
	return nil
}

// write writes the handoff for one closed window. It prefers the unfiltered
// window file, because the filtered copy cuts the owner's long turns to 700
// characters.
//
// A window whose file is a NOT KEPT stub gets no handoff, whatever else is on
// disk. That check comes first, because falling back to a filtered copy would
// quote turns from a closed period.
func write(home *paths, out io.Writer, number int) error {
	win := filepath.Join(
		home.windows,
		fmt.Sprintf("%02d-window.md", number),
	)
	body, err := os.ReadFile(win)
	if err == nil && windows.IsClosed(string(body)) {
		logf(out, "closed window, no handoff", "window", number)
		return nil
	}
	if err != nil {
		win = filepath.Join(
			home.windows,
			"filtered",
			fmt.Sprintf("%02d-window.filtered.md", number),
		)
		body, err = os.ReadFile(win)
		if err != nil {
			return fmt.Errorf(
				"no window %d; run keel windows",
				number,
			)
		}
	}
	label := fmt.Sprintf("w%02d", number)
	page := handoff.Mechanical(windows.Parse(string(body)), label)
	file := filepath.Join(home.handoffs, fmt.Sprintf("%02d.md", number))
	if err := atomic(file, []byte(page)); err != nil {
		return err
	}
	logf(
		out,
		"handoff written (mechanical)",
		"label",
		label,
		"bytes",
		selectors.Len(page),
	)
	return nil
}

// seam brings the record up to date with the transcript. It splits out any
// window a compaction has closed, writes missing handoffs, and then refreshes
// now.md, which also rebuilds the current page.
//
// Existing handoffs are never rewritten, so running it again writes no new
// numbered handoff.
func seam(home *paths, out io.Writer, clock time.Time) error {
	return seamFor(home, out, clock, "")
}

// seamFor is seam as a hook runs it, for the session about to compact. keel
// keeps the record of one session, and its window numbers only make sense for
// that transcript. For any other session, such as a fork started in the same
// directory, it logs that and writes nothing.
//
// from is empty when the agent runs seam by hand.
func seamFor(home *paths, out io.Writer, clock time.Time, from string) error {
	// The hook names the compacting session. If no id is on disk, this is
	// the session, and there is no better source.
	if home.session == "" && from != "" {
		home.session, home.sessionFrom = from, "the hook payload"
	}
	if from != "" && from != home.session {
		logf(
			out,
			"seam for another session; nothing written",
			"session",
			from,
			"keeps",
			home.session,
		)
		return nil
	}
	// Read once and share it with every step. At 1.6 GB a read takes about
	// 18 seconds, and by default a hook is cancelled after 60.
	tr, problem := readTranscript(home)
	// Warn with the same lines keel check fails on, but carry on. A record
	// that is behind must not stop the compaction.
	if reasons, _ := staleOf(home, tr, problem); len(reasons) > 0 {
		for _, reason := range reasons {
			fmt.Fprintln(
				out,
				"NO-GO:",
				reason,
				"(seam --hook goes on)",
			)
		}
	}
	if problem != "" {
		// If the transcript cannot be read, each step tries for itself
		// and reports why.
		if err := layout(home, out, false); err != nil {
			return err
		}
		return verbsSeamRest(home, out, clock, nil)
	}
	if err := layoutOf(home, out, false, tr); err != nil {
		return err
	}
	return verbsSeamRest(home, out, clock, tr)
}

// verbsSeamRest does the rest of a seam after the windows are split: missing
// handoffs, then now.md, using tr if it was read.
func verbsSeamRest(
	home *paths,
	out io.Writer,
	clock time.Time,
	tr *transcript.Transcript,
) error {
	for _, number := range verbsUnwritten(home) {
		if err := write(home, out, number); err != nil {
			return err
		}
	}
	if tr == nil {
		return writeNow(home, out, clock, false)
	}
	return writeNowOf(home, out, clock, false, tr)
}

// verbsUnwritten returns, in order, the numbers of windows that have no
// handoff yet.
func verbsUnwritten(home *paths) []int {
	var unwritten []int
	for number := range windows.Have(home.windows) {
		file := filepath.Join(
			home.handoffs,
			fmt.Sprintf("%02d.md", number),
		)
		if _, err := os.Stat(file); os.IsNotExist(err) {
			unwritten = append(unwritten, number)
		}
	}
	sort.Ints(unwritten)
	return unwritten
}

// layout splits the transcript at its compaction boundaries into windows/ and
// summaries/. With list, it only reports which windows exist and which are
// missing.
func layout(home *paths, out io.Writer, list bool) error {
	if err := home.need(); err != nil {
		return err
	}
	path, err := home.find()
	if err != nil {
		return err
	}
	ts, err := scan(path)
	if err != nil {
		return err
	}
	return layoutOf(home, out, list, ts)
}

// layoutOf is layout for a transcript already read.
func layoutOf(
	home *paths,
	out io.Writer,
	list bool,
	ts *transcript.Transcript,
) error {
	first := windows.First(home.windows, ts)
	if list {
		have := windows.Have(home.windows)
		var nums []int
		for number := range have {
			nums = append(nums, number)
		}
		sort.Ints(nums)
		fmt.Fprintf(
			out,
			"%d compactions; windows laid out: %v\n",
			len(ts.Boundaries()),
			nums,
		)
		fmt.Fprintf(
			out,
			"missing: %v\n",
			windows.Missing(home.windows, first,
				len(ts.Boundaries())),
		)
		return nil
	}
	cfg, err := loadConfig(home)
	if err != nil {
		return err
	}
	made, err := windows.Layout(ts, home.root, cfg.Closed(), first)
	if err != nil {
		return err
	}
	fmt.Fprintf(
		out,
		"windows: %d window(s) laid out; %d compactions total\n",
		made,
		len(ts.Boundaries()),
	)
	return nil
}

// replies is an experiment that prints and writes nothing. For the window in
// progress, it pairs the owner's short turns with the turns they answer and
// prints the owner's mid-length turns as samples of register.
//
// It includes every assistant turn in full, so each reply is paired with what
// it really answered. A handoff keeps only the relational ones, shortened.
func replies(home *paths, out io.Writer) error {
	path, err := home.find()
	if err != nil {
		return err
	}
	ts, err := transcript.Scan(path)
	if err != nil {
		return err
	}
	var since time.Time
	if count := len(ts.Boundaries()); count > 0 {
		since = ts.Boundaries()[count-1].At()
	}
	turns := verbsRepliesTurns(ts, since)
	label := "now"
	fmt.Fprintf(
		out,
		"REPLIES (her turns of %d characters or fewer, with the tail "+
			"of the turn before)\n",
		selectors.ShortReply,
	)
	for _, line := range handoff.Replies(turns, label) {
		fmt.Fprintln(out, line)
	}
	fmt.Fprintf(
		out,
		"\nREGISTER SAMPLES (her turns of %d to %d characters)\n",
		selectors.RegisterMin,
		selectors.RegisterMax,
	)
	for _, line := range handoff.RegisterSamples(turns, label) {
		fmt.Fprintln(out, line)
	}
	return nil
}

// verbsRepliesTurns returns the turns of the window in progress with the tool
// calls between them, in transcript order. The owner's short replies are as
// often about what the agent ran as about what it said.
func verbsRepliesTurns(
	ts *transcript.Transcript,
	since time.Time,
) []windows.Turn {
	var turns []windows.Turn
	nextCall := 0
	for _, turn := range ts.Turns() {
		for nextCall < len(ts.Calls()) &&
			ts.Calls()[nextCall].Line() < turn.Line() {
			call := ts.Calls()[nextCall]
			nextCall++
			if call.At().After(since) {
				turns = append(
					turns,
					windows.NewTurn(call.At().In(local()).
						Format("15:04"),
						"assistant", "ran "+call.Name()+
							": "+call.Summary()),
				)
			}
		}
		if !turn.At().After(since) || turn.Who() == transcript.Summary {
			continue
		}
		if turn.Who() == transcript.Operator &&
			strings.HasPrefix(turn.Text(), "[Request interrupted") {
			continue // written by the harness, not the owner
		}
		turns = append(
			turns,
			windows.NewTurn(
				turn.At().In(local()).Format("15:04"),
				turn.Who().String(),
				selectors.Normalise(turn.Text()),
			),
		)
	}
	return turns
}

// themesDir returns the themes directory, next to keel's own state.
func themesDir(home *paths) string {
	return filepath.Join(home.root, "themes")
}

// themesRun implements `keel themes ...`.
func themesRun(
	home *paths,
	out io.Writer,
	args []string,
	budget string,
	clock time.Time,
) error {
	dir := themesDir(home)
	verb := "list"
	var rest []string
	if len(args) > 0 {
		verb = args[0]
		rest = args[1:]
	}
	switch {
	case verb == "list":
		return verbsThemesList(out, dir)
	case verb == "show" && len(rest) > 0:
		return verbsThemesShow(out, dir, rest[0])
	case verb == "open" && len(rest) > 1:
		msg, err := themes.Open(
			dir,
			rest[0],
			strings.Join(rest[1:], " "),
			clock,
		)
		fmt.Fprintln(out, msg)
		return err
	case verb == "touch" && len(rest) > 1:
		msg, err := themes.Touch(
			dir,
			rest[0],
			strings.Join(rest[1:], " "),
			clock,
		)
		fmt.Fprintln(out, msg)
		return err
	case verb == "close" && len(rest) > 0:
		msg, err := themes.Close(dir, rest[0], clock)
		fmt.Fprintln(out, msg)
		return err
	case verb == "find" && len(rest) > 0:
		return verbsThemesFind(out, dir, rest)
	case verb == "wake":
		return verbsThemesWake(out, dir, budget)
	}
	return fmt.Errorf(
		"themes: list | show NAME | open NAME WORDS | touch NAME " +
			"WORDS | close NAME | find WORDS | wake [--budget N]",
	)
}

// verbsThemesList prints one line per theme.
func verbsThemesList(out io.Writer, dir string) error {
	all, err := themes.All(dir)
	if err != nil {
		return err
	}
	for _, theme := range all {
		fmt.Fprintln(out, themes.ListLine(theme))
	}
	return nil
}

// verbsThemesShow prints one theme's file.
func verbsThemesShow(out io.Writer, dir, name string) error {
	raw, err := os.ReadFile(themes.PathFor(dir, name))
	if err != nil {
		return fmt.Errorf("no theme %q", name)
	}
	_, err = out.Write(raw)
	return err
}

// verbsThemesFind prints the themes that match the words, each with its first
// four matching lines.
func verbsThemesFind(out io.Writer, dir string, words []string) error {
	hits, err := themes.Find(dir, words)
	if err != nil {
		return err
	}
	for _, hit := range hits {
		fmt.Fprintf(
			out,
			"\n%s  (%s, touched %s, %d hits)\n",
			hit.Theme().Name(),
			hit.Theme().State(),
			hit.Theme().Touched(),
			hit.Score(),
		)
		for i, line := range hit.Lines() {
			if i == 4 {
				break
			}
			fmt.Fprintf(out, "  %s\n", line)
		}
	}
	return nil
}

// verbsThemesWake prints live themes up to a character budget, 12000 unless
// --budget says otherwise, and prints the count on stderr.
func verbsThemesWake(out io.Writer, dir, given string) error {
	// A budget that is not a number keeps the default.
	budget := 12000
	fmt.Sscanf(given, "%d", &budget)
	text, used, live, err := themes.Wake(dir, budget)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, text)
	fmt.Fprintf(
		os.Stderr,
		"\n[%d characters of %d; %d live themes]\n",
		used,
		budget,
		live,
	)
	return nil
}

// now.md counts as fresh for this long after it is written. The agent may have
// written it by hand, so keel leaves it alone.
const freshFor = 2 * time.Hour

// A window with fewer turns than this is not worth a handoff.
const minTurns = 4

// now writes handoffs/now.md, the handoff for the window in progress, and
// rebuilds the current page. It holds the owner's turns and the agent's
// relational turns since the last compaction. PreCompact hooks and sessions
// about to /clear run it.
func now(home *paths, out io.Writer, clock time.Time) error {
	return writeNow(home, out, clock, true)
}

// writeNow is now with a choice, keepFresh, of whether to keep a mechanical
// now.md younger than freshFor. seam turns it off, because before a compaction
// now.md has to cover the whole window.
//
// A fresh now.md that differs from the new one is then moved to
// now.replaced.md, so it is not lost. An identical one is left alone, so a
// second seam changes nothing. A now.md marked by hand is never touched.
func writeNow(
	home *paths,
	out io.Writer,
	clock time.Time,
	keepFresh bool,
) error {
	if err := home.need(); err != nil {
		return err
	}
	path, err := home.find()
	if err != nil {
		return err
	}
	ts, err := scan(path)
	if err != nil {
		return err
	}
	return writeNowOf(home, out, clock, keepFresh, ts)
}

// writeNowOf is writeNow for a transcript already read.
func writeNowOf(
	home *paths,
	out io.Writer,
	clock time.Time,
	keepFresh bool,
	ts *transcript.Transcript,
) error {
	win, since, err := verbsNowWindow(home, ts)
	if err != nil {
		return err
	}
	if len(win) < minTurns {
		logf(out, "current window too short", "turns", len(win))
		return nil
	}
	nowf := filepath.Join(home.handoffs, "now.md")
	old, kept, fresh := verbsNowKept(out, clock, keepFresh, nowf)
	if kept {
		return current(home, out)
	}
	body := strings.Join(verbsNowBlocks(win), "\n")
	label := verbsNowLabel(since)
	page := handoff.Mechanical(windows.Parse(body), label)
	if !keepFresh && old != nil {
		if string(old) == page {
			logf(out, "now.md unchanged")
			return current(home, out)
		}
		if fresh {
			err := verbsNowReplaced(home, out, nowf)
			if err != nil {
				return err
			}
		}
	}
	if err := atomic(nowf, []byte(page)); err != nil {
		return err
	}
	// "bytes" is a character count, as Python's len() gave. The key keeps
	// its name so the PreCompact hook's note reads the same.
	logf(
		out,
		"handoff written (mechanical)",
		"label",
		label,
		"bytes",
		selectors.Len(page),
	)
	return current(home, out)
}

// verbsNowWindow returns the turns of the window in progress and the time of
// the compaction that opened it, which is zero if there has been none.
func verbsNowWindow(
	home *paths,
	ts *transcript.Transcript,
) ([]transcript.Turn, time.Time, error) {
	var since time.Time
	// Use the live branch only. Windows left by a rewind are still in the
	// file but are not part of the current session.
	ts = ts.Live()
	cfg, err := loadConfig(home)
	if err != nil {
		return nil, since, err
	}
	if count := len(ts.Boundaries()); count > 0 {
		since = ts.Boundaries()[count-1].At()
	}
	return verbsWindowTurns(ts, since, cfg.Closed()), since, nil
}

// verbsNowLabel names the window in progress for its handoff. With no
// compaction yet, it says "since session start".
func verbsNowLabel(since time.Time) string {
	if since.IsZero() {
		return "now (since session start)"
	}
	return fmt.Sprintf(
		"now (since %s)",
		since.In(local()).Format("01-02 15:04"),
	)
}

// verbsWindowTurns returns the turns after the last boundary, leaving out
// summaries and anything in a closed period.
func verbsWindowTurns(
	ts *transcript.Transcript,
	since time.Time,
	closed []windows.Period,
) []transcript.Turn {
	var win []transcript.Turn
	for _, turn := range ts.Turns() {
		if turn.At().After(since) && turn.Who() != transcript.Summary &&
			!windows.InClosed(turn.At(), closed) {
			win = append(win, turn)
		}
	}
	return win
}

// verbsNowKept reads now.md and reports whether to keep it, logging why. It is
// kept if the agent wrote it by hand, or if it is fresh and keepFresh is set.
// fresh reports that it is recent but is not being kept.
//
// old holds the contents, or nil if there is no now.md.
func verbsNowKept(
	out io.Writer,
	clock time.Time,
	keepFresh bool,
	nowf string,
) (old []byte, kept, fresh bool) {
	old, err := os.ReadFile(nowf)
	if err != nil {
		return old, false, false
	}
	first := strings.SplitN(string(old), "\n", 2)[0]
	// A first line saying "by hand" marks the agent's own now.md, which is
	// never overwritten. keel's mechanical header also says "by hand", so
	// it has to be excluded or keel would never refresh its own file.
	if strings.Contains(first, "by hand") &&
		!strings.Contains(first, "(mechanical;") {
		logf(out, "now.md is the agent's, by hand; kept")
		return old, true, false
	}
	info, err := os.Stat(nowf)
	if err != nil || clock.Sub(info.ModTime()) >= freshFor {
		return old, false, false
	}
	if !keepFresh {
		return old, false, true
	}
	logf(
		out,
		"now.md is fresh (the agent may have written it by hand); kept",
		"age_min",
		int(clock.Sub(info.ModTime()).Minutes()),
	)
	return old, true, false
}

// verbsNowBlocks turns the window's turns into handoff blocks. The owner's
// long typed turns are kept whole and others are cut to 700 characters. The
// agent's relational turns are cut to 600.
func verbsNowBlocks(win []transcript.Turn) []string {
	var blocks []string
	for _, turn := range win {
		switch turn.Who() {
		case transcript.Operator:
			// Very long typed turns stay whole. Others are cut to
			// 700.
			body := turn.Text()
			typed := selectors.TypedAtLength(body) ||
				selectors.Len(body) >= 1500
			if !typed {
				body = selectors.Truncate(body, 700)
			}
			blocks = append(
				blocks,
				windows.Block(turn.At(), "OPERATOR", body),
			)
		case transcript.Assistant:
			if selectors.Meta().MatchString(
				selectors.Truncate(turn.Text(), 1500),
			) {
				blocks = append(
					blocks,
					windows.Block(
						turn.At(),
						"assistant",
						selectors.Truncate(
							turn.Text(),
							600,
						),
					),
				)
			}
		}
	}
	return blocks
}

// verbsNowReplaced moves a fresh now.md to now.replaced.md, making way for the
// new one without losing the old.
func verbsNowReplaced(home *paths, out io.Writer, nowf string) error {
	replaced := filepath.Join(home.handoffs, "now.replaced.md")
	if err := disk.Rename(nowf, replaced); err != nil {
		return err
	}
	logf(
		out,
		"fresh now.md replaced; the old one is now.replaced.md",
	)
	return nil
}
