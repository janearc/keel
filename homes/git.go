package homes

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// initRepo makes the home a git repository authored by the agent, with
// everything created so far as the first commit. A repository that already has
// commits, as when an import brings its history, is left alone.
//
// A repository with no commits gets the same identity and first commit as a new
// one. Without that commit, the agent's first write would commit the whole home
// as its own work.
//
// Commit signing is turned off in the repository. A hook commits here, and a
// signing key would prompt the owner on every write.
func initRepo(agent Agent) error {
	if _, err := exec.LookPath("git"); err != nil {
		return fmt.Errorf("no git on the path: %v", err)
	}
	if _, err := os.Stat(filepath.Join(agent.home, ".git")); err == nil &&
		Git(agent.home, "rev-parse", "-q", "--verify", "HEAD") == nil {
		return nil
	}
	ignore := filepath.Join(agent.home, ".gitignore")
	if _, err := os.Stat(ignore); err != nil {
		err := os.WriteFile(ignore, []byte(".DS_Store\n"), 0o644)
		if err != nil {
			return err
		}
	}
	steps := [][]string{{"init", "-q"}}
	for _, pair := range identity(agent, signer()) {
		steps = append(steps, []string{"config", pair[0], pair[1]})
	}
	steps = append(steps, []string{"config", "commit.gpgsign", "false"},
		[]string{"add", "-A"},
		[]string{"commit", "-q", "-m", "carved by keel add-session",
			"-m", "every write here commits: keel commit --hook"})
	for _, step := range steps {
		if err := Git(agent.home, step...); err != nil {
			return err
		}
	}
	return nil
}

// errNoSigner means the global git config of whoever is creating, importing or
// updating an agent has no user.name.
var errNoSigner = errors.New("your global git config has no " +
	"user.name: every agent's commits are signed with your initials, " +
	"so keel must know your name")

// signer returns the name every agent's commits are signed off with: user.name
// from the global git config of whoever runs keel, which should be the owner.
//
// The commit-msg hook in the owner's template signs each commit with the
// initials from user.name and the session id, as <initials>/<session>. That
// identifies both the owner and the agent's session.
func signer() string {
	out, _ := exec.Command("git", "config", "--global", "--get",
		"user.name").Output()
	return strings.TrimSpace(string(out))
}

// needSigner returns errNoSigner if there is no signer.
func needSigner() error {
	if signer() == "" {
		return errNoSigner
	}
	return nil
}

// identity returns the git config for a home repository as key and value pairs.
// user.name is the signer, whose initials the hook uses, and the agent is
// author and committer, so each commit shows who wrote it.
//
// user.name is never the agent, or each agent would sign with its own initial.
func identity(agent Agent, signer string) [][2]string {
	return [][2]string{
		{"user.name", signer},
		{"user.email", agent.Email()},
		{"author.name", agent.name},
		{"author.email", agent.Email()},
		{"committer.name", agent.name},
		{"committer.email", agent.Email()},
	}
}

// Git runs a git command in repo. If it fails, the error includes git's output.
func Git(repo string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "),
			err, strings.TrimSpace(string(out)))
	}
	return nil
}
