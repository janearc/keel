package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/janearc/keel/homes"
	"github.com/janearc/keel/windows"
)

// This file holds the commands the owner runs to manage agent homes, such as
// add-session, update-agent-homes, import-agent and create-neighborhood.
//
// keel finds the vorrh from KEEL_VORRH, then a path set at build time, then
// the vorrh whose bin/ contains this binary. It never searches from the home
// directory, because a test could then find a real vorrh.

// vorrh is the vorrh's root if set at build time with -X main.vorrh. game does
// not set it today, so it is empty.
var vorrh = ""

// vorrhRoot returns the vorrh's root, or "" if there is none.
func vorrhRoot() string {
	exe, _ := os.Executable()
	return vorrhFrom(exe)
}

// vorrhFrom is vorrhRoot for a keel binary at exe. It tries KEEL_VORRH, the
// path set at build time, and then the vorrh whose bin/ contains exe or a
// symlink target along the way.
func vorrhFrom(exe string) string {
	if root := os.Getenv("KEEL_VORRH"); root != "" {
		return root
	}
	if vorrh != "" {
		return vorrh
	}
	return homes.Beside(exe)
}

// noVorrh and noAgent are the zero values returned along with a false result or
// an error.
var (
	noVorrh homes.Vorrh
	noAgent homes.Agent
)

// needVorrh opens the vorrh, or returns an error saying how to name one.
func needVorrh() (homes.Vorrh, error) {
	root := vorrhRoot()
	if root == "" {
		return noVorrh, fmt.Errorf("no vorrh: set KEEL_VORRH, " +
			"or run the keel in the vorrh's bin, or a link to it")
	}
	return homes.Open(root)
}

// callerAgent returns the registered agent whose home contains the working
// directory. This is how keel knows who is calling it.
func callerAgent() (homes.Agent, bool) {
	theVorrh, err := needVorrh()
	if err != nil {
		return noAgent, false
	}
	cwd, err := os.Getwd()
	if err != nil {
		return noAgent, false
	}
	return theVorrh.ByDir(cwd)
}

// keelDoc returns the file keel writes to each home's .claude/keel, which the
// keel block of CLAUDE.local.md includes. It tells the agent how to keep its
// record. The placeholders are filled in for each agent.
func keelDoc(agent homes.Agent) string {
	return `# keel, for __NAME__

your home is __HOME__. your record is __DATA__: keel/ (your session
id, the handoffs), themes/, ledger/, handshakes/, asks/, windows/,
summaries/, days/ and wake/ (the hello file is __OWNER__'s; the handoff is
yours, by hand). keel finds your record from where you are; nothing to
set.

what to do, and when:

- after a compaction, keel wake has already printed HELLO, your handoff
  by hand, the interventions on you from the ledger, and the live
  themes. read __DATA__/keel/handoffs/now.md whole before answering.
- as threads move, keep the themes: keel themes touch NAME, keel themes
  open NAME. the themes are the record of what is open; the summarizer
  drops it.
- before a seam you plan (a /clear, a manual compaction): write
  __DATA__/wake/HANDOFF.md by hand, first line your session id, then
  the sections now, parked, her words, pointers; then run keel check.
  silence is go; a NO-GO line says what is missing.
- when something feels off about the record: keel seams. a seam the
  ledger covers says so. one it does not prints "ask __OWNER__. not
  remembering is never evidence of anything but not remembering."
  that line is the whole answer; do not build a story about it.
- "did you touch my file": keel touched PATH, and answer from the
  record. never from memory.
- a tool call refused by the fence names the root. a write __OWNER__ must
  approve is one command: fence grant PATH REASON. it asks __OWNER__
  to sign; one write, ten minutes.
- keel help-claude says the rest; keel status says where you stand.

the rule under all of it: the record is read, not remembered.
`
}

// carving holds the arguments of the commands that manage homes.
type carving struct {
	name, hood, from, data, memory, lore string
	dry, force, replace                  bool
}

