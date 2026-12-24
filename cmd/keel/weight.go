package main

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/janearc/keel/transcript"
)

// weight shows what filled a window: its largest tool results, the tool that
// produced each and their size. A compaction is mostly tool results, and
// knowing which ones are large shows what to trim.
//
// Byte counts come from the record. Token counts are estimated as bytes over
// four, and the output says so.

// span is one window of the live branch, between two boundaries.
type span struct {
	label    string
	from, to time.Time
}

// spansOf returns the windows of the live branch. Window k is between boundary
// k-1 and boundary k, and "now" follows the last one.
func spansOf(live *transcript.Transcript) []span {
	var spans []span
	for index, boundary := range live.Boundaries() {
		var from time.Time
		if index > 0 {
			from = live.Boundaries()[index-1].At()
		}
		name := fmt.Sprintf("w%02d", index+1)
		spans = append(spans, span{name, from, boundary.At()})
	}
	var last time.Time
	if count := len(live.Boundaries()); count > 0 {
		last = live.Boundaries()[count-1].At()
	}
	return append(spans, span{"now", last, time.Now().Add(24 * time.Hour)})
}

// resultsIn returns the tool results in one span, largest first.
func resultsIn(live *transcript.Transcript, window span) []transcript.Result {
	var results []transcript.Result
	for _, result := range live.Results() {
		when := result.At()
		if when.After(window.from) && !when.After(window.to) {
			results = append(results, result)
		}
	}
	sort.Slice(
		results,
		func(i, k int) bool {
			return results[i].Bytes() > results[k].Bytes()
		},
	)
	return results
}

// totalBytes adds up the sizes of the results.
func totalBytes(results []transcript.Result) int {
	total := 0
	for _, result := range results {
		total += result.Bytes()
	}
	return total
}

// weightAll prints one line per window: result count, bytes and the largest.
func weightAll(
	out io.Writer,
	live *transcript.Transcript,
	names map[string]transcript.Call,
) {
	fmt.Fprintf(out, "window  results  bytes       ~tokens   largest\n")
	for _, window := range spansOf(live) {
		results := resultsIn(live, window)
		largest := ""
		if len(results) > 0 {
			call := names[results[0].ToolUseID()]
			tool := orNone(call.Name())
			largest = fmt.Sprintf(
				"%s %s (%s)",
				commas(results[0].Bytes()),
				tool,
				cut(call.Summary(), 50),
			)
		}
		fmt.Fprintf(
			out,
			"%-7s %7d  %10s  %8s   %s\n",
			window.label,
			len(results),
			commas(totalBytes(results)),
			commas(totalBytes(results)/4),
			largest,
		)
	}
}

// weightOne prints the 20 largest results in one window.
func weightOne(
	out io.Writer,
	live *transcript.Transcript,
	names map[string]transcript.Call,
	window span,
) {
	results := resultsIn(live, window)
	fmt.Fprintf(
		out,
		"%s: %d tool results, %s bytes, about %s tokens (bytes over "+
			"four)\n",
		window.label,
		len(results),
		commas(totalBytes(results)),
		commas(totalBytes(results)/4),
	)
	fmt.Fprintf(
		out,
		"  bytes      ~tokens  at     tool      what was asked\n",
	)
	for index, result := range results {
		if index == 20 {
			break
		}
		call := names[result.ToolUseID()]
		tool := orNone(call.Name())
		fmt.Fprintf(
			out,
			"  %-10s %-8s %s  %-9s %s\n",
			commas(result.Bytes()),
			commas(result.Bytes()/4),
			result.At().In(local()).Format("15:04"),
			tool,
			cut(call.Summary(), 70),
		)
	}
}

// weight implements the weight command.
func weight(home *paths, out io.Writer, which string) error {
	tr, problem := readTranscript(home)
	if problem != "" {
		return fmt.Errorf("weight: %s", problem)
	}
	live := tr.Live()
	names := map[string]transcript.Call{}
	for _, call := range tr.Calls() {
		if call.ID() != "" {
			names[call.ID()] = call
		}
	}
	if which == "--all" {
		weightAll(out, live, names)
		return nil
	}
	spans := spansOf(live)
	for _, window := range spans {
		if window.label == which ||
			(which == "" && window.label == "now") {
			weightOne(out, live, names, window)
			return nil
		}
	}
	number, err := strconv.Atoi(strings.TrimPrefix(which, "w"))
	if err == nil &&
		number >= 1 &&
		number < len(spans) {
		weightOne(out, live, names, spans[number-1])
		return nil
	}
	return fmt.Errorf(
		"weight: no window %q (1 to %d, or now, or --all)",
		which,
		len(spans)-1,
	)
}

// cut shortens text to limit runes, adding an ellipsis.
func cut(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "..."
}
