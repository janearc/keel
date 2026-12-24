package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodHandoff = `session 12345678-1234-1234-1234-123456789abc, 2026-10-08, by hand

## now
building the wake.

## parked, and why
- the parser experiment: she said not useful for a leaflet.

## her words, today
- "the garden gate is painted now."

## pointers
- data/keel/handoffs/now.md
- wake/HELLO.md
`

func setupWake(t *testing.T, hello, handoff, now string) *paths {
	t.Helper()
	root := t.TempDir()
	data := filepath.Join(root, "data")
	wake := filepath.Join(root, "wake")
	os.MkdirAll(filepath.Join(data, "keel", "handoffs"), 0o755)
	os.MkdirAll(wake, 0o755)
	t.Setenv("KEEL_ROOT", data)
	t.Setenv("KEEL_SID", "x")
	t.Setenv("KEEL_WAKE", "")
	if hello != "" {
		os.WriteFile(
			filepath.Join(wake, "HELLO.md"),
			[]byte(hello),
			0o644,
		)
	}
	if handoff != "" {
		os.WriteFile(
			filepath.Join(wake, "HANDOFF.md"),
			[]byte(handoff),
			0o644,
		)
	}
	if now != "" {
		os.WriteFile(
			filepath.Join(data, "keel", "handoffs", "now.md"),
			[]byte(now),
			0o644,
		)
	}
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func TestWakePrintsAllWhenItFits(t *testing.T) {
	home := setupWake(
		t,
		"# hello\n\nwelcome back.\n",
		goodHandoff,
		"# handoff now\n\nLAST\nJ =\"ok\"\n",
	)
	_ = home
	var out bytes.Buffer
	if err := wake(home, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"welcome back.", "## now", `J ="ok"`} {
		if !strings.Contains(text, want) {
			t.Errorf("wake lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "read it whole") {
		t.Error("printed a pointer when everything fit")
	}
}

func TestWakeCarriesLiveThemes(t *testing.T) {
	home := setupWake(t, "# hello\n", goodHandoff, "# handoff now\n")
	dir := filepath.Join(home.root, "themes")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(
		filepath.Join(dir, "live-one.md"),
		[]byte(
			"# live-one\nstate: live\nopened: 2026-10-08\ntouched: 2026-10-08\n\na running thread\n- 2026-10-08  still open.\n",
		),
		0o644,
	)
	os.WriteFile(
		filepath.Join(dir, "done-one.md"),
		[]byte(
			"# done-one\nstate: closed\nopened: 2026-10-01\ntouched: 2026-10-02\n\nfinished\n",
		),
		0o644,
	)
	var out bytes.Buffer
	if err := wake(home, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "# themes, the running threads") ||
		!strings.Contains(
			text,
			"## live-one  (touched 2026-10-08)\na running thread\n- 2026-10-08  still open.",
		) ||
		strings.Contains(text, "done-one") {
		t.Errorf("wake and themes:\n%s", text)
	}
	// Order: hello, handoff, themes, now.
	if !(strings.Index(text, "welcome") < strings.Index(text, "## now") && strings.Index(text, "## now") < strings.Index(text, "# themes") && strings.Index(text, "# themes") < strings.Index(text, "# handoff now")) {
		t.Errorf("order:\n%s", text)
	}
}

// TestWakeCarriesLedgerEntries checks that wake includes this session's ledger
// entries, with what and why, so a seam is explained at first sight.
func TestWakeCarriesLedgerEntries(t *testing.T) {
	home := setupWake(t, "# hello\n", goodHandoff, "# handoff now\n")
	dir := filepath.Join(home.root, "ledger")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(
		filepath.Join(dir, "20261009-1410-rewind.md"),
		[]byte(
			"---\nat: 2026-10-09T14:10:00-07:00\nkind: rewind\nby: owner\nsession: x\nfrom: 2026-10-09T14:10:00-07:00\nto: 2026-10-10T15:40:00-07:00\n---\n\n## what\n\n- windows 12 and 13 left behind.\n\n## why\n\nshe wanted the old map back.\n",
		),
		0o644,
	)
	os.WriteFile(
		filepath.Join(dir, "20260914-0000-edit.md"),
		[]byte(
			"---\nat: 2026-09-14T00:45:00-07:00\nkind: edit\nby: owner\nsession: other\n---\n\n## what\n\nrows removed.\n",
		),
		0o644,
	)
	var out bytes.Buffer
	if err := wake(home, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "# interventions on this session") ||
		!strings.Contains(
			text,
			"2026-10-09 14:10 PDT  rewind by owner, span 10-09 14:10 to 10-10 15:40",
		) ||
		!strings.Contains(text, "- windows 12 and 13 left behind.") ||
		!strings.Contains(
			text,
			"why, in her words: she wanted the old map back.",
		) {
		t.Errorf("wake and ledger:\n%s", text)
	}
	if strings.Contains(text, "rows removed") {
		t.Error("another session's entry rode in")
	}
	// Order: hello, handoff, interventions, themes and now.
	if !(strings.Index(text, "## now") < strings.Index(text, "# interventions") && strings.Index(text, "# interventions") < strings.Index(text, "# handoff now")) {
		t.Errorf("order:\n%s", text)
	}
}

func TestWakePointsInsteadOfTruncating(t *testing.T) {
	big := "# handoff now\n\n" + strings.Repeat(
		"J =\"a long verbatim turn that must never be cut\"\n",
		300,
	)
	home := setupWake(t, "# hello\n", goodHandoff, big)
	var out bytes.Buffer
	if err := wake(home, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if len(text) > hookCap {
		t.Errorf("wake is %d characters, over the cap", len(text))
	}
	if !strings.Contains(text, "read it whole") ||
		strings.Contains(text, "must never be cut") {
		t.Errorf(
			"expected a pointer to now.md and none of its text:\n%s",
			text,
		)
	}
}

func TestWakeWithoutHandoffSaysSo(t *testing.T) {
	home := setupWake(t, "# hello\n", "", "# handoff now\n")
	var out bytes.Buffer
	if err := wake(home, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "did not write one") {
		t.Errorf("got:\n%s", out.String())
	}
}

// TestWakeWithNoSessionAtAll checks that wake prints even when keel finds no
// transcript, as for a brand-new session, since the hook is how it wakes.
func TestWakeWithNoSessionAtAll(t *testing.T) {
	setupWake(
		t,
		"# hello\n\nwelcome back.\n",
		goodHandoff,
		"# handoff now\n",
	)
	t.Setenv("KEEL_SID", "")
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := wake(home, &out); err != nil ||
		!strings.Contains(out.String(), "welcome back.") {
		t.Errorf("wake with no session: %v\n%s", err, out.String())
	}
	if err := check(home, &out); err != nil {
		t.Errorf("check with no session: %v", err)
	}
}

func TestWakeNeedsHello(t *testing.T) {
	home := setupWake(t, "", goodHandoff, "")
	if err := wake(home, &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "HELLO.md") {
		t.Errorf("expected an error naming HELLO.md, got %v", err)
	}
}

func TestCheckPasses(t *testing.T) {
	home := setupWake(t, "# hello\n", goodHandoff, "x")
	var out bytes.Buffer
	if err := check(home, &out); err != nil {
		t.Errorf("good handoff failed: %v\n%s", err, out.String())
	}
}

func TestCheckFails(t *testing.T) {
	cases := map[string]string{
		"does not name the session id": "by hand, no id\n" + goodHandoff[len("session 12345678-1234-1234-1234-123456789abc, 2026-10-08, by hand\n"):],
		"HANDOFF.md has no section ## parked": strings.Replace(
			goodHandoff,
			"## parked",
			"## shelved",
			1,
		),
		"is out of order": strings.Replace(
			strings.Replace(goodHandoff, "## now", "## XX", 1),
			"## pointers",
			"## now",
			1,
		),
		"does not exist": strings.Replace(
			goodHandoff,
			"wake/HELLO.md",
			"wake/NOPE.md",
			1,
		),
		"identity stance": goodHandoff + "\ni am not the agent.\n",
		"dash":            goodHandoff + "\nthis \u2014 that\n",
		"together are": goodHandoff + strings.Repeat(
			"padding padding padding\n",
			500,
		),
	}
	for want, handoff := range cases {
		home := setupWake(t, "# hello\n", handoff, "x")
		var out bytes.Buffer
		err := check(home, &out)
		if err == nil || !strings.Contains(out.String(), want) {
			t.Errorf(
				"%q: expected a NO-GO mentioning it, got err=%v out=%s",
				want,
				err,
				out.String(),
			)
		}
	}
}