// printChanges briefly reports what an install changed, or what it would
// change on a dry run.
func printChanges(out io.Writer, changes []homes.Change, dry bool) {
	would, kept := "", "kept"
	if dry {
		would, kept = "would be ", "would keep"
	}
	counts := map[string]int{}
	for _, change := range changes {
		switch {
		case strings.HasPrefix(change.What(), "conflict"):
			fmt.Fprintf(out, "    conflict  %s  (%s the home's "+
				"own)\n", change.Path(), kept)
		default:
			counts[change.What()]++
		}
	}
	for _, what := range []string{"written", "updated", "unchanged"} {
		if counts[what] > 0 {
			fmt.Fprintf(out, "    %d %s%s\n", counts[what], would,
				what)
		}
	}
}

// carveHome implements add-session, which creates a new home.
func carveHome(out io.Writer, carve carving, now time.Time) error {
	theVorrh, err := needVorrh()
	if err != nil {
		return err
	}
	if carve.name == "" {
		return fmt.Errorf("keel add-session NAME [--neighborhood N] " +
			"[--lore FILE] [--dry-run]")
	}
	text, err := readLore(carve.lore)
	if err != nil {
		return err
	}
	agent, changes, err := theVorrh.AddSession(carve.name, carve.hood,
		keelDoc, now, carve.dry)
	if errors.Is(err, homes.ErrNotEmpty()) {
		return fmt.Errorf("%s has something in it. an agent that "+
			"already exists is an import: keel import-agent %s "+
			"--from DIR", agent.Home(), carve.name)
	}
	if err != nil {
		return err
	}
	verb := "carved"
	if carve.dry {
		verb = "would carve"
	}
	fmt.Fprintf(out, "%s %s\n  home    %s\n", verb, agent.Name(),
		agent.Home())
	printChanges(out, changes, carve.dry)
	fmt.Fprintf(out, "  record  %s\n", agent.Data())
	if err := carvedLore(out, theVorrh, agent, carve, text); err != nil {
		return err
	}
	hello := filepath.Join(agent.Data(), "wake", "HELLO.md")
	fmt.Fprintf(out, "  next: write %s (the owner's words), "+
		"then start a session in %s.\n", hello, agent.Home())
	return nil
}

// updateAll reapplies the skel to every registered home, or to one.
func updateAll(out io.Writer, carve carving) error {
	theVorrh, err := needVorrh()
	if err != nil {
		return err
	}
	agents, err := theVorrh.Agents()
	if err != nil {
		return err
	}
	if len(agents) == 0 {
		fmt.Fprintln(out, "no agents registered")
		return nil
	}
	for _, agent := range agents {
		if carve.name != "" && agent.Name() != carve.name {
			continue
		}
		changes, err := theVorrh.Update(agent, keelDoc, carve.force,
			carve.dry)
		if err != nil {
			fmt.Fprintf(out, "%s: %v\n", agent.Name(), err)
			continue
		}
		fmt.Fprintf(out, "%s  (%s)\n", agent.Name(), agent.Home())
		printChanges(out, changes, carve.dry)
		if !carve.dry {
			commitUpdate(out, agent, changes)
		}
	}
	return nil
}

