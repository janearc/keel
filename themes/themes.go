// Package themes stores the record by thread. A handoff covers one window, in
// order, so forty handoffs mention the same running threads again and again,
// and the file grows without bound.
//
// A theme is one thread, updated in place, so the store grows with the number
// of live threads, not with the length of the conversation. A conversation has
// many threads at once.
//
// Stored text is never shortened. A handoff is truncated because it is loaded
// whole. A theme is retrieved on demand, so a wake reads only the live ones.
// The file format comes from an earlier Python tool, so its files read back
// unchanged.
package themes

import (
	"fmt"
	"github.com/janearc/keel/internal/disk"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Theme is one file: a short header that the owner can edit by hand, a blank
// line, and the body, which is a one-line summary followed by dated lines.
type Theme struct {
	path string
	name string
	keys []string // header keys in file order
	head map[string]string
	body string
}

// Name returns the theme's name, taken from its file name.
func (theme *Theme) Name() string { return theme.name }

// Body returns the text after the header.
func (theme *Theme) Body() string { return theme.body }

// parse reads a theme file.
func parse(path string) (*Theme, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	theme := &Theme{
		path: path,
		name: strings.TrimSuffix(filepath.Base(path), ".md"),
		head: map[string]string{},
	}
	head, body, _ := strings.Cut(string(raw), "\n\n")
	theme.body = body
	for _, line := range strings.Split(head, "\n") {
		k, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimLeft(strings.TrimSpace(k), "# ")
		theme.keys = append(theme.keys, k)
		theme.head[k] = strings.TrimSpace(value)
	}
	return theme, nil
}

// State returns the theme's state, live or closed.
func (theme *Theme) State() string {
	if state, ok := theme.head["state"]; ok {
		return state
	}
	return "live"
}

// Touched returns the date the theme was last touched.
func (theme *Theme) Touched() string {
	if touched, ok := theme.head["touched"]; ok {
		return touched
	}
	return "0000-00-00"
}

// summary returns the first body line that is not blank or a dated entry.
func (theme *Theme) summary() string {
	for _, line := range strings.Split(theme.body, "\n") {
		if strings.TrimSpace(line) != "" &&
			!strings.HasPrefix(line, "-") {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// set sets a header key.
func (theme *Theme) set(k, value string) {
	if _, ok := theme.head[k]; !ok {
		theme.keys = append(theme.keys, k)
	}
	theme.head[k] = value
}

// write saves the theme in the Python tool's layout: the name line, the header
// keys in order, a blank line and the body.
func (theme *Theme) write() error {
	lines := []string{"# " + theme.name}
	for _, k := range theme.keys {
		lines = append(lines, k+": "+theme.head[k])
	}
	return disk.WriteFile(
		theme.path,
		[]byte(strings.Join(lines, "\n")+"\n\n"+theme.body),
		0o644,
	)
}

// All returns every theme in dir, most recently touched first. Themes with the
// same date stay in file name order.
func All(dir string) ([]*Theme, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []*Theme
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") ||
			entry.Name() == "README.md" {
			continue
		}
		theme, err := parse(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, theme)
	}
	sort.SliceStable(
		out,
		func(left, right int) bool {
			return out[left].Touched() > out[right].Touched()
		},
	)
	return out, nil
}

// Live returns the themes that still load at a wake.
func Live(dir string) ([]*Theme, error) {
	all, err := All(dir)
	if err != nil {
		return nil, err
	}
	var out []*Theme
	for _, theme := range all {
		if theme.State() == "live" {
			out = append(out, theme)
		}
	}
	return out, nil
}

var unsafe = regexp.MustCompile(`[^a-z0-9-]`)

// PathFor returns the file for a name, lowercased, with any character other
// than a-z, 0-9 or a hyphen replaced by a hyphen.
func PathFor(dir, name string) string {
	return filepath.Join(
		dir,
		unsafe.ReplaceAllString(strings.ToLower(name), "-")+".md",
	)
}

// today formats the date of clock, in the time zone it carries.
func today(clock time.Time) string { return clock.Format("2006-01-02") }

// Open starts a theme, or touches it if it exists.
func Open(dir, name, words string, clock time.Time) (string, error) {
	path := PathFor(dir, name)
	if _, err := os.Stat(path); err == nil {
		return Touch(dir, name, words, clock)
	}
	if err := disk.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	slug := strings.TrimSuffix(filepath.Base(path), ".md")
	body := fmt.Sprintf(
		"# %s\nstate: live\nopened: %s\ntouched: %s\n\n%s\n",
		slug,
		today(clock),
		today(clock),
		words,
	)
	if err := disk.WriteFile(path, []byte(body), 0o644); err != nil {
		return "", err
	}
	return "opened " + slug, nil
}

// Touch adds a dated line to a theme, or opens the theme if it does not exist.
func Touch(dir, name, words string, clock time.Time) (string, error) {
	path := PathFor(dir, name)
	if _, err := os.Stat(path); err != nil {
		return Open(dir, name, words, clock)
	}
	theme, err := parse(path)
	if err != nil {
		return "", err
	}
	theme.body = strings.TrimRight(
		theme.body,
		"\n",
	) + fmt.Sprintf(
		"\n- %s  %s\n",
		today(clock),
		words,
	)
	theme.set("touched", today(clock))
	if err := theme.write(); err != nil {
		return "", err
	}
	return "touched " + theme.name, nil
}

// Close marks a theme as done, so it no longer loads at a wake.
func Close(dir, name string, clock time.Time) (string, error) {
	theme, err := parse(PathFor(dir, name))
	if err != nil {
		return "", err
	}
	theme.set("state", "closed")
	theme.set("touched", today(clock))
	if err := theme.write(); err != nil {
		return "", err
	}
	return "closed " + theme.name, nil
}

// Hit is a theme that matched a search, with the matching lines.
type Hit struct {
	theme *Theme
	score int
	lines []string
}

// Theme returns the theme that matched.
func (hit Hit) Theme() *Theme { return hit.theme }

// Score returns how many times the search words occur in the theme's body.
func (hit Hit) Score() int { return hit.score }

// Lines returns the body lines that contain a search word.
func (hit Hit) Lines() []string { return hit.lines }

var word = regexp.MustCompile(`\w+`)

// Find returns at most six themes that match the words, best first. It matches
// words on purpose: dense vectors scored every theme alike, since all the text
// is the same two people in one conversation. With tens of themes, word
// matching works better and can show why a theme matched.
func Find(dir string, words []string) ([]Hit, error) {
	var terms []string
	for _, found := range word.FindAllString(strings.Join(words, " "), -1) {
		if len(found) > 2 {
			terms = append(terms, strings.ToLower(found))
		}
	}
	all, err := All(dir)
	if err != nil {
		return nil, err
	}
	var hits []Hit
	for _, theme := range all {
		lower := strings.ToLower(theme.body)
		score := 0
		for _, term := range terms {
			score += strings.Count(lower, term)
		}
		if score == 0 {
			continue
		}
		var lines []string
		for _, line := range strings.Split(theme.body, "\n") {
			lowerLine := strings.ToLower(line)
			for _, term := range terms {
				if strings.Contains(lowerLine, term) {
					lines = append(lines, line)
					break
				}
			}
		}
		hits = append(hits, Hit{theme: theme, score: score,
			lines: lines})
	}
	sort.SliceStable(
		hits,
		func(left, right int) bool {
			return hits[left].score > hits[right].score
		},
	)
	if len(hits) > 6 {
		hits = hits[:6]
	}
	return hits, nil
}

// Wake returns what a wake loads: the live themes, most recently touched
// first, each in full while it fits in the budget, counted in characters. A
// theme that does not fit is listed by name as "over budget" so it can be
// shown on demand. It also returns the characters used and the live count.
func Wake(dir string, budget int) (string, int, int, error) {
	live, err := Live(dir)
	if err != nil {
		return "", 0, 0, err
	}
	var out []string
	used := 0
	for _, theme := range live {
		block := fmt.Sprintf(
			"## %s  (touched %s)\n%s\n",
			theme.name,
			theme.Touched(),
			strings.TrimRight(theme.body, " \n"),
		)
		if count := utf8.RuneCountInString(block); used+count > budget {
			out = append(
				out,
				fmt.Sprintf(
					"## %s  (touched %s) -- over budget\n",
					theme.name,
					theme.Touched(),
				),
			)
			continue
		} else {
			used += count
		}
		out = append(out, block)
	}
	return strings.Join(out, "\n"), used, len(live), nil
}

// ListLine formats one line of `themes list`: a mark if closed, the name, the
// date and up to 60 characters of the summary.
func ListLine(theme *Theme) string {
	mark := " "
	if theme.State() != "live" {
		mark = "-"
	}
	gist := theme.summary()
	if utf8.RuneCountInString(gist) > 60 {
		gist = string([]rune(gist)[:60])
	}
	return fmt.Sprintf("%s %-28s %s  %s", mark, theme.name,
		theme.Touched(), gist)
}
