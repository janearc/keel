package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/keel/transcript"
)

// handshake reports, in numbers, what state the agent's record is in, so that
// the owner is not left talking to a session that has lost its context without
// being told. Every line is read from disk.
//
// The three recall questions are written by the owner
// (ROOT/keel/handshake-checks.json). The agent answers them before it sees the
// expected answers.
//
// Each run is saved to ROOT/handshakes/<timestamp>.json so the next run can
// compare against it. No session id is required or validated, because what can
// be verified is what is on disk.

// hsRecord is one saved run. The JSON keys match the earlier handshake's where
// they mean the same thing, so both sets of records can be read together.
type hsRecord struct {
	//ninja:vow gate json reads this field; it is the wire
	At string `json:"at"`
	//ninja:vow gate json reads this field; it is the wire
	Session string `json:"session"`
	//ninja:vow gate json reads this field; it is the wire
	Model string `json:"model"`
	//ninja:vow gate json reads this field; it is the wire
	Effort string `json:"effort"`
	//ninja:vow gate json reads this field; it is the wire
	CtxPct *float64 `json:"ctx_pct"`
	//ninja:vow gate json reads this field; it is the wire
	CostUSD *float64 `json:"cost_usd"`
	//ninja:vow gate json reads this field; it is the wire
	Compactions int `json:"compactions"`
	//ninja:vow gate json reads this field; it is the wire
	LastCompaction *hsCompac `json:"last_compaction"`
	//ninja:vow gate json reads this field; it is the wire
	HandoffByHand *hsFile `json:"handoff_by_hand"`
	//ninja:vow gate json reads this field; it is the wire
	NowMD *hsFile `json:"now_md"`
	//ninja:vow gate json reads this field; it is the wire
	MemoryFiles []string `json:"memory_files"`
	//ninja:vow gate json reads this field; it is the wire
	MemoryIndex int `json:"memory_index_lines"`
	//ninja:vow gate json reads this field; it is the wire
	MemoryIndexSize int `json:"memory_index_bytes"`
	//ninja:vow gate json reads this field; it is the wire
	TranscriptBytes int64 `json:"transcript_bytes"`
	//ninja:vow gate json reads this field; it is the wire
	MemoryAdded []string `json:"memory_added"`
	//ninja:vow gate json reads this field; it is the wire
	MemoryRemoved []string `json:"memory_removed"`
	//ninja:vow gate json reads this field; it is the wire
	PrevHandshake string `json:"prev_handshake"`
	//ninja:vow gate json reads this field; it is the wire
	Recall string `json:"recall"`
	//ninja:vow gate json reads this field; it is the wire
	Refusals int `json:"refusals"`
	//ninja:vow gate json reads this field; it is the wire
	RefusalsCodes []string `json:"refusals_codes"`
	//ninja:vow gate json reads this field; it is the wire
	NewRefusals int `json:"new_refusals"`
	//ninja:vow gate json reads this field; it is the wire
	HerLastTurn string `json:"her_last_turn_at"`
	//ninja:vow gate json reads this field; it is the wire
	HerTurns int `json:"her_turns"`
	//ninja:vow gate json reads this field; it is the wire
	HisTurns int `json:"his_turns"`
	//ninja:vow gate json reads this field; it is the wire
	SessionFrom string `json:"session_source"`
}

type hsCompac struct {
	//ninja:vow gate json reads this field; it is the wire
	At string `json:"at"`
	//ninja:vow gate json reads this field; it is the wire
	Trigger string `json:"trigger"`
	//ninja:vow gate json reads this field; it is the wire
	Pre int `json:"pre"`
	//ninja:vow gate json reads this field; it is the wire
	Post int `json:"post"`
}

type hsFile struct {
	//ninja:vow gate json reads this field; it is the wire
	AgeMin int `json:"age_min"`
	//ninja:vow gate json reads this field; it is the wire
	Session string `json:"session,omitempty"`
}

type hsCheck struct {
	//ninja:vow gate json reads this field; it is the wire
	Question string `json:"q"`
	//ninja:vow gate json reads this field; it is the wire
	MustContain []string `json:"must_contain"`
}

