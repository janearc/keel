package digest

import (
	"regexp"
	"testing"

	"pgregory.net/rapid"
)

// eight matches a turn id: eight lowercase hex digits.
var eight = regexp.MustCompile(`^[0-9a-f]{8}$`)

// A turn with no uuid, as every Codex turn has none, gets an id of eight hex
// digits from its time and text. It is the same on every cut, and a different
// time or text gives a different id. Eight hex digits collide about once in
// four billion, which a hundred random draws will not hit.
func TestEveryTurnWithNoUUIDHasAFixedID(test *testing.T) {
	rapid.Check(test, func(check *rapid.T) {
		stamp := rapid.String().Draw(check, "stamp")
		words := rapid.String().Draw(check, "words")
		id := turnID("", stamp, words)
		if !eight.MatchString(id) || turnID("", stamp, words) != id {
			check.Fatalf("%q %q: %q", stamp, words, id)
		}
		if turnID("", stamp+"x", words) == id {
			check.Fatalf("%q %q: the id ignores the time", stamp, words)
		}
		if turnID("", stamp, words+"x") == id {
			check.Fatalf("%q %q: the id ignores the words", stamp, words)
		}
	})
}
