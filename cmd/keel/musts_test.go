package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mustsConfig writes a keel config and points KEEL_CONFIG at it.
func mustsConfig(t *testing.T, text string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "config")
	os.WriteFile(file, []byte(text), 0o644)
	t.Setenv("KEEL_CONFIG", file)
	return file
}

// TestReadMusts checks that musts are read from the config in order, that
// there are none without a config, and that a malformed config is rejected
// with an error naming the file.
func TestReadMusts(t *testing.T) {
	file := mustsConfig(t, "# hers\nmust game :: game help-claude\n"+
		"must pzm :: cat /a :: b\n")
	got, err := readMusts(file)
	if err != nil || len(got) != 2 || got[0] != (must{"game",
		"game help-claude"}) || got[1] != (must{"pzm", "cat /a :: b"}) {
		t.Errorf("%+v %v", got, err)
	}
	if got, err := readMusts(filepath.Join(t.TempDir(), "none")); got !=
		nil || err != nil {
		t.Errorf("no config: %+v %v", got, err)
	}
	if got, err := readMusts(""); got != nil || err != nil {
		t.Errorf("no path: %+v %v", got, err)
	}
	bad := mustsConfig(t, "must game\nshould x :: y\n")
	if _, err := readMusts(bad); err == nil ||
		!strings.Contains(err.Error(), bad) {
		t.Errorf("bounced: %v", err)
	}
	if _, err := readMusts(t.TempDir()); err == nil {
		t.Error("a directory read as a config")
	}
}

// TestRunMust checks that a must returns its command's output, and that one
// that fails or prints nothing says so in place of the output.
func TestRunMust(t *testing.T) {
	if got := runMust(must{"a", "printf 'one\\ntwo\\n'"}); got !=
		"one\ntwo" {
		t.Errorf("printed: %q", got)
	}
	failed := runMust(must{"b", "echo why >&2; exit 3"})
	if !strings.Contains(failed, "this did not print: `echo why >&2; "+
		"exit 3`: exit status 3: why") {
		t.Errorf("failed: %q", failed)
	}
	if got := runMust(must{"c", "true"}); !strings.Contains(got,
		"`true`: it printed nothing") {
		t.Errorf("nothing: %q", got)
	}
	if got := runMust(must{"d", "echo x; false"}); !strings.Contains(got,
		"exit status 1") {
		t.Errorf("printed and failed: %q", got)
	}
}

// TestMustsText checks that each must appears under its name, and that a
// config that does not parse is reported.
func TestMustsText(t *testing.T) {
	file := mustsConfig(t, "must one :: echo 1\nmust two :: echo 2\n")
	if got := mustsText(file); got !=
		"# must: one\n\n1\n\n# must: two\n\n2" {
		t.Errorf("%q", got)
	}
	bad := mustsConfig(t, "nope\n")
	if got := mustsText(bad); !strings.HasPrefix(got,
		"# musts: her keel config did not read\n\n"+bad) {
		t.Errorf("%q", got)
	}
}

