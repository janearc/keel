package fence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLiteral checks that a literal is either sessions, sorted and
// deduplicated, or a search with its whitespace collapsed, and that giving both
// or neither is an error.
func TestLiteral(t *testing.T) {
	for _, scenario := range []struct {
		sessions []string
		search   string
		want     string
	}{
		{[]string{" b", "a", "b", ""}, "", "sessions: a,b"},
		{[]string{"a"}, "", "sessions: a"},
		{nil, "  two\twords ", "search: two words"},
		{[]string{"a"}, "x", ""},
		{[]string{" ", ""}, " ", ""},
	} {
		got, err := Literal(scenario.sessions, scenario.search)
		if got != scenario.want || (err == nil) != (got != "") {
			t.Errorf("%v %q: %q %v", scenario.sessions,
				scenario.search, got, err)
		}
	}
}

// TestReadGrantText checks that a read grant's text parses back to the same
// grant, and that text that is not one, or lacks a required field, fails.
func TestReadGrantText(t *testing.T) {
	now := time.Date(2026, 10, 14, 1, 0, 0, 0, time.UTC)
	grant, _ := NewReadGrant("search: a b", "s1", " the  why ", now, 10)
	if len(grant.nonce) != 12 {
		t.Errorf("nonce %q", grant.nonce)
	}
	back, err := ParseReadGrant(grant.text())
	if err != nil || back.what != "search: a b" || back.session != "s1" ||
		back.reason != "the why" || !back.asked.Equal(now) ||
		!back.until.Equal(now.Add(10*time.Minute)) ||
		back.nonce != grant.nonce || back.text() != grant.text() {
		t.Errorf("%+v %v", back, err)
	}
	bad := map[string]string{
		"not one":   strings.Replace(grant.text(), "vulture", "fence", 1),
		"a path":    strings.Replace(grant.text(), "search: a b", "path: /x", 1),
		"bad line":  strings.Replace(grant.text(), "reason: ", "reason ", 1),
		"unknown":   strings.Replace(grant.text(), "reason:", "why:", 1),
		"bad until": strings.Replace(grant.text(), "until: 2026", "until: x", 1),
		"no nonce":  strings.Replace(grant.text(), "nonce: "+grant.nonce, "nonce:", 1),
		"no until":  strings.Replace(grant.text(), "until: 2026-10-14T01:10:00Z", "until:", 1),
		"short":     "vulture grant\nsearch: a\n",
		"no colon":  strings.Replace(grant.text(), "session: s1", "session", 1),
		"bad asked": strings.Replace(grant.text(), "asked: 2026", "asked: x", 1),
	}
	for name, text := range bad {
		if _, err := ParseReadGrant(text); err == nil {
			t.Errorf("%s parsed", name)
		}
	}
	empty := strings.Replace(grant.text(), "session: s1", "session:", 1)
	if back, err := ParseReadGrant(empty); err != nil || back.session != "" {
		t.Errorf("an empty value: %+v %v", back, err)
	}
}

// TestReadGrantCovers checks that a grant covers its own literal, for its own
// session, until it expires.
func TestReadGrantCovers(t *testing.T) {
	now := time.Date(2026, 10, 14, 1, 0, 0, 0, time.UTC)
	grant, _ := NewReadGrant("sessions: a", "s1", "why", now, 10)
	end := now.Add(10 * time.Minute)
	if !grant.Covers("sessions: a", "s1", end) ||
		grant.Covers("sessions: a", "s1", end.Add(time.Second)) ||
		grant.Covers("sessions: b", "s1", now) ||
		grant.Covers("sessions: a", "s2", now) {
		t.Error("covers")
	}
}

