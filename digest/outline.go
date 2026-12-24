package digest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/vulture"
	vulturev1 "github.com/janearc/vulture/api/vulture/v1"
)

// An outline is a factual summary of a session, and seams are what happened at
// each compaction. Both are built without a model, so neither interprets
// anything.

// callInput holds the fields of a tool call's input that an action needs: a
// path or a command, as Claude Code and Codex tools provide them. The JSON
// tags match the transcript format.
type callInput struct {
	FilePath     string `json:"file_path"`
	NotebookPath string `json:"notebook_path"`
	Command      any    `json:"command"`
	Cmd          string `json:"cmd"`
}

var risky = regexp.MustCompile(`(^|[;&|\s])(rm|mv|cp|git (commit|push|rm|` +
	`mv|reset|checkout|branch -D)|ln -s|sed -i)\b`)

// action is one change a session made on disk, taken from its tool calls.
type action struct {
	at   time.Time
	what string
}

// outlineLine formats one of the asker's turns for an outline: time, note, and
// the first chars bytes of its text.
func outlineLine(said turn, chars int) string {
	text := strings.Join(strings.Fields(said.text), " ")
	more := ""
	if len(text) > chars {
		text = strings.TrimRight(text[:chars], " ")
		more = " [...]"
	}
	note := ""
	if said.note != "" {
		note = " (" + said.note + ")"
	}
	return fmt.Sprintf("- **%s**%s %s%s", stamp(said.at)[5:], note, text,
		more)
}

// Outline writes a session outline to out: when the session ran, the start of
// every turn from the asker, and every disk change recorded in its tool calls.
// chars is how much of the start of each turn to keep.
func Outline(path, out string, names Names, chars int,
	now time.Time) (hers, acts int, err error) {
	walk := &outlineWalk{names: names, chars: chars}
	if err := (&reader{names: names}).walk(path, walk.take); err != nil {
		return 0, 0, err
	}
	if err := disk.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return 0, 0, err
	}
	report := walk.report(path, now)
	return len(walk.lines), len(walk.actions), disk.WriteFile(out,
		[]byte(report), 0o644)
}

// outlineWalk collects what an outline needs in one walk: the time span, the
// start of each of the asker's turns, the number of assistant turns, and the
// disk changes.
type outlineWalk struct {
	names       Names
	chars       int
	first, last time.Time
	lines       []string
	actions     []action
	voiceTurns  int
	unread      int
}

// take handles one step of the walk.
func (walk *outlineWalk) take(each step) bool {
	switch {
	case each.did != nil:
		walk.actions = append(walk.actions, *each.did)
	case each.unread:
		walk.unread++
	case each.isTurn():
		walk.counted(each.said)
	}
	return true
}

// counted records a turn's time, and either the start of the asker's turn or
// one more assistant turn.
func (walk *outlineWalk) counted(said turn) {
	if walk.first.IsZero() {
		walk.first = said.at
	}
	walk.last = said.at
	switch said.who {
	case walk.names.asker:
		walk.lines = append(walk.lines, outlineLine(said, walk.chars))
	case walk.names.voice:
		walk.voiceTurns++
	}
}

// report formats the outline as Markdown.
func (walk *outlineWalk) report(path string, now time.Time) string {
	var report strings.Builder
	fmt.Fprintf(&report, "# %s, an outline\n\nbuilt %s by keel digest "+
		"from %s, by script, with no model. times are local.\n"+
		"%s to %s; %d turns of the asker's, %d of the assistant's.\n\n"+
		"## what %s said, in order\n\n", walk.names.voice,
		now.In(local).Format("2006-01-02"), filepath.Base(path),
		stamp(walk.first), stamp(walk.last), len(walk.lines),
		walk.voiceTurns, walk.names.asker)
	report.WriteString(unreadNote(walk.unread, "of the transcript"))
	report.WriteString(strings.Join(walk.lines, "\n"))
	report.WriteString("\n\n## what it did on disk, from its own " +
		"tool calls\n\n")
	if len(walk.actions) == 0 {
		report.WriteString("- nothing recorded\n")
	}
	for _, entry := range walk.actions {
		fmt.Fprintf(&report, "- %s  %s\n", stamp(entry.at)[5:],
			entry.what)
	}
	return report.String()
}