// spool returns the statusline's record of a session: model, context used and
// cost. KEEL_SPOOL overrides its directory.
func spool(sid string) map[string]any {
	dir := os.Getenv("KEEL_SPOOL")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, "var", "the cluster", "claude-spool")
	}
	raw, err := os.ReadFile(filepath.Join(dir, sid+".json"))
	if err != nil {
		return nil
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return nil
	}
	return payload
}

// dig walks a decoded JSON value down a chain of keys.
func dig(payload map[string]any, keys ...string) any {
	var cur any = payload
	for _, k := range keys {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[k]
	}
	return cur
}

// The harness loads only the first 200 lines or 25KB of MEMORY.md, whichever
// comes first. Entries past that are silently left out.
const (
	memoryIndexLineCap = 200
	memoryIndexByteCap = 25 * 1000 // the stricter reading of "25KB"
)

// memoryDir returns the auto-memory directory for a working directory.
// KEEL_MEMORY wins, then memory: in the record's config.yml. Otherwise it is
// autoMemoryDirectory from the directory's settings.local.json or
// settings.json, or the default under ~/.claude/projects.
func memoryDir(home *paths, cwd string) string {
	if override := os.Getenv("KEEL_MEMORY"); override != "" {
		return override
	}
	// memory: in config.yml names the session's own directory. The record
	// belongs to one session, and without this a handshake run from the
	// record's home measures an empty directory.
	if home != nil {
		if cfg, err := loadConfig(home); err == nil &&
			cfg.Memory() != "" {
			return cfg.Memory()
		}
	}
	return memoryPlaces(cwd)[0]
}

// memory describes the auto-memory directory: its files, the number of index
// entries, the index size in bytes and the index's age.
func memory(
	home *paths,
	cwd string,
) (files []string, index, indexBytes int, indexAge time.Duration) {
	dir := memoryDir(home, cwd)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, 0, -1
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".md") ||
			name == "MEMORY.md" ||
			name == "README.md" {
			continue
		}
		files = append(files, name)
	}
	sort.Strings(files)
	indexPath := filepath.Join(dir, "MEMORY.md")
	if raw, err := os.ReadFile(indexPath); err == nil {
		indexBytes = len(raw)
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "- [") {
				index++
			}
		}
		if info, err := os.Stat(indexPath); err == nil {
			indexAge = time.Since(info.ModTime())
		}
	}
	return files, index, indexBytes, indexAge
}

// indexVerdict warns if the index is near or over what the harness loads. It
// returns "" otherwise.
func indexVerdict(lines, bytes int) string {
	switch {
	case lines > memoryIndexLineCap || bytes > memoryIndexByteCap:
		return fmt.Sprintf(
			overCapLine,
			lines,
			memoryIndexLineCap,
			bytes,
			memoryIndexByteCap,
		)
	case lines > memoryIndexLineCap-10 || bytes > memoryIndexByteCap-1500:
		return fmt.Sprintf(
			nearCapLine,
			lines,
			memoryIndexLineCap,
			bytes,
			memoryIndexByteCap,
		)
	}
	return ""
}

// hsDir returns the record's handshakes directory.
func hsDir(home *paths) string {
	return filepath.Join(home.root, "handshakes")
}

// lastRecord returns the newest saved handshake and its path.
func lastRecord(home *paths) (*hsRecord, string) {
	files, _ := filepath.Glob(filepath.Join(hsDir(home), "*.json"))
	if len(files) == 0 {
		return nil, ""
	}
	sort.Strings(files)
	raw, err := os.ReadFile(files[len(files)-1])
	if err != nil {
		return nil, ""
	}
	var rec hsRecord
	if json.Unmarshal(raw, &rec) != nil {
		return nil, ""
	}
	return &rec, files[len(files)-1]
}

// readChecks reads the recall questions file, keeping at most three.
func readChecks(home *paths) []hsCheck {
	raw, err := os.ReadFile(
		filepath.Join(home.keel, "handshake-checks.json"),
	)
	if err != nil {
		return nil
	}
	var qs []hsCheck
	_ = json.Unmarshal(raw, &qs)
	if len(qs) > 3 {
		qs = qs[:3]
	}
	return qs
}

// minutes returns a duration in whole minutes.
func minutes(span time.Duration) int { return int(span.Minutes()) }

