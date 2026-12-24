package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/janearc/keel/transcript"
)

// TestHelpClaudeFitsHookOutput checks the size of help-claude. The harness
// delivers at most 10,000 characters of hook output. Past that it saves the
// text to a file and injects a 2,000-character preview. help-claude must never
// be truncated.
func TestHelpClaudeFitsHookOutput(t *testing.T) {
	if count := len(helpClaude); count > 10000 {
		t.Errorf(
			"help-claude is %d characters; the harness cap is 10,000",
			count,
		)
	}
	for _, char := range helpClaude {
		if char > unicode.MaxASCII {
			t.Errorf(
				"help-claude contains a non-ASCII character %q; no dashes, no emoji",
				char,
			)
		}
	}
}

// TestHelpNamesNoOneMachine checks that the text keel prints or writes names
// no folder, file or person from the machine it was first written on.
func TestHelpNamesNoOneMachine(t *testing.T) {
	for what, text := range map[string]string{
		"help-claude": helpClaude,
		"pages":       allPages(),
		"keel.md":     keelDoc(noAgent),
	} {
		for _, private := range []string{"august", "TRAITS", "the-vorrh",
			"1Password"} {
			if strings.Contains(text, private) {
				t.Errorf("%s names %q", what, private)
			}
		}
	}
}

func TestResolveFromSessionFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "keel"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keel", "SESSION"), []byte("abc-123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KEEL_ROOT", root)
	t.Setenv("KEEL_SID", "")
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	if home.session != "abc-123" || home.root != root ||
		home.handoffs != filepath.Join(root, "keel", "handoffs") {
		t.Errorf("got %+v", home)
	}
}

func TestResolveEnvWins(t *testing.T) {
	t.Setenv("KEEL_ROOT", t.TempDir())
	t.Setenv("KEEL_SID", " env-id ")
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	if home.session != "env-id" || home.sessionFrom != "KEEL_SID" {
		t.Errorf("got %+v", home)
	}
}

// TestResolveFallsBackToNewest checks that with no session id anywhere, keel
// uses the newest transcript for the working directory. An id is never
// required.
func TestResolveFallsBackToNewest(t *testing.T) {
	t.Setenv("KEEL_ROOT", t.TempDir())
	t.Setenv("KEEL_SID", "")
	projects := t.TempDir()
	t.Setenv("KEEL_PROJECTS", projects)
	cwd, _ := os.Getwd()
	dir := filepath.Join(projects, transcript.ProjectDir(cwd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "found-me.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	if home.session != "found-me" ||
		!strings.HasPrefix(home.sessionFrom, "newest transcript for ") {
		t.Errorf("got %+v", home)
	}
}

// TestResolveNothingIsAllowed checks that resolve succeeds with no session at
// all, because wake, check and themes need no transcript. A command that does
// need one gets an error naming the file.
func TestResolveNothingIsAllowed(t *testing.T) {
	root := t.TempDir()
	t.Setenv("KEEL_ROOT", root)
	t.Setenv("KEEL_SID", "")
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	home, err := resolve()
	if err != nil {
		t.Fatalf("resolve with no session: %v", err)
	}
	if home.session != "" || home.sessionFrom != "none found" {
		t.Errorf("got %+v", home)
	}
	if err := home.need(); err == nil ||
		!strings.Contains(
			err.Error(),
			filepath.Join(root, "keel", "SESSION"),
		) {
		t.Errorf("need should name the SESSION file, got %v", err)
	}
	var out bytes.Buffer
	if err := status(&out); err != nil ||
		!strings.Contains(out.String(), "transcript  MISSING") {
		t.Errorf("status with no session: %v\n%s", err, out.String())
	}
}

// TestStatus runs status end to end on a synthetic transcript. No real data is
// read.
func TestStatus(t *testing.T) {
	root := t.TempDir()
	projects := t.TempDir()
	t.Setenv("KEEL_ROOT", root)
	t.Setenv("KEEL_SID", "syn-1")
	t.Setenv("KEEL_PROJECTS", projects)
	dir := filepath.Join(projects, "-some-project")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"user","timestamp":"2026-10-08T07:03:00.000Z","message":{"role":"user","content":"hello"}}
{"type":"assistant","timestamp":"2026-10-08T07:03:30.000Z","effort":"xhigh","message":{"role":"assistant","model":"claude-fable-5-1","content":[{"type":"text","text":"hi"}]}}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T08:00:00.000Z","compactMetadata":{"trigger":"auto"}}
{"type":"user","timestamp":"2026-10-08T08:01:00.000Z","message":{"role":"user","content":"again"}}
`
	if err := os.WriteFile(filepath.Join(dir, "syn-1.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := status(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"session     syn-1  (from KEEL_SID)", "hers 2   the agent 1   summaries 0", "ran as      fable-5-1 x1; effort xhigh x1", "compactions 1, last 2026-10-08 01:00 PDT", "(auto)", "windows     0 laid out", "now.md MISSING", "CURRENT.md  MISSING"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf(
				"status output lacks %q:\n%s",
				want,
				out.String(),
			)
		}
	}
}

func TestStatusMissingTranscriptIsNotAnError(t *testing.T) {
	t.Setenv("KEEL_ROOT", t.TempDir())
	t.Setenv("KEEL_SID", "ghost")
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	var out bytes.Buffer
	if err := status(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "transcript  MISSING") {
		t.Errorf("got:\n%s", out.String())
	}
}

// TestVerbsAreDocumented checks that every command keel help lists has a page
// and appears in help-claude, so none can ship undocumented.
func TestVerbsAreDocumented(t *testing.T) {
	code, out, errs := drive(t, "", "help")
	if code != 0 {
		t.Fatal(code, errs)
	}
	listed, _, _ := strings.Cut(out, "\nfor every verb:")
	seen := 0
	for _, line := range strings.Split(listed, "\n")[2:] {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] == "lore" {
			continue // skip the alias
		}
		name := fields[0]
		seen++
		if pages[name] == "" {
			t.Errorf("no page for %q", name)
		}
		if name == "lay-lore" {
			name = "lore"
		}
		if !strings.Contains(helpClaude, "keel "+name) {
			t.Errorf("help-claude does not mention verb %q", name)
		}
	}
	if seen != len(pages) {
		t.Errorf("%d verbs listed, %d pages", seen, len(pages))
	}
}

// allPages returns the help pages of all commands, concatenated.
func allPages() string {
	var all strings.Builder
	for _, page := range pages {
		all.WriteString(string(page))
	}
	return all.String()
}
