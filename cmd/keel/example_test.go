package main

// There is one example for each command, all on one made-up vorrh with an
// agent and a window in it. Each prints the exit status. Commands that write
// run with --dry-run, so the examples leave the vorrh unchanged.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// stage holds the made-up paths the examples run against.
var stage struct {
	once                              sync.Once
	root, vorrh, transcript, old, txt string
}

// madeStage sets up the stage. Nothing here removes it: it lives under the
// test binary's HOME, which is cleaned up with the binary.
func madeStage() {
	at, err := os.MkdirTemp(os.Getenv("HOME"), "stage-")
	check := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	check(err)
	stage.root = filepath.Join(at, "data")
	stage.vorrh = filepath.Join(at, "vorrh")
	stage.old = filepath.Join(at, "old")
	stage.txt = filepath.Join(at, "lore.md")
	stage.transcript = filepath.Join(at,
		"made-up-session-0001.jsonl")
	for _, dir := range []string{"wake", "vorrh/config/skel/.claude", "old/.claude"} {
		check(os.MkdirAll(filepath.Join(at, dir), 0o755))
	}
	for name, body := range map[string]string{
		"wake/HELLO.md": "# hello\n", "lore.md": "keep the books.\n",
		"vorrh/config/skel/.claude/settings.json": "{}\n",
		filepath.Base(stage.transcript):           formsTranscript,
	} {
		check(os.WriteFile(filepath.Join(at, name), []byte(body), 0o644))
	}
	for _, words := range [][]string{{"add-session", "quill"},
		{"create-neighborhood", "empty"}, {"seam"},
		{"themes", "open", "build", "a gist"}} {
		if status := shown("", words...); status != 0 {
			panic(fmt.Sprint("the stage: ", words, status))
		}
	}
}

// shown runs keel with words and input against the stage, and returns the
// exit status.
func shown(input string, words ...string) int {
	for name, value := range map[string]string{
		"KEEL_ROOT": stage.root, "KEEL_VORRH": stage.vorrh,
		"KEEL_TRANSCRIPT": stage.transcript,
		"KEEL_PROJECTS":   filepath.Dir(stage.transcript),
		"KEEL_OLLAMA":     "http://127.0.0.1:9",
		"KEEL_CONFIG":     filepath.Join(stage.vorrh, "none"),
	} {
		was, set := os.LookupEnv(name)
		os.Setenv(name, value)
		defer func() {
			if set {
				os.Setenv(name, was)
			} else {
				os.Unsetenv(name)
			}
		}()
	}
	return run(words, strings.NewReader(input), io.Discard, io.Discard)
}

// ran is shown, setting up the stage first if needed.
func ran(input string, words ...string) int {
	stage.once.Do(madeStage)
	return shown(input, words...)
}

// payload returns the hook payload for a write in quill's home.
func payload(event string) string {
	stage.once.Do(madeStage)
	home := filepath.Join(stage.vorrh, "homes", "quill")
	return `{"session_id":"made-up-session-0001",` +
		`"hook_event_name":"` + event + `","tool_name":"Write",` +
		`"cwd":"` + home + `","tool_input":{"file_path":"` + home +
		`/notes.md"}}`
}

// TestExamples checks that every command has an example that runs, that each
// command that writes shows a dry run, and that only pzm reads command lines.
func TestExamples(t *testing.T) {
	if err := keelTool(usual()).Examples(os.DirFS(".")); err != nil {
		t.Fatal(err)
	}
}

func Example_status() {
	fmt.Println(ran("", "status"))
	// Output: 0
}

func Example_wake() {
	fmt.Println(ran("", "wake", "--dry-run"))
	// Output: 0
}

func Example_check() {
	fmt.Println(ran("", "check"))
	// Output: 1
}

func Example_integrity() {
	fmt.Println(ran("", "integrity", "quill"))
	// Output: 0
}

func Example_touched() {
	fmt.Println(ran("", "touched", "notes.md"))
	// Output: 0
}

func Example_seams() {
	fmt.Println(ran("", "seams"))
	// Output: 0
}

func Example_receipt() {
	fmt.Println(ran("", "receipt", "2026-10-08 00:00", "2026-10-08 02:00"))
	// Output: 0
}

func Example_weight() {
	fmt.Println(ran("", "weight", "--all"))
	// Output: 0
}

func Example_show() {
	fmt.Println(ran("", "show"))
	// Output: 0
}

func Example_replies() {
	fmt.Println(ran("", "replies"))
	// Output: 0
}

func Example_handshake() {
	fmt.Println(ran("", "handshake", "--dry-run"))
	// Output: 0
}

func Example_themes() {
	fmt.Println(ran("", "themes", "touch", "--dry-run", "build", "more"))
	// Output: 0
}

func Example_ask() {
	fmt.Println(ran("", "ask", "--dry-run", "read-only", "build"))
	// Output: 0
}

func Example_windows() {
	fmt.Println(ran("", "windows", "--dry-run"))
	// Output: 0
}

func Example_now() {
	fmt.Println(ran("", "now", "--dry-run"))
	// Output: 0
}

func Example_seam() {
	fmt.Println(ran("", "seam", "--dry-run"))
	// Output: 0
}

func Example_write() {
	fmt.Println(ran("", "write", "--dry-run", "1"))
	// Output: 0
}

func Example_current() {
	fmt.Println(ran("", "current", "--dry-run"))
	// Output: 0
}

func Example_digest() {
	fmt.Println(ran("", "digest", "outline", "--dry-run", "--name", "quill"))
	// Output: 0
}

func Example_log() {
	fmt.Println(ran(payload("PreToolUse"), "log", "--hook", "--dry-run"))
	// Output: 0
}

func Example_commit() {
	fmt.Println(ran(payload("PostToolUse"), "commit", "--hook", "--dry-run"))
	// Output: 0
}

func Example_codexhook() {
	fmt.Println(ran(payload("PostToolUse"), "codex-hook", "--dry-run"))
	// Output: 0
}

func Example_addsession() {
	fmt.Println(ran("", "add-session", "wren", "--dry-run"))
	// Output: 0
}

func Example_updateagenthomes() {
	fmt.Println(ran("", "update-agent-homes", "--dry-run"))
	// Output: 0
}

func Example_importagent() {
	fmt.Println(ran("", "import-agent", "older", "--from", stage.old, "--dry-run"))
	// Output: 0
}

func Example_laylore() {
	fmt.Println(ran("", "lore", "quill", stage.txt, "--dry-run"))
	// Output: 0
}

func Example_createneighborhood() {
	fmt.Println(ran("", "create-neighborhood", "more", "--dry-run"))
	// Output: 0
}

func Example_removeneighborhood() {
	fmt.Println(ran("", "remove-neighborhood", "empty", "--dry-run"))
	// Output: 0
}
