package main

import (
	"context"
	"fmt"
	"github.com/janearc/keel/windows"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/janearc/keel/ledger"
	"github.com/janearc/keel/themes"
)

// receipt reports what a span of time left on disk, formatted as the "## what"
// section of a ledger entry, typically for a discarded span.
//
// It reads the keel record and git history, never the transcript, which the
// harness rewrites on a rewind. A source it cannot read is reported and
// skipped.

// receiptSlack widens the span at both ends, as ledger.Covers does. A person
// writes the times in an entry and the harness writes those in the record, so
// a window closed 49 seconds after "to" still belongs to the span.
const receiptSlack = ledger.Slack

// gitTimeout bounds each git log, so a stuck tree cannot hang the command.
const gitTimeout = 20 * time.Second

// receipt implements the receipt command.
func receipt(
	home *paths,
	out io.Writer,
	from, to time.Time,
	clock time.Time,
) error {
	loc := local()
	fmt.Fprintf(
		out,
		"## what (receipt, %s to %s, session %s, computed %s)\n\n",
		from.In(loc).Format("2006-01-02 15:04"),
		to.In(loc).Format("2006-01-02 15:04 MST"),
		orNone(short(home.session, 8)),
		clock.In(loc).Format("2006-01-02 15:04"),
	)
	from, to = from.Add(-receiptSlack), to.Add(receiptSlack)
	receiptSection(
		out,
		"windows and handoffs",
		receiptWindows(home, from, to),
	)
	receiptSection(
		out,
		"themes touched (by date; the day, not the hour)",
		receiptThemes(home, from, to),
	)
	asks := filepath.Join(home.root, "asks")
	receiptSection(
		out,
		"asks recorded",
		stampedFiles(asks, "*.md", from, to),
	)
	receiptSection(
		out,
		"handshakes recorded",
		stampedFiles(hsDir(home), "*.json", from, to),
	)
	receiptCommits(home, out, from, to)
	return nil
}

// receiptSection prints a titled list of lines, or nothing if it is empty.
func receiptSection(out io.Writer, title string, lines []string) {
	if len(lines) > 0 {
		fmt.Fprintf(
			out,
			"%s:\n%s\n\n",
			title,
			strings.Join(lines, "\n"),
		)
	}
}

// receiptWindows lists the windows that closed in the span, according to the
// window file headers, with each one's handoff and summary.
func receiptWindows(home *paths, from, to time.Time) []string {
	var lines []string
	for _, file := range windows.Files(home.windows, "-window.md") {
		closed, ok := windows.ClosedAt(file.Path)
		if !ok || closed.Before(from) || closed.After(to) {
			continue
		}
		number := file.Name
		handoff := "no handoff"
		handoffFile := filepath.Join(home.handoffs, number+".md")
		if _, err := os.Stat(handoffFile); err == nil {
			handoff = "handoff " + number + ".md"
		}
		summary, trigger := "no summary", "trigger unknown"
		pattern := filepath.Join(home.root, "summaries", number+"-*.md")
		if matches, _ := filepath.Glob(pattern); len(
			matches,
		) > 0 {
			summary = filepath.Base(matches[0])
			if head, err := os.ReadFile(matches[0]); err == nil {
				first := firstLine(string(head))
				_, after, ok := strings.Cut(first, "trigger ")
				fields := strings.Fields(after)
				if ok && len(fields) > 0 {
					trigger = fields[0]
				}
			}
		}
		lines = append(
			lines,
			fmt.Sprintf(
				"- window %s closed %s (%s); %s; %s",
				number,
				closed.In(local()).Format("2006-01-02 15:04"),
				trigger,
				handoff,
				summary,
			),
		)
	}
	return lines
}

// receiptThemes returns the dated theme lines that fall on a day in the span.
func receiptThemes(home *paths, from, to time.Time) []string {
	all, err := themes.All(themesDir(home))
	if err != nil {
		return []string{"- themes not read: " + err.Error()}
	}
	var lines []string
	fromDay, toDay := from.In(local()).
		Format("2006-01-02"),
		to.In(local()).
			Format("2006-01-02")
	for _, theme := range all {
		for _, line := range strings.Split(theme.Body(), "\n") {
			if len(line) >= 12 && strings.HasPrefix(line, "- ") &&
				line[2:12] >= fromDay &&
				line[2:12] <= toDay {
				lines = append(
					lines,
					fmt.Sprintf(
						"- %s: %s",
						theme.Name(),
						strings.TrimSpace(line[2:]),
					),
				)
			}
		}
	}
	return lines
}

