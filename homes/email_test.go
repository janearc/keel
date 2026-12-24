package homes

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestEmail checks that an agent's git address includes its neighborhood, if it
// has one.
func TestEmail(t *testing.T) {
	inHood := Agent{name: "marigold", hood: "ambergris"}
	if got := inHood.Email(); got != "marigold@ambergris.the-vorrh" {
		t.Errorf("in a neighborhood: %q", got)
	}
	alone := Agent{name: "vera"}
	if got := alone.Email(); got != "vera@the-vorrh" {
		t.Errorf("in none: %q", got)
	}
}

// TestCarvedEmail checks that a new home's repository and the skel's __EMAIL__
// both get the address with the neighborhood.
func TestCarvedEmail(t *testing.T) {
	vorrh := tempVorrh(t)
	if err := vorrh.CreateNeighborhood("ambergris"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(vorrh.skel(), ".config", "git", "config"),
		"[user]\n\temail = __EMAIL__\n")
	agent, _, err := vorrh.AddSession("marigold", "ambergris", doc,
		time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := exec.Command("git", "-C", agent.home, "config",
		"user.email").Output()
	laid, _ := exec.Command("git", "config", "--file",
		filepath.Join(agent.home, ".config", "git", "config"),
		"user.email").Output()
	want := "marigold@ambergris.the-vorrh"
	if strings.TrimSpace(string(repo)) != want ||
		strings.TrimSpace(string(laid)) != want {
		t.Errorf("repository %q, skel %q", repo, laid)
	}
}

// TestUpdateRepoIdentity checks that Update corrects the address in an existing
// home's repository and reports it, and that a dry run or a second run changes
// nothing.
func TestUpdateRepoIdentity(t *testing.T) {
	vorrh := tempVorrh(t)
	vorrh.CreateNeighborhood("ambergris")
	agent, _, err := vorrh.AddSession("marigold", "ambergris", doc,
		time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	Git(agent.home, "config", "user.email", "marigold@the-vorrh")
	email := func() string {
		raw, _ := exec.Command("git", "-C", agent.home, "config",
			"--local", "user.email").Output()
		return strings.TrimSpace(string(raw))
	}
	changes, err := vorrh.Update(agent, doc, false, true)
	if err != nil || email() != "marigold@the-vorrh" ||
		!hasChange(changes, ".git/config user.email", "updated") {
		t.Errorf("dry: %v %q %+v", err, email(), changes)
	}
	changes, err = vorrh.Update(agent, doc, false, false)
	if err != nil || email() != "marigold@ambergris.the-vorrh" ||
		!hasChange(changes, ".git/config user.email", "updated") {
		t.Errorf("update: %v %q %+v", err, email(), changes)
	}
	changes, _ = vorrh.Update(agent, doc, false, false)
	if hasChange(changes, ".git/config user.email", "updated") {
		t.Errorf("already right: %+v", changes)
	}
}

// hasChange reports whether changes includes path with what.
func hasChange(changes []Change, path, what string) bool {
	for _, change := range changes {
		if change.path == path && change.what == what {
			return true
		}
	}
	return false
}

// TestRepoIdentityEdges covers a home with no repository, one with no address
// set and one whose config cannot be written. It uses its own signer, not that
// of whoever runs the tests.
func TestRepoIdentityEdges(t *testing.T) {
	withSigner(t, "test signer")
	bare := Agent{name: "vera", home: t.TempDir()}
	if got := repoIdentity(bare, false); got != nil {
		t.Errorf("no repository: %+v", got)
	}
	home := t.TempDir()
	exec.Command("git", "-C", home, "init", "-q").Run()
	unset := Agent{name: "vera", home: home}
	got := repoIdentity(unset, false)
	if !hasChange(got, ".git/config user.email", "updated") ||
		!hasChange(got, ".git/config user.name", "updated") {
		t.Errorf("unset: %+v", got)
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes anything")
	}
	locked := t.TempDir()
	exec.Command("git", "-C", locked, "init", "-q").Run()
	os.Chmod(filepath.Join(locked, ".git"), 0o555)
	defer os.Chmod(filepath.Join(locked, ".git"), 0o755)
	got = repoIdentity(Agent{name: "vera", home: locked}, false)
	if len(got) != 6 || !strings.HasPrefix(got[0].what, "conflict: ") {
		t.Errorf("unwritable: %+v", got)
	}
}

// TestImportEmptyRepository checks that an imported repository with no commits
// gets the agent's identity and a first commit. One with history is not given
// another commit.
func TestImportEmptyRepository(t *testing.T) {
	vorrh := tempVorrh(t)
	vorrh.CreateNeighborhood("ambergris")
	empty := t.TempDir()
	exec.Command("git", "-C", empty, "init", "-q").Run()
	write(t, filepath.Join(empty, "memory", "kept.md"), "kept\n")
	agent, _, _, err := vorrh.Import("pip", "ambergris", empty, "", doc,
		time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	email, _ := exec.Command("git", "-C", agent.home, "config",
		"--local", "user.email").Output()
	tracked, _ := exec.Command("git", "-C", agent.home, "ls-files",
		"memory/kept.md").Output()
	if strings.TrimSpace(string(email)) != "pip@ambergris.the-vorrh" ||
		strings.TrimSpace(string(tracked)) != "memory/kept.md" {
		t.Errorf("email %q, tracked %q", email, tracked)
	}
	old := t.TempDir()
	exec.Command("git", "-C", old, "init", "-q").Run()
	write(t, filepath.Join(old, "a.md"), "a\n")
	exec.Command("git", "-C", old, "add", "-A").Run()
	exec.Command("git", "-C", old, "-c", "user.name=x", "-c",
		"user.email=x@x", "commit", "-q", "-m", "history").Run()
	kept, _, _, err := vorrh.Import("vera", "ambergris", old, "", doc,
		time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	count, _ := exec.Command("git", "-C", kept.home, "rev-list",
		"--count", "HEAD").Output()
	if strings.TrimSpace(string(count)) != "1" {
		t.Errorf("history rewritten: %q commits", count)
	}
}

// TestScratchIgnored checks that git ignores a new home's scratch directory, so
// its files are in no commit.
func TestScratchIgnored(t *testing.T) {
	vorrh := tempVorrh(t)
	agent, _, err := vorrh.AddSession("vera", "", doc, time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(agent.home, ".gitignore"))
	info, _ := os.Stat(filepath.Join(agent.home, ".gitignore"))
	if string(raw) != ".DS_Store\n/scratch/\n" ||
		info.Mode().Perm() != 0o644 {
		t.Errorf(".gitignore: %q %v", raw, info.Mode())
	}
	write(t, filepath.Join(agent.home, "scratch", "notes.md"), "x\n")
	ignored := exec.Command("git", "-C", agent.home, "check-ignore", "-q",
		"scratch/notes.md")
	if ignored.Run() != nil {
		t.Error("scratch/notes.md is not ignored")
	}
}

// TestScratchKeepsTheirs checks that an imported .gitignore keeps its lines and
// gains the scratch line only once, adding a missing final newline first.
func TestScratchKeepsTheirs(t *testing.T) {
	vorrh := tempVorrh(t)
	from := t.TempDir()
	write(t, filepath.Join(from, ".gitignore"), "mine")
	agent, _, _, err := vorrh.Import("vera", "", from, "", doc,
		time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	vorrh.Update(agent, doc, false, false)
	raw, _ := os.ReadFile(filepath.Join(agent.home, ".gitignore"))
	if string(raw) != "mine\n/scratch/\n" {
		t.Errorf(".gitignore: %q", raw)
	}
	info, err := os.Stat(filepath.Join(agent.home, "scratch"))
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o755 {
		t.Errorf("scratch: %v %v", info, err)
	}
	vorrh.Update(agent, doc, false, true)
	if raw, _ := os.ReadFile(filepath.Join(agent.home, ".gitignore")); string(raw) != "mine\n/scratch/\n" {
		t.Errorf("a dry run changed it: %q", raw)
	}
}

// TestScratchErrors checks that an unreadable .gitignore, or a file where
// scratch/ should be, is an error.
func TestScratchErrors(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, "scratch"), "a file")
	if makeScratch(home) == nil {
		t.Error("scratch is a file")
	}
	other := t.TempDir()
	os.Mkdir(filepath.Join(other, ".gitignore"), 0o755)
	if makeScratch(other) == nil {
		t.Error(".gitignore is a directory")
	}
	if os.Geteuid() != 0 {
		locked := t.TempDir()
		ignore := filepath.Join(locked, ".gitignore")
		write(t, ignore, "mine\n")
		os.Chmod(ignore, 0o200)
		err := makeScratch(locked)
		os.Chmod(ignore, 0o644)
		raw, _ := os.ReadFile(ignore)
		if err == nil || string(raw) != "mine\n" {
			t.Errorf("unreadable: %v %q", err, raw)
		}
	}
	vorrh := tempVorrh(t)
	agent, _, _ := vorrh.AddSession("vera", "", doc, time.Now(), false)
	os.RemoveAll(filepath.Join(agent.home, "scratch"))
	write(t, filepath.Join(agent.home, "scratch"), "a file")
	if _, err := vorrh.Update(agent, doc, false, false); err == nil {
		t.Error("update with scratch a file")
	}
}
