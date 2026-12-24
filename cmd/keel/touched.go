package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/janearc/keel/transcript"
)

// touched answers "did anything write to my file?" from the record, never from
// memory. It lists every tool call whose input names the path, in the
// transcript and in the session's subagent transcripts.
//
// After a compaction an agent may deny a write it no longer remembers, and
// this search settles it. It reads the transcript twice, once to find the live
// branch and once here, which takes a few seconds.

// pathForms lists the ways to spell an absolute path under the user's home: as
// given, and with ~, $HOME or ${HOME}. It duplicates fence.Forms so that keel
// and fence stay separate, so any change to one must be made to the other.
func pathForms(path, userHome string) []string {
	path = filepath.Clean(path)
	forms := []string{path}
	userHome = filepath.Clean(userHome)
	if userHome == "" || userHome == "." ||
		!strings.HasPrefix(path, userHome+"/") {
		return forms
	}
	rel := strings.TrimPrefix(path, userHome)
	for _, prefix := range []string{"~", "$HOME", "${HOME}"} {
		forms = append(forms, prefix+rel)
	}
	return forms
}

// subagentFiles returns the session's subagent transcripts, which the harness
// stores next to the main one.
func subagentFiles(transcriptPath string) []string {
	dir := strings.TrimSuffix(transcriptPath, ".jsonl")
	pattern := filepath.Join(dir, "subagents", "agent-*.jsonl")
	files, _ := filepath.Glob(pattern)
	return files
}

// touchedSpan is the time span a touched report is limited to. The zero value
// means the whole transcript.
type touchedSpan struct {
	from, to time.Time
}

// holds reports whether a time falls in the span.
func (span touchedSpan) holds(at time.Time) bool {
	return span.from.IsZero() ||
		(!at.Before(span.from) && !at.After(span.to))
}

// describe formats the span in the owner's time zone for the report header.
func (span touchedSpan) describe() string {
	if span.from.IsZero() {
		return "the whole transcript"
	}
	return span.from.In(local()).Format("2006-01-02 15:04") + " to " +
		span.to.In(local()).Format("2006-01-02 15:04 MST")
}

// touched implements the command. It takes PATH, plus FROM and TO to limit it.
func touched(home *paths, out io.Writer, args []string, clock time.Time) error {
	if len(args) == 0 {
		return fmt.Errorf("touched needs a PATH, " +
			"and FROM TO for a window")
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("touched: home directory unknown: %v", err)
	}
	target := args[0]
	if strings.HasPrefix(target, "~/") {
		target = userHome + target[1:]
	}
	var span touchedSpan
	if len(args) > 1 {
		var err error
		if span.from, span.to, err = receiptArgs(args[1:]); err != nil {
			return err
		}
	}
	tr, problem := readTranscript(home)
	if problem != "" {
		return fmt.Errorf("touched: %s", problem)
	}
	forms := pathForms(target, userHome)
	mentions, err := transcript.Mentions(tr.Path(), forms)
	if err != nil {
		return err
	}
	session := mainShortOrNone(home.session, 8)
	fmt.Fprintf(out, "touched %s  session %s  (%s)\n", target,
		session, span.describe())
	live, dead := touchedMain(out, tr, mentions, span)
	if live+dead == 0 {
		fmt.Fprintf(out, "  none: no tool call in the transcript "+
			"names it in these spellings: %s. (a relative path "+
			"after a cd would not be found.)\n",
			strings.Join(forms, ", "))
	} else {
		fmt.Fprintf(out, "  %d on the live branch, %d on branches "+
			"a rewind left behind.\n", live, dead)
	}
	touchedSubagents(out, tr.Path(), forms, span)
	return nil
}

// touchedMain prints each mention in the span from the main transcript, and
// returns how many are on the live branch and how many a rewind left behind.
func touchedMain(out io.Writer, tr *transcript.Transcript,
	mentions []transcript.Mention, span touchedSpan) (live, dead int) {
	alive := tr.Alive()
	for _, mention := range mentions {
		if !span.holds(mention.At()) {
			continue
		}
		tag := ""
		if alive(mention.Line()) {
			live++
		} else {
			dead++
			tag = "  (left behind by a rewind)"
		}
		fmt.Fprintf(out, "  %s  line %d  %-9s %s%s\n",
			stampOr(mention.At()), mention.Line(), mention.Tool(),
			mention.Snippet(), tag)
	}
	return live, dead
}

// touchedSubagents prints each mention in the span from the session's subagent
// transcripts, and how many transcripts it read.
func touchedSubagents(out io.Writer, transcriptPath string,
	forms []string, span touchedSpan) {
	files := subagentFiles(transcriptPath)
	count := 0
	for _, file := range files {
		ms, err := transcript.Mentions(file, forms)
		if err != nil {
			fmt.Fprintf(out, "  subagent %s: not read: %v\n",
				filepath.Base(file), err)
			continue
		}
		for _, mention := range ms {
			if !span.holds(mention.At()) {
				continue
			}
			count++
			fmt.Fprintf(out, "  %s  %s line %d  %-9s %s\n",
				stampOr(mention.At()), filepath.Base(file),
				mention.Line(), mention.Tool(),
				mention.Snippet())
		}
	}
	fmt.Fprintf(out, "  subagents: %d transcripts read, "+
		"%d calls name it.\n", len(files), count)
}

// stampOr formats a time in the owner's time zone, or returns "time unknown"
// for a record without one.
func stampOr(at time.Time) string {
	if at.IsZero() {
		return "time unknown         "
	}
	return at.In(local()).Format("2006-01-02 15:04 MST")
}
