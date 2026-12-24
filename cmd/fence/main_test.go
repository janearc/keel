package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// files writes a roots file and returns it with a path for a log beside it.
func files(t *testing.T) (roots, log string) {
	t.Helper()
	dir := t.TempDir()
	roots = filepath.Join(dir, "roots")
	os.WriteFile(roots, []byte("~/.config\nallow keel touched\n"), 0o644)
	return roots, filepath.Join(dir, "log")
}

// drive runs fence with buffered streams and a fixed clock.
func drive(t *testing.T, args []string, stdin string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errs,
		time.Date(2026, 10, 11, 9, 21, 0, 0, time.UTC))
	return code, out.String(), errs.String()
}

func TestRefuses(t *testing.T) {
	roots, log := files(t)
	userHome, _ := os.UserHomeDir()
	in := `{"session_id":"cafe0001-0000-4000-8000-000000000001",` +
		`"agent_id":"a0000000000000001",` +
		`"tool_name":"Bash","tool_input":{"command":"printf 'x' >> ` +
		userHome + `/.config/game/config","description":"add a block"}}`
	args := []string{"--roots", roots, "--log", log}
	code, out, errs := drive(t, args, in)
	if code != 2 || out != "" {
		t.Fatalf("code %d out %q errs %q", code, out, errs)
	}
	if !strings.HasPrefix(errs, "fence: refused Bash: it names "+userHome+
		"/.config (as "+userHome+"/.config), which is not an agent's "+
		"to touch. the roots are in "+roots+". one write can be asked "+
		"for: fence grant PATH REASON.\n") {
		t.Errorf("stderr: %q", errs)
	}
	logged, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(logged), "2026-10-11T09:21:00Z  session "+
		"cafe0001  agent a0000000000000001  refused Bash  root "+
		userHome+"/.config  as ") ||
		!strings.Contains(string(logged), "printf 'x' >> ") {
		t.Errorf("log: %q", logged)
	}
	if info, _ := os.Stat(log); info.Mode().Perm() != 0o600 {
		t.Errorf("the log is hers: mode %v", info.Mode().Perm())
	}
}

func TestLetsThrough(t *testing.T) {
	roots, log := files(t)
	args := []string{"--roots", roots, "--log", log}
	for _, in := range []string{
		`{"tool_name":"Bash","tool_input":{"command":"go test ./..."}}`,
		`{"tool_name":"Read","tool_input":{"file_path":"~/.config/x"}}`,
		`{"tool_name":"Bash","tool_input":{"command":"keel touched ` +
			`~/.config/game/config"}}`,
		`{"tool_name":"Write","tool_input":` +
			`{"file_path":"/tmp/note.md",` +
			`"content":"never edit ~/.config/game/config"}}`,
	} {
		code, out, errs := drive(t, args, in)
		if code != 0 || out != "" || errs != "" {
			t.Errorf("%s: want silence and 0, got %d %q %q",
				in, code, out, errs)
		}
	}
	if _, err := os.Stat(log); err == nil {
		t.Error("nothing to log")
	}
}

func TestMissingListRefuses(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none")
	in := `{"tool_name":"Bash","tool_input":{"command":"ls"}}`
	code, _, errs := drive(t, []string{"--roots", missing}, in)
	if code != 2 ||
		!strings.Contains(errs, "refusing every protected call") {
		t.Errorf("a missing roots file refuses: %d %q", code, errs)
	}
	t.Setenv("HOME", "")
	code, _, errs = drive(t, nil, in)
	if code != 2 || !strings.Contains(errs, "home directory unknown") {
		t.Errorf("an unknown home refuses: %d %q", code, errs)
	}
}