// TestReadGrantSigned checks that a grant signed in the vulture namespace is
// open, verifies and can be spent once, and that one signed in fence's
// namespace does not verify as a read.
func TestReadGrantSigned(t *testing.T) {
	private, signers := testKey(t)
	raw, _ := os.ReadFile(signers)
	os.WriteFile(signers, []byte(strings.Replace(string(raw),
		`namespaces="fence"`, `namespaces="fence,vulture"`, 1)), 0o644)
	dir := t.TempDir()
	grant, _ := NewReadGrant("sessions: a", "s1", "why", time.Now(), 10)
	grant.Save(dir)
	if len(OpenReads(dir)) != 0 {
		t.Error("an unsigned request is open")
	}
	if err := grant.Sign(private, ""); err != nil {
		t.Fatal(err)
	}
	open := OpenReads(dir)
	if len(open) != 1 || open[0].Verify(signers) != nil {
		t.Fatalf("open: %+v", open)
	}
	if err := open[0].Use("by s1"); err != nil {
		t.Fatal(err)
	}
	if open[0].Use("again") == nil || len(OpenReads(dir)) != 0 {
		t.Error("spent twice")
	}
	used, _ := os.ReadFile(strings.TrimSuffix(open[0].file, ".grant") +
		".used")
	if !strings.HasSuffix(string(used), "\nused: by s1\n") {
		t.Errorf("used: %q", used)
	}
	other, _ := NewReadGrant("sessions: b", "s1", "why", time.Now(), 10)
	other.Save(dir)
	Sign(other.file, private, "")
	if other.Verify(signers) == nil {
		t.Error("a fence signature verified as a read")
	}
	if key, err := ReadKey(signers, t.TempDir()); err != nil ||
		filepath.Base(key) != "signer.pub" {
		t.Errorf("read key: %q %v", key, err)
	}
}

// TestAllows checks that a key line may sign in the namespaces it lists, or in
// all of them if it lists none.
func TestAllows(t *testing.T) {
	for options, want := range map[string]bool{
		`namespaces="fence,vulture"`:                  true,
		`namespaces="vulture"`:                        true,
		`namespaces="fence"`:                          false,
		`namespaces="vultures"`:                       false,
		`cert-authority,namespaces="fence,vulture"`:   true,
		`valid-after="20260101"`:                      true,
		`valid-after="1",namespaces="fence"`:          false,
		`namespaces="fence,vulture",valid-before="2"`: true,
	} {
		if allows(options, "vulture") != want {
			t.Errorf("%s: want %v", options, want)
		}
	}
	line := "p namespaces=\"fence\" ssh-ed25519 AAAA\n" +
		"q namespaces=\"vulture\" ssh-ed25519 BBBB\n"
	file := filepath.Join(t.TempDir(), "allowed_signers")
	os.WriteFile(file, []byte(line), 0o644)
	if who, key, _ := signer(file, "vulture"); who != "q" ||
		key != "ssh-ed25519 BBBB" {
		t.Errorf("by namespace: %q %q", who, key)
	}
	if _, _, err := signer(file, "other"); err == nil ||
		!strings.Contains(err.Error(), "no key line for the other "+
			"namespace") {
		t.Errorf("none: %v", err)
	}
}

// TestReadGrantSaved checks the file modes of a saved request, and that a
// signed file that is not a read grant is not listed as open.
func TestReadGrantSaved(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vulture", "grants")
	grant, _ := NewReadGrant("sessions: a", "s1", "why", time.Now(), 10)
	if err := grant.Save(dir); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(dir)
	file, _ := os.Stat(grant.file)
	if info.Mode().Perm() != 0o755 || file.Mode().Perm() != 0o644 {
		t.Errorf("modes %v %v", info.Mode(), file.Mode())
	}
	junk := filepath.Join(dir, "junk.grant")
	os.WriteFile(junk, []byte("not one\n"), 0o644)
	os.WriteFile(junk+".sig", nil, 0o644)
	os.WriteFile(grant.file+".sig", nil, 0o644)
	if open := OpenReads(dir); len(open) != 1 || open[0].file != grant.file {
		t.Errorf("open: %+v", open)
	}
}
