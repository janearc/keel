package fence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Each test below kills a mutant that survived the first run: a boundary that
// could change without any test noticing, or a branch no test reached.

func TestFormsWithNoHome(t *testing.T) {
	for _, home := range []string{"", "."} {
		if got := forms("/x/y", home); len(got) != 1 || got[0] != "/x/y" {
			t.Errorf("home %q: %v", home, got)
		}
	}
}

func TestReadMakesTheFileAbsolute(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "roots"), []byte("/etc\n"), 0o644)
	t.Chdir(dir)
	rules, err := Read("roots", "/srv/owner")
	if err != nil || !filepath.IsAbs(rules.file) ||
		rules.roots[0].path != rules.file {
		t.Errorf("relative roots file: %+v %v", rules, err)
	}
}

func TestAllowedEdges(t *testing.T) {
	allow := []string{"keel touched"}
	if !allowed("keel touched", allow) {
		t.Error("the whole prefix with nothing after it is allowed")
	}
	if allowed("", allow) || allowed("keel", allow) ||
		allowed("keel touch", allow) {
		t.Error("fewer words, or other words, are not")
	}
}

func TestSortedKeys(t *testing.T) {
	got := sortedKeys(map[string]any{"b": 1, "a": 2})
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("%v", got)
	}
}

func TestASCIILowerEdges(t *testing.T) {
	if got := asciiLower("AZaz09Üé"); got != "azaz09Üé" {
		t.Errorf("%q", got)
	}
}

func TestNameByteEdges(t *testing.T) {
	for _, char := range []byte("09azAZ._-") {
		if !nameByte(char) {
			t.Errorf("%q continues a name", char)
		}
	}
	for _, char := range []byte("/:@[`{ \"'+=,;") {
		if nameByte(char) {
			t.Errorf("%q ends a name", char)
		}
	}
}

func TestIndexPathSecondOccurrence(t *testing.T) {
	text := "/x/.configs and /x/.config"
	if at := indexPath(text, "/x/.config"); at != 16 {
		t.Errorf("the first is a longer name; the second is the hit: %d", at)
	}
	if at := indexPath("/x/.configs", "/x/.config"); at != -1 {
		t.Errorf("no hit: %d", at)
	}
}

func TestSnippetBoundaries(t *testing.T) {
	text := strings.Repeat("x", 41) + "HIT" + strings.Repeat("y", 41)
	want := "..." + strings.Repeat("x", 40) + "HIT" +
		strings.Repeat("y", 40) + "..."
	if got := snippet(text, 41, 3); got != want {
		t.Errorf("forty each side:\n%s\n%s", got, want)
	}
	text = strings.Repeat("x", 40) + "HIT"
	if got := snippet(text, 40, 3); got != text {
		t.Errorf("no ellipsis when nothing is cut: %q", got)
	}
	if got := snippet("abc", 100, 1); got != "..." {
		t.Errorf("a hit past the end is empty, not a panic: %q", got)
	}
}

func TestNonceLength(t *testing.T) {
	grant, err := NewGrant("/x", "s", "why", time.Now(), 5)
	if err != nil || len(grant.nonce) != 12 {
		t.Errorf("twelve hex characters: %+v %v", grant, err)
	}
}

func TestParseGrantShapes(t *testing.T) {
	good := "fence grant\npath: /x\nsession: s\nreason: r\n" +
		"asked: 2026-10-12T08:10:00-07:00\nuntil: 2026-10-12T08:20:00-07:00\n" +
		"nonce: abc\n"
	if _, err := ParseGrant(good); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"wrong head":   strings.Replace(good, "fence grant", "fence giant", 1),
		"six lines":    strings.Replace(good, "nonce: abc\n", "", 1),
		"bad line":     strings.Replace(good, "reason: r", "reason r", 1),
		"bad asked":    strings.Replace(good, "T08:10:00-07:00", "x", 1),
		"no path":      strings.Replace(good, "path: /x", "path:", 1),
		"no nonce":     strings.Replace(good, "nonce: abc", "nonce:", 1),
		"unknown line": strings.Replace(good, "reason: r", "colour: r", 1),
	}
	for name, text := range cases {
		if _, err := ParseGrant(text); err == nil {
			t.Errorf("%s should not parse", name)
		}
	}
	if _, err := ParseGrant(cases["bad line"]); err == nil ||
		!strings.Contains(err.Error(), "bad line") {
		t.Errorf("a line with no colon is said to be one: %v", err)
	}
	grant, err := ParseGrant(strings.Replace(good, "reason: r", "reason:", 1))
	if err != nil || grant.reason != "" {
		t.Errorf("an empty reason is a line with a bare colon: %+v %v", grant, err)
	}
}

