package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// weightRec builds a transcript one record at a time, each a child of the one
// before, so all of it is the live branch.
type weightRec struct {
	lines []string
	prev  string
	count int
}

// weightStamp formats a time as the transcript does.
func weightStamp(at time.Time) string {
	return at.UTC().Format("2006-01-02T15:04:05.000Z")
}

// weightDay returns a time on October 9.
func weightDay(clock string) time.Time {
	at, err := time.Parse("2006-01-02 15:04", "2026-10-09 "+clock)
	if err != nil {
		panic(err)
	}
	return at
}

// add appends a record with the given type and message body.
func (rec *weightRec) add(typ string, at time.Time, tail string) {
	rec.count++
	id := uuidN(rec.count)
	parent := ""
	if rec.prev != "" {
		parent = `,"parentUuid":"` + rec.prev + `"`
	}
	rec.lines = append(rec.lines, `{"type":"`+typ+`","timestamp":"`+
		weightStamp(at)+`",`+tail+`,"uuid":"`+id+`"`+parent+`}`)
	rec.prev = id
}

// boundary appends a compaction.
func (rec *weightRec) boundary(at time.Time) {
	rec.count++
	id := uuidN(rec.count)
	rec.lines = append(rec.lines, `{"type":"system","subtype":`+
		`"compact_boundary","timestamp":"`+weightStamp(at)+
		`","compactMetadata":{"trigger":"auto"},"uuid":"`+id+
		`","logicalParentUuid":"`+rec.prev+`"}`)
	rec.prev = id
}

// call appends an assistant record that calls one tool.
func (rec *weightRec) call(at time.Time, id, name, what string) {
	rec.add("assistant", at, `"message":{"role":"assistant","content":`+
		`[{"type":"tool_use","id":"`+id+`","name":"`+name+
		`","input":{"description":"`+what+`"}}]}`)
}

// result appends a user record with a tool result, padded so that its line is
// exactly size bytes including the newline.
func (rec *weightRec) result(at time.Time, id string, size int) {
	build := func(pad string) string {
		rec.count++
		defer func() { rec.count-- }()
		return `{"type":"user","timestamp":"` + weightStamp(at) +
			`","message":{"role":"user","content":[{"type":"tool_result",` +
			`"tool_use_id":"` + id + `","content":"` + pad +
			`"}]},"uuid":"` + uuidN(rec.count) + `","parentUuid":"` +
			rec.prev + `"}`
	}
	pad := size - 1 - len(build(""))
	if pad < 0 {
		panic("weight fixture: result too small")
	}
	line := build(strings.Repeat("x", pad))
	rec.count++
	rec.lines = append(rec.lines, line)
	rec.prev = uuidN(rec.count)
}

