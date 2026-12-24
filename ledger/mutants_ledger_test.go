package ledger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// whole is the frontmatter every case starts from, one line per key.
const whole = "at: 2026-03-01T07:45:00Z\nkind: cut\nsession: s\n" +
	"from: 2026-03-01T07:40:00Z\nto: 2026-03-01T09:00:00Z\n"

// An entry covers its span widened by exactly Slack on each side.
func TestCoversSlackEdges(t *testing.T) {
	from := time.Date(2026, 3, 1, 7, 40, 0, 0, time.UTC)
	to := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	entries := []Entry{{session: "s", from: from, to: to}}
	cases := []struct {
		name string
		at   time.Time
		want bool
	}{
		{"at the start", from, true},
		{"at the end", to, true},
		{"slack before the start", from.Add(-Slack), true},
		{"a second before the slack", from.Add(-Slack - time.Second), false},
		{"slack after the end", to.Add(Slack), true},
		{"a second after the slack", to.Add(Slack + time.Second), false},
	}
	for _, scenario := range cases {
		if _, ok := Covers(entries, "s", scenario.at); ok != scenario.want {
			t.Errorf("%s: got %v", scenario.name, ok)
		}
	}
	if Slack != 15*time.Minute {
		t.Errorf("slack is %v", Slack)
	}
}

// The readme is not an entry even if it looks like one, and is not reported as
// skipped.
func TestReadIgnoresReadme(t *testing.T) {
	dir := t.TempDir()
	body := "---\n" + whole + "---\n"
	for _, name := range []string{"README.md", "one.md"} {
		if err := os.WriteFile(
			filepath.Join(dir, name), []byte(body), 0o644,
		); err != nil {
			t.Fatal(err)
		}
	}
	entries, skipped := Read(dir)
	if len(entries) != 1 || filepath.Base(entries[0].path) != "one.md" {
		t.Errorf("entries: %+v", entries)
	}
	if len(skipped) != 0 {
		t.Errorf("skipped: %+v", skipped)
	}
}

// A file that cannot be read is skipped, with the read error as the reason.
func TestReadUnreadableIsSkipped(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "dir.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries, skipped := Read(dir)
	if len(entries) != 0 || len(skipped) != 1 {
		t.Fatalf("got %+v %+v", entries, skipped)
	}
	if skipped[0].file != "dir.md" ||
		!strings.Contains(skipped[0].reason, "directory") {
		t.Errorf("skipped: %+v", skipped[0])
	}
}

// Empty frontmatter is missing its time, not its closing dashes. The closing
// dashes may end the file.
func TestParseEmptyFrontmatter(t *testing.T) {
	for _, text := range []string{"---\n\n---\n", "---\n\n---"} {
		_, reason := parse(text)
		if reason != "at is missing or not a time" {
			t.Errorf("%q: %q", text, reason)
		}
	}
	if _, reason := parse("---\n"); reason != "no closing ---" {
		t.Errorf("unclosed: %q", reason)
	}
}

// A frontmatter line without a colon is ignored, not reported as a bad key.
func TestParseLineWithoutColon(t *testing.T) {
	parsed, reason := parse("---\n" + whole + "\na note to self\n---\n")
	if reason != "" || parsed.kind != "cut" {
		t.Errorf("got %+v %q", parsed, reason)
	}
}

// A span needs both ends.
func TestParseNeedsBothEnds(t *testing.T) {
	head := "at: 2026-03-01T07:45:00Z\nkind: cut\nsession: s\n"
	for _, one := range []string{
		"from: 2026-03-01T07:40:00Z\n", "to: 2026-03-01T09:00:00Z\n",
	} {
		_, reason := parse("---\n" + head + one + "---\n")
		if !strings.Contains(reason, "from or to is missing") {
			t.Errorf("%q: %q", one, reason)
		}
	}
}

// The body is read from just after the closing dashes.
func TestParseBodyStartsAfterDashes(t *testing.T) {
	parsed, reason := parse("---\n" + whole + "---## what\nthing\n")
	if reason != "" || parsed.what != "thing" {
		t.Errorf("got %+v %q", parsed, reason)
	}
}