// handshakeFacts is what one run gathers before printing: the new record, the
// previous one, the time, and two facts about the memory directory that the
// record does not store.
type handshakeFacts struct {
	rec      hsRecord
	prev     *hsRecord
	now      time.Time
	cwd      string
	indexAge time.Duration
}

// handshake prints the report and the recall questions, and saves the run.
// source is the SessionStart source ("clear", "compact" and so on) when run as
// a hook, and "manual" otherwise.
func handshake(
	home *paths,
	out io.Writer,
	source string,
	clock time.Time,
) error {
	if err := home.need(); err != nil {
		return err
	}
	path, err := home.find()
	if err != nil {
		return err
	}
	ts, err := transcript.Scan(path)
	if err != nil {
		return err
	}
	run := handshakeBuild(home, ts.Live(), clock)
	if err := disk.MkdirAll(hsDir(home), 0o755); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(run.rec, "", " ")
	stamp := run.now.Format("20060102-150405") + ".json"
	file := filepath.Join(hsDir(home), stamp)
	if err := atomic(file, raw); err != nil {
		return err
	}
	handshakeReport(out, home, source, run)
	return nil
}

// handshakeBuild reads the disk and the transcript and builds this run's
// record, one part at a time in the order of the report. It writes nothing.
func handshakeBuild(
	home *paths,
	ts *transcript.Transcript,
	clock time.Time,
) handshakeFacts {
	now := clock.In(local())
	prev, _ := lastRecord(home)
	rec := hsRecord{
		At:          now.Format("2006-01-02T15:04:05-07:00"),
		Session:     home.session[:min(8, len(home.session))],
		SessionFrom: home.sessionFrom,
	}
	handshakeModel(&rec, ts)
	handshakeSpoolFigures(&rec, home.session)
	handshakeTurns(&rec, ts, now)
	handshakeHandoffs(&rec, home, now)
	run := handshakeFacts{rec: rec, prev: prev, now: now}
	handshakeMemory(&run, home)
	handshakeRefusals(&run.rec, ts, prev)
	return run
}

// handshakeModel records which models and effort levels the session ran as.
func handshakeModel(rec *hsRecord, ts *transcript.Transcript) {
	models, efforts := ts.RanAs()
	if len(models) > 0 {
		rec.Model = strings.Join(models, ", ")
		rec.Effort = strings.Join(efforts, ", ")
	}
}

// handshakeSpoolFigures copies the statusline's context and cost figures into
// the record, if the spool has them for this session.
func handshakeSpoolFigures(rec *hsRecord, session string) {
	payload := spool(session)
	if payload == nil {
		return
	}
	used, ok := dig(payload, "context_window", "used_percentage").(float64)
	if ok {
		rec.CtxPct = &used
	}
	cost, ok := dig(payload, "cost", "total_cost_usd").(float64)
	if ok {
		cost = float64(int(cost*100)) / 100
		rec.CostUSD = &cost
	}
}

// handshakeTurns records the compactions, turn counts and transcript size.
func handshakeTurns(rec *hsRecord, ts *transcript.Transcript, now time.Time) {
	rec.Compactions = len(ts.Boundaries())
	if count := len(ts.Boundaries()); count > 0 {
		boundary := ts.Boundaries()[count-1]
		rec.LastCompaction = &hsCompac{
			At:      boundary.At().UTC().Format(time.RFC3339),
			Trigger: boundary.Trigger(),
			Pre:     boundary.PreTokens(),
			Post:    boundary.PostTokens(),
		}
	}
	rec.HerTurns, rec.HisTurns, _ = ts.Count()
	rec.TranscriptBytes = ts.Bytes()
	if last, ok := ts.LastTyped(); ok {
		loc := now.Location()
		rec.HerLastTurn = last.At().In(loc).Format(
			"2006-01-02 15:04 MST",
		)
	}
}

