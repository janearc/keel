package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/keel/ollama"
	"github.com/janearc/keel/themes"
	"github.com/janearc/keel/transcript"
	"github.com/janearc/keel/windows"
)

// ask answers a question from the record without asking the owner. It first
// searches the record for the words of the question, which is instant, and
// prints the matches with their sources.
//
// Then, if ollama is up and the owner has been quiet (or KEEL_FORCE is set),
// the local model reads only those lines and answers in one paragraph that
// cites its sources.
//
// Every question and its results are written to
// ROOT/asks/<timestamp>.md.

var askWord = regexp.MustCompile(`\w+`)

// stop lists words that carry no meaning when searching this record.
var stop = map[string]bool{
	"the":   true,
	"and":   true,
	"what":  true,
	"did":   true,
	"was":   true,
	"were":  true,
	"when":  true,
	"how":   true,
	"who":   true,
	"she":   true,
	"her":   true,
	"him":   true,
	"his":   true,
	"about": true,
	"with":  true,
	"that":  true,
	"this":  true,
	"for":   true,
	"are":   true,
	"you":   true,
	"does":  true,
	"have":  true,
	"has":   true,
	"had":   true,
	"say":   true,
	"said":  true,
	"why":   true,
	"where": true,
	"which": true,
	"our":   true,
	"not":   true,
	"there": true,
	"then":  true,
	"into":  true,
	"from":  true,
}

type askHit struct {
	source string // "theme NAME", "handoff wNN" or "handoff now"
	score  int
	lines  []string
}

// askTerms returns the words of the question worth searching for, without
// stop words.
func askTerms(question string) []string {
	var terms []string
	lowered := strings.ToLower(question)
	for _, word := range askWord.FindAllString(lowered, -1) {
		if len(word) > 2 && !stop[word] {
			terms = append(terms, word)
		}
	}
	return terms
}

// askSpeaker returns whose words the question is after. "she", "her", "hers"
// or the owner's name select the owner's lines ("J"). "he", "him", "his" or
// the agent's name select the agent's ("P").
//
// Without this filter, the agent's long commitments in the handoffs drown out
// the owner's short answers.
func askSpeaker(question, owner, agent string) string {
	lowered := strings.ToLower(question)
	for _, word := range askWord.FindAllString(lowered, -1) {
		switch word {
		case "she", "her", "hers", owner:
			return "J"
		case "he", "him", "his", agent:
			return "P"
		}
	}
	return ""
}

// lineSpeaker returns the speaker of a handoff line, "J" or "P", based on how
// the line starts. A "J→P" line counts as "J".
func lineSpeaker(line string) string {
	switch {
	case strings.HasPrefix(line, "J"):
		return "J"
	case strings.HasPrefix(line, "P"):
		return "P"
	}
	return ""
}

// askSearch searches the themes and handoffs for the terms. A file's score is
// the number of term hits in it, and at most 12 matching lines are kept per
// file. It returns the 8 highest scoring files. Theme lines are never
// filtered by speaker.
func askSearch(home *paths, terms []string, speaker string) ([]askHit,
	error) {
	var hits []askHit
	all, err := themes.All(themesDir(home))
	if err != nil {
		return nil, err
	}
	for _, theme := range all {
		hit, found := askScore(terms, speaker, "theme "+theme.Name(),
			theme.Body(), true)
		if found {
			hits = append(hits, hit)
		}
	}
	for _, path := range askHandoffs(home) {
		body, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		name := askHandoffName(path)
		hit, found := askScore(terms, speaker, name, string(body),
			false)
		if found {
			hits = append(hits, hit)
		}
	}
	sort.SliceStable(
		hits,
		func(i, k int) bool { return hits[i].score > hits[k].score },
	)
	if len(hits) > 8 {
		hits = hits[:8]
	}
	return hits, nil
}

// askScore scores one file and keeps at most 12 of its matching lines. It
// returns false if nothing matched. Unless the file is a theme, it skips
// lines from the other speaker.
func askScore(terms []string, speaker, name, body string,
	isTheme bool) (askHit, bool) {
	var lines []string
	score := 0
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !isTheme && speaker != "" && lineSpeaker(line) != "" &&
			lineSpeaker(line) != speaker {
			continue
		}
		ll := strings.ToLower(line)
		matched := false
		for _, term := range terms {
			if count := strings.Count(ll, term); count > 0 {
				score += count
				matched = true
			}
		}
		if matched && len(lines) < 12 {
			lines = append(lines, line)
		}
	}
	if score == 0 {
		return askHit{}, false
	}
	return askHit{source: name, score: score, lines: lines}, true
}

// askHandoffs returns the numbered handoffs, followed by now.md if it exists.
func askHandoffs(home *paths) []string {
	files := windows.Paths(windows.Files(home.handoffs, ".md"))
	if nowf := filepath.Join(home.handoffs, "now.md"); exists(nowf) {
		files = append(files, nowf)
	}
	return files
}

