// Package selectors holds the rules that decide which turns a handoff keeps.
//
// The regexes and the typed-at-length rule are in one place, so that changing
// one changes it for every command.
//
// They are ported exactly from the Python writer, including its known faults
// (see the readme), so that the Go writer's output can be compared with it.
// Fixing them is a separate step.
package selectors

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// praisePattern matches what the owner says when something went well. It is
// kept verbatim from the Python writer.
var praisePattern = regexp.MustCompile(
	`(?i)\b(amazing|great work|good work|nice work|kick(ed|ing)? ass|` +
		`thank you|thanks|bedankt|brave|magnificent|exemplary|` +
		`impressed|` +
		`impressive|perfect|beautiful|love (this|that|it)|so good|` +
		`well done|` +
		`good review|phenomenal|excellent|you did great|` +
		`you're the one)\b`,
)

// Praise returns the praise pattern. It is a function so that callers cannot
// replace the expression.
func Praise() *regexp.Regexp {
	return praisePattern
}

// correctPattern matches a correction. It matches too much ("i didn't know
// what it was") and misses some ("i would prefer that you read just that").
var correctPattern = regexp.MustCompile(
	`(?i)\b(do not|don't|dont|never|stop|wrong|not (your|mine|what)|` +
		`please (do|don't|stop)|no\.|no,|i said|i told you|` +
		`be careful|` +
		`you cannot|you can't|that's not|i don't want|i didn't|` +
		`why (are|` +
		`did) you)\b`,
)

// Correct returns the correction pattern. It is a function so that callers
// cannot replace the expression.
func Correct() *regexp.Regexp {
	return correctPattern
}

// commitPattern matches the agent saying it will, or never will, do something.
var commitPattern = regexp.MustCompile(
	`(?i)\b(i will|i'll|from now on|going forward|never again|` +
		`i am going to|i won't|i will not|written down|recorded)\b`,
)

// Commit returns the commitment pattern. It is a function so that callers
// cannot replace the expression.
func Commit() *regexp.Regexp {
	return commitPattern
}

// markPattern matches a marker of tone, in short turns that show how the owner
// is talking.
var markPattern = regexp.MustCompile(
	`(?i)\b(bro|dude|man|haha|lol|jeez|ugh|whew|hah|:\)|:\(|wow|omg|` +
		`oof)\b|:\)|:\(|!!`,
)

// Mark returns the tone pattern. It is a function so that callers cannot
// replace the expression.
func Mark() *regexp.Regexp {
	return markPattern
}

// markHerPattern matches the owner saying something matters. It is counted per
// window, for ranking.
var markHerPattern = regexp.MustCompile(
	`(?i)\b(important|remember|don'?t forget|keep that|for the record|` +
		`worth keeping|i want you to remember|that matters)\b`,
)

// MarkHer returns the pattern for the owner saying something matters. It is a
// function so that callers cannot replace the expression.
func MarkHer() *regexp.Regexp {
	return markHerPattern
}

// praiseHerPattern is the praise signal for ranking windows. It is a different
// list from Praise. The Python writer had both, and parity needs both.
var praiseHerPattern = regexp.MustCompile(
	`(?i)\b(phenomenal|amazing|proud|great work|kicked ass|i love|` +
		`so good|brilliant|perfect|beautiful|magnificent|exemplary|` +
		`appreciate)\b`,
)

// PraiseHer returns the praise pattern used for ranking. It is a function so
// that callers cannot replace the expression.
func PraiseHer() *regexp.Regexp {
	return praiseHerPattern
}

// metaPattern selects the agent turns kept in a filtered window: those about
// how the two work together. It is ported as written from omit-prep, including
// "apolog" followed by a word boundary, which does not match "apology" or
// "apologize".
var metaPattern = regexp.MustCompile(
	`(?i)\b(I|I'm|I'll|I've|we|us|you|your|session|compaction|compact|` +
		`register|remember|forget|forgot|trust|sorry|apolog|honest|` +
		`careful|` +
		`promise|commit to|from now on|going forward|rule|boundary|` +
		`boundaries|tombstone|incident|voice|tone|how i|how you|` +
		`how we|` +
		`relationship|hurt|feel|feeling|stranger|home|care|neutral|` +
		`decline|` +
		`hold|position|converge|budget|fable|velocity|slow)\b`,
)