// stampedFiles lists the files in a directory whose names start with a
// timestamp in the span.
func stampedFiles(dir, pattern string, from, to time.Time) []string {
	files, _ := filepath.Glob(filepath.Join(dir, pattern))
	var lines []string
	for _, file := range files {
		name := filepath.Base(file)
		if len(name) < 15 {
			continue
		}
		at, err := time.ParseInLocation(
			"20060102-150405",
			name[:15],
			local(),
		)
		if err != nil || at.Before(from) || at.After(to) {
			continue
		}
		lines = append(lines, "- "+name)
	}
	return lines
}

// receiptCommits lists the commits signed by this session on every branch of
// the trees named in config.yml. A tree that is missing or does not respond is
// reported and skipped.
func receiptCommits(home *paths, out io.Writer, from, to time.Time) {
	cfg, err := loadConfig(home)
	if err != nil {
		fmt.Fprintf(out, "trees: config.yml not read: %v\n\n", err)
		return
	}
	signature := "jm/" + short(home.session, 8)
	if len(cfg.Trees()) == 0 {
		fmt.Fprintf(
			out,
			noTreesLine,
			signature,
		)
		return
	}
	for _, tree := range cfg.Trees() {
		receiptCommitsOf(out, tree, signature, from, to)
	}
	fmt.Fprintln(out)
}

// receiptCommitsOf lists this session's commits in one tree during the span, or
// says why it could not.
func receiptCommitsOf(
	out io.Writer,
	tree, signature string,
	from, to time.Time,
) {
	if _, err := os.Stat(filepath.Join(tree, ".git")); err != nil {
		fmt.Fprintf(
			out,
			"tree %s: not a git working tree here; skipped\n",
			tree,
		)
		return
	}
	result, err := receiptGitLog(tree, signature, from, to)
	if err != nil {
		fmt.Fprintf(
			out,
			"tree %s: git log failed or timed out: %v\n",
			tree,
			err,
		)
		return
	}
	found := strings.TrimSpace(string(result))
	if found == "" {
		fmt.Fprintf(
			out,
			"tree %s: no commits signed %s in the span\n",
			tree,
			signature,
		)
		return
	}
	fmt.Fprintf(out, "tree %s, commits signed %s:\n", tree, signature)
	for _, line := range strings.Split(found, "\n") {
		fmt.Fprintf(out, "- %s\n", line)
	}
}

// receiptGitLog runs git log on every branch of a tree for commits in the span
// that carry the signature. It gives up after gitTimeout.
func receiptGitLog(
	tree, signature string,
	from, to time.Time,
) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	args := []string{"-C", tree, "log", "--all",
		"--since=" + from.Format(time.RFC3339),
		"--until=" + to.Format(time.RFC3339),
		"--grep=" + signature, "--format=%h  %ci  %s"}
	return exec.CommandContext(ctx, "git", args...).Output()
}

// receiptArgs reads the span from a ledger entry file, or from two times given
// as "2026-10-09 14:10" (two arguments each) or RFC 3339.
func receiptArgs(args []string) (from, to time.Time, err error) {
	if len(args) == 1 && strings.HasSuffix(args[0], ".md") {
		entries, _ := ledger.Read(filepath.Dir(args[0]))
		for _, entry := range entries {
			name := filepath.Base(entry.Path())
			if name == filepath.Base(args[0]) {
				return entry.From(), entry.To(), nil
			}
		}
		return from, to, fmt.Errorf(
			"%s is not a ledger entry keel can read (keel seams "+
				"says why)",
			args[0],
		)
	}
	stamps, err := stampsIn(args)
	if err != nil {
		return from, to, err
	}
	if len(stamps) != 2 {
		return from, to, fmt.Errorf(
			"receipt needs FROM TO (2026-10-09 14:10 2026-10-10 "+
				"15:40), or a ledger entry file; got %d times",
			len(stamps),
		)
	}
	if stamps[1].Before(stamps[0]) {
		return from, to, fmt.Errorf("receipt: TO is before FROM")
	}
	return stamps[0], stamps[1], nil
}

// stampsIn parses the times in receipt's arguments, each one or two words long.
func stampsIn(args []string) ([]time.Time, error) {
	fields := strings.Fields(strings.Join(args, " "))
	var stamps []time.Time
	// taken skips a field already consumed as the second word of a time. A
	// range loop visits each field once, so no edit here can make it loop
	// forever, which decrementing a loop counter could.
	taken := false
	for index, field := range fields {
		if taken {
			taken = false
			continue
		}
		if index+1 < len(fields) {
			two := field + " " + fields[index+1]
			if parsed, err := stampOf(two); err == nil {
				stamps = append(stamps, parsed)
				taken = true
				continue
			}
		}
		parsed, err := stampOf(field)
		if err != nil {
			return nil, err
		}
		stamps = append(stamps, parsed)
	}
	return stamps, nil
}

// noTreesLine is printed when config.yml names no trees.
const noTreesLine = "trees: none named in config.yml (add `trees:` with the " +
	"working trees to search for commits signed %s)\n\n"
