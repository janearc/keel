package main

// keel codex-hook handles the hooks of a Codex home. Every hook in
// .codex/hooks.json calls this one command, which reads Codex's event on stdin
// and does what the Claude hooks do.
//
// SessionStart runs wake, PreCompact runs seam, every tool call is logged, and
// writing tools are committed after they run. No call is ever refused.
//
// Codex's apply_patch names its files inside the patch, so each file it adds,
// updates, deletes or moves is committed as a separate edit.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// game: allow width: a directive is one line and cannot be wrapped.
//go:generate go tool mockgen -write_command_comment=false -source=codexhook.go -destination=codexhook_mock_test.go -package=main

// codexSteps is what a Codex hook asks keel to do. Each method receives the
// event as Codex wrote it, or rewritten as an edit of one file.
type codexSteps interface {
	wake(event []byte, out io.Writer) error
	seam(event []byte, out io.Writer) error
	log(event []byte) error
	commit(event []byte) error
}

// codexEvent holds the fields of a Codex hook event that keel reads.
type codexEvent struct {
	Event   string          `json:"hook_event_name"`
	Tool    string          `json:"tool_name"`
	Input   json.RawMessage `json:"tool_input"`
	Cwd     string          `json:"cwd"`
	Session string          `json:"session_id"`
}

// codexWriting lists the tools that write, whose calls are committed.
var codexWriting = []string{"Bash", "Edit", "Write", "MultiEdit",
	"NotebookEdit", "apply_patch"}

// errNoEvent means a hook received no Codex event it could read.
var errNoEvent = errors.New("codex-hook: no hook event on stdin")

// codexHook reads Codex's event on stdin and acts on it. If the event names no
// session, it uses thread.
func codexHook(stdin io.Reader, out io.Writer, steps codexSteps,
	thread string) error {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return err
	}
	var event codexEvent
	if err := json.Unmarshal(raw, &event); err != nil {
		return fmt.Errorf("%w: %w", errNoEvent, err)
	}
	if event.Session == "" && thread != "" {
		if raw, err = withField(raw, "session_id", thread); err != nil {
			return err
		}
	}
	switch event.Event {
	case "SessionStart":
		return steps.wake(raw, out)
	case "PreCompact":
		return steps.seam(raw, out)
	case "PreToolUse":
		return steps.log(raw)
	case "PostToolUse":
		return codexAfter(steps, event, raw)
	}
	return nil
}

// codexAfter logs a call and commits what a writing call changed, committing
// each file in a patch as its own edit.
func codexAfter(steps codexSteps, event codexEvent, raw []byte) error {
	logged := steps.log(raw)
	edits, err := codexEdits(event, raw)
	if err != nil {
		return errors.Join(logged, err)
	}
	for _, edit := range edits {
		if err := steps.commit(edit); err != nil {
			return errors.Join(logged, err)
		}
	}
	return logged
}

// codexEdits returns the events to commit for a call. A patch becomes one edit
// per file it names, any other writing call is returned unchanged, and other
// calls yield nothing.
func codexEdits(event codexEvent, raw []byte) ([][]byte, error) {
	switch {
	case event.Tool == "apply_patch":
		paths, err := patchPaths(event.Input, event.Cwd)
		if err != nil {
			return nil, err
		}
		var edits [][]byte
		for _, path := range paths {
			edit, err := asEdit(raw, event.Input, path)
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
		}
		return edits, nil
	case slices.Contains(codexWriting, event.Tool):
		return [][]byte{raw}, nil
	}
	return nil, nil
}

// The first line of an apply_patch, and the line prefixes that name a file.
const patchBegins = "*** Begin Patch\n"

var patchNames = []string{"*** Add File: ", "*** Update File: ",
	"*** Delete File: ", "*** Move to: "}

// errPatch means the files of an apply_patch cannot be read from it.
var errPatch = errors.New("codex-hook: an apply_patch whose files " +
	"cannot be read, so its files cannot be committed")

// patchPaths returns every file a patch adds, updates, deletes or moves,
// including both sides of a move. Paths are made absolute from cwd and listed
// once each, in order.
func patchPaths(input json.RawMessage, cwd string) ([]string, error) {
	var patch string
	if json.Unmarshal(input, &patch) != nil {
		var wrapped struct {
			Command string `json:"command"`
		}
		json.Unmarshal(input, &wrapped)
		patch = wrapped.Command
	}
	if !strings.HasPrefix(patch, patchBegins) {
		return nil, fmt.Errorf("%w: it does not begin %q", errPatch,
			strings.TrimSpace(patchBegins))
	}
	var paths []string
	for _, line := range strings.Split(patch, "\n") {
		for _, name := range patchNames {
			path, named := strings.CutPrefix(line, name)
			if !named {
				continue
			}
			if !filepath.IsAbs(path) {
				path = filepath.Join(cwd, path)
			}
			path = filepath.Clean(path)
			if !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("%w: it names no file", errPatch)
	}
	return paths, nil
}

// asEdit rewrites a patch event as an Edit of one of its files, keeping the
// patch in the input.
func asEdit(raw []byte, patch json.RawMessage, path string) ([]byte,
	error) {
	edit, err := withField(raw, "tool_name", "Edit")
	if err != nil {
		return nil, err
	}
	return withField(edit, "tool_input", map[string]any{
		"file_path": path, "codex_patch": patch})
}

// withField returns a JSON object with one field set.
func withField(raw []byte, key string, value any) ([]byte, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, fmt.Errorf("codex-hook: setting %s: %w", key, err)
	}
	if object == nil {
		return nil, fmt.Errorf("%w: setting %s on null", errNoEvent,
			key)
	}
	set, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("codex-hook: setting %s: %w", key, err)
	}
	object[key] = set
	return json.Marshal(object)
}

// keelSteps implements codexSteps by running keel in this process.
type keelSteps struct{}

// wake runs keel wake --hook on the record this process resolves.
func (keelSteps) wake(event []byte, out io.Writer) error {
	return withPaths(func(home *paths) error {
		return wakeHook(home, hookSource(bytes.NewReader(event)), out)
	})
}

// seam runs keel seam --hook.
func (keelSteps) seam(event []byte, out io.Writer) error {
	from, err := hookSession(bytes.NewReader(event))
	if err != nil {
		return err
	}
	return withPaths(func(home *paths) error {
		return seamFor(home, out, time.Now(), from)
	})
}

// log runs keel log --hook.
func (keelSteps) log(event []byte) error {
	return logHook(bytes.NewReader(event), time.Now())
}

// commit runs keel commit --hook.
func (keelSteps) commit(event []byte) error {
	return commitHook(bytes.NewReader(event), time.Now())
}

// codexEnv sets the environment variables listed in a JSON file.
func codexEnv(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var set map[string]string
	if err := json.Unmarshal(raw, &set); err != nil {
		return fmt.Errorf("codex-hook --env %s: %w", path, err)
	}
	for name, value := range set {
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return nil
}

// codexRun implements the codex-hook command. --env FILE names the home's
// environment.json, whose variables are set before the event is read.
func codexRun(stdin io.Reader, out io.Writer, given bool, env string,
	words []string) error {
	if len(words) > 0 {
		return fmt.Errorf("codex-hook takes --env FILE, or nothing")
	}
	if given {
		if err := codexEnv(env); err != nil {
			return err
		}
	}
	return codexHook(stdin, out, keelSteps{}, os.Getenv("CODEX_THREAD_ID"))
}
