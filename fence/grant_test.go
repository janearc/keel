package fence

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testKey makes a throwaway ed25519 key and an allowed_signers file for it. It
// skips the test if ssh-keygen is not available.
func testKey(t *testing.T) (private, signers string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	dir := t.TempDir()
	private = filepath.Join(dir, "k")
	out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "",
		"-C", "test", "-f", private).CombinedOutput()
	if err != nil {
		t.Skipf("ssh-keygen -t ed25519: %v %s", err, out)
	}
	pub, _ := os.ReadFile(private + ".pub")
	signers = filepath.Join(dir, "allowed_signers")
	line := "owner namespaces=\"fence\" " + strings.TrimSpace(string(pub))
	os.WriteFile(signers, []byte("# hers\n"+line+"\n"), 0o644)
	return private, signers
}

func TestGrantText(t *testing.T) {
	pdt := time.FixedZone("PDT", -7*3600)
	now := time.Date(2026, 10, 12, 8, 10, 0, 0, pdt)
	grant, err := NewGrant("/srv/owner/.config/game/config/", "5e55104a",
		"  add the\npuzzlemouth block ", now, 10)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseGrant(grant.text())
	if err != nil {
		t.Fatal(err)
	}
	if back.path != "/srv/owner/.config/game/config" ||
		back.reason != "add the puzzlemouth block" ||
		!back.until.Equal(now.Add(10*time.Minute)) ||
		back.nonce != grant.nonce || back.session != "5e55104a" {
		t.Errorf("round trip: %+v", back)
	}
	if !strings.HasPrefix(grant.Name(), "20261012-151000-") {
		t.Errorf("name: %s", grant.Name())
	}
	if _, err := ParseGrant("hello\n"); err == nil {
		t.Error("not a grant")
	}
	if _, err := ParseGrant(strings.Replace(grant.text(), "nonce: ",
		"nonce:", 1)); err == nil {
		t.Error("an empty nonce is not a grant")
	}
}

// signedGrant saves a grant, signs it with the test key and verifies it. It
// returns the grant, its directory, the signers file and the time the grant
// was requested.
func signedGrant(t *testing.T) (Grant, string, string, time.Time) {
	t.Helper()
	private, signers := testKey(t)
	dir := t.TempDir()
	now := time.Now()
	grant, _ := NewGrant("/srv/owner/.config/game/config", "s", "why",
		now, 10)
	if err := grant.Save(dir); err != nil {
		t.Fatal(err)
	}
	if len(Open(dir)) != 0 {
		t.Error("an unsigned request is not open")
	}
	if err := Sign(grant.file, private, ""); err != nil {
		t.Fatal(err)
	}
	if err := Verify(grant.file, signers); err != nil {
		t.Fatalf("verify: %v", err)
	}
	return grant, dir, signers, now
}

func TestSignVerify(t *testing.T) {
	grant, dir, signers, _ := signedGrant(t)
	open := Open(dir)
	if len(open) != 1 || open[0].nonce != grant.nonce {
		t.Fatalf("open: %+v", open)
	}
	// A changed text does not verify.
	os.WriteFile(grant.file, []byte(strings.Replace(grant.text(), "why",
		"something else", 1)), 0o644)
	if err := Verify(grant.file, signers); err == nil {
		t.Error("an edited grant must not verify")
	}
}

func TestGrantCovers(t *testing.T) {
	grant, _, _, now := signedGrant(t)
	home := "/srv/owner"
	hit := Hit{root: "/srv/owner/.config/game/config",
		text: "printf x >> ~/.config/game/config"}
	if !grant.Covers(hit, home, now) {
		t.Error("the grant covers a write to its path")
	}
	if grant.Covers(Hit{root: "/srv/owner/.claude/settings.json",
		text: "printf x >> ~/.claude/settings.json"}, home, now) {
		t.Error("another root is not covered")
	}
	if grant.Covers(hit, home, now.Add(11*time.Minute)) {
		t.Error("an expired grant covers nothing")
	}
	dirHit := Hit{root: "/srv/owner/.config",
		text: "cat > /srv/owner/.config/game/config"}
	if !grant.Covers(dirHit, home, now) {
		t.Error("a grant under a directory root covers " +
			"the path it names")
	}
	if grant.Covers(Hit{root: "/srv/owner/.config",
		text: "cat > /srv/owner/.config/other"}, home, now) {
		t.Error("a grant does not cover another file under the root")
	}
}

