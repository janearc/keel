package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// updateRig adds marigold, then changes the skel so an update has something to
// apply, and stages a file of the agent's own in the home.
func updateRig(t *testing.T, global string) *homesRig {
	t.Helper()
	rig := homesCarved(t)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte(global), 0o644)
	os.WriteFile(filepath.Join(rig.root, "config", "skel", ".claude",
		"settings.json"), []byte(`{"env": {"KEEL_ROOT": "__DATA__", `+
		`"X": "1"}}`+"\n"), 0o644)
	os.WriteFile(filepath.Join(rig.home, "hers.md"), []byte("h"), 0o644)
	exec.Command("git", "-C", rig.home, "add", "hers.md").Run()
	return rig
}

// update runs update-agent-homes and returns what it printed.
func update(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := updateHomes(&out, args); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// gitText returns a git command's output in a repository.
func gitText(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, _ := exec.Command("git", append([]string{"-C", repo},
		args...)...).Output()
	return strings.TrimSpace(string(out))
}

// TestUpdateCommitsAsOwner checks that with a name and email in the global git
// config, the update is committed under them. The commit holds only the files
// the update changed, not what the agent staged. A dry run commits nothing.
func TestUpdateCommitsAsOwner(t *testing.T) {
	rig := updateRig(t, "[user]\n\tname = owner\n\temail = o@x\n")
	before := gitText(t, rig.home, "rev-parse", "HEAD")
	update(t, "marigold", "--dry-run")
	if gitText(t, rig.home, "rev-parse", "HEAD") != before {
		t.Error("a dry run committed")
	}
	out := update(t, "marigold")
	if !strings.Contains(out, "committed as owner, unsigned: your "+
		"global git config names no signing key") {
		t.Errorf("said:\n%s", out)
	}
	who := gitText(t, rig.home, "log", "-1", "--format=%an <%ae>|%s")
	files := gitText(t, rig.home, "show", "--name-only", "--format=",
		"HEAD")
	if who != "owner <o@x>|keel update-agent-homes" ||
		files != ".claude/settings.json" {
		t.Errorf("commit %q with %q", who, files)
	}
	if staged := gitText(t, rig.home, "diff", "--cached",
		"--name-only"); staged != "hers.md" {
		t.Errorf("the agent's staged file: %q", staged)
	}
	if out := update(t, "marigold"); strings.Contains(out, "committed") {
		t.Errorf("nothing changed, and it committed:\n%s", out)
	}
}

// TestUpdateWithoutOwnerName checks that with no user.name in the global git
// config there is no one to commit as, so the update is refused.
func TestUpdateWithoutOwnerName(t *testing.T) {
	rig := updateRig(t, "")
	before := gitText(t, rig.home, "rev-parse", "HEAD")
	if out := update(t, "marigold"); !strings.Contains(out,
		"marigold: your global git config has no user.name") {
		t.Errorf("said:\n%s", out)
	}
	if gitText(t, rig.home, "rev-parse", "HEAD") != before {
		t.Error("committed without her name")
	}
}

// TestUpdateSigned checks that with a signing key in the global git config,
// the commit is signed.
func TestUpdateSigned(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	key := filepath.Join(t.TempDir(), "k")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519",
		"-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Skipf("ssh-keygen: %v %s", err, out)
	}
	rig := updateRig(t, "[user]\n\tname = owner\n\temail = o@x\n"+
		"\tsigningkey = "+key+"\n[gpg]\n\tformat = ssh\n")
	if out := update(t, "marigold"); !strings.Contains(out,
		"committed as owner, signed") {
		t.Errorf("said:\n%s", out)
	}
	raw := gitText(t, rig.home, "cat-file", "commit", "HEAD")
	if !strings.Contains(raw, "gpgsig -----BEGIN SSH SIGNATURE") {
		t.Errorf("not signed:\n%s", raw)
	}
	// A home with its own signing key is still signed with the owner's. The
	// home's key here is not a real file, so only the owner's can sign.
	exec.Command("git", "-C", rig.home, "config", "user.signingkey",
		filepath.Join(t.TempDir(), "agent-key")).Run()
	os.WriteFile(filepath.Join(rig.root, "config", "skel", ".claude",
		"settings.json"), []byte(`{"env": {"KEEL_ROOT": "__DATA__", `+
		`"X": "2"}}`+"\n"), 0o644)
	if out := update(t, "marigold"); !strings.Contains(out,
		"committed as owner, signed") {
		t.Errorf("with the home's own key:\n%s", out)
	}
}

// TestUpdateCommitFails checks that a failed commit is reported and the
// change is left for the owner.
func TestUpdateCommitFails(t *testing.T) {
	rig := updateRig(t, "[user]\n\tname = owner\n\temail = o@x\n")
	hook := filepath.Join(rig.home, ".git", "hooks", "pre-commit")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	if out := update(t, "marigold"); !strings.Contains(out,
		"not committed: git ") {
		t.Errorf("said:\n%s", out)
	}
}

// TestUpdateWithoutOwnerAddress checks that a name with no email address is not
// enough to commit.
func TestUpdateWithoutOwnerAddress(t *testing.T) {
	updateRig(t, "[user]\n\tname = owner\n")
	if out := update(t, "marigold"); !strings.Contains(out,
		"not committed: your global git config has no user.name") {
		t.Errorf("said:\n%s", out)
	}
}

// TestUpdateLeavesAConflict checks that a file the agent edited, kept by the
// update as a conflict, is never committed under the owner's name.
func TestUpdateLeavesAConflict(t *testing.T) {
	rig := updateRig(t, "[user]\n\tname = owner\n\temail = o@x\n")
	settings := filepath.Join(rig.home, ".claude", "settings.json")
	os.WriteFile(settings, []byte(`{"mine": true}`+"\n"), 0o644)
	out := update(t, "marigold")
	if !strings.Contains(out, "conflict") || gitText(t, rig.home,
		"log", "-1", "--format=%an") == "owner" {
		t.Errorf("said:\n%s", out)
	}
	modified := gitText(t, rig.home, "diff", "--name-only")
	if modified != ".claude/settings.json" {
		t.Error("the agent's edit was committed")
	}
}
