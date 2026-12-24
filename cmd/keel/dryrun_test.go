package main

import (
	"crypto/sha256"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// picture hashes every file under the made-up world. It skips git's index,
// which git rewrites even when it only reads.
func (world formsWorld) picture() map[string][32]byte {
	world.t.Helper()
	all := map[string][32]byte{}
	err := filepath.WalkDir(world.at,
		func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || entry.Name() == "index" &&
				strings.HasSuffix(filepath.Dir(path), ".git") {
				return err
			}
			body, err := os.ReadFile(path)
			all[strings.TrimPrefix(path, world.at)] = sha256.Sum256(body)
			return err
		})
	if err != nil {
		world.t.Fatal(err)
	}
	return all
}

// TestDryRunsChangeNothing runs every command that writes with --dry-run, in
// a world where each one has something to do, and checks every file after.
func TestDryRunsChangeNothing(t *testing.T) {
	t.Parallel()
	world := newFormsWorld(t)
	rec := []string{"KEEL_ROOT=$T/rec/data"}
	vorrh := []string{"KEEL_VORRH=$T/vorrh"}
	home := "vorrh/homes/quill"
	// Set up a theme, two agents and a neighborhood.
	for _, each := range []form{
		{env: rec, args: []string{"themes", "open", "build", "a gist"}},
		{env: vorrh, args: []string{"add-session", "quill"}},
		{env: vorrh, args: []string{"create-neighborhood", "empty"}},
		{env: rec, args: []string{"seam"}},
	} {
		if got := world.run(each); !strings.HasPrefix(got, "exit 0") {
			t.Fatal(each.line(), got)
		}
	}
	world.write("vorrh/homes/quill/notes.md", "not yet committed\n")
	world.write("vorrh/config/skel/new.md", "new in the skel\n")
	world.write("musts", "must writes :: echo ran > "+world.at+"/must-ran\n")
	call := func(event string) string {
		return `{"session_id":"` + formsSession + `","hook_event_name":"` +
			event + `","tool_name":"Write","tool_use_id":"t9",` +
			`"cwd":"$T/vorrh/homes/quill","tool_input":{"file_path":` +
			`"$T/vorrh/homes/quill/notes.md"}}`
	}
	dry := func(env []string, dir, stdin, verb string,
		args ...string) form {
		return form{env: env, dir: dir, stdin: stdin,
			args: append([]string{verb, "--dry-run"}, args...)}
	}
	before := world.picture()
	musts := append([]string{"KEEL_CONFIG=$T/musts"}, rec...)
	for _, each := range []form{
		dry(musts, "", "", "wake"),
		dry(rec, "", `{"source":"startup"}`, "wake", "--hook"),
		dry(rec, "", "", "handshake"),
		dry(rec, "", "", "themes", "open", "other", "words"),
		dry(rec, "", "", "themes", "touch", "build", "words"),
		dry(rec, "", "", "themes", "close", "build"),
		dry(rec, "", "", "themes", "wake"),
		dry(rec, "", "", "ask", "read-only"),
		dry(rec, "", "", "windows"),
		dry(rec, "", "", "now"),
		dry(rec, "", "", "seam"),
		dry(rec, "", `{"session_id":"`+formsSession+`"}`, "seam", "--hook"),
		dry(rec, "", "", "write", "1"),
		dry(rec, "", "", "current"),
		dry(vorrh, home, call("PreToolUse"), "log", "--hook"),
		dry(vorrh, home, call("PostToolUse"), "commit", "--hook"),
		dry(vorrh, home, call("PostToolUse"), "codex-hook"),
		dry(vorrh, home, `{"hook_event_name":"SessionStart"}`,
			"codex-hook"),
		dry(vorrh, home, "", "digest", "cutall"),
		dry(vorrh, home, "", "digest", "outline"),
		dry(vorrh, home, "", "digest", "seams"),
		dry(vorrh, home, "", "digest", "cut", "00:00", "02:00", "--day",
			"2026-10-08"),
		dry(vorrh, "", "", "add-session", "wren", "--lore", "$T/lore.md"),
		dry(vorrh, "", "", "update-agent-homes"),
		dry(vorrh, "", "", "import-agent", "older", "--from", "$T/old"),
		dry(vorrh, "", "", "lore", "quill", "$T/lore.md"),
		dry(vorrh, "", "", "create-neighborhood", "more"),
		dry(vorrh, "", "", "remove-neighborhood", "empty"),
	} {
		if got := world.run(each); !strings.HasPrefix(got, "exit 0") {
			t.Error(each.line(), got)
		}
		after := world.picture()
		for name, sum := range after {
			if was, ok := before[name]; !ok || was != sum {
				t.Errorf("%s wrote %s", each.line(), name)
			}
		}
		for name := range before {
			if _, ok := after[name]; !ok {
				t.Errorf("%s removed %s", each.line(), name)
			}
		}
		before = after
	}
}
