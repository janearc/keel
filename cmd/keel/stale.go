package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/janearc/keel/transcript"
)

// The staleness rule: the by-hand handoff and the live themes must be newer
// than the last compaction, or the next session starts without a window it
// never saw.
//
// keel check fails on it, and seam --hook prints the same line and carries on.
// If the transcript cannot be read, the rule does not run and says so once.

var writtenByHand = regexp.MustCompile(
	`written by hand (\d{4}-\d{2}-\d{2} \d{2}:\d{2})`,
)

// handoffWritten returns when a handoff file was written: the timestamp on its
// first line if there is one, or else the file's modification time.
func handoffWritten(path string) (time.Time, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, false
	}
	if raw, err := os.ReadFile(path); err == nil {
		first := strings.SplitN(string(raw), "\n", 2)[0]
		match := writtenByHand.FindStringSubmatch(first)
		if match != nil {
			at, err := mainParseLocal("2006-01-02 15:04", match[1])
			if err == nil {
				return at, true
			}
		}
	}
	return info.ModTime(), true
}

// stale returns why the record is behind the transcript, or a note if the rule
// could not run.
func stale(home *paths) (reasons []string, note string) {
	tr, problem := readTranscript(home)
	return staleOf(home, tr, problem)
}

// staleOf is stale for a transcript already read, or for the problem that
// prevented reading it.
func staleOf(home *paths, tr *transcript.Transcript,
	problem string) (reasons []string, note string) {
	if problem != "" {
		return nil, "the handoff-age rule did not run: " + problem
	}
	live := tr.Live()
	if len(live.Boundaries()) == 0 {
		return nil, ""
	}
	last := live.Boundaries()[len(live.Boundaries())-1].At()
	when := last.In(local()).Format("2006-01-02 15:04 MST")
	handoff := filepath.Join(wakeDir(home), "HANDOFF.md")
	if written, ok := handoffWritten(handoff); ok &&
		written.Before(last) {
		reasons = append(
			reasons,
			fmt.Sprintf(
				staleHandoff,
				written.In(local()).
					Format("2006-01-02 15:04 MST"),
				when,
			),
		)
	}
	day := last.In(local()).Format("2006-01-02")
	liveThemes, err := mainLiveThemes(home)
	if err != nil {
		return reasons, "the themes rule did not run: " + err.Error()
	}
	touched := false
	for _, theme := range liveThemes {
		if theme.Touched() >= day {
			touched = true
			break
		}
	}
	if !touched {
		reasons = append(
			reasons,
			fmt.Sprintf(
				staleThemes,
				when,
				len(liveThemes),
			),
		)
	}
	return reasons, ""
}

// The two failure messages of the staleness rule.
const staleHandoff = "HANDOFF.md was written %s, before the last compaction " +
	"at %s: the next session would wake on a window it never saw. write " +
	"it again by hand"

const staleThemes = "no live theme has been touched since the last " +
	"compaction at %s (%d live): keel themes touch NAME for what moved"
