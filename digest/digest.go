// Package digest turns a session transcript into something two people can read
// together. It splits the transcript at compaction boundaries or cuts out the
// stretch between two times, measures the size of a cut, outlines a session,
// and reports what happened at each compaction. No model is involved.
//
// No output alters a word, though an outline keeps only the start of each
// turn. Every output says where it came from, when, and what it costs to hand
// to a session.
package digest

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/vulture"
	vulturev1 "github.com/janearc/vulture/api/vulture/v1"
)

// turn is one thing somebody said, as the transcript records it.
type turn struct {
	at   time.Time
	who  string // the asker, the voice, or relay
	text string
	note string // queued-message note
	id   string // first eight characters of the record's uuid, or of a hash
}

// Names holds what the two sides are called in a cut. The caller chooses the
// assistant's name. It is not assumed to be the agent.
type Names struct {
	voice string // name for the assistant's turns
	asker string // asking side, or a subagent's parent
}

// NewNames returns the names for the voice and the asker.
func NewNames(voice, asker string) Names {
	return Names{voice: voice, asker: asker}
}

// Voice returns the name of the assistant in a cut.
func (names Names) Voice() string { return names.voice }

// Asker returns the name of the asking side in a cut.
func (names Names) Asker() string { return names.asker }

// noise lists prefixes of text that the harness adds to the owner's side.
var noise = []string{"<bash-input", "<bash-stdout", "<bash-stderr",
	"<command-name", "<command-message", "<local-command", "<user-memory",
	"<system-reminder", "Caveat:", "This session is being continued",
	"<task-notification", "[Request interrupted", "[SYSTEM NOTIFICATION"}

// relay lists prefixes of messages from another session that arrive on the
// owner's side.
var relay = []string{"Another Claude session sent a message",
	"<cross-session-message", "<agent-message", "[Subagent hand-back]"}

// userText classifies a turn from the owner's side. It returns who said it and
// the text, with a note of any images. ok is false if the turn has no text or
// images, is harness noise, or is marked as written by the harness. Messages
// relayed from another session are returned even if so marked.
func userText(text string, images int, isMeta bool) (who, said string,
	ok bool) {
	text = withImages(text, images)
	lead := strings.TrimLeft(text, " \t\n")
	if lead == "" || hasPrefix(lead, noise) {
		return "", "", false
	}
	head := lead
	if len(head) > 400 {
		head = head[:400]
	}
	if hasPrefix(lead, relay) ||
		strings.Contains(head, "<cross-session-message") {
		return "relay", text, true
	}
	// isMeta means the harness wrote the record, such as a skill body, a
	// command caveat or a scheduled repeat of a prompt. Nobody typed it.
	if isMeta {
		return "", "", false
	}
	return "asker", text, true
}

// withImages appends a note of the number of images to a turn's text, if it
// had any.
func withImages(text string, images int) string {
	if images == 0 {
		return text
	}
	plural := "s"
	if images == 1 {
		plural = ""
	}
	if text != "" {
		text += "\n"
	}
	return text + fmt.Sprintf("[%d image%s]", images, plural)
}