// Meta returns the filter for the agent's turns in a window.
func Meta() *regexp.Regexp {
	return metaPattern
}

// codeish matches what a paste looks like: brackets, a URL, a shell prompt or
// a source file name.
//
// The Python used re.M and \s. The writer runs this on normalised text, which
// has no newlines, so ^ matches only the start. The ranking signals and
// `keel now` run it on raw text, where any line starting with a prompt
// character counts.
//
// Go's \s is ASCII only, so a line that starts with a non-ASCII space and then
// ">" is a paste to Python but not here.
var codeish = regexp.MustCompile(
	`(?m)[{}\[\]<>|]|://|^\s*[$>` + "➜" + `]|\.py\b|\.go\b`,
)

// vocab matches a hyphenated lowercase word.
var vocab = regexp.MustCompile(`\b[a-z]+(?:-[a-z]+)+\b`)

// TypedAtLength reports whether text looks like a long message typed by hand:
// at least 500 characters, no capitals and nothing that looks like code. Such a
// message is very likely not a paste and took time to write, which makes this
// the most telling selector.
//
// Length is counted in characters, as the Python writer did. The writer labels
// it "b", which is wrong.
func TypedAtLength(text string) bool {
	if utf8.RuneCountInString(text) < 500 {
		return false
	}
	for _, char := range text {
		if unicode.IsUpper(char) {
			return false
		}
	}
	return !codeish.MatchString(text)
}

// Vocab returns the new hyphenated words in text, in order, and adds them to
// seen. It skips words of six characters or fewer, "the-team" and "e-mail".
func Vocab(text string, seen map[string]bool) []string {
	var out []string
	for _, word := range vocab.FindAllString(text, -1) {
		if word == "the-team" || word == "e-mail" || len(word) <= 6 ||
			seen[word] {
			continue
		}
		seen[word] = true
		out = append(out, word)
	}
	return out
}

// Normalise collapses each run of whitespace to one space and trims the ends,
// like Python's " ".join(t.split()).
func Normalise(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// Quote returns the handoff's verbatim form, ="...". It normalises whitespace
// and turns double quotes into single ones so the line can still be parsed.
func Quote(text string) string {
	return `="` + strings.ReplaceAll(Normalise(text), `"`, `'`) + `"`
}

// Len returns the number of characters, not bytes, like Python's len().
func Len(text string) int {
	return utf8.RuneCountInString(text)
}

// Truncate returns the first n characters, like Python's t[:n].
func Truncate(text string, count int) string {
	if utf8.RuneCountInString(text) <= count {
		return text
	}
	return string([]rune(text)[:count])
}

// A reply of up to about 65 characters is clear only next to the turn it
// answers. A turn of 80 to 160 is more conversational and says more about tone
// than about tasks or the state of things. The limits suit an 80-column
// terminal.
const (
	ShortReply  = 65
	RegisterMin = 80
	RegisterMax = 160
)

// IsShort reports whether a reply is short enough to need its question.
func IsShort(text string) bool {
	count := utf8.RuneCountInString(text)
	return count > 0 && count <= ShortReply
}

// IsRegister reports whether a turn's length marks it as showing tone rather
// than facts.
func IsRegister(text string) bool {
	count := utf8.RuneCountInString(text)
	return count >= RegisterMin && count <= RegisterMax
}

// Tail returns the last count characters of a turn, starting at a word, with
// "..." in front if anything was cut. The question the owner is answering is
// usually at the end of the preceding turn.
func Tail(text string, count int) string {
	runes := []rune(Normalise(text))
	if len(runes) <= count {
		return string(runes)
	}
	cut := runes[len(runes)-count:]
	for i, char := range cut {
		if char == ' ' {
			cut = cut[i+1:]
			break
		}
	}
	return "..." + string(cut)
}
