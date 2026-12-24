// Package transcript reads a session transcript. That is either the JSONL
// file Claude Code writes at
// ~/.claude/projects/<project>/<session-id>.jsonl, or the rollout Codex
// writes under ~/.codex/sessions/YYYY/MM/DD/.
//
// It extracts what keel needs: the owner's turns, the agent's turns and tool
// calls, tool results, compaction boundaries, refusals, and the tree of
// parent links that shows which records are still current after a rewind.
//
// vulture (github.com/janearc/vulture) does the parsing, reading each line
// once, as the harness wrote it. This package decides what the records mean:
// who said a turn, which records are the owner's, and how a call is
// summarized.
package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/janearc/vulture"
	vulturev1 "github.com/janearc/vulture/api/vulture/v1"
	"github.com/janearc/vulture/tree"
)

// Who identifies the speaker of a turn.
type Who int

const (
	Operator  Who = iota // typed by the owner
	Assistant            // said by the agent
	// Summary is the harness's "This session is being continued"
	// text.
	Summary
)

// String returns the speaker's name.
func (who Who) String() string {
	switch who {
	case Operator:
		return "OPERATOR"
	case Assistant:
		return "assistant"
	case Summary:
		return "SUMMARY"
	}
	return fmt.Sprintf("Who(%d)", int(who))
}

// Turn is one message, with its time and speaker.
type Turn struct {
	at   time.Time
	who  Who
	text string
	line int // 1-based line in the transcript
	// model is the model that answered, without its vendor prefix.
	// It is set only on assistant turns.
	model  string
	effort string // assistant turns: low, medium, high or xhigh
}

// At returns when the turn was said.
func (turn Turn) At() time.Time { return turn.at }

// Who returns the speaker.
func (turn Turn) Who() Who { return turn.who }

// Text returns the text of the turn.
func (turn Turn) Text() string { return turn.text }

// Line returns the turn's 1-based line in the transcript.
func (turn Turn) Line() int { return turn.line }

// Boundary is one compaction. Everything before it was replaced by a summary.
type Boundary struct {
	at   time.Time
	line int
	// trigger is "auto", "manual", or "" if the record does not
	// say.
	trigger    string
	preTokens  int // context size before, as the harness counted it
	postTokens int // size of the summary
}

// At returns when the compaction happened.
func (boundary Boundary) At() time.Time { return boundary.at }

// Line returns the boundary's line in the transcript.
func (boundary Boundary) Line() int { return boundary.line }

// Trigger returns "auto", "manual", or "" if the record does not say.
func (boundary Boundary) Trigger() string { return boundary.trigger }

// PreTokens returns the context size before the compaction, as the harness
// counted it.
func (boundary Boundary) PreTokens() int { return boundary.preTokens }

// PostTokens returns the size of the summary in tokens.
func (boundary Boundary) PostTokens() int { return boundary.postTokens }

// Refusal is a record where the API refused a turn ("safeguards flagged this
// message"). keel counts these from the record instead of relying on the
// agent to report them or explain them away. A person who sees one may not
// mention it, for fear of causing another.
type Refusal struct {
	at   time.Time
	line int
	code string // the bracketed code in the error's Details, or "?"
}

// Code returns the bracketed code in the error's details, or "?".
func (refusal Refusal) Code() string { return refusal.code }

// Call is one tool call the agent made. A short reply from the owner is often
// about a call rather than about anything the agent said.
type Call struct {
	at   time.Time
	line int
	id   string // the tool_use id, which the result refers to
	name string // Bash, Read, Edit, ...
	// summary is the call's description, command, path or pattern,
	// whichever it has.
	summary string
}

// At returns when the call was made.
func (call Call) At() time.Time { return call.at }

// Line returns the call's line in the transcript.
func (call Call) Line() int { return call.line }

// ID returns the tool_use id, which the result refers to.
func (call Call) ID() string { return call.id }

// Name returns the tool name: Bash, Read, Edit, ...
func (call Call) Name() string { return call.name }

// Summary returns the call's description, command, path or pattern.
func (call Call) Summary() string { return call.summary }

// Transcript is one whole session.
type Transcript struct {
	path       string
	turns      []Turn
	boundaries []Boundary
	calls      []Call
	refusals   []Refusal
	results    []Result
	bytes      int64 // size of the file when it was read

	// tree holds the parent links of every record that has a uuid,
	// which separates the live branch from dead ones after a
	// rewind. linked reports whether there are any links.
	tree   *tree.Tree
	linked bool
	// dead is the number of records with a uuid that Live left out.
	dead int
}

