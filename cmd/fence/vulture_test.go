package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// readFlow holds the setup for the read grant tests: a key allowed in both
// namespaces, a log, a read grants directory and the base arguments.
type readFlow struct {
	base     []string
	grants   string
	private  string
	signers  string
	readOnly string // allowed_signers naming only the fence namespace
}

// setupReadFlow builds a readFlow for session s1.
func setupReadFlow(t *testing.T) readFlow {
	t.Helper()
	private, signers := testKey(t)
	raw, _ := os.ReadFile(signers)
	both := strings.Replace(string(raw), `namespaces="fence"`,
		`namespaces="fence,vulture"`, 1)
	os.WriteFile(signers, []byte(both), 0o644)
	_, log := files(t)
	grants := filepath.Join(t.TempDir(), "vulture", "grants")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	fenceOnly := filepath.Join(t.TempDir(), "allowed_signers")
	os.WriteFile(fenceOnly, raw, 0o644)
	return readFlow{
		base: []string{"--log", log, "--read-grants", grants,
			"--signers", signers, "--signer", private},
		grants: grants, private: private, signers: signers,
		readOnly: fenceOnly,
	}
}

// at runs fence at the given time with the base arguments plus more.
func (flow readFlow) at(t *testing.T, now time.Time,
	more ...string) (int, string, string) {
	t.Helper()
	var out, errs strings.Builder
	args := append(append([]string{}, flow.base...), more...)
	code := run(args, strings.NewReader(""), &out, &errs, now)
	return code, out.String(), errs.String()
}

// clock is the fixed time used by the read grant tests.
var clock = time.Date(2026, 10, 14, 1, 0, 0, 0, time.UTC)

