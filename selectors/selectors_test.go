package selectors

import (
	"strings"
	"testing"
)

func TestTypedAtLength(t *testing.T) {
	long := strings.Repeat(
		"the parser reads each line and keeps the field ",
		12,
	) // 564 chars, no caps
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"long lowercase prose", long, true},
		{"too short", "short and lowercase", false},
		{"one capital anywhere", long + "Rose", false},
		{"a url is a paste", long + " see https://example.test", false},
		{"brackets are a paste", long + " x[0]", false},
		{"a go file is a paste", long + " in main.go", false},
		{"a python file is a paste", long + " in keel.py", false},
		{"a prompt line is a paste", "$ " + long, false},
		{
			"length counts characters not bytes",
			strings.Repeat("é", 499),
			false,
		},
		{"500 characters is enough", strings.Repeat("é", 500), true},
	}
	for _, scenario := range cases {
		if got := TypedAtLength(scenario.in); got != scenario.want {
			t.Errorf("%s: got %v want %v", scenario.name, got, scenario.want)
		}
	}
}

func TestSelectors(t *testing.T) {
	if !Praise().MatchString("that was Magnificent work") {
		t.Error("praise should be case-insensitive")
	}
	if !Correct().MatchString("no, that's not it") ||
		Correct().MatchString("yes, fine") {
		t.Error("correct")
	}
	// A known over-match, kept on purpose until the selectors are fixed.
	if !Correct().MatchString("i didn't see the bus stop, so i checked") {
		t.Error(
			"the python matched this; the port must too, until the fix is ratified",
		)
	}
	if !Commit().MatchString("I'll rerun the tests") ||
		Commit().MatchString("we might") {
		t.Error("commit")
	}
	if !Mark().MatchString("dude, that parser") ||
		!Mark().MatchString("fine!!") ||
		Mark().MatchString("a plain sentence") {
		t.Error("mark")
	}
}

func TestVocab(t *testing.T) {
	seen := map[string]bool{}
	got := Vocab(
		"the garden-shaped story and row-by-row, and the-team, and e-mail, and a sub-par one, garden-shaped again",
		seen,
	)
	// "sub-par" is seven characters, more than six, so it is kept. "e-mail"
	// and "the-team" are excluded by name.
	want := []string{"garden-shaped", "row-by-row", "sub-par"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %v want %v", got, want)
	}
	// A second turn does not repeat words from the first.
	if got := Vocab("row-by-row once more, and long-and-new", seen); strings.Join(
		got,
		",",
	) != "long-and-new" {
		t.Errorf("second turn: got %v", got)
	}
}

func TestShortRegisterTail(t *testing.T) {
	if !IsShort("yes, the parser, run it.") || IsShort("") ||
		IsShort(strings.Repeat("x", 66)) ||
		!IsShort(strings.Repeat("é", 65)) {
		t.Error("short")
	}
	if IsRegister(strings.Repeat("x", 79)) ||
		!IsRegister(strings.Repeat("x", 80)) ||
		!IsRegister(strings.Repeat("x", 160)) ||
		IsRegister(strings.Repeat("x", 161)) {
		t.Error("register")
	}
	if got := Tail("did you water the pole beans?", 100); got != "did you water the pole beans?" {
		t.Errorf("tail whole: %q", got)
	}
	if got := Tail("a long preamble and then: did you water the pole beans?", 20); got != "...the pole beans?" {
		t.Errorf("tail cut: %q", got)
	}
	if got := Tail("one  two\nthree", 8); got != "...three" {
		t.Errorf("tail normalises: %q", got)
	}
}

func TestNormaliseAndQuote(t *testing.T) {
	if got := Normalise("  a \n\n b\tc  "); got != "a b c" {
		t.Errorf("normalise: %q", got)
	}
	if got := Quote(`she said "hi"  there`); got != `="she said 'hi' there"` {
		t.Errorf("quote: %q", got)
	}
	if Len("héllo") != 5 {
		t.Error("len counts characters")
	}
}