// Path returns the file the transcript was read from.
func (session *Transcript) Path() string { return session.path }

// Turns returns the owner's and the agent's turns, in file order.
func (session *Transcript) Turns() []Turn { return session.turns }

// Boundaries returns the compactions, in file order.
func (session *Transcript) Boundaries() []Boundary { return session.boundaries }

// Calls returns the agent's tool calls, in file order.
func (session *Transcript) Calls() []Call { return session.calls }

// Refusals returns the records where the API refused a turn.
func (session *Transcript) Refusals() []Refusal { return session.refusals }

// Results returns the tool results, in file order.
func (session *Transcript) Results() []Result { return session.results }

// Bytes returns the size of the file when it was read.
func (session *Transcript) Bytes() int64 { return session.bytes }

// Dead returns how many records Live left out. It is zero before Live.
func (session *Transcript) Dead() int { return session.dead }

// Cut is a record whose parent is not in the file, which means rows were
// removed between it and the record it answered.
type Cut struct {
	line   int
	at     time.Time
	parent string // the uuid that is missing
}

// Line returns the line of the record whose parent is missing.
func (cut Cut) Line() int { return cut.line }

// At returns that record's timestamp.
func (cut Cut) At() time.Time { return cut.at }

// Parent returns the missing uuid.
func (cut Cut) Parent() string { return cut.parent }

// Cuts returns every record that names a parent the file does not have.
func (session *Transcript) Cuts() []Cut {
	var out []Cut
	for _, cut := range session.links().Cuts() {
		found := Cut{line: int(cut.Line()), at: cut.At(),
			parent: cut.Parent()}
		out = append(out, found)
	}
	return out
}

// Jump is a record timestamped earlier than the record before it in the file
// by more than a tolerance, which indicates copied history (a fork) or an
// edit. The harness stamps a compaction's summary two seconds before its
// boundary, so the tolerance needs to be minutes, not seconds.
type Jump struct {
	line int
	at   time.Time
	from time.Time // timestamp of the record before
}

// Line returns the line of the earlier-stamped record.
func (jump Jump) Line() int { return jump.line }

// At returns its timestamp.
func (jump Jump) At() time.Time { return jump.at }

// From returns the timestamp of the record before it.
func (jump Jump) From() time.Time { return jump.from }

// Jumps returns every backwards jump in time larger than tolerance.
func (session *Transcript) Jumps(tolerance time.Duration) []Jump {
	var out []Jump
	for _, jump := range session.links().Jumps(tolerance) {
		found := Jump{line: int(jump.Line()), at: jump.At(),
			from: jump.From()}
		out = append(out, found)
	}
	return out
}

// Origin describes where a fork came from: the first record that carries this
// file's own session id, and the session id of the records before it. It is
// not set if the whole file belongs to one session.
type Origin struct {
	session string    // session the copied history belonged to
	line    int       // first record that belongs to this session
	at      time.Time // its timestamp
}

// Session returns the session the copied history belonged to.
func (origin Origin) Session() string { return origin.session }

// Line returns the line of the first record that belongs to this session.
func (origin Origin) Line() int { return origin.line }

// At returns that record's timestamp.
func (origin Origin) At() time.Time { return origin.at }

// Origin returns a fork's parent session, if the copied history kept its
// sessionId. own is this file's session id, taken from its name.
func (session *Transcript) Origin(own string) (Origin, bool) {
	found, ok := session.links().Origin(own)
	if !ok {
		return Origin{}, false
	}
	return Origin{session: found.Session(), line: int(found.Line()),
		at: found.At()}, true
}

// Result is one tool result, measured by its size in the transcript, which is
// what it cost the context. Tool results make up most of what a compaction
// removes. toolUseID links it to its Call.
type Result struct {
	at        time.Time
	line      int
	bytes     int
	toolUseID string
}

// At returns when the result came back.
func (result Result) At() time.Time { return result.at }

// Bytes returns the result's size in the transcript.
func (result Result) Bytes() int { return result.bytes }

// ToolUseID returns the id of the call the result answers.
func (result Result) ToolUseID() string { return result.toolUseID }

// links returns the session's tree, or an empty tree if it has none.
func (session *Transcript) links() *tree.Tree {
	if session.tree == nil {
		return new(tree.Tree)
	}
	return session.tree
}