// hasPrefix reports whether text starts with any of the prefixes.
func hasPrefix(text string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// turnID returns a turn's id: the first eight characters of its record's uuid,
// which the transcript never changes. A message typed while the assistant was
// working has no uuid, so its id comes from a hash of its time and text, which
// do not change either.
func turnID(uuid, stamp, content string) string {
	if id := strings.ReplaceAll(uuid, "-", ""); len(id) >= 8 {
		return id[:8]
	} else if id != "" {
		return id
	}
	sum := sha1.Sum([]byte(stamp + "\x00" + content))
	return hex.EncodeToString(sum[:])[:8]
}

// parseTime parses a transcript timestamp, with or without fractional seconds.
// An invalid one gives the zero time.
func parseTime(stamp string) time.Time {
	at, _ := time.Parse(time.RFC3339Nano, stamp)
	return at
}

// reader walks a transcript from either harness once, through vulture, and
// passes each turn to a function in file order. That includes turns with
// images and messages typed while the assistant was working, which Claude Code
// records only as queue operations.
//
// It holds no more of the file than the current line.
type reader struct {
	names  Names
	typed  map[string][]string // send times by content
	unread int                 // long lines unread
}

// step is one item from a walk: a turn, a compaction (which ends a window), a
// change a tool call made on disk, or a line too long to read.
type step struct {
	said       turn
	compaction bool
	did        *action
	unread     bool
}

// walk calls fn for every step in path, in file order. It stops if fn returns
// false.
func (walker *reader) walk(path string, fn func(step) bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	walker.typed = map[string][]string{}
	walker.unread = 0
	for seen, err := range vulture.Scan(file, vulture.IDOf(path)) {
		if err != nil {
			return err
		}
		for _, each := range walker.steps(seen) {
			if !fn(each) {
				return nil
			}
		}
	}
	return nil
}

// each calls fn for every turn in path. It stops if fn returns false.
func (walker *reader) each(path string, fn func(turn) bool) error {
	return walker.walk(path, turnsTo(fn).take)
}

// turnsTo is a function that receives only turns.
type turnsTo func(turn) bool

// take passes a turn to fn and skips any other step.
func (fn turnsTo) take(each step) bool {
	return !each.isTurn() || fn(each.said)
}

// isTurn reports whether a step is a turn.
func (each step) isTurn() bool {
	return !each.compaction && each.did == nil && !each.unread
}

// overCap is vulture's finding for a line longer than its limit. vulture does
// not read such a line, so a cut has to say that it is missing.
const overCap = vulturev1.FindingKind_FINDING_KIND_OVER_CAP

// steps returns what one line contributes to a cut: a compaction, turns, disk
// changes from tool calls, a queued message delivered mid-turn, or a note that
// the line was too long to read.
func (walker *reader) steps(seen vulture.Seen) []step {
	var record *vulturev1.Record
	var out []step
	for _, event := range seen.Events() {
		switch {
		case event.GetFinding().GetKind() == overCap:
			walker.unread++
			out = append(out, step{unread: true})
		case event.HasRecord():
			record = event.GetRecord()
		case event.HasBoundary():
			out = append(out, step{compaction: true})
		case event.HasCall():
			for _, did := range actionsOf(event.GetCall()) {
				out = append(out, step{did: &did})
			}
		case event.HasTurn():
			said, ok := walker.spoken(event.GetTurn(), record,
				given(seen.Images()))
			if ok {
				out = append(out, step{said: said})
			}
		}
	}
	if asked := seen.Queued(); asked != nil {
		if said, ok := walker.queued(*asked); ok {
			out = append(out, step{said: said})
		}
	}
	return out
}

// given counts the images the owner attached to a turn. Images inside a tool
// call or result do not count.
func given(images []vulture.Image) int {
	count := 0
	for _, image := range images {
		if !image.InTool() {
			count++
		}
	}
	return count
}

// queued handles a message typed while the assistant was working. The enqueue
// record gives the time it was sent, and the remove record that absorbed it
// gives the time it was delivered. A message that userText rejects is not a
// turn.
func (walker *reader) queued(asked vulture.Queued) (turn, bool) {
	content := asked.Content()
	if asked.Operation() == "enqueue" {
		walker.typed[content] = append(walker.typed[content],
			asked.Written())
		return turn{}, false
	}
	absorbed := asked.Reason() == "absorbed_mid_turn"
	if asked.Operation() != "remove" || !absorbed {
		return turn{}, false
	}
	sent := asked.Written()
	if queue := walker.typed[content]; len(queue) > 0 {
		sent, walker.typed[content] = queue[0], queue[1:]
	}
	who, text, ok := userText(content, 0, false)
	if !ok {
		return turn{}, false
	}
	return turn{at: parseTime(asked.Written()), who: walker.name(who),
		text: text,
		note: fmt.Sprintf("sent %s while %s was working",
			parseTime(sent).In(local).Format("15:04"),
			walker.names.voice),
		id: turnID("", asked.Written(), content)}, true
}

// spoken converts a turn from the owner or the assistant, with its image
// count. A compaction summary belongs to neither.
func (walker *reader) spoken(said *vulturev1.Turn, record *vulturev1.Record,
	images int) (turn, bool) {
	text := strings.Join(said.GetTexts(), "\n")
	var who string
	switch said.GetRole() {
	case vulturev1.Role_ROLE_ASSISTANT:
		who = "voice"
	case vulturev1.Role_ROLE_USER:
		if said.GetKind() == vulturev1.TurnKind_TURN_KIND_SUMMARY {
			return turn{}, false
		}
		var ok bool
		who, text, ok = userText(text, images, record.GetMeta())
		if !ok {
			return turn{}, false
		}
	default:
		return turn{}, false
	}
	if strings.TrimSpace(text) == "" {
		return turn{}, false
	}
	at := time.Time{}
	if record.HasTime() {
		at = record.GetTime().AsTime()
	}
	return turn{at: at, who: walker.name(who), text: text,
		id: idOf(record, at, text)}, true
}

// idOf returns a turn's id from its record's uuid. A Codex record has none, so
// its id comes from the time and text.
func idOf(record *vulturev1.Record, at time.Time, text string) string {
	if record.GetUuid() != "" {
		return turnID(record.GetUuid(), "", "")
	}
	return turnID("", at.UTC().Format(time.RFC3339Nano), text)
}

// name returns what a side is called in this cut.
func (walker *reader) name(side string) string {
	switch side {
	case "voice":
		return walker.names.voice
	case "asker":
		return walker.names.asker
	}
	return side
}

// local is the owner's time zone. Transcripts are in UTC, and everything the
// owner reads is shown in this zone.
var local = zoneOr("America/Los_Angeles")

// zoneOr returns the named time zone, or UTC if it cannot be loaded.
func zoneOr(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

// stamp formats a time in the local zone, as cuts show it.
func stamp(at time.Time) string {
	return at.In(local).Format("2006-01-02 15:04")
}

// heading returns a turn's heading in a cut: who, local time, note and id.
func heading(said turn) string {
	note := ""
	if said.note != "" {
		note = "  (" + said.note + ")"
	}
	return fmt.Sprintf("## %s  %s%s  {#%s}", said.who, stamp(said.at)[5:],
		note, said.id)
}

// words counts the words in text.
func words(text string) int {
	return len(strings.Fields(text))
}

// Window is one window's row in windows.json.
type Window struct {
	//ninja:vow gate json reads this field; it is the wire
	Window int `json:"window"`
	//ninja:vow gate json reads this field; it is the wire
	File string `json:"file"`
	//ninja:vow gate json reads this field; it is the wire
	From string `json:"from"`
	//ninja:vow gate json reads this field; it is the wire
	To string `json:"to"`
	//ninja:vow gate json reads this field; it is the wire
	FromLocal string `json:"from_local"`
	//ninja:vow gate json reads this field; it is the wire
	ToLocal string `json:"to_local"`
	//ninja:vow gate json reads this field; it is the wire
	Turns int `json:"turns"`
	//ninja:vow gate json reads this field; it is the wire
	HersWords int `json:"hers_words"`
	//ninja:vow gate json reads this field; it is the wire
	VoiceWords int `json:"his_words"`
	//ninja:vow gate json reads this field; it is the wire
	Tokens int `json:"tokens"`
	//ninja:vow gate json reads this field; it is the wire
	Unread int `json:"unread,omitempty"`
}

// unreadNote returns a note of how many lines were longer than vulture's limit
// and are missing from the cut, or "" if there were none.
func unreadNote(count int, where string) string {
	switch count {
	case 0:
		return ""
	case 1:
		return "\none line " + where + " ran over vulture's line " +
			"cap, and is not in this cut.\n"
	}
	return fmt.Sprintf("\n%d lines %s ran over vulture's line cap, and "+
		"are not in this cut.\n", count, where)
}

// tokens estimates the token cost of a number of words, taking a token to be
// three quarters of a word.
func tokens(count int) int {
	return int(float64(count)/0.75 + 0.5)
}

// cutHeader returns the top of a cut: its title, its source, and the promise
// that text is verbatim.
func cutHeader(title, source string, now time.Time) string {
	return fmt.Sprintf("# %s\n\ncut %s by keel digest from %s. both "+
		"voices, verbatim, oldest\nfirst. no word is altered.\n", title,
		now.In(local).Format("2006-01-02"), filepath.Base(source))
}

// windowCut is the window CutAll is building: its text, the times of the first
// and last turns, the turn and word counts, the rows of windows already
// written, and the error if a window could not be written.
type windowCut struct {
	path, dir string
	names     Names
	now       time.Time
	rows      []Window
	buf       strings.Builder
	first     time.Time
	last      time.Time
	hers      int
	voice     int
	count     int
	unread    int
	win       int
	unwritten error
}

// flush writes the current window to its file and adds its row. A window with
// no turns and no unread lines is not written. One with only unread lines is
// written, to say so.
func (cut *windowCut) flush() error {
	if cut.count == 0 && cut.unread == 0 {
		return nil
	}
	row := Window{Window: cut.win, Turns: cut.count, HersWords: cut.hers,
		VoiceWords: cut.voice, Tokens: tokens(cut.hers + cut.voice),
		Unread: cut.unread}
	title := fmt.Sprintf("window %d, no line of it could be read", cut.win)
	row.File = fmt.Sprintf("w%02d-unread.md", cut.win)
	if cut.count > 0 {
		day := stamp(cut.first)[:10]
		row.File = fmt.Sprintf("w%02d-%s.md", cut.win, day)
		title = fmt.Sprintf("window %d, %s to %s, local time", cut.win,
			stamp(cut.first), stamp(cut.last))
		row.From = cut.first.UTC().Format(time.RFC3339)
		row.To = cut.last.UTC().Format(time.RFC3339)
		row.FromLocal, row.ToLocal = stamp(cut.first), stamp(cut.last)
	}
	text := cutHeader(title, cut.path, cut.now) +
		unreadNote(cut.unread, "here") + cut.buf.String()
	file := filepath.Join(cut.dir, row.File)
	if err := disk.WriteFile(file, []byte(text), 0o644); err != nil {
		return err
	}
	cut.rows = append(cut.rows, row)
	return nil
}

// take handles one step of the walk. A turn goes into the current window. A
// compaction writes that window and starts the next one. It stops the walk if
// the window cannot be written.
func (cut *windowCut) take(each step) bool {
	if each.isTurn() {
		cut.add(each.said)
	}
	if each.unread {
		cut.unread++
	}
	if !each.compaction {
		return true
	}
	if cut.unwritten = cut.flush(); cut.unwritten != nil {
		return false
	}
	cut.next()
	return true
}

// next starts an empty window after a compaction boundary.
func (cut *windowCut) next() {
	cut.win++
	cut.buf.Reset()
	cut.first, cut.last = time.Time{}, time.Time{}
	cut.hers, cut.voice, cut.count, cut.unread = 0, 0, 0, 0
}

// add appends a turn to the current window and counts its words for the side
// that said it.
func (cut *windowCut) add(said turn) {
	if cut.first.IsZero() {
		cut.first = said.at
	}
	cut.last = said.at
	cut.count++
	switch said.who {
	case cut.names.asker:
		cut.hers += words(said.text)
	case cut.names.voice:
		cut.voice += words(said.text)
	}
	fmt.Fprintf(&cut.buf, "\n%s\n\n%s\n", heading(said), said.text)
}

// CutAll walks the transcript once and writes one file per compaction window
// into dir, named wNN-DATE.md, with windows.json next to them. Only the
// current window is held in memory, so a 650 MB transcript takes seconds.
func CutAll(path, dir string, names Names, now time.Time) ([]Window,
	error) {
	if err := disk.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	walker := &reader{names: names}
	cut := &windowCut{path: path, dir: dir, names: names, now: now}
	err := walker.walk(path, cut.take)
	if cut.unwritten != nil {
		return cut.rows, cut.unwritten
	}
	if err != nil {
		return cut.rows, err
	}
	if err := cut.flush(); err != nil {
		return cut.rows, err
	}
	raw, _ := json.MarshalIndent(cut.rows, "", " ")
	return cut.rows, disk.WriteFile(filepath.Join(dir, "windows.json"),
		append(raw, '\n'), 0o644)
}

// Cut writes the turns from from up to, but not including, to, from both
// sides, verbatim, and returns how many. The header gives the times of the
// first and last turns written.
func Cut(path, out string, from, to time.Time, names Names,
	now time.Time) (int, error) {
	walker := &reader{names: names}
	var buf strings.Builder
	var first, last time.Time
	count := 0
	err := walker.each(path, func(said turn) bool {
		if said.at.Before(from) || !said.at.Before(to) {
			return true
		}
		if first.IsZero() {
			first = said.at
		}
		last = said.at
		count++
		fmt.Fprintf(&buf, "\n%s\n\n%s\n", heading(said), said.text)
		return true
	})
	if err != nil {
		return 0, err
	}
	if count == 0 {
		first, last = from, to
	}
	title := fmt.Sprintf("%s, %s to %s, local time", names.voice,
		stamp(first), stamp(last))
	head := cutHeader(title, path, now)
	head = strings.Replace(head, "both voices", "the assistant here is "+
		names.voice+". both voices", 1)
	// A line too long to read has no time, so it could fall inside or
	// outside the span. The note counts them for the whole transcript.
	head += unreadNote(walker.unread, "of the transcript, in this span or "+
		"out of it,")
	if err := disk.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return 0, err
	}
	return count, disk.WriteFile(out, []byte(head+buf.String()), 0o644)
}

// Stats is the size of a cut: its words, in total and for each side, and the
// cost of handing it to a session.
type Stats struct {
	words, hers, voice, tokens int
	// share is the cut as a percentage of a million-token context window.
	share float64
}

// Words returns the number of words in the cut.
func (stats Stats) Words() int { return stats.words }

// Hers returns the number of words from the asking side.
func (stats Stats) Hers() int { return stats.hers }

// Voice returns the number of words from the assistant.
func (stats Stats) Voice() int { return stats.voice }

// Tokens returns the estimated token cost of the cut.
func (stats Stats) Tokens() int { return stats.tokens }

// Share returns the cut as a percentage of a million-token context window.
func (stats Stats) Share() float64 { return stats.share }

// Weigh reads a cut file and counts its words. It tells the sides apart by the
// turn headings, which use the names the cut was made with.
func Weigh(file string, names Names) (Stats, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return Stats{}, err
	}
	text := string(raw)
	asker, voice := names.asker, names.voice
	var stats Stats
	who := ""
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "## ") {
			who = strings.Fields(line)[1]
			continue
		}
		switch who {
		case asker:
			stats.hers += words(line)
		case voice:
			stats.voice += words(line)
		}
	}
	stats.words = words(text)
	stats.tokens = tokens(stats.words)
	stats.share = 100 * float64(stats.tokens) / 1e6
	return stats, nil
}