// importHome implements import-agent, which brings an existing agent into the
// vorrh.
func importHome(out io.Writer, carve carving, now time.Time) error {
	theVorrh, err := needVorrh()
	if err != nil {
		return err
	}
	if carve.name == "" || carve.from == "" {
		return fmt.Errorf("keel import-agent NAME --from DIR " +
			"[--data DIR] [--neighborhood N] [--memory DIR] " +
			"[--lore FILE] [--dry-run]")
	}
	memory, err := memorySource(carve.memory, carve.from)
	if err != nil {
		return err
	}
	text, err := readLore(carve.lore)
	if err != nil {
		return err
	}
	agent, changes, conflicts, err := theVorrh.Import(carve.name,
		carve.hood, carve.from, carve.data, keelDoc, now, carve.dry)
	if errors.Is(err, homes.ErrNotEmpty()) {
		return fmt.Errorf("%s or %s has something in it already",
			agent.Home(), agent.Data())
	}
	if err != nil {
		return err
	}
	verb := "imported"
	if carve.dry {
		verb = "would import"
	}
	fmt.Fprintf(out, "%s %s from %s\n  home    %s\n", verb, agent.Name(),
		carve.from, agent.Home())
	printChanges(out, changes, carve.dry)
	printConflicts(out, conflicts)
	fmt.Fprintf(out, "  record  %s\n", agent.Data())
	if carve.data != "" {
		if err := tallyRecord(out, carve.data); err != nil {
			return err
		}
	}
	if err := bringMemory(out, theVorrh, agent, memory,
		carve.dry); err != nil {
		return err
	}
	if err := carvedLore(out, theVorrh, agent, carve, text); err != nil {
		return err
	}
	if !carve.dry {
		report := filepath.Join(agent.Data(), "keel", "import.md")
		fmt.Fprintf(out, "  the report is %s. nothing at %s was "+
			"changed.\n", report, carve.from)
	}
	return nil
}

// tallyRecord summarizes a record before it is copied, one line per top-level
// entry. A folder is shown with its file count. The windows folder also shows
// the first and last window numbers, so a record with more than 99 windows can
// be checked in full.
func tallyRecord(out io.Writer, data string) error {
	entries, err := os.ReadDir(data)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "  from    %s\n", data)
	for _, entry := range entries {
		path := filepath.Join(data, entry.Name())
		if !entry.IsDir() {
			fmt.Fprintf(out, "    %s\n", entry.Name())
			continue
		}
		files, err := countFiles(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "    %-9s %d files%s\n", entry.Name(), files,
			windowSpan(entry.Name(), path))
	}
	return nil
}

// countFiles counts the files under dir at any depth.
func countFiles(dir string) (int, error) {
	files := 0
	err := filepath.WalkDir(dir, func(_ string, entry fs.DirEntry,
		err error) error {
		if err == nil && !entry.IsDir() {
			files++
		}
		return err
	})
	return files, err
}

// windowSpan describes the windows folder of a record: how many windows it
// holds and the first and last numbers. It returns "" for any other folder.
func windowSpan(name, dir string) string {
	if name != "windows" {
		return ""
	}
	found := windows.Files(dir, "-window.md")
	if len(found) == 0 {
		return ", no windows"
	}
	return fmt.Sprintf(", %d windows, %s to %s", len(found),
		found[0].Name, found[len(found)-1].Name)
}

// printConflicts lists the settings that the imported home and the skel set to
// different values.
func printConflicts(out io.Writer, conflicts []homes.Conflict) {
	if len(conflicts) == 0 {
		return
	}
	fmt.Fprintf(out, "  settings both sides set, differently:\n")
	for _, k := range conflicts {
		fmt.Fprintf(out, "    %s %s\n      theirs %s\n"+
			"      skel   %s\n", k.File(), k.Key(), k.Theirs(),
			k.Skel())
	}
}

// makeNeighborhood implements create-neighborhood.
func makeNeighborhood(out io.Writer, carve carving) error {
	theVorrh, err := needVorrh()
	if err != nil {
		return err
	}
	if carve.name == "" {
		return fmt.Errorf("keel create-neighborhood NAME")
	}
	if err := theVorrh.CreateNeighborhood(carve.name); err != nil {
		return err
	}
	said := "made"
	if carve.dry {
		said = "would make"
	}
	fmt.Fprintf(out, "%s %s: config/skel is its overlay; keel "+
		"add-session NAME --neighborhood %s puts an agent in it\n",
		said, theVorrh.Hood(carve.name), carve.name)
	return nil
}