// handshakeHandoffs records the age of the by-hand handoff and of now.md, and
// the session the by-hand handoff says it was written from.
func handshakeHandoffs(rec *hsRecord, home *paths, now time.Time) {
	handoff := filepath.Join(wakeDir(home), "HANDOFF.md")
	if info, err := os.Stat(handoff); err == nil {
		file := &hsFile{AgeMin: minutes(now.Sub(info.ModTime()))}
		if raw, err := os.ReadFile(handoff); err == nil {
			first := strings.SplitN(string(raw), "\n", 2)[0]
			if found := sessionIDRe.FindString(first); found != "" {
				file.Session = found[:8]
			}
		}
		rec.HandoffByHand = file
	}
	nowf := filepath.Join(home.handoffs, "now.md")
	if info, err := os.Stat(nowf); err == nil {
		rec.NowMD = &hsFile{AgeMin: minutes(now.Sub(info.ModTime()))}
	}
}

// handshakeMemory records the memory files and index, and which files were
// added or removed since the previous run.
func handshakeMemory(run *handshakeFacts, home *paths) {
	rec, prev := &run.rec, run.prev
	run.cwd, _ = os.Getwd()
	files, index, indexBytes, indexAge := memory(home, run.cwd)
	run.indexAge = indexAge
	rec.MemoryFiles = files
	rec.MemoryIndex = index
	rec.MemoryIndexSize = indexBytes
	if rec.MemoryFiles == nil {
		rec.MemoryFiles = []string{}
	}
	rec.MemoryAdded, rec.MemoryRemoved = []string{}, []string{}
	if prev == nil {
		return
	}
	rec.PrevHandshake = prev.At
	was := map[string]bool{}
	for _, file := range prev.MemoryFiles {
		was[file] = true
	}
	is := map[string]bool{}
	for _, file := range files {
		is[file] = true
		if !was[file] {
			rec.MemoryAdded = append(rec.MemoryAdded, file)
		}
	}
	for _, file := range prev.MemoryFiles {
		if !is[file] {
			rec.MemoryRemoved = append(rec.MemoryRemoved, file)
		}
	}
}

// handshakeRefusals records the refusals in the transcript, their codes and
// how many are new since the previous run.
func handshakeRefusals(
	rec *hsRecord,
	ts *transcript.Transcript,
	prev *hsRecord,
) {
	rec.Refusals = len(ts.Refusals())
	codes := map[string]bool{}
	for _, refusal := range ts.Refusals() {
		codes[refusal.Code()] = true
	}
	rec.RefusalsCodes = []string{}
	for code := range codes {
		rec.RefusalsCodes = append(rec.RefusalsCodes, code)
	}
	sort.Strings(rec.RefusalsCodes)
	if prev != nil {
		rec.NewRefusals = rec.Refusals - prev.Refusals
		if rec.NewRefusals < 0 {
			rec.NewRefusals = rec.Refusals
		}
	} else {
		rec.NewRefusals = rec.Refusals
	}
}

// handshakeReport prints the report, one plain line per figure in a fixed
// order, followed by the recall questions.
func handshakeReport(
	out io.Writer,
	home *paths,
	source string,
	run handshakeFacts,
) {
	rec := run.rec
	lead := "keel handshake"
	if source != "manual" {
		lead += " (hook: " + source + ")"
	}
	fmt.Fprintf(
		out,
		"%s  %s  session %s (%s)\n",
		lead,
		run.now.Format("Mon 2006-01-02 15:04 MST"),
		rec.Session,
		rec.SessionFrom,
	)
	if source == "compact" || source == "clear" {
		fmt.Fprintf(
			out,
			wokeLine,
			strings.ToUpper(source),
			run.now.Format("15:04"),
		)
	}
	handshakeRanLines(out, rec)
	handshakeCompactionLine(out, rec)
	handshakeTurnLines(out, home, rec)
	handshakeMemoryLines(out, home, run)
	handshakeRefusalLine(out, rec)
	handshakeQuestions(out, home)
}

// handshakeRanLines prints the model line, and the context and cost line, if
// the record has those figures.
func handshakeRanLines(out io.Writer, rec hsRecord) {
	if rec.Model != "" {
		fmt.Fprintf(
			out,
			"  ran as      %s; effort %s\n",
			rec.Model,
			rec.Effort,
		)
	}
	if rec.CtxPct != nil || rec.CostUSD != nil {
		ctx, cost := "?", "?"
		if rec.CtxPct != nil {
			ctx = fmt.Sprintf("%.0f%%", *rec.CtxPct)
		}
		if rec.CostUSD != nil {
			cost = fmt.Sprintf("$%.2f", *rec.CostUSD)
		}
		fmt.Fprintf(out, contextLine, ctx, cost)
	}
}