// TestWakeMusts checks that musts come after the handoff and before the window
// in progress. Musts too big for the page are written whole to a file the page
// points to, but only by a wake that is writing to the record.
func TestWakeMusts(t *testing.T) {
	home := setupWake(t, "# hello\n", "# handoff\n", "# now\n")
	mustsConfig(t, "must one :: echo the first thing\n")
	page, err := buildWake(home, true)
	at := func(text string) int { return strings.Index(page, text) }
	if err != nil || at("# handoff") < 0 || at("# must: one\n\nthe "+
		"first thing") < at("# handoff") || at("# now") < at("# must") {
		t.Errorf("%v\n%s", err, page)
	}
	big := strings.Repeat("x", hookCap)
	mustsConfig(t, "must big :: printf "+big+"\n")
	file := filepath.Join(home.handoffs, mustsName)
	page, _ = buildWake(home, false)
	if _, err := os.Stat(file); err == nil {
		t.Error("a wake that keeps nothing wrote the musts")
	}
	page, _ = buildWake(home, true)
	written, _ := os.ReadFile(file)
	if !strings.Contains(page, "# musts: read "+file+" whole") ||
		!strings.Contains(page, "(10 KB)") ||
		string(written) != "# must: big\n\n"+big+"\n" {
		t.Errorf("page:\n%.300s\nfile %d bytes", page, len(written))
	}
	os.Remove(file)
	os.Mkdir(file, 0o755)
	page, _ = buildWake(home, true)
	if !strings.Contains(page, "# musts: they did not fit on this page, "+
		"and could not be written to a file") {
		t.Errorf("unwritable:\n%.300s", page)
	}
	t.Setenv("KEEL_CONFIG", filepath.Join(t.TempDir(), "none"))
	if page, _ = buildWake(home, true); strings.Contains(page, "must") {
		t.Errorf("no config, no musts:\n%s", page)
	}
}

// TestKeelConfig checks that the config is ~/.config/keel/config unless
// KEEL_CONFIG is set.
func TestKeelConfig(t *testing.T) {
	t.Setenv("KEEL_CONFIG", "")
	userHome, _ := os.UserHomeDir()
	if got := keelConfig(); got != filepath.Join(userHome, ".config",
		"keel", "config") {
		t.Errorf("%q", got)
	}
	t.Setenv("KEEL_CONFIG", "/x")
	if keelConfig() != "/x" {
		t.Error("KEEL_CONFIG")
	}
}

// TestWakeMustsAtTheCap checks that musts that fill the page to exactly the
// hook limit stay on it, and that one character more moves them to the file.
func TestWakeMustsAtTheCap(t *testing.T) {
	home := setupWake(t, "# hello\n", "", "")
	header := "\n\n# must: m\n\n"
	room := hookCap - len("h") - len("t") - len(header)
	for size, whole := range map[int]bool{room: true, room + 1: false} {
		mustsConfig(t, "must m :: printf "+strings.Repeat("x", size)+"\n")
		got := wakeMusts(home, "h", "t", false)
		if strings.HasPrefix(got, header) != whole {
			t.Errorf("%d characters: whole %v, got %.60q", size,
				!whole, got)
		}
	}
}

// TestKeelConfigNoHome checks that with no HOME and no KEEL_CONFIG there is no
// config.
func TestKeelConfigNoHome(t *testing.T) {
	t.Setenv("KEEL_CONFIG", "")
	t.Setenv("HOME", "")
	if got := keelConfig(); got != "" {
		t.Errorf("%q", got)
	}
}

// TestWakeMustsSize checks that the pointer gives the musts' size in whole
// kilobytes, rounded up.
func TestWakeMustsSize(t *testing.T) {
	home := setupWake(t, "# hello\n", "", "")
	// "# must: m\n\n" is 11 characters, so the total is 10245: just over
	// 10 KB, and less than 10 times 1025.
	mustsConfig(t, "must m :: printf "+strings.Repeat("x", 10234)+"\n")
	if got := wakeMusts(home, "h", "t", false); !strings.Contains(got,
		"(11 KB)") {
		t.Errorf("%.200q", got)
	}
}

// TestRunMustBounded checks that a must is bounded even when its command
// leaves a child holding the output open: what was printed is kept. A command
// that only hangs is reported as taking too long.
func TestRunMustBounded(t *testing.T) {
	saved := mustTimeout
	mustTimeout = 300 * time.Millisecond
	defer func() { mustTimeout = saved }()
	start := time.Now()
	if got := runMust(must{"a", "sleep 5 & echo hi"}); got != "hi" {
		t.Errorf("a child left behind: %q", got)
	}
	got := runMust(must{"b", "sleep 5"})
	if !strings.Contains(got, "`sleep 5`: it took more than 300ms") {
		t.Errorf("a hang: %q", got)
	}
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("not bounded: %v", took)
	}
}