func TestOwnTroubleIsOne(t *testing.T) {
	roots, _ := files(t)
	code, _, errs := drive(t, []string{"--roots", roots}, "not json")
	if code != 1 || !strings.Contains(errs, "cannot read the call") {
		t.Errorf("bad stdin: %d %q", code, errs)
	}
	code, _, errs = drive(t, []string{"--what"}, `{}`)
	if code != 1 || !strings.Contains(errs, "unknown flag") {
		t.Errorf("an unknown flag prints usage: %d %q", code, errs)
	}
	code, _, errs = drive(t, []string{"--roots"}, `{}`)
	if code != 1 || !strings.Contains(errs, "--roots needs a value") {
		t.Errorf("a flag without its file: %d %q", code, errs)
	}
	code, _, errs = drive(t, []string{"--minutes", "0"}, `{}`)
	if code != 1 || !strings.Contains(errs, "1 to 60") {
		t.Errorf("minutes out of range: %d %q", code, errs)
	}
	code, _, errs = drive(t, []string{"sing"}, `{}`)
	if code != 1 || !strings.Contains(errs, `no verb "sing"`) {
		t.Errorf("an unknown verb: %d %q", code, errs)
	}
}

func TestShowAndAge(t *testing.T) {
	roots, _ := files(t)
	userHome, _ := os.UserHomeDir()
	code, out, _ := drive(t, []string{"--roots", roots, "--show"}, "")
	label := roots + "  (the roots file itself)"
	if code != 0 || !strings.Contains(out, label) ||
		!strings.Contains(out, userHome+"/.config\n    ~/.config\n") ||
		!strings.Contains(out, "allow keel touched") {
		t.Errorf("show: %d %q", code, out)
	}
	code, out, _ = drive(t, []string{"--age"}, "")
	if code != 0 || !strings.Contains(out, "by go rather than by game") {
		t.Errorf("age without game: %d %q", code, out)
	}
	build, built = "abc1234", "2026-10-11T16:00:00Z"
	defer func() { build, built = "dev", "" }()
	if _, out, _ := drive(t, []string{"--age"}, ""); !strings.HasPrefix(out,
		"fence abc1234, committed ") {
		t.Errorf("age: %q", out)
	}
}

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
	os.WriteFile(signers, []byte(line+"\n"), 0o644)
	return private, signers
}

// grantFlow is the setup for the grant tests: the base arguments, a write that
// a grant would allow, and the relevant paths.
type grantFlow struct {
	base        []string
	write       string
	target      string
	grants, log string
}

// with returns the base arguments plus more.
func (flow grantFlow) with(more ...string) []string {
	return append(append([]string{}, flow.base...), more...)
}

// setupGrantFlow creates a key, a roots file, a log and a grants directory.
func setupGrantFlow(t *testing.T) grantFlow {
	t.Helper()
	private, signers := testKey(t)
	roots, log := files(t)
	grants := filepath.Join(t.TempDir(), "grants")
	userHome, _ := os.UserHomeDir()
	target := userHome + "/.config/game/config"
	return grantFlow{
		base: []string{"--roots", roots, "--log", log, "--grants",
			grants, "--signers", signers, "--signer", private,
			"--session", "5e55104a"},
		write: `{"session_id":"5e55104a-0000-4000-8000-00000000000a",` +
			`"tool_name":"Bash","tool_input":{"command":"printf 'x' >> ` +
			target + `"}}`,
		target: target, grants: grants, log: log,
	}
}