// weightHome writes the transcript and returns the record.
func weightHome(t *testing.T, rec *weightRec) *paths {
	t.Helper()
	root := t.TempDir()
	projects := t.TempDir()
	t.Setenv("KEEL_ROOT", filepath.Join(root, "data"))
	t.Setenv("KEEL_SID", "w-2")
	t.Setenv("KEEL_PROJECTS", projects)
	os.MkdirAll(filepath.Join(root, "data", "keel"), 0o755)
	dir := filepath.Join(projects, "-p")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(
		filepath.Join(dir, "w-2.jsonl"),
		[]byte(strings.Join(rec.lines, "\n")+"\n"),
		0o600,
	)
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

// weightRun returns the weight command's output for a window.
func weightRun(t *testing.T, home *paths, which string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := weight(home, &out, which)
	return out.String(), err
}

// weightThree has three compactions, with one result in each window and one
// after the last.
func weightThree() *weightRec {
	rec := &weightRec{}
	rec.add("user", weightDay("10:00"), `"message":{"role":"user","content":"go"}`)
	rec.call(weightDay("10:29"), "t1", "Read", "first")
	rec.result(weightDay("10:30"), "t1", 500)
	rec.boundary(weightDay("11:00"))
	rec.call(weightDay("11:29"), "t2", "Grep", "second")
	rec.result(weightDay("11:30"), "t2", 600)
	rec.boundary(weightDay("12:00"))
	rec.call(weightDay("12:29"), "t3", "Bash", "third")
	rec.result(weightDay("12:30"), "t3", 700)
	rec.boundary(weightDay("13:00"))
	rec.call(weightDay("13:29"), "t4", "Edit", "fourth")
	rec.result(weightDay("13:30"), "t4", 800)
	return rec
}

// TestWeightWindowsAreBetweenBoundaries checks that each window holds only
// what lies between its two compactions.
func TestWeightWindowsAreBetweenBoundaries(t *testing.T) {
	home := weightHome(t, weightThree())
	for which, only := range map[string]string{
		"1": "first", "w01": "first", "2": "second", "w2": "second",
		"3": "third", "now": "fourth", "": "fourth",
	} {
		out, err := weightRun(t, home, which)
		if err != nil {
			t.Fatalf("%q: %v", which, err)
		}
		if !strings.Contains(out, ": 1 tool results, ") ||
			!strings.Contains(out, only) {
			t.Errorf("%q wants only %s:\n%s", which, only, out)
		}
	}
	for _, which := range []string{"0", "-1", "4", "w9", "later"} {
		_, err := weightRun(t, home, which)
		if err == nil || !strings.Contains(err.Error(), "(1 to 3, or now") {
			t.Errorf("%q: %v", which, err)
		}
	}
}

// TestWeightWithoutBoundaries checks that a transcript never compacted has one
// window, now, and no window 1.
func TestWeightWithoutBoundaries(t *testing.T) {
	rec := &weightRec{}
	rec.call(weightDay("10:29"), "t1", "Read", "only")
	rec.result(weightDay("10:30"), "t1", 500)
	home := weightHome(t, rec)
	out, err := weightRun(t, home, "now")
	if err != nil || !strings.HasPrefix(out, "now: 1 tool results, 500 ") {
		t.Errorf("now: %v\n%s", err, out)
	}
	if _, err := weightRun(t, home, "1"); err == nil {
		t.Error("window 1 does not exist before a compaction")
	}
}

// TestWeightNowReachesADayAhead checks that the window after the last
// compaction extends a day into the future and no further.
func TestWeightNowReachesADayAhead(t *testing.T) {
	rec := &weightRec{}
	rec.boundary(weightDay("11:00"))
	now := time.Now()
	rec.call(now, "t1", "Read", "soon")
	rec.result(now.Add(time.Hour), "t1", 500)
	rec.call(now, "t2", "Read", "later")
	rec.result(now.Add(24*time.Hour+30*time.Minute), "t2", 600)
	home := weightHome(t, rec)
	out, err := weightRun(t, home, "now")
	if err != nil || !strings.HasPrefix(out, "now: 1 tool results, 500 ") {
		t.Errorf("now: %v\n%s", err, out)
	}
}

// TestWeightEqualSizesKeepTheirOrder checks that results of equal size keep
// their original order.
func TestWeightEqualSizesKeepTheirOrder(t *testing.T) {
	rec := &weightRec{}
	rec.call(weightDay("10:00"), "t1", "Read", "alpha")
	rec.call(weightDay("10:01"), "t2", "Read", "beta")
	rec.result(weightDay("10:02"), "t1", 500)
	rec.result(weightDay("10:03"), "t2", 500)
	rec.result(weightDay("10:04"), "t3", 900)
	home := weightHome(t, rec)
	out, _ := weightRun(t, home, "now")
	atAlpha, atBeta := strings.Index(out, "alpha"), strings.Index(out, "beta")
	if atAlpha < 0 || atBeta < 0 || atAlpha > atBeta {
		t.Errorf("equal sizes reordered:\n%s", out)
	}
}

// TestWeightAllRows checks that the table has one row per window, including
// empty ones.
func TestWeightAllRows(t *testing.T) {
	rec := &weightRec{}
	rec.call(weightDay("10:00"), "t1", "Read", "first")
	rec.call(weightDay("10:01"), "t2", "Bash", "second")
	rec.result(weightDay("10:02"), "t1", 1000)
	rec.result(weightDay("10:03"), "t2", 3000)
	rec.boundary(weightDay("11:00"))
	rec.boundary(weightDay("12:00"))
	long := strings.Repeat("a", 51)
	rec.call(weightDay("12:01"), "t4", "Grep", long)
	rec.result(weightDay("12:02"), "t4", 2000)
	home := weightHome(t, rec)
	out, err := weightRun(t, home, "--all")
	if err != nil {
		t.Fatal(err)
	}
	want := "window  results  bytes       ~tokens   largest\n" +
		"w01           2       4,000     1,000   3,000 Bash (second)\n" +
		"w02           0           0         0   \n" +
		"now           1       2,000       500   2,000 Grep (" +
		strings.Repeat("a", 50) + "...)\n"
	if out != want {
		t.Errorf("table:\n%s\nwant:\n%s", out, want)
	}
}

// TestWeightOneRows checks the totals and the per-result rows for one window.
func TestWeightOneRows(t *testing.T) {
	rec := &weightRec{}
	long := strings.Repeat("b", 71)
	at := weightDay("10:00")
	rec.call(at, "t1", "Read", long)
	rec.result(at.Add(time.Minute), "t1", 4000)
	for i := 2; i <= 22; i++ {
		id := fmt.Sprintf("t%d", i)
		rec.result(at.Add(time.Duration(i)*time.Minute), id, 1000+i)
	}
	home := weightHome(t, rec)
	out, err := weightRun(t, home, "now")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	total := 4000
	for i := 2; i <= 22; i++ {
		total += 1000 + i
	}
	head := fmt.Sprintf("now: 22 tool results, %s bytes, about %s tokens "+
		"(bytes over four)", commas(total), commas(total/4))
	if lines[0] != head {
		t.Errorf("head %q, want %q", lines[0], head)
	}
	if len(lines) != 22 {
		t.Errorf("want header, columns and 20 rows, got %d lines",
			len(lines))
	}
	clock := at.Add(time.Minute).In(local()).Format("15:04")
	row := fmt.Sprintf("  %-10s %-8s %s  %-9s %s", "4,000", "1,000",
		clock, "Read", strings.Repeat("b", 70)+"...")
	if len(lines) > 2 && lines[2] != row {
		t.Errorf("first row %q, want %q", lines[2], row)
	}
	next := fmt.Sprintf("  %-10s %-8s %s  %-9s %s", "1,022", "255",
		at.Add(22*time.Minute).In(local()).Format("15:04"), "none", "")
	if len(lines) > 3 && lines[3] != next {
		t.Errorf("second row %q, want %q", lines[3], next)
	}
}

// TestWeightNoTranscript checks that a missing transcript is an error that
// says why.
func TestWeightNoTranscript(t *testing.T) {
	home := setupRecord(t)
	_, err := weightRun(t, home, "now")
	if err == nil || !strings.HasPrefix(err.Error(), "weight: ") {
		t.Errorf("no transcript: %v", err)
	}
}

// TestWeightCut checks that cut keeps a string of exactly n runes whole.
func TestWeightCut(t *testing.T) {
	if got := cut("abc", 3); got != "abc" {
		t.Errorf("exact: %q", got)
	}
	if got := cut("abcd", 3); got != "abc..." {
		t.Errorf("over: %q", got)
	}
	if got := cut("\u00e9\u00e9\u00e9", 3); got != "\u00e9\u00e9\u00e9" {
		t.Errorf("runes: %q", got)
	}
}
