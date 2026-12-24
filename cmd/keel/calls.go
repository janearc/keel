package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/janearc/keel/homes"
	"github.com/janearc/keel/internal/disk"
)

// This file logs every tool call to disk and commits every write made in a
// home, so that it is possible to tell who did what.
//
// It takes two hooks. keel log --hook runs on PreToolUse and PostToolUse and
// writes one JSON line per event to the calling agent's record.
//
// keel commit --hook runs on PostToolUse. It commits what a writing call
// changed, in the home's repository and, for the record, in the vorrh's. The
// message carries the session and tool call ids.
//
// Neither hook blocks a tool call. A failed commit is noted in the record.

// hookCall is the JSON the harness writes on stdin for a tool hook.
type hookCall struct {
	//ninja:vow gate json reads this field; it is the wire
	Session string `json:"session_id"`
	//ninja:vow gate json reads this field; it is the wire
	Agent string `json:"agent_id"`
	//ninja:vow gate json reads this field; it is the wire
	Event string `json:"hook_event_name"`
	//ninja:vow gate json reads this field; it is the wire
	Tool string `json:"tool_name"`
	//ninja:vow gate json reads this field; it is the wire
	Input json.RawMessage `json:"tool_input"`
	//ninja:vow gate json reads this field; it is the wire
	UseID string `json:"tool_use_id"`
	//ninja:vow gate json reads this field; it is the wire
	Response json.RawMessage `json:"tool_response"`
	//ninja:vow gate json reads this field; it is the wire
	Cwd string `json:"cwd"`
}

// writingTools lists the tools that can change a file.
var writingTools = map[string]bool{
	"Bash":         true,
	"Edit":         true,
	"Write":        true,
	"MultiEdit":    true,
	"NotebookEdit": true,
}

// readHook decodes the tool call on stdin.
func readHook(stdin io.Reader) (hookCall, error) {
	var hook hookCall
	if err := json.NewDecoder(stdin).Decode(&hook); err != nil {
		return hook, fmt.Errorf("no hook call on stdin: %v", err)
	}
	return hook, nil
}

// callsDir returns where a session's calls are logged. That is the agent's
// record, or data/calls/<session> in the vorrh for a session with no home, so
// no calls are lost.
func callsDir(theVorrh homes.Vorrh, hook hookCall) (string, homes.Agent, bool) {
	if agent, ok := theVorrh.ByDir(hook.Cwd); ok {
		return filepath.Join(agent.Data(), "calls"), agent, true
	}
	session := short(hook.Session, 8)
	return filepath.Join(theVorrh.Root(), "data", "calls", session),
		noAgent, false
}

// logHook appends one log line for a tool call. See callsLine for its
// contents.
func logHook(stdin io.Reader, now time.Time) error {
	hook, err := readHook(stdin)
	if err != nil {
		return err
	}
	theVorrh, err := needVorrh()
	if err != nil {
		return err
	}
	dir, _, _ := callsDir(theVorrh, hook)
	raw, err := json.Marshal(callsLine(hook, now))
	if err != nil {
		return err
	}
	if err := disk.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	day := now.In(local()).Format("2006-01-02")
	file := filepath.Join(dir, day+".jsonl")
	return disk.Append(file, append(raw, '\n'), 0o644)
}

// subjectOf builds a commit's subject line from the tool and what it touched.
func subjectOf(hook hookCall, home string) string {
	var input map[string]any
	json.Unmarshal(hook.Input, &input)
	text := ""
	switch hook.Tool {
	case "Bash":
		text, _ = input["description"].(string)
		if text == "" {
			text, _ = input["command"].(string)
		}
	case "NotebookEdit":
		text, _ = input["notebook_path"].(string)
	default:
		text, _ = input["file_path"].(string)
	}
	if rel, err := filepath.Rel(home, text); err == nil &&
		!strings.HasPrefix(rel, "..") && filepath.IsAbs(text) {
		text = rel
	}
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 60 {
		text = text[:57] + "..."
	}
	return strings.TrimSpace(hook.Tool + " " + text)
}

// commitHook commits what a writing call changed, first in the calling agent's
// home and then in its record in the vorrh.
func commitHook(stdin io.Reader, now time.Time) error {
	hook, err := readHook(stdin)
	if err != nil {
		return err
	}
	if !writingTools[hook.Tool] {
		return nil
	}
	theVorrh, err := needVorrh()
	if err != nil {
		return err
	}
	agent, ok := theVorrh.ByDir(hook.Cwd)
	if !ok {
		return nil
	}
	subject := subjectOf(hook, agent.Home())
	// The message has no signature line. Every repository keel creates
	// inherits the owner's attribution hook from the owner's git template.
	// That hook adds the session from the environment and rejects a message
	// signed by a different one.
	//
	// The hook exists because a signature typed by the agent comes from
	// memory.
	agentID := orNone(hook.Agent)
	useID := orNone(hook.UseID)
	body := fmt.Sprintf("session %s\nagent %s\ntool_use %s", hook.Session,
		agentID, useID)
	author := agent.Name() + " <" + agent.Email() + ">"
	if paths := homePaths(hook, agent, now); len(paths) > 0 {
		err := commitIn(agent.Home(), paths, subject, body, "")
		if err != nil {
			noteMiss(agent, now, "home: "+err.Error())
		}
	}
	if err := commitIn(theVorrh.Root(), []string{agent.Data()}, subject,
		body, author); err != nil {
		noteMiss(agent, now, "vorrh: "+err.Error())
	}
	return nil
}