// Live returns the transcript as the harness currently sees it: the records on
// the parent chain from the last record back to the root, plus everything
// older than the point where the chain ends.
//
// A record whose parent is not in the file ends the chain early. That does not
// make the records before it dead.
//
// After a rewind, the abandoned windows are not on the chain, so Live leaves
// them out. Dead reports how many records were left out.
func (session *Transcript) Live() *Transcript {
	if !session.linked {
		return session
	}
	live := session.Alive()
	out := &Transcript{path: session.path, tree: session.tree,
		linked: session.linked, bytes: session.bytes,
		dead: session.tree.Dead()}
	for _, turn := range session.turns {
		if live(turn.line) {
			out.turns = append(out.turns, turn)
		}
	}
	for _, boundary := range session.boundaries {
		if live(boundary.line) {
			out.boundaries = append(out.boundaries, boundary)
		}
	}
	for _, call := range session.calls {
		if live(call.line) {
			out.calls = append(out.calls, call)
		}
	}
	for _, refused := range session.refusals {
		if live(refused.line) {
			out.refusals = append(out.refusals, refused)
		}
	}
	for _, result := range session.results {
		if live(result.line) {
			out.results = append(out.results, result)
		}
	}
	return out
}

// LeftBehind returns the boundaries that are not on the live branch. Each one
// is a window that a rewind abandoned, whose summary and handoff may still be
// on disk.
func (session *Transcript) LeftBehind() []Boundary {
	live := session.Alive()
	var out []Boundary
	for _, boundary := range session.boundaries {
		if !live(boundary.line) {
			out = append(out, boundary)
		}
	}
	return out
}

// Alive walks the parent chain back from the last record and returns a test
// for whether a line is on the current branch: the walk reaches it, or it is
// before the lowest line the walk reaches. A /rewind turns the file into a
// tree, and this is the branch the harness shows.
func (session *Transcript) Alive() func(line int) bool {
	alive := session.links().Alive()
	return func(line int) bool { return alive(int64(line)) }
}

// Projects returns the directory where the harness keeps transcripts.
// KEEL_PROJECTS overrides it, for tests and for reading a copy of the
// directory on another machine.
func Projects() string {
	if path := os.Getenv("KEEL_PROJECTS"); path != "" {
		return path
	}
	root, _ := vulture.Root()
	return root
}

// SessionOf returns the session id in a transcript's file name: Claude Code's
// <id>.jsonl, or the thread id in the name of a Codex rollout.
func SessionOf(path string) string { return vulture.IDOf(path) }

// rollouts returns the directory where Codex keeps its rollouts, which is
// CODEX_HOME or else ~/.codex. It is empty if there is no home directory.
func rollouts() string {
	home, _ := vulture.CodexRoot()
	return home
}

// library opens a vulture library over both harnesses' transcripts: Claude
// Code's projects and Codex's home. If only one of them exists, it opens that
// one. If neither does, it returns the error for the projects directory.
func library() (*vulture.Library, error) {
	both, err := vulture.OpenBoth(Projects(), rollouts())
	if err == nil {
		return both, nil
	}
	claude, err := vulture.Open(Projects())
	if err == nil {
		return claude, nil
	}
	codex, codexErr := vulture.OpenCodex(rollouts())
	if codexErr == nil {
		return codex, nil
	}
	return nil, err
}

// Find returns the path of the transcript for a session id, searching every
// project directory and every day of Codex's home.
func Find(sid string) (string, error) {
	library, err := library()
	if err != nil {
		return "", fmt.Errorf("transcript: %w", err)
	}
	found, err := library.Find(sid)
	if errors.Is(err, vulture.ErrNotFound) {
		return "", fmt.Errorf("transcript: no %s.jsonl under %s, "+
			"nor a rollout of it under %s: %w", sid, Projects(),
			rollouts(), err)
	}
	if err != nil {
		return "", fmt.Errorf("transcript: %w", err)
	}
	return found.GetPath(), nil
}

// Newest returns the id of the most recently written session for a working
// directory, from either harness. A /clear starts a new session id, so this is
// how a wake finds the session that just ended.
func Newest(cwd string) (string, error) {
	library, err := library()
	if err != nil {
		return "", fmt.Errorf("transcript: %w", err)
	}
	found, err := library.Newest(cwd)
	if err != nil {
		return "", fmt.Errorf("transcript: %w", err)
	}
	return found.GetId(), nil
}

