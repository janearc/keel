package transcript

import (
	"encoding/json"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// For any input, a call's summary is a single line with no leading or trailing
// space. A command given as a list of words is summarized as those words, with
// whitespace collapsed and joined by single spaces.
func TestEverySummaryIsOneFlatLine(test *testing.T) {
	rapid.Check(test, func(check *rapid.T) {
		input := rapid.String().Draw(check, "input")
		got := summaryOf(input)
		if strings.ContainsAny(got, "\n\r\t") ||
			got != strings.TrimSpace(got) {
			check.Fatalf("%q: %q", input, got)
		}
		words := rapid.SliceOfN(rapid.StringMatching(`[a-z./-]{1,12}`),
			1, 6).Draw(check, "words")
		raw, err := json.Marshal(map[string]any{"command": words})
		if err != nil {
			check.Fatal(err)
		}
		if got := summaryOf(string(raw)); got != strings.Join(words, " ") {
			check.Fatalf("%s: %q", raw, got)
		}
	})
}