// askHandoffName returns the source name of a handoff: "handoff wNN" for a
// numbered one and "handoff now" for now.md.
func askHandoffName(path string) string {
	name := "handoff " + strings.TrimSuffix(filepath.Base(path), ".md")
	if filepath.Base(path) != "now.md" {
		name = "handoff w" + strings.TrimSuffix(
			filepath.Base(path),
			".md",
		)
	}
	return name
}

// exists reports whether a path exists.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ask implements the ask command.
func ask(home *paths, out io.Writer, question string, clock time.Time) error {
	terms := askTerms(question)
	if len(terms) == 0 {
		return fmt.Errorf("ask: no words to search for in %q", question)
	}
	speaker := askSpeaker(question, ownerOf(home), agentOf(home))
	hits, err := askSearch(home, terms, speaker)
	if err != nil {
		return err
	}
	rec := askRecord(clock, question, terms, speaker, hits)
	fmt.Fprint(out, rec.String())

	// The local model, if allowed to run, reads only the lines above.
	if len(hits) > 0 {
		askConsult(out, rec, home, clock, question, hits)
	}
	dir := filepath.Join(home.root, "asks")
	if err := disk.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(
		dir,
		clock.In(local()).Format("20060102-150405")+".md",
	)
	if err := atomic(path, []byte(rec.String())); err != nil {
		return err
	}
	fmt.Fprintf(out, "\n(recorded in %s)\n", path)
	return nil
}

// askRecord builds the text that is printed and saved under asks/: the
// question and the lines in the record that match its words.
func askRecord(clock time.Time, question string, terms []string,
	speaker string, hits []askHit) *strings.Builder {
	whose := "either"
	if speaker != "" {
		whose = speaker
	}
	var rec strings.Builder
	fmt.Fprintf(
		&rec,
		"# ask, %s\n\nquestion: %s\nterms: %s; speaker: %s\n\n## "+
			"what the record has, by words\n\n",
		clock.In(local()).Format("2006-01-02 15:04 MST"),
		question,
		strings.Join(terms, ", "),
		whose,
	)
	if len(hits) == 0 {
		fmt.Fprintf(
			&rec,
			"nothing in the themes or the handoffs matches those "+
				"words.\n",
		)
	}
	for _, hit := range hits {
		fmt.Fprintf(&rec, "%s (%d hits)\n", hit.source, hit.score)
		for _, line := range hit.lines {
			if len(line) > 400 {
				line = line[:400] + "..."
			}
			fmt.Fprintf(&rec, "  %s\n", line)
		}
		rec.WriteString("\n")
	}
	return &rec
}

// askConsult has the local model answer from the matches, if it is running and
// the owner has been quiet. The answer is printed and added to the record. If
// there is no answer, it prints why, and the matched lines stand as the
// answer.
func askConsult(out io.Writer, rec *strings.Builder, home *paths,
	clock time.Time, question string, hits []askHit) {
	client := ollama.FromEnv()
	if !client.Up() {
		fmt.Fprint(out, notRunningLine)
		return
	}
	if err := ollama.Guard(askQuiet(home, clock)); err != nil {
		askNoAnswer(out, err)
		return
	}
	var lines strings.Builder
	for _, hit := range hits {
		fmt.Fprintf(&lines, "[%s]\n", hit.source)
		for _, line := range hit.lines {
			fmt.Fprintf(&lines, "%s\n", line)
		}
		lines.WriteString("\n")
	}
	prompt := ollama.Legend + askPreamble + question +
		"\n\nLINES:\n" + lines.String()
	fmt.Fprintf(out, "asking %s...\n", client.Model())
	reply, err := client.Generate(prompt, 600)
	if err != nil {
		askNoAnswer(out, err)
		return
	}
	fmt.Fprintf(out, "\n## %s says\n\n%s\n", client.Model(), reply)
	fmt.Fprintf(rec, "## %s says\n\n%s\n", client.Model(), reply)
}

// askQuiet returns how long the owner has been quiet in the session, or zero
// if the transcript cannot tell.
func askQuiet(home *paths, clock time.Time) time.Duration {
	quiet := time.Duration(0)
	if path, err := home.find(); err == nil {
		measured, err := transcript.Quiet(path, clock)
		if err == nil {
			quiet = measured
		}
	}
	return quiet
}

// askNoAnswer prints why the model gave no answer.
func askNoAnswer(out io.Writer, err error) {
	fmt.Fprintf(
		out,
		"(%v; the lines above are the "+
			"answer.)\n",
		err,
	)
}

// askPreamble is the prompt text that goes before the matched lines.
const askPreamble = "\n\nThe lines below were found in the agent's record by " +
	"matching the words of a question. Each line carries its source in " +
	"square brackets, [wNN hh:mm] or the name of a theme or a handoff. " +
	"Answer the question in one paragraph, plainly, using ONLY these " +
	"lines. Quote her words where they matter and keep the source beside " +
	"every claim. If the lines do not answer the question, say exactly: " +
	"NOT IN THESE LINES. Do not add anything the lines do not " +
	"say.\n\nQUESTION: "

// notRunningLine is printed when there is no model to ask.
const notRunningLine = "(the local model is not running; the lines above are " +
	"the answer. `ollama serve` to start it.)\n"
