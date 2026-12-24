package selectors

import (
	"strings"
	"testing"
)

// A hyphenated word of six characters is not vocabulary, and one of seven is.
func TestVocabSixIsTooShort(t *testing.T) {
	got := Vocab("ab-cde and ab-cdef", map[string]bool{})
	if strings.Join(got, ",") != "ab-cdef" {
		t.Errorf("got %v", got)
	}
}

// Truncate keeps the first n characters, or everything if there are fewer.
func TestTruncateCases(t *testing.T) {
	cases := []struct {
		in    string
		count int
		want  string
	}{
		{"abcdef", 3, "abc"},
		{"abc", 3, "abc"},
		{"ab", 5, "ab"},
		{"", 4, ""},
		{"héllo", 2, "hé"},
	}
	for _, scenario := range cases {
		if got := Truncate(scenario.in, scenario.count); got != scenario.want {
			t.Errorf("Truncate(%q, %d) = %q, want %q",
				scenario.in, scenario.count, got, scenario.want)
		}
	}
}

// A single character is a short reply, and an empty string is not.
func TestIsShortOneCharacter(t *testing.T) {
	if !IsShort("y") {
		t.Error("one character is short")
	}
	if IsShort("") {
		t.Error("empty is not short")
	}
}

// A turn exactly as long as the tail requested is returned whole.
func TestTailExactLength(t *testing.T) {
	if got := Tail("ab cd", 5); got != "ab cd" {
		t.Errorf("got %q", got)
	}
}