// callsLine builds the log line for a tool call. Before the call runs, it
// records the input. Afterwards, it records the response size and whether the
// call failed.
func callsLine(hook hookCall, now time.Time) map[string]any {
	line := map[string]any{
		"at":          now.Format(time.RFC3339Nano),
		"event":       hook.Event,
		"session":     hook.Session,
		"tool":        hook.Tool,
		"tool_use_id": hook.UseID,
		"cwd":         hook.Cwd,
	}
	if hook.Agent != "" {
		line["agent_id"] = hook.Agent
	}
	switch hook.Event {
	case "PostToolUse":
		line["response_bytes"] = len(hook.Response)
		resp := string(hook.Response)
		line["ok"] = !strings.Contains(resp, `"is_error":true`)
	default:
		if json.Valid(hook.Input) {
			line["input"] = hook.Input
		} else {
			line["input"] = string(hook.Input)
		}
	}
	return line
}

// maxPathBytes limits the paths of one commit, counted in bytes. They are
// passed as arguments, which the system caps at about 1 MB. Git also slows to
// minutes when it has tens of thousands to match.
//
// No single call writes that many files, so a longer list is a backlog, such as
// a cache directory that git should ignore.
const maxPathBytes = 256 << 10

// pathBytes returns the space a list of paths takes as arguments: each one's
// bytes, the zero that ends it, and an eight-byte pointer to it.
func pathBytes(paths []string) int {
	total := 0
	for _, path := range paths {
		total += len(path) + 9
	}
	return total
}

// commitIn stages paths, or the whole repository if there are none, and
// commits them if anything changed. It tries up to five times if another hook
// holds the repository's lock.
func commitIn(repo string, paths []string, subject, body,
	author string) error {
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		return nil
	}
	if disk.IsDry() {
		disk.Would("commit in %s: %s", repo, subject)
		return nil
	}
	if size := pathBytes(paths); size > maxPathBytes {
		return fmt.Errorf("%d changed files are too many to commit "+
			"after one call; commit or ignore them by hand",
			len(paths))
	}
	add := []string{"add", "-A", "--"}
	if len(paths) == 0 {
		add = append(add, ".")
	} else {
		add = append(add, paths...)
	}
	if err := retry(repo, add...); err != nil {
		return err
	}
	// Only look at and commit the given paths. Anything else the agent
	// staged with its own git add stays staged for its own commit. With no
	// paths, a bare -- names nothing and git reads the whole index.
	scope := append([]string{"--"}, paths...)
	quiet := append([]string{"diff", "--cached", "--quiet"}, scope...)
	if homes.Git(repo, quiet...) == nil {
		return nil // nothing staged
	}
	commit := []string{"-c", "commit.gpgsign=false", "commit", "-q",
		"-m", subject, "-m", body}
	if author != "" {
		commit = append(commit, "--author", author)
	}
	commit = append(commit, scope...)
	return retry(repo, commit...)
}

// retry runs a git command, retrying while another hook holds the index lock.
func retry(repo string, args ...string) error {
	var err error
	for i := 0; i < 5; i++ {
		if err = homes.Git(repo, args...); err == nil ||
			!strings.Contains(err.Error(), "index.lock") {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

// maxMiss is the most of one failure that noteMiss keeps, in bytes.
const maxMiss = 2000

// noteMiss notes in the record that a commit failed, so that a gap in the
// history has an explanation.
//
// It shortens the reason. The log is committed with the record, so git stores
// the whole file again every time it changes.
func noteMiss(agent homes.Agent, now time.Time, what string) {
	dir := filepath.Join(agent.Data(), "calls")
	disk.MkdirAll(dir, 0o755)
	if len(what) > maxMiss {
		cut := len(what) - maxMiss
		what = strings.ToValidUTF8(what[:maxMiss/2], "") +
			fmt.Sprintf(" [%d bytes left out] ", cut) +
			strings.ToValidUTF8(what[len(what)-maxMiss/2:], "")
	}
	line := fmt.Sprintf("%s  %s\n", now.Format(time.RFC3339), what)
	log := filepath.Join(dir, "uncommitted.log")
	_ = disk.Append(log, []byte(line), 0o644)
}