// ProjectDir returns the harness's name for a project directory: the working
// directory with every character that is not a letter, digit or hyphen
// replaced by a hyphen.
func ProjectDir(cwd string) string { return vulture.ProjectDir(cwd) }

const summaryPrefix = "This session is being continued"

// Scan reads a whole transcript. It skips lines that are not JSON. The file is
// append-only, so an incomplete last line is normal.
func Scan(path string) (*Transcript, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("transcript: %w", err)
	}
	defer file.Close()
	session := &Transcript{path: path, tree: new(tree.Tree)}
	if info, err := file.Stat(); err == nil {
		session.bytes = info.Size()
	}
	own := vulture.IDOf(path)
	var line lineOf
	for event, err := range vulture.Read(file, own) {
		if err != nil {
			session.take(line)
			return session, fmt.Errorf("transcript: %s: %w", path,
				err)
		}
		if event.HasRecord() {
			session.take(line)
			line = lineOf{record: event}
		}
		line.events = append(line.events, event)
	}
	session.take(line)
	return session, nil
}

// lineOf holds the events from one line, with the record first.
type lineOf struct {
	record *vulturev1.Event
	events []*vulturev1.Event
}

// take adds one line's events to the transcript: the parent link, the size of
// a tool result, a refusal, and any turn, boundary or calls. A record without
// a readable time contributes none of the last three.
//
// Only Claude Code records are linked by uuid. A Codex rollout has no tree, so
// all of its lines are live, and its tool results still count.
//
// The empty lineOf before the first record adds nothing. A missing record
// reads as one with no uuid and no time, and no events follow it.
func (session *Transcript) take(line lineOf) {
	record := line.record.GetRecord()
	at := time.Time{}
	if record.HasTime() {
		at = record.GetTime().AsTime()
	}
	number := int(record.GetCite().GetLine())
	if record.GetUuid() != "" {
		session.tree.Add(line.record)
		session.linked = true
	}
	session.result(line.events, at, number, written(record, line.events))
	if !record.HasTime() {
		return
	}
	answers := firstResult(line.events) != nil
	for _, event := range line.events {
		session.add(event, record, answers, at, number)
	}
}

// result records a line's tool result, if it has one. size is the line's
// length in bytes, including the newline, which is what it cost the context.
// The first result's id ties it to its call. In Claude Code a result is part
// of a user record. In Codex it is a line of its own.
func (session *Transcript) result(events []*vulturev1.Event, at time.Time,
	number, size int) {
	answered := firstResult(events)
	if answered == nil {
		return
	}
	made := Result{at: at, line: number, bytes: size,
		toolUseID: answered.GetCallId()}
	session.results = append(session.results, made)
}

// add puts one event into the transcript if it is a refusal, a boundary, a
// named call, or a turn that keel counts.
func (session *Transcript) add(event *vulturev1.Event,
	record *vulturev1.Record, answers bool, at time.Time, number int) {
	switch {
	case event.HasRefusal():
		code := event.GetRefusal().GetCode()
		refused := Refusal{at: at, line: number, code: code}
		session.refusals = append(session.refusals, refused)
	case event.HasBoundary():
		boundary := boundaryOf(event.GetBoundary(), at, number)
		session.boundaries = append(session.boundaries, boundary)
	case event.HasCall() && event.GetCall().GetTool() != "":
		call := callOf(event.GetCall(), at, number)
		session.calls = append(session.calls, call)
	case event.HasTurn():
		turn, ok := turnOf(record, event.GetTurn(), answers, at, number)
		if ok {
			session.turns = append(session.turns, turn)
		}
	}
}

// written returns a line's length on disk: the record plus its newline. A
// truncated last line has no newline.
func written(record *vulturev1.Record, events []*vulturev1.Event) int {
	for _, event := range events {
		if event.GetFinding().GetKind() ==
			vulturev1.FindingKind_FINDING_KIND_TORN {
			return int(record.GetBytes())
		}
	}
	return int(record.GetBytes()) + 1
}

// firstResult returns the first tool result among a line's events, or nil.
func firstResult(events []*vulturev1.Event) *vulturev1.Result {
	for _, event := range events {
		if event.HasResult() {
			return event.GetResult()
		}
	}
	return nil
}

