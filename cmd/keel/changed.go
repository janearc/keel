package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/janearc/keel/homes"
)

// homePaths returns the files a writing call changed in the agent's home,
// relative to the home, so that the commit includes only the agent's own
// writes. Edit, Write and NotebookEdit calls name their file.
//
// A Bash call does not, so homePaths returns every change git sees in a file
// written since the call began, using the start time keel log recorded. If
// there is no start time, it returns only changes to tracked files, never new
// ones.
func homePaths(hook hookCall, agent homes.Agent, now time.Time) []string {
	if hook.Tool != "Bash" {
		return namedPath(hook, agent.Home())
	}
	start, known := callStart(agent, hook, now)
	var paths []string
	for _, change := range gitChanges(agent.Home()) {
		if changedSince(agent.Home(), change, start, known) {
			paths = append(paths, change.path)
		}
	}
	return paths
}

// namedPath returns the file an editing call names, relative to the home, if
// the file is inside the home and git does not ignore it.
func namedPath(hook hookCall, home string) []string {
	var input map[string]any
	json.Unmarshal(hook.Input, &input)
	file, _ := input["file_path"].(string)
	if hook.Tool == "NotebookEdit" {
		file, _ = input["notebook_path"].(string)
	}
	// Rel rejects a relative file against the absolute home.
	rel, err := filepath.Rel(home, file)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return nil
	}
	ignored := exec.Command("git", "-C", home, "check-ignore", "-q",
		"--", rel)
	if ignored.Run() == nil {
		return nil
	}
	return []string{rel}
}

// change is one path reported by git status, and whether git tracks it.
type change struct {
	path    string
	tracked bool
}

// gitChanges returns every path in a repository's working tree that differs
// from the last commit, listing untracked files individually.
func gitChanges(repo string) []change {
	// A failed status prints nothing on stdout, so yields no entries.
	out, _ := exec.Command("git", "-C", repo, "status",
		"--porcelain=v1", "-z", "--untracked-files=all").Output()
	var changes []change
	// After a rename or copy, the next field is the source path rather than
	// an entry, and from says to skip it. A range loop visits each field
	// once, so no edit here can make it loop forever, which decrementing a
	// loop counter could.
	from := false
	for _, entry := range strings.Split(string(out), "\x00") {
		if from {
			from = false
			continue
		}
		if len(entry) < 4 {
			continue
		}
		code := entry[:2]
		changes = append(changes,
			change{path: entry[3:], tracked: code != "??"})
		from = code[0] == 'R' || code[0] == 'C'
	}
	return changes
}

// changedSince reports whether a change belongs to the call. If the start time
// is known, the file must have been written since then or be gone. If not,
// only tracked files count.
func changedSince(repo string, one change, start time.Time,
	known bool) bool {
	if !known {
		return one.tracked
	}
	info, err := os.Stat(filepath.Join(repo, one.path))
	if err != nil {
		return one.tracked // the call removed the file
	}
	return !info.ModTime().Before(start)
}

// callStart returns when the call began, taken from the PreToolUse line with
// its tool_use_id in today's or yesterday's log.
func callStart(agent homes.Agent, hook hookCall,
	now time.Time) (time.Time, bool) {
	if hook.UseID == "" {
		return time.Time{}, false
	}
	dir := filepath.Join(agent.Data(), "calls")
	for _, day := range []time.Time{now, now.AddDate(0, 0, -1)} {
		file := filepath.Join(dir,
			day.In(local()).Format("2006-01-02")+".jsonl")
		if at, ok := startIn(file, hook.UseID); ok {
			return at, true
		}
	}
	return time.Time{}, false
}

// startIn returns the time on a call's PreToolUse line in one log.
func startIn(file, useID string) (time.Time, bool) {
	raw, _ := os.ReadFile(file) // a missing log has no lines
	mark := `"tool_use_id":"` + useID + `"`
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.Contains(line, mark) ||
			!strings.Contains(line, `"event":"PreToolUse"`) {
			continue
		}
		var logged struct {
			At string `json:"at"`
		}
		json.Unmarshal([]byte(line), &logged)
		at, err := time.Parse(time.RFC3339Nano, logged.At)
		if err == nil {
			return at, true
		}
	}
	return time.Time{}, false
}