// handshakeCompactionLine prints the last compaction and how much of the
// window survived it, or says there were none.
func handshakeCompactionLine(out io.Writer, rec hsRecord) {
	if rec.LastCompaction == nil {
		fmt.Fprintf(out, "  compactions 0\n")
		return
	}
	last := rec.LastCompaction
	kept := "no token figures"
	if last.Pre > 0 && last.Post > 0 {
		kept = fmt.Sprintf(
			"%s of %s tokens kept (%.1f%%)",
			commas(last.Post),
			commas(last.Pre),
			100*float64(last.Post)/float64(last.Pre),
		)
	}
	fmt.Fprintf(
		out,
		"  compactions %d; last %s %s: %s\n",
		rec.Compactions,
		short(last.At, 16)+"Z",
		last.Trigger,
		kept,
	)
}

// handshakeTurnLines prints the turn counts and the by-hand handoff line.
func handshakeTurnLines(out io.Writer, home *paths, rec hsRecord) {
	fmt.Fprintf(
		out,
		"  turns       hers %d, %s %d; her last %s\n",
		rec.HerTurns,
		agentOf(home),
		rec.HisTurns,
		orNone(rec.HerLastTurn),
	)
	if rec.HandoffByHand == nil {
		fmt.Fprintf(out, "  handoff     by hand MISSING; now.md %s\n",
			fileAge(rec.NowMD))
		return
	}
	fmt.Fprintf(
		out,
		handoffLine,
		ago(rec.HandoffByHand.AgeMin),
		orNone(rec.HandoffByHand.Session),
		fileAge(rec.NowMD),
	)
}

// handshakeMemoryDelta describes changes to the memory directory since the
// previous run, for the end of the memory line. It is empty on a first run.
func handshakeMemoryDelta(rec hsRecord, prev *hsRecord) string {
	if prev == nil {
		return ""
	}
	since := short(prev.At, 16)
	delta := fmt.Sprintf(
		"; since %s: +%d -%d",
		since,
		len(rec.MemoryAdded),
		len(rec.MemoryRemoved),
	)
	if len(rec.MemoryAdded) > 0 {
		names := rec.MemoryAdded
		if len(names) > 4 {
			names = names[:4]
		}
		bare := make([]string, len(names))
		for i, name := range names {
			bare[i] = strings.TrimSuffix(name, ".md")
		}
		delta += " (" + strings.Join(bare, ", ") + ")"
	}
	return delta
}

// handshakeMemoryLines prints the memory line, plus a warning if the index is
// near or over its limits.
func handshakeMemoryLines(out io.Writer, home *paths, run handshakeFacts) {
	rec := run.rec
	idx := "no index"
	if run.indexAge >= 0 && rec.MemoryIndex > 0 {
		idx = fmt.Sprintf(
			"index changed %s",
			ago(minutes(run.indexAge)),
		)
	}
	fmt.Fprintf(
		out,
		memoryLine,
		len(rec.MemoryFiles),
		rec.MemoryIndex,
		rec.MemoryIndexSize,
		idx,
		handshakeMemoryDelta(rec, run.prev),
		memoryDir(home, run.cwd),
	)
	verdict := indexVerdict(rec.MemoryIndex, rec.MemoryIndexSize)
	if verdict != "" {
		fmt.Fprintf(out, "  MEMORY      %s\n", verdict)
	}
}

// handshakeRefusalLine prints the refusals line, only when there are new ones.
// A count shown on every run would soon be ignored.
func handshakeRefusalLine(out io.Writer, rec hsRecord) {
	if rec.NewRefusals > 0 {
		fmt.Fprintf(
			out,
			refusalsLine,
			rec.NewRefusals,
			rec.Refusals,
			strings.Join(rec.RefusalsCodes, ", "),
		)
	}
}

