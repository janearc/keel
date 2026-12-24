package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestResolveTakesTheHarnessSession checks that without KEEL_TRANSCRIPT or
// KEEL_SID, the harness's own session id wins over a pinned keel/SESSION and
// over the newest transcript for the working directory.
//
// The transcript is found by id under any project directory, since an
// imported session's stays under its old path.
func TestResolveTakesTheHarnessSession(test *testing.T) {
	root := test.TempDir()
	projects := test.TempDir()
	test.Setenv("KEEL_ROOT", root)
	test.Setenv("KEEL_SID", "")
	test.Setenv("KEEL_PROJECTS", projects)
	old := filepath.Join(projects, "-the-old-home")
	os.MkdirAll(old, 0o755)
	file := filepath.Join(old, "live-1.jsonl")
	os.WriteFile(file, []byte("{}\n"), 0o644)
	os.MkdirAll(filepath.Join(root, "keel"), 0o755)
	os.WriteFile(filepath.Join(root, "keel", "SESSION"), []byte("pinned\n"),
		0o644)
	test.Setenv("CLAUDE_CODE_SESSION_ID", "live-1")
	home, err := resolve()
	if err != nil || home.session != "live-1" ||
		home.sessionFrom != "CLAUDE_CODE_SESSION_ID" {
		test.Fatalf("%+v %v", home, err)
	}
	if found, err := home.find(); err != nil || found != file {
		test.Errorf("transcript %q %v", found, err)
	}
	test.Setenv("KEEL_SID", "explicit")
	if home, _ := resolve(); home.session != "explicit" {
		test.Errorf("KEEL_SID did not win: %+v", home)
	}
	test.Setenv("KEEL_SID", "")
	test.Setenv("CLAUDE_CODE_SESSION_ID", " ")
	if home, _ := resolve(); home.session != "pinned" {
		test.Errorf("a blank harness id is none: %+v", home)
	}
}

// TestResolveTakesTheCodexThread checks that Codex's thread id names the
// session when Claude Code's id is not set, and that its rollout is found in
// the Codex home. A rollout given by KEEL_TRANSCRIPT supplies its own thread
// id.
func TestResolveTakesTheCodexThread(test *testing.T) {
	const thread = "0194f3a2-7b3d-7c5e-8f6a-0b1c2d3e4f5a"
	test.Setenv("KEEL_ROOT", test.TempDir())
	test.Setenv("KEEL_PROJECTS", test.TempDir())
	codex := test.TempDir()
	test.Setenv("CODEX_HOME", codex)
	day := filepath.Join(codex, "sessions", "2026", "11", "02")
	os.MkdirAll(day, 0o755)
	file := filepath.Join(day, "rollout-2026-11-02T10-00-00-"+thread+
		".jsonl")
	os.WriteFile(file, []byte(`{"type":"session_meta","payload":`+
		`{"id":"`+thread+`","cwd":"/work/thing"}}`+"\n"), 0o644)
	test.Setenv("CODEX_THREAD_ID", thread)
	home, err := resolve()
	if err != nil || home.session != thread ||
		home.sessionFrom != "CODEX_THREAD_ID" {
		test.Fatalf("%+v %v", home, err)
	}
	if found, err := home.find(); err != nil || found != file {
		test.Errorf("rollout %q %v", found, err)
	}
	test.Setenv("CLAUDE_CODE_SESSION_ID", "live-1")
	if home, _ := resolve(); home.session != "live-1" {
		test.Errorf("claude code's id did not come first: %+v", home)
	}
	test.Setenv("KEEL_TRANSCRIPT", file)
	if home, _ := resolve(); home.session != thread ||
		home.sessionFrom != "KEEL_TRANSCRIPT" {
		test.Errorf("a rollout named outright: %+v", home)
	}
}
