package homes

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Lore (spelled "lorrh" in this package) is standing text an agent loads, in
// layers like the skel: the vorrh's, then a neighborhood's, then the agent's
// own. The first two are claude.local.md files at the vorrh's root and in the
// neighborhood's directory. The vorrh's belongs to the owner.
//
// Claude Code reads both, since they sit above every home, at each start and
// after each compaction. An agent's own lore is .claude/keel/lore.md in its
// home, included by its keel block.

// errLoreDiffers means different lore is already in place. It is only
// overwritten when replacing is requested.
var errLoreDiffers = errors.New("a different lorrh is in place")

// ErrLoreDiffers returns errLoreDiffers, for use with errors.Is.
func ErrLoreDiffers() error { return errLoreDiffers }

// Named returns the registered agent with the given name.
func (vorrh Vorrh) Named(name string) (Agent, bool) {
	return vorrh.find(name)
}

// LoreFile returns the path of the agent's own lore in its home.
func (agent Agent) LoreFile() string {
	return filepath.Join(agent.home, ".claude", "keel", "lore.md")
}

// hoodLore returns the path of a neighborhood's lore relative to the vorrh's
// root. The file is claude.local.md, lower case like the vorrh's.
func hoodLore(hood string) string {
	return filepath.Join("neighborhoods", hood, "claude.local.md")
}

// HoodLoreFile returns the path of a neighborhood's lore.
func (vorrh Vorrh) HoodLoreFile(hood string) string {
	return filepath.Join(vorrh.root, hoodLore(hood))
}

// placeLore writes text to file and reports what it did: written if there was
// no file, unchanged if the text matches, or updated if it differed and replace
// is set.
//
// Without replace, different text returns errLoreDiffers and nothing is
// written. A dry run only reports.
func placeLore(file string, text []byte, replace, dry bool) (string,
	error) {
	old, err := os.ReadFile(file)
	what := "updated"
	switch {
	case errors.Is(err, fs.ErrNotExist):
		what = "written"
	case err != nil:
		return "", err
	case bytes.Equal(old, text):
		return "unchanged", nil
	case !replace:
		return "", errLoreDiffers
	}
	if dry {
		return what, nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	return what, os.WriteFile(file, text, 0o644)
}

// SetLore writes an agent's own lore and adds it to the keel block in
// CLAUDE.local.md, leaving the text below the block unchanged. Change paths are
// relative to the home.
func (vorrh Vorrh) SetLore(agent Agent, text []byte, replace,
	dry bool) ([]Change, error) {
	what, err := placeLore(agent.LoreFile(), text, replace, dry)
	if err != nil {
		return nil, err
	}
	changes := []Change{{".claude/keel/lore.md", what}}
	if dry || what == "unchanged" {
		return changes, nil
	}
	local := filepath.Join(agent.home, "CLAUDE.local.md")
	before, _ := os.ReadFile(local)
	after, err := writeLocal(agent.home, agent.name, false)
	if err != nil {
		return changes, err
	}
	if after != string(before) {
		changes = append(changes, Change{"CLAUDE.local.md", "updated"})
	}
	return changes, nil
}

// SetHoodLore writes a neighborhood's lore into its directory. The change path
// is relative to the vorrh's root. The neighborhood must already exist.
func (vorrh Vorrh) SetHoodLore(hood string, text []byte, replace,
	dry bool) (Change, error) {
	if !nameRe.MatchString(hood) {
		return Change{}, fmt.Errorf("%q is not a neighborhood's name",
			hood)
	}
	if _, err := os.Stat(vorrh.Hood(hood)); err != nil {
		return Change{}, fmt.Errorf("no neighborhood %s at %s", hood,
			vorrh.Hood(hood))
	}
	what, err := placeLore(vorrh.HoodLoreFile(hood), text, replace, dry)
	return Change{hoodLore(hood), what}, err
}