// sessionActions returns what a session did on disk: each write, edit and
// notebook edit by path, each file a patch changed, and each shell command
// that removes, moves, copies, commits, pushes or edits in place.
func sessionActions(path string) ([]action, error) {
	walk := &outlineWalk{}
	err := (&reader{}).walk(path, walk.take)
	return walk.actions, err
}

// shells are the tools that run a command: Claude Code's Bash, and Codex's
// shell, exec_command and local_shell (vulture's name for a
// local_shell_call).
var shells = map[string]bool{"Bash": true, "shell": true,
	"exec_command": true, "local_shell": true}

// actionsOf returns what one tool call did on disk.
func actionsOf(call *vulturev1.Call) []action {
	at := time.Time{}
	if call.HasTime() {
		at = call.GetTime().AsTime()
	}
	var input callInput
	raw := []byte(call.GetInput())
	decoded := json.Unmarshal(raw, &input) == nil
	switch name := call.GetTool(); {
	case name == "apply_patch":
		return patched(at, call.GetInput())
	case !decoded:
		// An input that is not a JSON object has no action to report.
		return nil
	case name == "Write" || name == "Edit" || name == "MultiEdit":
		what := strings.ToLower(name) + " " + input.FilePath
		return []action{{at, what}}
	case name == "NotebookEdit":
		return []action{{at, "notebookedit " + input.NotebookPath}}
	case shells[name]:
		words := strings.Fields(commandOf(input))
		cmd := strings.Join(words, " ")
		if !risky.MatchString(cmd) {
			return nil
		}
		if len(cmd) > 160 {
			cmd = cmd[:160]
		}
		return []action{{at, "bash: " + cmd}}
	}
	return nil
}

// commandOf returns a shell call's command. Codex's shell tool gives it as a
// list of words, and other Codex calls use cmd.
func commandOf(input callInput) string {
	switch command := input.Command.(type) {
	case string:
		return command
	case []any:
		var words []string
		for _, each := range command {
			if word, ok := each.(string); ok {
				words = append(words, word)
			}
		}
		return strings.Join(words, " ")
	}
	return input.Cmd
}

// patchFile matches a line in an apply_patch patch that names a file it adds,
// updates or deletes.
var patchFile = regexp.MustCompile(`(?m)^\*\*\* ` +
	`(?P<change>Add|Update|Delete) File: (?P<file>.+)$`)

// changeIn and fileIn are the indexes of the change and file groups in a
// patchFile match.
var (
	changeIn = patchFile.SubexpIndex("change")
	fileIn   = patchFile.SubexpIndex("file")
)

// patched returns an action for each file a patch changes.
func patched(at time.Time, patch string) []action {
	var out []action
	for _, found := range patchFile.FindAllStringSubmatch(patch, -1) {
		change := strings.ToLower(found[changeIn])
		file := strings.TrimSpace(found[fileIn])
		out = append(out, action{at, "patch " + change + " " + file})
	}
	return out
}

// Seam is what happened at one compaction: the /compact line the owner typed,
// the boundary, and the summary the harness gave the session afterwards.
type Seam struct {
	//ninja:vow gate json reads this field; it is the wire
	Number int `json:"n"`
	//ninja:vow gate json reads this field; it is the wire
	At string `json:"at"`
	//ninja:vow gate json reads this field; it is the wire
	AtLocal string `json:"at_local"`
	//ninja:vow gate json reads this field; it is the wire
	Trigger string `json:"trigger"`
	//ninja:vow gate json reads this field; it is the wire
	PreTokens int `json:"pre_tokens"`
	//ninja:vow gate json reads this field; it is the wire
	PostToken int `json:"post_tokens"`
	//ninja:vow gate json reads this field; it is the wire
	HerLine string `json:"her_line"`
	//ninja:vow gate json reads this field; it is the wire
	HerLineAt string `json:"her_line_at"`
	//ninja:vow gate json reads this field; it is the wire
	Summary string `json:"summary"`
}

var argsRe = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)

// seamSpan is how many lines on each side of a boundary are searched for the
// /compact line and the summary.
const seamSpan = 12

const compactCommand = "<command-name>/compact"

// pending is a seam that is still reading the lines after its boundary.
type pending struct {
	idx, left int
}

