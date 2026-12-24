package main

import (
	"github.com/janearc/keel/fence"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Each test below kills a mutant that survived the first run.

func TestParseMinutes(t *testing.T) {
	for _, bad := range []string{"0", "61", "x", "-5"} {
		var opts options
		if _, _, err := parse([]string{"--minutes", bad}, &opts); err == nil ||
			!strings.Contains(err.Error(), "1 to 60") {
			t.Errorf("--minutes %s: %v", bad, err)
		}
	}
	for _, good := range []string{"1", "60", "10"} {
		var opts options
		if _, _, err := parse([]string{"--minutes", good}, &opts); err != nil ||
			opts.minutes <= 0 {
			t.Errorf("--minutes %s: %v", good, err)
		}
	}
	var opts options
	verb, rest, err := parse([]string{"grant", "a", "--session", "s", "b"}, &opts)
	if err != nil || verb != "grant" || len(rest) != 2 || opts.session != "s" {
		t.Errorf("verb and rest: %q %v %+v %v", verb, rest, opts, err)
	}
}

func TestDefaultsAndRecordHome(t *testing.T) {
	root := t.TempDir()
	t.Setenv("KEEL_VORRH", root)
	opts, _ := defaults()
	if opts.minutes != 10 || opts.session != "unknown" ||
		opts.grants != filepath.Join(root, "data", "fence", "grants") ||
		opts.log != filepath.Join(root, "data", "fence", "fence.log") {
		t.Errorf("defaults: %+v", opts)
	}
	// a vorrh under the home directory is never searched for
	t.Setenv("KEEL_VORRH", "")
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	os.MkdirAll(filepath.Join(userHome, "mesh", "the-vorrh", "config"),
		0o755)
	if got := recordHome(); got != "" {
		t.Errorf("the vorrh under home: %q", got)
	}
}

func TestOnePasswordAgent(t *testing.T) {
	// unix socket paths must be short, and test temp directories are not
	home, err := os.MkdirTemp("/tmp", "f")
	if err != nil {
		t.Skip(err)
	}
	defer os.RemoveAll(home)
	dir := filepath.Join(home, "Library", "Group Containers",
		"2BUA8C4S2C.com.1password", "t")
	os.MkdirAll(dir, 0o755)
	if got := onePasswordAgent(home); got != "" {
		t.Errorf("no socket yet: %q", got)
	}
	sock := filepath.Join(dir, "agent.sock")
	os.WriteFile(sock, []byte("x"), 0o644)
	if got := onePasswordAgent(home); got != "" {
		t.Errorf("a plain file is not a socket: %q", got)
	}
	os.Remove(sock)
	listener, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if got := onePasswordAgent(home); got != sock {
		t.Errorf("a socket: %q", got)
	}
}

func TestAgeLines(t *testing.T) {
	defer func() { build, built = "dev", "" }()
	build, built = "abc", ""
	if got := age(); got != "fence abc, with no commit time in it" {
		t.Errorf("%q", got)
	}
	build, built = "abc", "garbage"
	if got := age(); got != "fence abc, committed at garbage" {
		t.Errorf("%q", got)
	}
	build, built = "dev", "garbage"
	if got := age(); !strings.HasPrefix(got, "fence dev, committed at") {
		t.Errorf("dev with a stamp is still stamped: %q", got)
	}
}

func TestShort(t *testing.T) {
	for in, want := range map[string]string{"": "none", "abcdefgh": "abcdefgh",
		"abcdefghi": "abcdefgh", "ab": "ab"} {
		if got := short(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestLogLineErrors(t *testing.T) {
	now := time.Now()
	req := call{Session: "s", Tool: "Bash"}
	if err := logLine("", now, req, "x"); err == nil ||
		!strings.Contains(err.Error(), "no log file") {
		t.Errorf("no file: %v", err)
	}
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	err := logLine(filepath.Join(blocker, "under", "log"), now, req, "x")
	if err == nil || !strings.Contains(err.Error(), "mkdir") {
		t.Errorf("a directory that cannot be made: %v", err)
	}
	if err := logLine(blocker, now, req, "x"); err != nil {
		t.Errorf("appending to a file: %v", err)
	}
	fresh := filepath.Join(t.TempDir(), "made", "log")
	if err := logLine(fresh, now, req, "x"); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(filepath.Dir(fresh)); info.Mode().Perm() != 0o755 {
		t.Errorf("the log's directory is made 0755: %v", info.Mode().Perm())
	}
	err = logLine(t.TempDir(), now, req, "x")
	if err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Errorf("a log path that is a directory: %v", err)
	}
}

func TestHookSaysWhenItCannotLog(t *testing.T) {
	roots, _ := files(t)
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	userHome, _ := os.UserHomeDir()
	in := `{"tool_name":"Bash","tool_input":{"command":"printf x >> ` +
		userHome + `/.config/x"}}`
	args := []string{"--roots", roots, "--log",
		filepath.Join(blocker, "under", "log"), "--signers", ""}
	code, _, errs := drive(t, args, in)
	if code != 2 || !strings.Contains(errs, "not logged") {
		t.Errorf("refused and said it could not log: %d %q", code, errs)
	}
}

// grantArgs sets up the grant command tests. It returns a function that appends
// to the base arguments, the grants directory and the roots file.
func grantArgs(t *testing.T) (func(...string) []string, string, string) {
	t.Helper()
	private, signers := testKey(t)
	roots, log := files(t)
	grants := filepath.Join(t.TempDir(), "grants")
	base := []string{"--roots", roots, "--log", log, "--grants", grants,
		"--signers", signers, "--signer", private}
	with := func(more ...string) []string {
		return append(append([]string{}, base...), more...)
	}
	return with, grants, roots
}

func TestGrantExitCodes(t *testing.T) {
	with, _, _ := grantArgs(t)
	code, _, errs := drive(t, with("grant", "~/.config/x"), "")
	if code != 1 || !strings.Contains(errs, "fence grant PATH REASON") {
		t.Errorf("one argument: %d %q", code, errs)
	}
	code, _, errs = drive(t, with("--grants", "", "grant", "~/.config/x", "y"),
		"")
	if code != 1 || !strings.Contains(errs, "no grants directory") {
		t.Errorf("no grants directory: %d %q", code, errs)
	}
	missing := filepath.Join(t.TempDir(), "none")
	code, _, errs = drive(t, with("--roots", missing, "grant", "~/.config/x",
		"y"), "")
	if code != 1 || !strings.Contains(errs, "no roots") {
		t.Errorf("no roots: %d %q", code, errs)
	}
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	code, _, errs = drive(t, with("--grants", filepath.Join(blocker, "u"),
		"grant", "~/.config/x", "y"), "")
	if code != 1 || !strings.Contains(errs, "cannot write the request") {
		t.Errorf("unwritable grants: %d %q", code, errs)
	}
}

// TestGrantNotSigned checks that a request the agent cannot sign stays on
// record as .asked, with every word after the path as its reason and a default
// of ten minutes, and that a relative path is made absolute before it is
// checked against the roots.
func TestGrantNotSigned(t *testing.T) {
	with, grants, roots := grantArgs(t)
	missing := filepath.Join(t.TempDir(), "none")
	code, _, errs := drive(t, with("--signer", missing, "grant",
		"~/.config/x", "why", "not"), "")
	if code != 1 || !strings.Contains(errs, "not granted") {
		t.Errorf("signing fails: %d %q", code, errs)
	}
	asked, _ := filepath.Glob(filepath.Join(grants, "*.asked"))
	if len(asked) != 1 {
		t.Fatalf("the request stays as .asked: %v", asked)
	}
	raw, _ := os.ReadFile(asked[0])
	if !strings.Contains(string(raw), "reason: why not\n") {
		t.Errorf("the reason is every word after the path: %s", raw)
	}
	parsed, err := parseGrantFile(t, string(raw))
	if err != nil || parsed.Until.Sub(parsed.Asked) != 10*time.Minute {
		t.Errorf("ten minutes by default: %v %v",
			parsed.Until.Sub(parsed.Asked), err)
	}
	dir := t.TempDir()
	os.WriteFile(roots, []byte(dir+"\n"), 0o644)
	t.Chdir(dir)
	code, out, errs := drive(t, with("grant", "sub/file", "why"), "")
	if code != 0 || !strings.Contains(out, "granted: one write to "+dir) {
		t.Errorf("relative path: %d %q %q", code, out, errs)
	}
}

// grantsFixture writes a grant file for every state the listing reports, with
// expiry times on both sides of now.
func grantsFixture(t *testing.T, grants string, now time.Time) {
	t.Helper()
	text := func(until time.Time) string {
		return "fence grant\npath: /x\nsession: s\nreason: r\nasked: " +
			now.Format(time.RFC3339) + "\nuntil: " +
			until.Format(time.RFC3339) + "\nnonce: abc\n"
	}
	later, earlier := now.Add(time.Hour), now.Add(-time.Hour)
	for name, body := range map[string]string{
		"open.grant":     text(later),
		"open.grant.sig": "s",
		"old.grant":      text(earlier),
		"old.grant.sig":  "s",
		"wait.grant":     text(later),
		"done.used":      text(later) + "used: Bash by s\n",
		"no.asked":       text(later),
		"junk.grant":     "junk\n",
	} {
		os.WriteFile(filepath.Join(grants, name), []byte(body), 0o644)
	}
	os.WriteFile(filepath.Join(grants, "shut.grant"), []byte("x\n"), 0o000)
}

func TestGrantsListing(t *testing.T) {
	grants := filepath.Join(t.TempDir(), "grants")
	code, out, _ := drive(t, []string{"--grants", "", "grants"}, "")
	if code != 1 || !strings.Contains(out, "no grants directory") {
		t.Errorf("no directory: %d %q", code, out)
	}
	os.MkdirAll(grants, 0o755)
	args := []string{"--grants", grants, "grants"}
	code, out, _ = drive(t, args, "")
	if code != 0 || !strings.Contains(out, "no grants asked for yet") {
		t.Errorf("empty: %d %q", code, out)
	}
	// drive's clock is 09:21 UTC; grants expire on both sides of it
	grantsFixture(t, grants, time.Date(2026, 10, 11, 9, 21, 0, 0, time.UTC))
	code, out, _ = drive(t, args, "")
	if code != 0 {
		t.Fatalf("%d %q", code, out)
	}
	for _, want := range []string{"open until", "expired unused",
		"signing in progress", "used: Bash by s", "asked, not granted",
		"junk.grant: not a grant"} {
		if !strings.Contains(out, want) {
			t.Errorf("listing lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, ".sig") || strings.Contains(out, "shut.grant") {
		t.Errorf("signature files and unreadable grants are not listed:"+
			"\n%s", out)
	}
}

func TestGrantedWithoutSigners(t *testing.T) {
	roots, log := files(t)
	grants := t.TempDir()
	userHome, _ := os.UserHomeDir()
	in := `{"tool_name":"Bash","tool_input":{"command":"printf x >> ` +
		userHome + `/.config/x"}}`
	args := []string{"--roots", roots, "--log", log, "--grants", grants,
		"--signers", ""}
	if code, _, _ := drive(t, args, in); code != 2 {
		t.Error("no signers file means nothing is granted")
	}
}

// parseGrantFile reads the asked and until times from a saved request.
func parseGrantFile(t *testing.T, text string) (grantTimes, error) {
	t.Helper()
	var parsed grantTimes
	for _, line := range strings.Split(text, "\n") {
		key, value, _ := strings.Cut(line, ": ")
		at, err := time.Parse(time.RFC3339, value)
		switch key {
		case "asked":
			parsed.Asked = at
			if err != nil {
				return parsed, err
			}
		case "until":
			parsed.Until = at
			if err != nil {
				return parsed, err
			}
		}
	}
	return parsed, nil
}

type grantTimes struct{ Asked, Until time.Time }

// TestGrantThatCannotBeSpent checks that a grant that verifies but cannot be
// spent is ignored, and the write is refused.
func TestGrantThatCannotBeSpent(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores modes")
	}
	flow := setupGrantFlow(t)
	drive(t, flow.with("grant", "~/.config/game/config", "add"), "")
	if err := os.Chmod(flow.grants, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(flow.grants, 0o755)
	code, _, errs := drive(t, flow.base, flow.write)
	if code != 2 || !strings.Contains(errs, "refused Bash") {
		t.Errorf("a grant that cannot be spent: %d %q", code, errs)
	}
}

// TestGrantNeedsSigners checks that without allowed_signers, where there is no
// key to sign with, fence stops before writing a request.
func TestGrantNeedsSigners(t *testing.T) {
	with, grants, _ := grantArgs(t)
	missing := filepath.Join(t.TempDir(), "none")
	code, _, errs := drive(t, with("--signer", "", "--signers", missing,
		"grant", "~/.config/x", "why"), "")
	if code != 1 || !strings.Contains(errs, "no allowed_signers") {
		t.Errorf("no signers: %d %q", code, errs)
	}
	if left, _ := filepath.Glob(filepath.Join(grants, "*")); len(left) != 0 {
		t.Errorf("nothing is written when there is no key: %v", left)
	}
}

// TestGrantsListingUsedWithoutNote checks that a .used file with no note, left
// by a failed append, is listed as such instead of crashing.
func TestGrantsListingUsedWithoutNote(t *testing.T) {
	grants := t.TempDir()
	now := time.Date(2026, 10, 11, 9, 21, 0, 0, time.UTC)
	text := "fence grant\npath: /x\nsession: s\nreason: r\nasked: " +
		now.Format(time.RFC3339) + "\nuntil: " +
		now.Add(time.Hour).Format(time.RFC3339) + "\nnonce: abc\n"
	os.WriteFile(filepath.Join(grants, "bare.used"), []byte(text), 0o644)
	code, out, errs := drive(t, []string{"--grants", grants, "grants"}, "")
	if code != 0 || !strings.Contains(out, "used, with no note") {
		t.Errorf("a used grant with no note: %d %q %q", code, out, errs)
	}
}

// TestNoGrantsDirectoryLooksNowhere checks that with no grants directory, a
// signed grant in the working directory is ignored. The explicit check prevents
// this, not the glob.
func TestNoGrantsDirectoryLooksNowhere(t *testing.T) {
	private, signers := testKey(t)
	roots, log := files(t)
	here := t.TempDir()
	userHome, _ := os.UserHomeDir()
	target := userHome + "/.config/x"
	grant, err := fence.NewGrant(target, "s", "why", time.Now(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := grant.Save(here); err != nil {
		t.Fatal(err)
	}
	if err := fence.Sign(grant.File(), private, ""); err != nil {
		t.Fatal(err)
	}
	t.Chdir(here)
	in := `{"tool_name":"Bash","tool_input":{"command":"printf x >> ` +
		target + `"}}`
	args := []string{"--roots", roots, "--log", log, "--grants", "",
		"--signers", signers}
	if code, _, _ := drive(t, args, in); code != 2 {
		t.Errorf("a grant in the working directory opened the door: %d",
			code)
	}
}

// TestGrantsListingNoteWithTheWords checks that a use note containing "used: "
// is listed in full.
func TestGrantsListingNoteWithTheWords(t *testing.T) {
	grants := t.TempDir()
	now := time.Date(2026, 10, 11, 9, 21, 0, 0, time.UTC)
	text := "fence grant\npath: /x\nsession: s\nreason: r\nasked: " +
		now.Format(time.RFC3339) + "\nuntil: " +
		now.Add(time.Hour).Format(time.RFC3339) + "\nnonce: abc\n" +
		"used: Bash by s: echo used: twice\n"
	os.WriteFile(filepath.Join(grants, "x.used"), []byte(text), 0o644)
	code, out, _ := drive(t, []string{"--grants", grants, "grants"}, "")
	if code != 0 || !strings.Contains(out, "used: Bash by s: echo used: twice") {
		t.Errorf("the whole note: %d %q", code, out)
	}
}

// TestRecordHomeFromBinary checks that a fence binary in a vorrh's bin/ keeps
// its record in that vorrh, and elsewhere uses the path set at build time, if
// any.
func TestRecordHomeFromBinary(t *testing.T) {
	t.Setenv("KEEL_VORRH", "")
	saved := home
	defer func() { home = saved }()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	os.MkdirAll(filepath.Join(root, "config"), 0o755)
	if got := recordHomeFrom(filepath.Join(root, "bin", "fence")); got != root {
		t.Errorf("beside the binary: %q", got)
	}
	home = "made-in"
	if got := recordHomeFrom(filepath.Join(root, "fence")); got != "made-in" {
		t.Errorf("not in a bin, the path made in: %q", got)
	}
	if got := recordHomeFrom(filepath.Join(root, "bin", "fence")); got != root {
		t.Errorf("the vorrh comes before the path made in: %q", got)
	}
}