// triggers maps a compaction trigger to the word the harness writes.
var triggers = map[vulturev1.Trigger]string{
	vulturev1.Trigger_TRIGGER_MANUAL: "manual",
	vulturev1.Trigger_TRIGGER_AUTO:   "auto",
}

// boundaryOf converts a compaction to a Boundary, with the trigger and token
// counts if the harness wrote them.
func boundaryOf(read *vulturev1.Boundary, at time.Time, line int) Boundary {
	return Boundary{at: at, line: line,
		trigger:    triggers[read.GetTrigger()],
		preTokens:  int(read.GetTokensBefore()),
		postTokens: int(read.GetTokensAfter())}
}

// callOf converts a tool call to a Call, summarized from its input.
func callOf(read *vulturev1.Call, at time.Time, line int) Call {
	return Call{at: at, line: line, id: read.GetId(), name: read.GetTool(),
		summary: summaryOf(read.GetInput())}
}

// turnOf converts a record's turn to a Turn, and reports whether keel counts
// it. An agent turn counts if it has any text. An owner turn or harness
// summary does not count if it is meta, a sidechain, a tool result, or text
// the harness injected (it opens with a tag or is a cross-session message).
func turnOf(record *vulturev1.Record, read *vulturev1.Turn, answers bool,
	at time.Time, line int) (Turn, bool) {
	joined := strings.Join(read.GetTexts(), " ")
	text := strings.TrimSpace(joined)
	if read.GetRole() == vulturev1.Role_ROLE_ASSISTANT {
		model := strings.TrimPrefix(read.GetModel(), "claude-")
		return Turn{at: at, who: Assistant, text: text, line: line,
			model: model, effort: read.GetEffort()}, text != ""
	}
	if record.GetMeta() || record.GetSidechain() || answers ||
		text == "" || strings.HasPrefix(text, "<") ||
		strings.Contains(text, "cross-session-message") {
		return Turn{}, false
	}
	who := Operator
	if read.GetKind() == vulturev1.TurnKind_TURN_KIND_SUMMARY ||
		strings.HasPrefix(text, summaryPrefix) {
		who = Summary
	}
	return Turn{at: at, who: who, text: text, line: line}, true
}

// summaryOf returns a one-line summary of a tool call's input: its description
// if it has one, otherwise the command, path, pattern or prompt. A command
// given as a list of words, as Codex's shell tool does, is joined with spaces.
//
// If the input is plain text, such as the patch Codex's apply_patch takes, the
// summary is its first meaningful line.
func summaryOf(input string) string {
	value := decoded(input)
	if text, ok := value.(string); ok {
		return firstSaid(text)
	}
	fields, _ := value.(map[string]any)
	for _, key := range summaryKeys {
		text := spelled(fields[key])
		if strings.TrimSpace(text) != "" {
			return strings.Join(strings.Fields(text), " ")
		}
	}
	return ""
}

// decoded parses a call's input as JSON. Input that is not JSON, such as an
// apply_patch patch, is returned as a single string.
func decoded(input string) any {
	var value any
	if json.Unmarshal([]byte(input), &value) != nil {
		return input
	}
	return value
}

// envelope is the opening line of an apply_patch patch. It carries no content.
const envelope = "*** Begin"

// firstSaid returns the first line of text that is neither blank nor the start
// of a patch envelope, with runs of whitespace collapsed.
func firstSaid(text string) string {
	for _, line := range strings.Split(text, "\n") {
		said := strings.Join(strings.Fields(line), " ")
		if said != "" && !strings.HasPrefix(said, envelope) {
			return said
		}
	}
	return ""
}

// spelled returns a field as text. A string is returned as is, and a list of
// strings is joined with spaces. Anything else is "".
func spelled(value any) string {
	switch held := value.(type) {
	case string:
		return held
	case []any:
		words := make([]string, 0, len(held))
		for _, each := range held {
			word, ok := each.(string)
			if !ok {
				return ""
			}
			words = append(words, word)
		}
		return strings.Join(words, " ")
	}
	return ""
}

// Quiet returns how long ago the owner last typed. It reads only the end of
// the file, so it stays cheap on a transcript of hundreds of MB. It is used to
// keep a local model off the owner's GPU while they are typing.
func Quiet(path string, now time.Time) (time.Duration, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, fmt.Errorf("transcript: %w", err)
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("transcript: %w", err)
	}
	defer file.Close()
	return quietIn(file, info.Size(), now)
}

