package homes

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// withSigner points the global git config at a temporary file naming signer, or
// naming no one if signer is "".
func withSigner(test *testing.T, signer string) {
	test.Helper()
	file := filepath.Join(test.TempDir(), "gitconfig")
	text := ""
	if signer != "" {
		text = "[user]\n\tname = " + signer + "\n"
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		test.Fatal(err)
	}
	test.Setenv("GIT_CONFIG_GLOBAL", file)
}

// gitIn returns a git command's trimmed output in repo.
func gitIn(repo string, args ...string) string {
	out, _ := exec.Command("git", append([]string{"-C", repo},
		args...)...).Output()
	return strings.TrimSpace(string(out))
}

// TestCarvedIdentity checks that in a new home user.name is the signer, whose
// initials the hook uses, while author and committer are the agent. It also
// checks that the skel's __SIGNER__ is filled.
func TestCarvedIdentity(test *testing.T) {
	vorrh := tempVorrh(test)
	write(test, filepath.Join(vorrh.skel(), ".config", "git", "config"),
		"[user]\n\tname = __SIGNER__\n[author]\n\tname = __NAME__\n")
	agent, _, err := vorrh.AddSession("vera", "", doc, time.Now(), false)
	if err != nil {
		test.Fatal(err)
	}
	laid := filepath.Join(agent.home, ".config", "git", "config")
	if got := gitIn(agent.home, "config", "--local", "user.name"); got !=
		"test signer" {
		test.Errorf("user.name %q", got)
	}
	for _, ident := range []string{"GIT_AUTHOR_IDENT",
		"GIT_COMMITTER_IDENT"} {
		if got := gitIn(agent.home, "var", ident); !strings.HasPrefix(
			got, "vera <vera@the-vorrh> ") {
			test.Errorf("%s %q", ident, got)
		}
	}
	if got := gitIn(agent.home, "log", "-1", "--format=%an"); got !=
		"vera" {
		test.Errorf("first commit by %q", got)
	}
	if got := gitIn(".", "config", "--file", laid,
		"user.name"); got != "test signer" {
		test.Errorf("laid user.name %q", got)
	}
}

// TestImportBringsIdentity checks that an imported repository's own identity is
// replaced with the signer's and the agent's.
func TestImportBringsIdentity(test *testing.T) {
	vorrh := tempVorrh(test)
	old := test.TempDir()
	os.WriteFile(filepath.Join(old, "notes.md"), []byte("n"), 0o644)
	for _, step := range [][]string{{"init", "-q"},
		{"config", "user.name", "vera"}, {"add", "-A"},
		{"-c", "user.email=v@x", "-c", "commit.gpgsign=false", "commit",
			"-q", "-m", "history"}} {
		if err := Git(old, step...); err != nil {
			test.Fatal(err)
		}
	}
	agent, changes, _, err := vorrh.Import("vera", "", old, "", doc,
		time.Now(), false)
	if err != nil || gitIn(agent.home, "config", "--local",
		"user.name") != "test signer" || gitIn(agent.home, "config",
		"--local", "author.name") != "vera" ||
		!hasChange(changes, ".git/config user.name", "updated") {
		test.Errorf("%v %+v", err, changes)
	}
}

// TestImportWhoseRepositoryFails checks that the import fails if the repository
// cannot be set up. Here .git names a gitdir that does not exist.
func TestImportWhoseRepositoryFails(test *testing.T) {
	vorrh := tempVorrh(test)
	old := test.TempDir()
	write(test, filepath.Join(old, "notes.md"), "n")
	write(test, filepath.Join(old, ".git"), "gitdir: /nowhere/at/all\n")
	if _, _, _, err := vorrh.Import("vera", "", old, "", doc,
		time.Now(), false); err == nil {
		test.Error("imported, with no repository made")
	}
}

// TestNoSignerRefuses checks that without a signer AddSession, Import and
// Update all fail, and no home is created.
func TestNoSignerRefuses(test *testing.T) {
	vorrh := tempVorrh(test)
	agent, _, err := vorrh.AddSession("vera", "", doc, time.Now(), false)
	if err != nil {
		test.Fatal(err)
	}
	withSigner(test, "")
	if _, _, err := vorrh.AddSession("other", "", doc, time.Now(),
		false); !errors.Is(err, errNoSigner) ||
		!empty(vorrh.home("other", "")) {
		test.Errorf("carve: %v", err)
	}
	if _, _, _, err := vorrh.Import("third", "", test.TempDir(), "",
		doc, time.Now(), false); !errors.Is(err, errNoSigner) {
		test.Errorf("import: %v", err)
	}
	if _, err := vorrh.Update(agent, doc, false,
		false); !errors.Is(err, errNoSigner) {
		test.Errorf("update: %v", err)
	}
}
