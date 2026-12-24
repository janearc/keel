package windows

import (
	"strings"
	"testing"
)

// A header that follows a leading newline is still parsed.
func TestParseLeadingNewlineCuts(t *testing.T) {
	got := Parse("\n### 2026-10-08T07:03:00  OPERATOR\n\nhello\n")
	if len(got) != 1 || got[0].text != "hello" {
		t.Errorf("got %+v", got)
	}
}

// The parsed header is the header line itself.
func TestParseHeaderIsTheLine(t *testing.T) {
	got := Parse("### 2026-10-08T07:03:00  OPERATOR\n\nhello\nmore\n")
	if len(got) != 1 ||
		got[0].header != "### 2026-10-08T07:03:00  OPERATOR" {
		t.Errorf("got %+v", got)
	}
}

// Only the first 400 bytes are searched for the stub's marker.
func TestIsClosedLooksAt400Bytes(t *testing.T) {
	mark := "NOT KEPT"
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"marker ends at byte 400", strings.Repeat(" ", 392) + mark, true},
		{
			"marker ends at byte 401",
			strings.Repeat(" ", 393) + mark,
			false,
		},
		{
			"marker ends at byte 401, more after",
			strings.Repeat(" ", 393) + mark + "xxxx",
			false,
		},
		{"marker starts at byte 400", strings.Repeat(" ", 400) + mark, false},
		{"marker at the start", mark + strings.Repeat(" ", 500), true},
		{"short without marker", "a window", false},
	}
	for _, scenario := range cases {
		if got := IsClosed(scenario.body); got != scenario.want {
			t.Errorf("%s: got %v", scenario.name, got)
		}
	}
}