// TestReadGrantFlow checks that a signed read grant allows exactly that read,
// once, for the session that asked, and that each step is recorded.
func TestReadGrantFlow(t *testing.T) {
	flow := setupReadFlow(t)
	code, out, errs := flow.at(t, clock, "vulture", "grant",
		"--sessions", "bbbb, aaaa", "the", "survey")
	if code != 0 || !strings.Contains(out,
		"granted: one read, sessions: aaaa,bbbb, until") {
		t.Fatalf("grant: %d %q %q", code, out, errs)
	}
	code, out, _ = flow.at(t, clock, "vulture", "grants")
	if code != 0 || !strings.Contains(out, "sessions: aaaa,bbbb  "+
		"session s1  the survey\n  open until 01:10 UTC") {
		t.Errorf("listed open: %q", out)
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s2")
	if code, _, errs = flow.at(t, clock, "vulture", "use", "--sessions",
		"aaaa,bbbb"); code != 1 || !strings.Contains(errs,
		"no open grant from her names sessions: aaaa,bbbb for "+
			"session s2") {
		t.Errorf("another session used it: %d %q", code, errs)
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	if code, _, _ = flow.at(t, clock, "vulture", "use", "--sessions",
		"aaaa"); code != 1 {
		t.Error("a different literal used it")
	}
	code, out, _ = flow.at(t, clock, "vulture", "use", "--sessions",
		"aaaa,bbbb,aaaa")
	if code != 0 || !strings.HasPrefix(out, "granted: sessions: "+
		"aaaa,bbbb (") {
		t.Errorf("use: %d %q", code, out)
	}
	if code, _, _ = flow.at(t, clock, "vulture", "use", "--sessions",
		"aaaa,bbbb"); code != 1 {
		t.Error("a grant opened two reads")
	}
	_, out, _ = flow.at(t, clock, "vulture", "grants")
	if !strings.Contains(out, "  used by session s1 at "+
		"2026-10-14T01:00:00Z") {
		t.Errorf("listed used: %q", out)
	}
}

// TestReadGrantSearch checks that searches match after whitespace is collapsed,
// and only until the grant expires.
func TestReadGrantSearch(t *testing.T) {
	flow := setupReadFlow(t)
	flow.at(t, clock, "--minutes", "5", "vulture", "grant", "--search",
		"the  old\tsurvey", "why")
	later := clock.Add(6 * time.Minute)
	if code, _, _ := flow.at(t, later, "vulture", "use", "--search",
		"the old survey"); code != 1 {
		t.Error("an expired grant was used")
	}
	_, out, _ := flow.at(t, later, "vulture", "grants")
	if !strings.Contains(out, "  expired unused") {
		t.Errorf("listed expired: %q", out)
	}
	flow.at(t, clock, "vulture", "grant", "--search", "the old survey",
		"why")
	if code, _, _ := flow.at(t, clock, "vulture", "use", "--search",
		" the old   survey "); code != 0 {
		t.Error("the same search, spaced differently")
	}
}

// TestReadGrantNamespace checks that a key line without the vulture namespace
// allows no reads: there is no key to sign with, and a grant signed anyway does
// not verify. A request the owner does not sign stays on record as asked.
func TestReadGrantNamespace(t *testing.T) {
	flow := setupReadFlow(t)
	var out, errs strings.Builder
	code := run([]string{"--read-grants", flow.grants, "--signers",
		flow.readOnly, "vulture", "grant", "--sessions", "a", "why"},
		strings.NewReader(""), &out, &errs, clock)
	if code != 1 || !strings.Contains(errs.String(),
		"her allowed_signers line needs vulture in its namespaces") {
		t.Errorf("no vulture key: %d %q", code, errs.String())
	}
	flow.at(t, clock, "vulture", "grant", "--sessions", "a", "why")
	errs.Reset()
	code = run([]string{"--read-grants", flow.grants, "--signers",
		flow.readOnly, "vulture", "use", "--sessions", "a"},
		strings.NewReader(""), &out, &errs, clock)
	if code != 1 || !strings.Contains(errs.String(), "names sessions: a "+
		"for session s1, but its signature does not verify in the "+
		"vulture namespace against "+flow.readOnly) {
		t.Errorf("a fence-only key line: %d %q", code, errs.String())
	}
	code, _, _ = flow.at(t, clock, "--signer", filepath.Join(t.TempDir(),
		"none"), "vulture", "grant", "--sessions", "c", "why")
	_, listed, _ := flow.at(t, clock, "vulture", "grants")
	if code != 1 || !strings.Contains(listed, "  asked, not granted") {
		t.Errorf("unsigned: %d %q", code, listed)
	}
}

// TestReadGrantUsage checks that incorrect commands print usage, and that
// --session is not accepted for read grants.
func TestReadGrantUsage(t *testing.T) {
	flow := setupReadFlow(t)
	for _, args := range [][]string{
		{"vulture"},
		{"vulture", "nothing"},
		{"--session", "s9", "vulture", "grants"},
		{"vulture", "grant", "--sessions", "a", "--search", "b", "why"},
		{"vulture", "grant", "--sessions", "a"},
		{"vulture", "use"},
	} {
		code, _, errs := flow.at(t, clock, args...)
		if code != 1 || !strings.Contains(errs, "fence vulture") {
			t.Errorf("%v: %d %q", args, code, errs)
		}
	}
	_, out, _ := flow.at(t, clock, "vulture", "grants")
	if out != "no read grants asked for yet\n" {
		t.Errorf("empty: %q", out)
	}
}

// TestReadGrantEdges checks that grant and use fail without a session id from
// the harness, that a request that cannot be written is reported, and that an
// invalid literal says why.
func TestReadGrantEdges(t *testing.T) {
	flow := setupReadFlow(t)
	flow.at(t, clock, "vulture", "grant", "--sessions", "a", "why")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	for _, verb := range [][]string{{"grant", "--sessions", "a", "why"},
		{"use", "--sessions", "a"}} {
		code, _, errs := flow.at(t, clock,
			append([]string{"vulture"}, verb...)...)
		if code != 1 || !strings.Contains(errs, "fence vulture: no "+
			"session: CLAUDE_CODE_SESSION_ID is not set") {
			t.Errorf("%s with no session: %d %q", verb[0], code,
				errs)
		}
	}
	if code, out, _ := flow.at(t, clock, "vulture", "grants"); code != 0 ||
		!strings.Contains(out, "sessions: a  session s1") {
		t.Errorf("grants with no session: %d %q", code, out)
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	blocked := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocked, nil, 0o644)
	code, _, errs := flow.at(t, clock, "--read-grants", blocked+"/g",
		"vulture", "grant", "--sessions", "a", "why")
	if code != 1 || !strings.Contains(errs, "cannot write the request") {
		t.Errorf("unwritable: %d %q", code, errs)
	}
	_, _, errs = flow.at(t, clock, "vulture", "grant", "--sessions", "a",
		"--search", "b", "why")
	if !strings.Contains(errs, "sessions or a search, not both") {
		t.Errorf("both: %q", errs)
	}
	_, _, errs = flow.at(t, clock, "vulture", "use")
	if !strings.Contains(errs, "fence vulture use: a read grant names "+
		"sessions or a search") {
		t.Errorf("use with nothing: %q", errs)
	}
}

// TestReadGrantUnspendable checks that a grant that cannot be renamed, because
// the directory is read-only, cannot be spent and allows nothing.
func TestReadGrantUnspendable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root renames anything")
	}
	flow := setupReadFlow(t)
	flow.at(t, clock, "vulture", "grant", "--sessions", "a", "why")
	os.Chmod(flow.grants, 0o555)
	defer os.Chmod(flow.grants, 0o755)
	if code, _, _ := flow.at(t, clock, "vulture", "use", "--sessions",
		"a"); code != 1 {
		t.Error("a grant that was not spent opened a read")
	}
}

// TestReadGrantList checks that the list skips signatures and unreadable files,
// flags files that are not read grants, and shows the state of each grant.
func TestReadGrantList(t *testing.T) {
	flow := setupReadFlow(t)
	flow.at(t, clock, "vulture", "grant", "--sessions", "a", "why")
	os.WriteFile(filepath.Join(flow.grants, "junk.grant"),
		[]byte("not one\n"), 0o644)
	locked := filepath.Join(flow.grants, "locked.used")
	os.WriteFile(locked, []byte("x"), 0o000)
	grant, _ := os.ReadFile(firstGlob(t, flow.grants, "2*.grant"))
	os.WriteFile(filepath.Join(flow.grants, "x.used"), grant, 0o644)
	os.WriteFile(filepath.Join(flow.grants, "y.grant"), grant, 0o644)
	_, out, _ := flow.at(t, clock, "vulture", "grants")
	for _, want := range []string{"junk.grant: not a read grant",
		"  used, with no note", "  signing in progress, or interrupted",
		"  open until 01:10 UTC"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, ".sig: not") || strings.Contains(out,
		"locked") || strings.Contains(out, "no read grants") {
		t.Errorf("listed what it should not:\n%s", out)
	}
}

// firstGlob returns the first file in dir that matches pattern.
func firstGlob(t *testing.T, dir, pattern string) string {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(dir, pattern))
	if len(found) == 0 {
		t.Fatalf("no %s in %s", pattern, dir)
	}
	return found[0]
}
