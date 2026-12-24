package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The tests below cover what mutation testing found untested after branches
// were merged, and pin defects those tests found.

// mergeSameLineFixture has an agent record that is both a turn and a tool
// call. The call is ordered after the turn's text, not before it.
const mergeSameLineFixture = `{"type":"user","timestamp":"2026-10-08T07:03:00.000Z","message":{"role":"user","content":"do it"}}
{"type":"assistant","timestamp":"2026-10-08T07:03:10.000Z","message":{"role":"assistant","content":[{"type":"text","text":"running it now"},{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls","description":"List the files"}}]}}
{"type":"user","timestamp":"2026-10-08T07:03:20.000Z","message":{"role":"user","content":"ok"}}
`

func TestMergeRepliesCallOnTheTurnsLine(t *testing.T) {
	home := setup(t, mergeSameLineFixture)
	var out bytes.Buffer
	if err := replies(home, &out); err != nil {
		t.Fatal(err)
	}
	var reply string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "J ") && strings.Contains(line, "ok") {
			reply = line
		}
	}
	if !strings.Contains(reply, "ran Bash") {
		t.Errorf("her ok answers the call, which came after the words "+
			"on the same line:\n%s", out.String())
	}
}

func TestMergeReceiptTriggerWithNothingAfter(t *testing.T) {
	home := setup(t, sessionFixture)
	if err := os.MkdirAll(home.windows, 0o755); err != nil {
		t.Fatal(err)
	}
	receiptWindowFile(t, home, "01", "2026-10-10T07:00:00+00:00")
	receiptWrite(
		t,
		filepath.Join(home.root, "summaries", "01-20261010-070000.md"),
		"<!-- compaction summary 1 of 1, written 2026-10-10, trigger \n"+
			"body\n",
	)
	out := receiptRun(t, home)
	if !strings.Contains(out, "trigger unknown") {
		t.Errorf("a line that ends in the word names no trigger:\n%s", out)
	}
	receiptWrite(
		t,
		filepath.Join(home.root, "summaries", "01-20261010-070000.md"),
		"<!-- compaction summary 1 of 1, written 2026-10-10, trigger auto\n"+
			"body\n",
	)
	if out := receiptRun(t, home); !strings.Contains(out, "(auto)") {
		t.Errorf("one word after the trigger is the trigger:\n%s", out)
	}
}

// TestMergeNeedVorrhSaysHow checks that with no vorrh, the error says how to
// name one.
func TestMergeNeedVorrhSaysHow(t *testing.T) {
	t.Setenv("KEEL_VORRH", "")
	t.Setenv("HOME", t.TempDir())
	if _, err := needVorrh(); err == nil ||
		!strings.Contains(err.Error(), "no vorrh: set KEEL_VORRH") {
		t.Errorf("no vorrh: %v", err)
	}
}

// TestMergeNowLabelWithoutACompaction checks that before any compaction, the
// window in progress is labelled from the start of the session.
func TestMergeNowLabelWithoutACompaction(t *testing.T) {
	if got := verbsNowLabel(time.Time{}); got != "now (since session start)" {
		t.Errorf("%q", got)
	}
	since := time.Date(2026, 10, 8, 15, 4, 0, 0, time.UTC)
	if got := verbsNowLabel(since); got != "now (since 10-08 08:04)" {
		t.Errorf("%q", got)
	}
}