func TestSaveModesAndErrors(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "grants")
	grant, _ := NewGrant("/x", "s", "why", time.Now(), 5)
	if err := grant.Save(dir); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o755 {
		t.Errorf("dir mode %v", info.Mode().Perm())
	}
	if info, _ := os.Stat(grant.file); info.Mode().Perm() != 0o644 {
		t.Errorf("file mode %v", info.Mode().Perm())
	}
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	err := grant.Save(filepath.Join(blocker, "under"))
	if err == nil || !strings.Contains(err.Error(), "mkdir") {
		t.Errorf("a directory that cannot be made: %v", err)
	}
}

func TestVerifyAndSignerErrors(t *testing.T) {
	_, signers := testKey(t)
	dir := t.TempDir()
	missing := filepath.Join(dir, "none")
	if err := Verify(missing, signers); err == nil ||
		!strings.Contains(err.Error(), "none") {
		t.Errorf("a missing grant names itself: %v", err)
	}
	grant, _ := NewGrant("/x", "s", "why", time.Now(), 5)
	grant.Save(dir)
	if err := Verify(grant.file, missing); err == nil ||
		!strings.Contains(err.Error(), "no such file") {
		t.Errorf("a missing signers file is said to be missing: %v", err)
	}
	if _, err := PublicKey(missing, dir); err == nil ||
		!strings.Contains(err.Error(), "no such file") {
		t.Errorf("PublicKey without signers: %v", err)
	}
	file, _ := PublicKey(signers, dir)
	if info, _ := os.Stat(file); info.Mode().Perm() != 0o644 {
		t.Errorf("public key mode %v", info.Mode().Perm())
	}
}

func TestSignerLines(t *testing.T) {
	dir := t.TempDir()
	write := func(text string) string {
		file := filepath.Join(dir, "s")
		os.WriteFile(file, []byte(text), 0o644)
		return file
	}
	principal, k, err := signer(write("# c\na b\np namespaces=\"fence\" ssh-ed25519\n"+
		"owner namespaces=\"fence\" ssh-ed25519 AAAA comment\n"), namespace)
	if err != nil || principal != "owner" || k != "ssh-ed25519 AAAA" {
		t.Errorf("options and comments: %q %q %v", principal, k, err)
	}
	principal, k, err = signer(write("owner ssh-ed25519 AAAA\n"), namespace)
	if err != nil || principal != "owner" || k != "ssh-ed25519 AAAA" {
		t.Errorf("three fields, no options: %q %q %v", principal, k, err)
	}
	principal, _, err = signer(write("x #y z\n"), namespace)
	if err != nil || principal != "x" {
		t.Errorf("a hash in the second field is not a comment: %q %v", principal, err)
	}
	if _, _, err := signer(write("# only\n"), namespace); err == nil {
		t.Error("no key line")
	}
}

func TestOpenSkipsWhatDoesNotParse(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x.grant"), []byte("junk\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "x.grant.sig"), []byte("sig"), 0o644)
	if got := Open(dir); len(got) != 0 {
		t.Errorf("junk with a signature is not a grant: %+v", got)
	}
}

func TestCoversOnlyUnderItsRoot(t *testing.T) {
	grant, _ := NewGrant("/srv/owner/.config/game/config", "s", "why",
		time.Now(), 5)
	hit := Hit{root: "/srv/owner/.claude/settings.json",
		text: "cat /srv/owner/.config/game/config"}
	if grant.Covers(hit, "/srv/owner", time.Now()) {
		t.Error("a grant under one root does not cover a hit on another")
	}
}

func TestUseErrors(t *testing.T) {
	grant := Grant{file: filepath.Join(t.TempDir(), "none.grant")}
	if err := grant.Use("x"); err == nil {
		t.Error("a missing grant cannot be used")
	}
}