// Index writes index.md in dir from windows.json, with one row per window.
func Index(dir string, now time.Time) error {
	raw, err := os.ReadFile(filepath.Join(dir, "windows.json"))
	if err != nil {
		return err
	}
	var rows []Window
	if err := json.Unmarshal(raw, &rows); err != nil {
		return err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "# windows\n\nbuilt %s by keel digest from "+
		"windows.json. one row per compaction\nwindow. times are "+
		"local. words are counted, not read.\n\n",
		now.In(local).Format("2006-01-02"))
	out.WriteString("| win | from | to | turns | hers | voice | tokens |" +
		" file |\n")
	out.WriteString("|---:|---|---|---:|---:|---:|---:|---|\n")
	total := 0
	for _, row := range rows {
		fmt.Fprintf(&out, "| %d | %s | %s | %d | %s | %s | %s |"+
			" `%s` |\n",
			row.Window, row.FromLocal, row.ToLocal, row.Turns,
			commas(row.HersWords), commas(row.VoiceWords),
			commas(row.Tokens), row.File)
		total += row.Tokens
	}
	fmt.Fprintf(&out, "\n%d windows, about %s tokens in all.\n", len(rows),
		commas(total))
	return disk.WriteFile(filepath.Join(dir, "index.md"),
		[]byte(out.String()), 0o644)
}

// commas formats a count with thousands separators.
func commas(count int) string {
	digits := fmt.Sprint(count)
	if len(digits) <= 3 {
		return digits
	}
	var out []string
	for len(digits) > 3 {
		out = append([]string{digits[len(digits)-3:]}, out...)
		digits = digits[:len(digits)-3]
	}
	return strings.Join(append([]string{digits}, out...), ",")
}