// quietTail is how much of the end of a transcript Quiet reads. It is enough
// to hold the owner's last turn and still cheap on a transcript of hundreds of
// MB.
const quietTail = 2 << 20

// quietIn is Quiet for a transcript of size bytes.
func quietIn(source io.ReaderAt, size int64,
	now time.Time) (time.Duration, error) {
	start := max(size-quietTail, 0)
	buf := make([]byte, size-start)
	if _, err := source.ReadAt(buf, start); err != nil && err != io.EOF {
		return 0, fmt.Errorf("transcript: %w", err)
	}
	read, err := tailOf(source, start, buf)
	if err != nil {
		return 0, fmt.Errorf("transcript: %w", err)
	}
	// In a Claude Code transcript, any user record that is not a
	// tool result and not meta counts as the owner being at the
	// keyboard, including slash commands, which is what a GPU
	// guard needs. In a Codex rollout, a typed turn counts.
	var last time.Time
	var line lineOf
	keep := func() {
		record := line.record.GetRecord()
		hers := record.GetType() == "user" && !record.GetMeta() &&
			firstResult(line.events) == nil
		if record.HasTime() && (hers || typedIn(line.events)) {
			last = record.GetTime().AsTime()
		}
	}
	for event, err := range vulture.Read(read, "") {
		if err != nil {
			return 0, fmt.Errorf("transcript: %w", err)
		}
		if event.HasRecord() {
			keep()
			line = lineOf{record: event}
		}
		line.events = append(line.events, event)
	}
	keep()
	// If there is no such record, report 9999 minutes, meaning
	// quiet.
	if last.IsZero() {
		return 9999 * time.Minute, nil
	}
	return now.Sub(last), nil
}

// tailOf returns a reader over the tail of a transcript, which begins at
// start, in a form vulture can read. vulture identifies a Codex rollout by its
// first line, which the tail has lost, so for a rollout that line is prepended.
//
// The first line is read to its newline however long it is, because a
// session_meta record holds all of Codex's base instructions. The read never
// goes past start. A tail from the start of the file already has its first
// line.
func tailOf(file io.ReaderAt, start int64, tail []byte) (io.Reader,
	error) {
	read := bytes.NewReader(tail)
	front := io.NewSectionReader(file, 0, start)
	head, err := bufio.NewReader(front).ReadBytes('\n')
	if err != nil && err != io.EOF {
		return nil, err
	}
	if !rollout(head) {
		return read, nil
	}
	return io.MultiReader(bytes.NewReader(head), read), nil
}

// rollout reports whether a first line is the start of a Codex rollout, as
// vulture reads it.
func rollout(head []byte) bool {
	for event := range vulture.Read(bytes.NewReader(head), "") {
		return event.GetRecord().GetType() == "session_meta"
	}
	return false
}

// typedIn reports whether a line's events include a turn the owner typed.
func typedIn(events []*vulturev1.Event) bool {
	for _, event := range events {
		turn := event.GetTurn()
		if turn.GetRole() == vulturev1.Role_ROLE_USER &&
			turn.GetKind() == vulturev1.TurnKind_TURN_KIND_TYPED {
			return true
		}
	}
	return false
}

// Count returns the number of turns of each kind, for status lines.
func (session *Transcript) Count() (hers, his, summaries int) {
	for _, turn := range session.turns {
		switch turn.who {
		case Operator:
			hers++
		case Assistant:
			his++
		case Summary:
			summaries++
		}
	}
	return
}

// RanAs returns the models and effort levels that answered in this transcript,
// each with its number of agent turns, most frequent first.
func (session *Transcript) RanAs() (models, efforts []string) {
	count := func(key func(Turn) string) []string {
		counts := map[string]int{}
		for _, turn := range session.turns {
			if turn.who == Assistant && key(turn) != "" {
				counts[key(turn)]++
			}
		}
		var keys []string
		for k := range counts {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(left, right int) bool {
			if counts[keys[left]] != counts[keys[right]] {
				return counts[keys[left]] > counts[keys[right]]
			}
			return keys[left] < keys[right]
		})
		var out []string
		for _, k := range keys {
			out = append(out, fmt.Sprintf("%s x%d", k, counts[k]))
		}
		return out
	}
	return count(
			func(turn Turn) string { return turn.model },
		), count(
			func(turn Turn) string { return turn.effort },
		)
}