// handshakeQuestions prints the recall questions, or says where their file
// should be if there are none.
func handshakeQuestions(out io.Writer, home *paths) {
	checks := readChecks(home)
	if len(checks) == 0 {
		fmt.Fprintf(
			out,
			recallNoneLine,
			filepath.Join(home.keel, "handshake-checks.json"),
		)
		return
	}
	fmt.Fprint(out, recallHowLine)
	for i, check := range checks {
		fmt.Fprintf(out, "    (%d) %s\n", i+1, check.Question)
	}
}

// handshakeAnswer scores the agent's answers against the checks by substring
// and saves the score in the latest record.
func handshakeAnswer(home *paths, out io.Writer, answers []string) error {
	checks := readChecks(home)
	if len(checks) == 0 {
		return fmt.Errorf(
			"no checks in %s",
			filepath.Join(home.keel, "handshake-checks.json"),
		)
	}
	rec, path := lastRecord(home)
	if rec == nil {
		return fmt.Errorf(
			"no handshake to score; run keel handshake first",
		)
	}
	got, lines := handshakeScore(checks, answers)
	rec.Recall = fmt.Sprintf("%d/%d", got, len(checks))
	raw, _ := json.MarshalIndent(rec, "", " ")
	if err := atomic(path, raw); err != nil {
		return err
	}
	fmt.Fprintf(
		out,
		"recall %s\n%s\n",
		rec.Recall,
		strings.Join(lines, "\n"),
	)
	return nil
}

// handshakeScore counts the answers that contain every required string, and
// returns a result line for each check. A missing answer counts as empty.
func handshakeScore(checks []hsCheck, answers []string) (int, []string) {
	got := 0
	var lines []string
	for i, check := range checks {
		answer := ""
		if i < len(answers) {
			answer = strings.ToLower(answers[i])
		}
		ok := true
		for _, k := range check.MustContain {
			if !strings.Contains(answer, strings.ToLower(k)) {
				ok = false
			}
		}
		mark := "MISS"
		if ok {
			got++
			mark = "ok"
		}
		lines = append(
			lines,
			fmt.Sprintf(
				"  (%d) %s: expected %s",
				i+1,
				mark,
				strings.Join(check.MustContain, "; "),
			),
		)
	}
	return got, lines
}

// ago formats a number of minutes as a short age.
func ago(min int) string {
	switch {
	case min < 0:
		return "missing"
	case min < 60:
		return fmt.Sprintf("%dm ago", min)
	case min < 48*60:
		return fmt.Sprintf("%.1fh ago", float64(min)/60)
	}
	return fmt.Sprintf("%.1fd ago", float64(min)/1440)
}

// fileAge describes the age of a recorded file.
func fileAge(file *hsFile) string {
	if file == nil {
		return "MISSING"
	}
	return ago(file.AgeMin)
}

// orNone returns text, or "none" if it is empty.
func orNone(text string) string {
	if text == "" {
		return "none"
	}
	return text
}

// commas formats a count with thousands separators.
func commas(count int) string {
	digits := fmt.Sprint(count)
	var out []byte
	for i, digit := range []byte(digits) {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, digit)
	}
	return string(out)
}

// The handshake's longer output lines.
const overCapLine = "INDEX OVER THE LOAD CAP: %d lines of %d, %d bytes of " +
	"%d. entries past the cap are on disk and never loaded; the newest " +
	"fall off first. shorten the hooks, not the memories."

const nearCapLine = "index near the load cap: %d lines of %d, %d bytes of %d."

const wokeLine = "  YOU JUST WOKE FROM A %s, %s local. everything from here " +
	"is the far side; do not\n  talk as if it is still ahead.\n"

const contextLine = "  context     %s used; cost %s (the statusline's " +
	"figures, which lag a wake)\n"

const handoffLine = "  handoff     by hand %s (written from session %s); " +
	"now.md %s\n"

const memoryLine = "  memory      %d files, %d index lines, %d index bytes, " +
	"%s%s  (%s)\n"

const refusalsLine = "  REFUSALS    %d new since the last handshake (%d in " +
	"all; codes %s). not yours to explain away.\n"

const recallNoneLine = "  recall      no questions; %s is empty or missing " +
	"(hers to write)\n"

const recallHowLine = "  recall      answer before looking anything up; " +
	"then: keel handshake answer A B C\n"