// seamWalk is the state of one pass: the seams found, the recent lines, and
// the seams still reading ahead. The file is never held in memory whole.
type seamWalk struct {
	seams  []Seam
	behind []vulture.Seen
	ahead  []pending
}

// line processes one line: it fills the seams still reading ahead, opens a
// seam at a compaction, and remembers the line.
func (walk *seamWalk) line(seen vulture.Seen) {
	kept := walk.ahead[:0]
	for _, waiting := range walk.ahead {
		fill(&walk.seams[waiting.idx], seen)
		if waiting.left--; waiting.left > 0 {
			kept = append(kept, waiting)
		}
	}
	walk.ahead = kept
	for _, event := range seen.Events() {
		if event.HasBoundary() {
			walk.boundary(seen, event.GetBoundary())
		}
	}
	walk.behind = append(walk.behind, seen)
	if len(walk.behind) > seamSpan {
		walk.behind = walk.behind[1:]
	}
}

// triggers maps a compaction trigger to the word the harness writes.
var triggers = map[vulturev1.Trigger]string{
	vulturev1.Trigger_TRIGGER_MANUAL: "manual",
	vulturev1.Trigger_TRIGGER_AUTO:   "auto",
}

// written formats a time as Claude Code writes timestamps, in UTC to the
// millisecond. It returns "" for the zero time.
func written(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format("2006-01-02T15:04:05.000Z")
}

// boundary opens a seam and fills it from the preceding lines, then from the
// boundary's own line, where Codex writes the summary.
func (walk *seamWalk) boundary(seen vulture.Seen,
	read *vulturev1.Boundary) {
	at := timeOf(seen)
	seam := Seam{Number: len(walk.seams) + 1, At: written(at),
		AtLocal:   stamp(at),
		Trigger:   triggers[read.GetTrigger()],
		PreTokens: int(read.GetTokensBefore()),
		PostToken: int(read.GetTokensAfter())}
	for i := len(walk.behind) - 1; i >= 0; i-- {
		fill(&seam, walk.behind[i])
	}
	fill(&seam, seen)
	walk.seams = append(walk.seams, seam)
	walk.ahead = append(walk.ahead, pending{len(walk.seams) - 1, seamSpan})
}

// timeOf returns a line's record time, or the zero time.
func timeOf(seen vulture.Seen) time.Time {
	for _, event := range seen.Events() {
		if record := event.GetRecord(); record.HasTime() {
			return record.GetTime().AsTime()
		}
	}
	return time.Time{}
}

// Seams walks a transcript from either harness once and returns every
// compaction with what the harness wrote around it.
func Seams(path string) ([]Seam, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	walk := &seamWalk{}
	for seen, err := range vulture.Scan(file, vulture.IDOf(path)) {
		if err != nil {
			return walk.seams, err
		}
		walk.line(seen)
	}
	return walk.seams, nil
}

// summaryOpens is how Claude Code starts a compaction summary.
const summaryOpens = "This session is being continued"

// fill takes the /compact line or the summary from a line near a compaction,
// if the seam does not have it yet. It looks only at turns from the owner's
// side.
func fill(seam *Seam, seen vulture.Seen) {
	for _, event := range seen.Events() {
		said := event.GetTurn()
		if said.GetRole() != vulturev1.Role_ROLE_USER {
			continue
		}
		text := strings.Join(said.GetTexts(), "\n")
		herLine := strings.Contains(text, compactCommand)
		switch {
		case seam.HerLine == "" && herLine:
			found := argsRe.FindStringSubmatch(text)
			if found != nil {
				seam.HerLine = strings.TrimSpace(found[1])
			}
			seam.HerLineAt = stamp(timeOf(seen))
		case seam.Summary == "" && (said.GetKind() ==
			vulturev1.TurnKind_TURN_KIND_SUMMARY ||
			strings.HasPrefix(text, summaryOpens)):
			seam.Summary = text
		}
	}
}

// WriteSeams writes the seams as JSON.
func WriteSeams(seams []Seam, out string) error {
	if mkErr := disk.MkdirAll(filepath.Dir(out), 0o755); mkErr != nil {
		return mkErr
	}
	// A list of plain structs always marshals.
	raw, _ := json.MarshalIndent(seams, "", " ")
	return disk.WriteFile(out, append(raw, '\n'), 0o644)
}
