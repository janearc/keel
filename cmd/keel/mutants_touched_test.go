package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// touchedRun runs the touched command and returns its output and error.
func touchedRun(t *testing.T, home *paths, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := touched(home, &out, args, time.Now())
	return out.String(), err
}

// TestTouchedHomeUnknown checks that with no home directory, touched says so
// and does not guess.
func TestTouchedHomeUnknown(t *testing.T) {
	home, target := setupTouched(t)
	t.Setenv("HOME", "")
	_, err := touchedRun(t, home, target)
	if err == nil || !strings.Contains(err.Error(), "home directory") {
		t.Errorf("no home: %v", err)
	}
}

// TestTouchedBadWindow checks that a time window needs two timestamps that
// parse.
func TestTouchedBadWindow(t *testing.T) {
	home, target := setupTouched(t)
	if _, err := touchedRun(t, home, target, "2026-10-09 13:00"); err == nil {
		t.Error("a window of one stamp must be refused")
	}
	_, err := touchedRun(t, home, target, "noon", "later")
	if err == nil {
		t.Error("stamps that are not times must be refused")
	}
}

// TestTouchedNoTranscript checks that a missing transcript is an error that
// says why.
func TestTouchedNoTranscript(t *testing.T) {
	home := setupRecord(t)
	_, err := touchedRun(t, home, "/etc/hosts")
	if err == nil || !strings.HasPrefix(err.Error(), "touched: ") {
		t.Errorf("no transcript: %v", err)
	}
}

// TestTouchedCounts checks the counts of calls on the live branch and on
// abandoned ones, with and without a time window.
func TestTouchedCounts(t *testing.T) {
	home, target := setupTouched(t)
	out, err := touchedRun(t, home, target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\n  2 on the live branch, 1 on ") {
		t.Errorf("whole transcript:\n%s", out)
	}
	out, err = touchedRun(t, home, target,
		"2026-10-09 13:27", "2026-10-09 13:28")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\n  1 on the live branch, 1 on ") ||
		strings.Contains(out, "none:") {
		t.Errorf("one live, one dead:\n%s", out)
	}
}

// TestTouchedSubagentWindow checks that subagent calls are counted only when
// they fall in the time window.
func TestTouchedSubagentWindow(t *testing.T) {
	home, target := setupTouched(t)
	out, _ := touchedRun(t, home, target,
		"2026-10-09 13:00", "2026-10-09 13:30")
	if !strings.Contains(out, "subagents: 1 transcripts read, "+
		"0 calls name it.") || strings.Contains(out, "agent-abc") {
		t.Errorf("window before the subagent:\n%s", out)
	}
	out, _ = touchedRun(t, home, target,
		"2026-10-09 13:50", "2026-10-09 14:10")
	if !strings.Contains(out, "1 calls name it.") ||
		!strings.Contains(out, "agent-abc.jsonl line 1") {
		t.Errorf("window on the subagent:\n%s", out)
	}
}

// TestTouchedSubagentUnreadable checks that an unreadable subagent transcript
// is named and skipped.
func TestTouchedSubagentUnreadable(t *testing.T) {
	home, target := setupTouched(t)
	tr, _ := readTranscript(home)
	file := subagentFiles(tr.Path())[0]
	os.Chmod(file, 0)
	defer os.Chmod(file, 0o600)
	if opened, err := os.Open(file); err == nil {
		opened.Close()
		t.Skip("permissions are not enforced here")
	}
	out, err := touchedRun(t, home, target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "subagent "+filepath.Base(file)+
		": not read: ") || !strings.Contains(out, "0 calls name it.") {
		t.Errorf("unreadable subagent:\n%s", out)
	}
}

// TestTouchedTimeUnknown checks that a call with no timestamp prints as time
// unknown.
func TestTouchedTimeUnknown(t *testing.T) {
	home, target := setupTouched(t)
	tr, _ := readTranscript(home)
	bare := `{"parentUuid":null,"type":"assistant","message":` +
		`{"role":"assistant","content":[{"type":"tool_use",` +
		`"id":"toolu_7","name":"Bash","input":{"command":"cat ` +
		target + `"}}]},"uuid":"` + uuidN(20) + `"}` + "\n"
	file, err := os.OpenFile(tr.Path(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	file.WriteString(bare)
	file.Close()
	out, err := touchedRun(t, home, target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "time unknown ") ||
		strings.Contains(out, "0001-01-01") {
		t.Errorf("no timestamp:\n%s", out)
	}
}
