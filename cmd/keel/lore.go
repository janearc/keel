package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/janearc/keel/homes"
)

// keel lore installs an agent's lore (its "lorrh"), which is standing text that
// every session of the agent reads. It has three layers: the vorrh's, a
// neighborhood's and the agent's own. The owner edits the vorrh's by hand, and
// keel does not write it.
//
// keel writes the neighborhood and agent layers and commits them as the person
// who ran the command, so nobody has to do that by hand.

// errLoreUsage describes how to call keel lore.
var errLoreUsage = errors.New("keel lore NAME FILE [--replace] " +
	"[--dry-run], or keel lore --neighborhood HOOD FILE [--replace] " +
	"[--dry-run]")

// layLore implements keel lore. It installs an agent's lore in its home, or a
// neighborhood's lore in the neighborhood's directory. If different text is
// already there, it refuses and shows the diff unless --replace is set.
func layLore(out io.Writer, carve carving, words []string) error {
	theVorrh, err := needVorrh()
	if err != nil {
		return err
	}
	var file string
	switch {
	case carve.hood == "" && len(words) == 2:
		carve.name, file = words[0], words[1]
	case carve.hood != "" && len(words) == 1:
		file = words[0]
	default:
		return errLoreUsage
	}
	text, err := readLore(file)
	if err != nil {
		return err
	}
	carve.lore = file
	if carve.hood != "" {
		return hoodLore(out, theVorrh, carve, text)
	}
	agent, ok := theVorrh.Named(carve.name)
	if !ok {
		return fmt.Errorf("no agent %s is registered in %s",
			carve.name, theVorrh.Root())
	}
	return agentLore(out, theVorrh, agent, carve, text)
}

// carvedLore installs the lore given with --lore to add-session or
// import-agent. It does nothing if none was given.
func carvedLore(out io.Writer, theVorrh homes.Vorrh, agent homes.Agent,
	carve carving, text []byte) error {
	if text == nil {
		return nil
	}
	return agentLore(out, theVorrh, agent, carve, text)
}

// readLore reads a lore file. It returns nil if no file is named.
func readLore(file string) ([]byte, error) {
	if file == "" {
		return nil, nil
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("the lorrh to lay: %v", err)
	}
	return text, nil
}

// agentLore installs an agent's own lore and commits it in its home.
func agentLore(out io.Writer, theVorrh homes.Vorrh, agent homes.Agent,
	carve carving, text []byte) error {
	changes, err := theVorrh.SetLore(agent, text, carve.replace,
		carve.dry)
	if errors.Is(err, homes.ErrLoreDiffers()) {
		return differs(out, agent.LoreFile(), carve.lore)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s's lorrh  (%s)\n", agent.Name(), agent.LoreFile())
	printChanges(out, changes, carve.dry)
	if carve.dry {
		return nil
	}
	var paths []string
	for _, change := range changes {
		if change.What() != "unchanged" {
			paths = append(paths, change.Path())
		}
	}
	commitAs(out, agent.Home(), paths, "lore: from "+sourceOf(carve.lore),
		"laid by keel lore, run by ")
	return nil
}

// hoodLore installs a neighborhood's lore and commits that one file in the
// vorrh.
func hoodLore(out io.Writer, theVorrh homes.Vorrh, carve carving,
	text []byte) error {
	change, err := theVorrh.SetHoodLore(carve.hood, text, carve.replace,
		carve.dry)
	file := theVorrh.HoodLoreFile(carve.hood)
	if errors.Is(err, homes.ErrLoreDiffers()) {
		return differs(out, file, carve.lore)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s's lorrh  (%s)\n", carve.hood, file)
	printChanges(out, []homes.Change{change}, carve.dry)
	if carve.dry || change.What() == "unchanged" {
		return nil
	}
	commitAs(out, theVorrh.Root(), []string{change.Path()}, "lore: "+
		carve.hood+"'s, from "+sourceOf(carve.lore),
		"laid by keel lore, run by ")
	return nil
}

// differs prints the diff between the installed lore and the new one, and
// returns the error that refuses the change.
func differs(out io.Writer, current, offered string) error {
	diff, _ := exec.Command("git", "diff", "--no-index", "--no-color",
		"--", current, offered).Output()
	out.Write(diff)
	return fmt.Errorf("a different lorrh is in place at %s; the diff "+
		"is above, and --replace lays %s over it", current, offered)
}

// sourceOf describes where lore came from, for a commit message: the path, plus
// the last commit of the file if it is in a repository, noting any changes
// since.
func sourceOf(file string) string {
	abs, err := filepath.Abs(file)
	if err != nil {
		abs = file
	}
	dir, base := filepath.Dir(abs), filepath.Base(abs)
	at, _ := exec.Command("git", "-C", dir, "log", "-1", "--format=%h",
		"--", base).Output()
	if strings.TrimSpace(string(at)) == "" {
		return abs
	}
	named := abs + " at " + strings.TrimSpace(string(at))
	status, _ := exec.Command("git", "-C", dir, "status", "--porcelain",
		"--", base).Output()
	if strings.TrimSpace(string(status)) != "" {
		named += ", changed since"
	}
	return named
}