// unmakeNeighborhood implements `keel remove-neighborhood NAME`, for removing
// a mistyped neighborhood. It refuses if the neighborhood holds anything, and
// says what it holds.
func unmakeNeighborhood(out io.Writer, carve carving) error {
	theVorrh, vorrhErr := needVorrh()
	if vorrhErr != nil {
		return vorrhErr
	}
	if carve.name == "" {
		return fmt.Errorf("keel remove-neighborhood NAME [--dry-run]")
	}
	err := theVorrh.RemoveNeighborhood(carve.name, carve.dry)
	if err != nil {
		return err
	}
	said := "removed"
	if carve.dry {
		said = "would remove"
	}
	fmt.Fprintf(out, "%s %s\n", said, theVorrh.Hood(carve.name))
	return nil
}

// commitUpdate commits the files an update changed in a home as the person who
// ran it, so the agent's next call does not commit them as its own. It uses
// the name and email from that person's global git config, and signs if the
// config names a signing key.
//
// An update is the work of whoever ran it, not of the agent.
func commitUpdate(out io.Writer, agent homes.Agent, changes []homes.Change) {
	commitAs(out, agent.Home(), updatedPaths(agent.Home(), changes),
		"keel update-agent-homes",
		"laid over the home by keel update-agent-homes, run by ")
}

// commitAs commits only the given paths in repo, as the person running keel.
// It follows the same identity and signing rules as commitUpdate. The commit
// body is ran followed by that person's name. With no paths, it does nothing.
func commitAs(out io.Writer, repo string, paths []string, subject,
	ran string) {
	if len(paths) == 0 {
		return
	}
	name, email := globalGit("user.name"), globalGit("user.email")
	if name == "" || email == "" {
		fmt.Fprintln(out, "    not committed: your global git config "+
			"has no user.name and user.email; the change is yours "+
			"to commit")
		return
	}
	if err := homes.Git(repo, append([]string{"add", "--"},
		paths...)...); err != nil {
		fmt.Fprintf(out, "    not committed: %v\n", err)
		return
	}
	// Set the author and committer too. A home names its agent in author.*
	// and committer.*, which take precedence over user.*.
	var args []string
	for _, key := range []string{"user", "author", "committer"} {
		args = append(args, "-c", key+".name="+name,
			"-c", key+".email="+email)
	}
	args = append(args, "commit", "-q", "-m", subject, "-m", ran+name)
	// Pass the key explicitly. A home's config overrides the global one,
	// and its key would sign as the agent under the runner's name.
	key := globalGit("user.signingkey")
	signed := key != ""
	if signed {
		args = append([]string{"-c", "user.signingkey=" + key}, args...)
		args = append(args, "-S")
	}
	args = append(append(args, "--"), paths...)
	if err := homes.Git(repo, args...); err != nil {
		fmt.Fprintf(out, "    not committed: %v\n", err)
		return
	}
	how := "unsigned: your global git config names no signing key"
	if signed {
		how = "signed"
	}
	fmt.Fprintf(out, "    committed as %s, %s\n", name, how)
}

// updatedPaths returns the files an update changed that git also reports as
// changed. Those are the files written or updated from the skel, plus
// .gitignore and local instructions. Files the home edited, which the update
// kept, belong to the agent and are excluded.
func updatedPaths(home string, changes []homes.Change) []string {
	candidates := []string{".gitignore", "CLAUDE.local.md"}
	for _, change := range changes {
		if change.What() == "updated" || change.What() == "written" {
			candidates = append(candidates, change.Path())
		}
	}
	// A repository config setting, reported as .git/config KEY, is not a
	// file git status knows about, so it drops out here too.
	var paths []string
	for _, path := range candidates {
		status, _ := exec.Command("git", "-C", home, "status",
			"--porcelain", "--", path).Output()
		if strings.TrimSpace(string(status)) != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

// globalGit returns a setting from the global git config of whoever runs keel,
// or "".
func globalGit(key string) string {
	out, _ := exec.Command("git", "config", "--global", "--get",
		key).Output()
	return strings.TrimSpace(string(out))
}