func TestGrantUse(t *testing.T) {
	grant, dir, _, _ := signedGrant(t)
	if err := grant.Use("Bash by session s"); err != nil {
		t.Fatal(err)
	}
	if len(Open(dir)) != 0 {
		t.Error("a used grant is not open")
	}
	used, _ := os.ReadFile(strings.TrimSuffix(grant.file, ".grant") +
		".used")
	if !strings.HasSuffix(string(used), "used: Bash by session s\n") {
		t.Errorf("the use is written into the record: %q", used)
	}
}

func TestPublicKey(t *testing.T) {
	private, signers := testKey(t)
	file, err := PublicKey(signers, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := os.ReadFile(private + ".pub")
	got, _ := os.ReadFile(file)
	if !strings.HasPrefix(string(pub), strings.TrimSpace(string(got))) {
		t.Errorf("public key: %q", got)
	}
	if _, _, err := signer(filepath.Join(t.TempDir(), "none"), namespace); err == nil {
		t.Error("a missing signers file is an error")
	}
}

// TestGrantPermits checks that a grant lets a call through only if the granted
// path is the one protected path in it. The grant names a file under the first
// root, and the second root is a file of its own.
func TestGrantPermits(t *testing.T) {
	home := "/srv/owner"
	rules := Rules{roots: []Root{
		{"/srv/owner/.config", forms("/srv/owner/.config", home)},
		{"/srv/owner/.keys", forms("/srv/owner/.keys", home)},
	}}
	file := Grant{path: "/srv/owner/.config/app"}
	granted := "~/.config/app"
	for command, want := range map[string]bool{
		"echo x > " + granted:                          true,
		"echo x > /SRV/owner/.config/app":              true,
		`echo x > "$HOME"/.config/app; cat ` + granted: true,
		"cp " + granted + " /tmp/x && echo done":       true,
		"echo x > " + granted + "/below/it":            true,

		"echo x > " + granted + "; echo x > ~/.keys":             false,
		"echo x > " + granted + "; echo x > ~/.config/other":     false,
		"echo x > ~/.keys; echo x > " + granted:                  false,
		"echo x > " + granted + "/../other":                      false,
		"echo x > " + granted + "/..":                            false,
		"echo x > " + granted + "/$X":                            false,
		"echo x > " + granted + "{,.bak}":                        false,
		"echo x > " + granted + "*":                              false,
		"echo x > " + granted + ".bak":                           false,
		"cd ~ && echo x > " + granted + " && echo x > .keys":     false,
		"cd ~/.config && echo x > " + granted + "; echo x > app": false,
	} {
		input := map[string]any{"command": command}
		if got := file.Permits("Bash", input, "/tmp", home, rules); got != want {
			t.Errorf("%s: permitted %v, want %v", command, got, want)
		}
	}
	command := map[string]any{"command": "echo x > " + granted}
	if file.Permits("Bash", command, "/srv/owner/.keys", home, rules) {
		t.Error("a shell inside another root could write to it unnamed")
	}
	edit := map[string]any{"file_path": "/srv/owner/.config/app"}
	if !file.Permits("Edit", edit, "/tmp", home, rules) {
		t.Error("an edit of the granted file is permitted")
	}
	edit["other_path"] = "/srv/owner/.keys"
	if file.Permits("Edit", edit, "/tmp", home, rules) {
		t.Error("an edit that also names another root is not permitted")
	}
}