// LastTyped returns the owner's most recent turn, or false if there is none.
func (session *Transcript) LastTyped() (Turn, bool) {
	for i := len(session.turns) - 1; i >= 0; i-- {
		if session.turns[i].who == Operator {
			return session.turns[i], true
		}
	}
	return Turn{}, false
}

// Mention is a tool call whose input names a path.
type Mention struct {
	line    int
	at      time.Time
	tool    string
	id      string
	form    string // the spelling that matched
	snippet string // the text around it
}

// Line returns the line of the call in the file.
func (mention Mention) Line() int { return mention.line }

// At returns when the call was made.
func (mention Mention) At() time.Time { return mention.at }

// Tool returns the name of the tool.
func (mention Mention) Tool() string { return mention.tool }

// Snippet returns the text around the match.
func (mention Mention) Snippet() string { return mention.snippet }

// Mentions streams the file at path and returns every tool call whose input
// contains one of forms, ignoring case. It checks each call's raw input first
// and decodes only the inputs that could match. Tool results and turns are not
// searched.
func Mentions(path string, forms []string) ([]Mention, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("transcript: %w", err)
	}
	defer file.Close()
	lowered := make([]string, len(forms))
	for i, form := range forms {
		lowered[i] = strings.ToLower(form)
	}
	var out []Mention
	for event, err := range vulture.Read(file, vulture.IDOf(path)) {
		if err != nil {
			return out, fmt.Errorf("transcript: %s: %w", path, err)
		}
		if !event.HasCall() || !mayMention(event.GetCall(), lowered) {
			continue
		}
		input := decoded(event.GetCall().GetInput())
		if found, ok := firstMention(jsonStrings(input), forms); ok {
			call := event.GetCall()
			found.line = int(call.GetCite().GetLine())
			found.at = vulture.When(event)
			found.tool, found.id = call.GetTool(), call.GetId()
			out = append(out, found)
		}
	}
	return out, nil
}

// mayMention reports whether a call's raw input could contain any form. It
// could if a form appears literally, or if it has a backslash, since a JSON
// escape can spell a form differently and the input has to be decoded.
func mayMention(call *vulturev1.Call, lowered []string) bool {
	written := strings.ToLower(call.GetInput())
	if strings.Contains(written, `\`) {
		return true
	}
	for _, form := range lowered {
		if strings.Contains(written, form) {
			return true
		}
	}
	return false
}

// firstMention returns the first string that contains a form, with the text
// around the match.
func firstMention(texts, forms []string) (Mention, bool) {
	for _, text := range texts {
		lower := asciiLower(text)
		for _, form := range forms {
			at := strings.Index(lower, asciiLower(form))
			if at >= 0 {
				return Mention{
					form:    form,
					snippet: around(text, at, len(form)),
				}, true
			}
		}
	}
	return Mention{}, false
}

// jsonStrings collects every string in a decoded JSON value, including object
// keys.
func jsonStrings(value any) []string {
	switch v := value.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, item := range v {
			out = append(out, jsonStrings(item)...)
		}
		return out
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var out []string
		for _, key := range keys {
			out = append(out, key)
			out = append(out, jsonStrings(v[key])...)
		}
		return out
	}
	return nil
}

// asciiLower lowercases ASCII letters only, so that an offset into the result
// is also an offset into the input. Full lowercasing can change a letter's
// length in bytes, which would shift a match and can cause a panic.
func asciiLower(text string) string {
	lowered := []byte(text)
	for i, char := range lowered {
		if 'A' <= char && char <= 'Z' {
			lowered[i] = char + 'a' - 'A'
		}
	}
	return string(lowered)
}

// around returns the text around a match, up to 70 bytes on each side, with
// whitespace collapsed.
func around(text string, at, length int) string {
	start, end := at-70, at+length+70
	if start < 0 {
		start = 0
	}
	if start > len(text) {
		start = len(text)
	}
	if end > len(text) {
		end = len(text)
	}
	if end < start {
		end = start
	}
	snippet := strings.Join(strings.Fields(text[start:end]), " ")
	if start > 0 {
		snippet = "..." + snippet
	}
	if end < len(text) {
		snippet += "..."
	}
	return snippet
}

// summaryKeys are the input fields used to summarize a call, in order of
// preference.
var summaryKeys = []string{"description", "command", "cmd", "file_path",
	"pattern", "query", "prompt", "url"}
