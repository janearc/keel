package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/keel/homes"
)

// TestWakeHookOnArrival checks that the SessionStart hook's wake prints on
// every start except a resume, which already holds its conversation. The one
// exception is the first resume after an import, which leaves an arrival mark
// in the home. That wake removes the mark, so the next resume is quiet again.
func TestWakeHookOnArrival(test *testing.T) {
	home := setupWake(test, "# hello\n\nwelcome back.\n", goodHandoff, "")
	mark := filepath.Join(home.keel, homes.Arriving)
	woke := func(source string) bool {
		var out bytes.Buffer
		if err := wakeHook(home, source, &out); err != nil {
			test.Fatalf("%s: %v", source, err)
		}
		return strings.Contains(out.String(), "welcome back.")
	}
	for _, source := range []string{"startup", "clear", "compact", "hook"} {
		if !woke(source) {
			test.Errorf("%s did not wake", source)
		}
	}
	if woke("resume") {
		test.Error("a resume with no arrival woke")
	}
	os.WriteFile(mark, []byte("imported\n"), 0o644)
	if !woke("resume") {
		test.Error("an arrival did not wake")
	}
	if _, err := os.Stat(mark); err == nil {
		test.Error("the arrival mark was left")
	}
	if woke("resume") {
		test.Error("a second resume woke")
	}
}

// TestWakeHookKeepsTheMarkWhenWakeFails checks that a failed wake leaves the
// arrival mark in place, so the next resume tries again.
func TestWakeHookKeepsTheMarkWhenWakeFails(test *testing.T) {
	home := setupWake(test, "", goodHandoff, "")
	mark := filepath.Join(home.keel, homes.Arriving)
	os.WriteFile(mark, []byte("imported\n"), 0o644)
	if err := wakeHook(home, "resume", &bytes.Buffer{}); err == nil {
		test.Error("a wake with no hello did not fail")
	}
	if _, err := os.Stat(mark); err != nil {
		test.Error("the arrival mark was taken with the wake failed")
	}
}

// TestHookSource checks that the source comes from the hook's payload, and is
// "hook" when the payload does not parse or names no source.
func TestHookSource(test *testing.T) {
	for payload, want := range map[string]string{
		`{"source":"resume"}`: "resume",
		`{"source":""}`:       "hook",
		`not json`:            "hook",
		``:                    "hook",
	} {
		if got := hookSource(strings.NewReader(payload)); got != want {
			test.Errorf("%q: %q, want %q", payload, got, want)
		}
	}
}

// TestWakeHookThroughMain checks that keel wake --hook reads its payload from
// stdin, while keel wake run by hand ignores stdin and always wakes.
func TestWakeHookThroughMain(test *testing.T) {
	setupWake(test, "# hello\n\nwelcome back.\n", goodHandoff, "")
	if _, out, _ := drive(test, `{"source":"resume"}`, "wake",
		"--hook"); strings.Contains(out, "welcome back.") {
		test.Errorf("a resume woke through main:\n%s", out)
	}
	if _, out, _ := drive(test, `{"source":"resume"}`,
		"wake"); !strings.Contains(out, "welcome back.") {
		test.Errorf("wake by hand did not wake:\n%s", out)
	}
}
