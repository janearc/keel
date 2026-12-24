package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// weightTranscript has two windows of tool results: a large Read and a small
// Bash before the compaction, and a Grep after it.
var weightTranscript = `{"type":"user","timestamp":"2026-10-09T10:00:00.000Z","message":{"role":"user","content":"go"},"uuid":"00000000-0000-0000-0000-000000000001"}
{"type":"assistant","timestamp":"2026-10-09T10:00:10.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_big","name":"Read","input":{"file_path":"/big/file"}},{"type":"tool_use","id":"toolu_small","name":"Bash","input":{"description":"List the files"}}]},"uuid":"00000000-0000-0000-0000-000000000002"}
{"type":"user","timestamp":"2026-10-09T10:00:11.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_big","content":"` + strings.Repeat(
	"x",
	4000,
) + `"}]},"uuid":"00000000-0000-0000-0000-000000000003"}
{"type":"user","timestamp":"2026-10-09T10:00:12.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_small","content":"a b c"}]},"uuid":"00000000-0000-0000-0000-000000000004"}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-09T11:00:00.000Z","compactMetadata":{"trigger":"auto"},"uuid":"00000000-0000-0000-0000-000000000005","logicalParentUuid":"00000000-0000-0000-0000-000000000004"}
{"type":"user","timestamp":"2026-10-09T11:01:00.000Z","message":{"role":"user","content":"after"},"uuid":"00000000-0000-0000-0000-000000000006","parentUuid":"00000000-0000-0000-0000-000000000005"}
{"type":"assistant","timestamp":"2026-10-09T11:01:10.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_now","name":"Grep","input":{"pattern":"needle"}}]},"uuid":"00000000-0000-0000-0000-000000000007","parentUuid":"00000000-0000-0000-0000-000000000006"}
{"type":"user","timestamp":"2026-10-09T11:01:11.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_now","content":"found"}]},"uuid":"00000000-0000-0000-0000-000000000008","parentUuid":"00000000-0000-0000-0000-000000000007"}
`

// weightFixture sets up a record whose session is weightTranscript.
func weightFixture(t *testing.T) *paths {
	t.Helper()
	root := t.TempDir()
	projects := t.TempDir()
	t.Setenv("KEEL_ROOT", filepath.Join(root, "data"))
	t.Setenv("KEEL_SID", "w-1")
	t.Setenv("KEEL_PROJECTS", projects)
	os.MkdirAll(filepath.Join(root, "data", "keel"), 0o755)
	dir := filepath.Join(projects, "-p")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "w-1.jsonl"),
		[]byte(weightTranscript), 0o600)
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

// weightFirst checks window 1: both results, largest first.
func weightFirst(t *testing.T, home *paths) {
	t.Helper()
	var out bytes.Buffer
	if err := weight(home, &out, "1"); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.HasPrefix(text, "w01: 2 tool results, 4,") ||
		!strings.Contains(text, "Read      /big/file") ||
		!strings.Contains(text, "Bash      List the files") {
		t.Errorf("window 1:\n%s", text)
	}
	// Largest first.
	if strings.Index(text, "/big/file") > strings.Index(text, "List the files") {
		t.Errorf("not sorted by size:\n%s", text)
	}
}

// weightNowAndAll checks the window in progress, the table of all windows,
// and that a missing window is an error.
func weightNowAndAll(t *testing.T, home *paths) {
	t.Helper()
	var out bytes.Buffer
	if err := weight(home, &out, "now"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "now: 1 tool results") ||
		!strings.Contains(out.String(), "Grep      needle") {
		t.Errorf("now:\n%s", out.String())
	}
	out.Reset()
	if err := weight(home, &out, "--all"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "w01           2") ||
		!strings.Contains(out.String(), "now           1") {
		t.Errorf("all:\n%s", out.String())
	}
	if err := weight(home, &out, "9"); err == nil {
		t.Error("a window that does not exist should error")
	}
}

func TestWeight(t *testing.T) {
	home := weightFixture(t)
	weightFirst(t, home)
	weightNowAndAll(t, home)
}
