package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTranscriptByPath checks that a transcript named by KEEL_TRANSCRIPT is
// read even outside every projects directory, and that its file name is the
// session id.
func TestTranscriptByPath(t *testing.T) {
	root := t.TempDir()
	t.Setenv("KEEL_ROOT", root)
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	t.Setenv("KEEL_SID", "not-this-one")
	file := filepath.Join(t.TempDir(), "elsewhere", "kept-elsewhere.jsonl")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte(strings.Join([]string{
		`{"type":"user","timestamp":"2026-10-08T07:00:00Z",` +
			`"message":{"role":"user","content":"hello"}}`,
		`{"type":"system","subtype":"compact_boundary",` +
			`"timestamp":"2026-10-08T08:00:00Z","compactMetadata":{}}`,
	}, "\n")+"\n"), 0o600)
	t.Setenv("KEEL_TRANSCRIPT", file)
	var out, errs bytes.Buffer
	if code := run([]string{"windows"}, nil, &out, &errs); code != 0 {
		t.Fatalf("windows: %d %s", code, errs.String())
	}
	if _, err := os.Stat(filepath.Join(root, "windows",
		"01-window.md")); err != nil {
		t.Errorf("no window from the named file: %s", out.String())
	}
	home, err := resolve()
	if err != nil || home.session != "kept-elsewhere" ||
		home.sessionFrom != "KEEL_TRANSCRIPT" {
		t.Errorf("session %q from %q: %v", home.session,
			home.sessionFrom, err)
	}
	t.Setenv("KEEL_TRANSCRIPT", t.TempDir())
	out.Reset()
	errs.Reset()
	code := run([]string{"windows"}, nil, &out, &errs)
	if code == 0 || !strings.Contains(errs.String(), "is not a file") {
		t.Errorf("a directory: %d %q", code, errs.String())
	}
	t.Setenv("KEEL_TRANSCRIPT", filepath.Join(root, "none.jsonl"))
	out.Reset()
	errs.Reset()
	code = run([]string{"windows"}, nil, &out, &errs)
	if code == 0 || !strings.Contains(errs.String(), "KEEL_TRANSCRIPT") {
		t.Errorf("a named file that is not there: %d %q", code,
			errs.String())
	}
}

// TestDigestPath checks that digest finds the --session transcript in the
// projects directory, and without --session uses the record's own.
func TestDigestPath(t *testing.T) {
	projects := t.TempDir()
	t.Setenv("KEEL_PROJECTS", projects)
	os.MkdirAll(filepath.Join(projects, "p"), 0o755)
	kept := filepath.Join(projects, "p", "kept.jsonl")
	os.WriteFile(kept, nil, 0o600)
	named := filepath.Join(t.TempDir(), "named.jsonl")
	os.WriteFile(named, nil, 0o600)
	home := &paths{session: "named", transcript: named}
	if got, err := digestPath(home, ""); err != nil || got != named {
		t.Errorf("the record's own: %q %v", got, err)
	}
	if got, err := digestPath(home, "kept"); err != nil || got != kept {
		t.Errorf("--session kept: %q %v", got, err)
	}
}