// TestGrantFlow runs the full flow: the agent asks, the owner signs, one write
// passes, and the record shows it.
func TestGrantFlow(t *testing.T) {
	flow := setupGrantFlow(t)
	// not protected, so there is nothing to grant
	args := flow.with("grant", "/tmp/x", "why")
	if code, _, errs := drive(t, args, ""); code != 1 ||
		!strings.Contains(errs, "not fenced") {
		t.Errorf("unfenced: %d %q", code, errs)
	}
	// ask for a grant, signing with the test key instead of the agent
	args = flow.with("grant", "~/.config/game/config", "add", "the", "block")
	code, out, errs := drive(t, args, "")
	if code != 0 ||
		!strings.Contains(out, "granted: one write to "+flow.target) {
		t.Fatalf("grant: %d %q %q", code, out, errs)
	}
	open, _ := filepath.Glob(filepath.Join(flow.grants, "*.grant.sig"))
	if len(open) != 1 {
		t.Fatalf("one signed grant: %v", open)
	}
	// the write passes once, and the grant records it
	code, out, errs = drive(t, flow.base, flow.write)
	if code != 0 || out != "" || errs != "" {
		t.Fatalf("granted write: %d %q %q", code, out, errs)
	}
	used, _ := filepath.Glob(filepath.Join(flow.grants, "*.used"))
	if len(used) != 1 {
		t.Fatalf("the grant is spent: %v", used)
	}
	body, _ := os.ReadFile(used[0])
	if !strings.Contains(string(body),
		"used: Bash by session 5e55104a at") {
		t.Errorf("use written into the grant: %q", body)
	}
}

// TestGrantFlowAfterUse checks that after the one write the next is refused,
// that a grant does not cover another file, that the log records every step,
// and that grants lists both grants.
func TestGrantFlowAfterUse(t *testing.T) {
	flow := setupGrantFlow(t)
	drive(t, flow.with("grant", "~/.config/game/config", "add"), "")
	drive(t, flow.base, flow.write)
	if code, _, errs := drive(t, flow.base, flow.write); code != 2 ||
		!strings.Contains(errs, "refused Bash") {
		t.Errorf("second write: %d %q", code, errs)
	}
	other := strings.Replace(flow.write, "game/config", "game/other", 1)
	drive(t, flow.with("grant", "~/.config/game/config", "again"), "")
	if code, _, _ := drive(t, flow.base, other); code != 2 {
		t.Error("a grant for one file does not open another")
	}
	logged, _ := os.ReadFile(flow.log)
	for _, want := range []string{"asked  path " + flow.target,
		"granted  path " + flow.target, "allowed by grant ",
		"refused Bash"} {
		if !strings.Contains(string(logged), want) {
			t.Errorf("log lacks %q:\n%s", want, logged)
		}
	}
	code, out, _ := drive(t, flow.with("grants"), "")
	if code != 0 || !strings.Contains(out, "used: Bash by session") ||
		!strings.Contains(out, "open until") {
		t.Errorf("grants: %d %q", code, out)
	}
}

func TestGrantWithoutSigners(t *testing.T) {
	roots, log := files(t)
	args := []string{"--roots", roots, "--log", log, "--grants",
		t.TempDir(), "--signers", filepath.Join(t.TempDir(), "none"),
		"grant", "~/.config/x", "why"}
	if code, _, errs := drive(t, args, ""); code != 1 ||
		!strings.Contains(errs, "no allowed_signers") {
		t.Errorf("no signers: %d %q", code, errs)
	}
}

// TestForgedGrant checks that a signature from a key the owner does not use
// authorizes nothing.
func TestForgedGrant(t *testing.T) {
	_, signers := testKey(t)
	forger, _ := testKey(t)
	roots, log := files(t)
	grants := filepath.Join(t.TempDir(), "grants")
	userHome, _ := os.UserHomeDir()
	target := userHome + "/.config/game/config"
	args := []string{"--roots", roots, "--log", log, "--grants", grants,
		"--signers", signers, "--signer", forger, "grant",
		"~/.config/game/config", "why"}
	if code, _, _ := drive(t, args, ""); code != 0 {
		t.Fatal("signing with another key still produces a file")
	}
	write := `{"tool_name":"Bash","tool_input":{"command":"printf x >> ` +
		target + `"}}`
	args = []string{"--roots", roots, "--log", log, "--grants", grants,
		"--signers", signers}
	if code, _, _ := drive(t, args, write); code != 2 {
		t.Error("a grant signed by someone else does not verify")
	}
}
