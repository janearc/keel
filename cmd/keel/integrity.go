package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/janearc/keel/homes"
	"github.com/janearc/keel/selectors"
	"github.com/janearc/keel/windows"
)

// finding is one line of an integrity report: a level and what was found. The
// levels are ok, fix (the agent will not start correctly until it is fixed)
// and look (worth the owner's attention, but not blocking).
type finding struct {
	level string
	text  string
}

// integrity reports whether each agent in the vorrh, or just the named one, is
// ready to start. It answers the owner's question before starting an agent,
// without reading the record by hand. It changes nothing.
func integrity(out io.Writer, args []string) error {
	theVorrh, err := needVorrh()
	if err != nil {
		return err
	}
	agents, err := theVorrh.Agents()
	if err != nil {
		return err
	}
	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	fixes, seen := 0, false
	for _, agent := range agents {
		if name == "" || agent.Name() == name {
			seen = true
			fixes += integrityReport(out, theVorrh, agent)
		}
	}
	switch {
	case !seen && name != "":
		return fmt.Errorf("no agent %s in the vorrh", name)
	case !seen:
		fmt.Fprintln(out, "no agents registered")
	case fixes > 0:
		return fmt.Errorf("%d to fix", fixes)
	}
	return nil
}

// integrityReport prints one agent's findings and verdict, and returns the
// number that need fixing.
func integrityReport(out io.Writer, theVorrh homes.Vorrh,
	agent homes.Agent) int {
	record := agentPaths(agent)
	var found []finding
	found = append(found, integrityDirs(agent)...)
	found = append(found, integritySettings(agent)...)
	found = append(found, integritySkel(theVorrh, agent)...)
	found = append(found, integrityHello(agent)...)
	found = append(found, integrityRecord(record)...)
	found = append(found, integrityWake(record)...)
	fmt.Fprintf(out, "%s  (%s)\n", agent.Name(), agent.Home())
	fixes, looks := 0, 0
	for _, line := range found {
		fmt.Fprintf(out, "  %-4s  %s\n", line.level, line.text)
		switch line.level {
		case "fix":
			fixes++
		case "look":
			looks++
		}
	}
	if fixes+looks == 0 {
		fmt.Fprintln(out, "  ready")
	} else {
		fmt.Fprintf(out, "  %d to fix, %d to look at\n", fixes, looks)
	}
	return fixes
}

// agentPaths returns an agent's record as commands see it, including the
// session pinned by its session file, if any.
func agentPaths(agent homes.Agent) *paths {
	record := &paths{root: agent.Data(),
		wake: filepath.Join(agent.Data(), "wake")}
	record.keel = filepath.Join(record.root, "keel")
	record.handoffs = filepath.Join(record.keel, "handoffs")
	record.windows = filepath.Join(record.root, "windows")
	raw, err := os.ReadFile(filepath.Join(record.keel, "SESSION"))
	fields := strings.Fields(string(raw))
	if err == nil && len(fields) > 0 {
		record.session = fields[0]
		record.sessionFrom = "the session file"
	}
	return record
}

// integrityDirs checks that the home, its repository and the record exist.
func integrityDirs(agent homes.Agent) []finding {
	var found []finding
	for _, dir := range []string{agent.Home(), agent.Data()} {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			found = append(found,
				finding{"fix", dir + " is not there"})
		}
	}
	_, err := os.Stat(filepath.Join(agent.Home(), ".git"))
	switch {
	case err != nil:
		found = append(found, finding{"fix", "the home has no " +
			"repository, so nothing it writes is kept"})
	case homes.Git(agent.Home(), "rev-parse", "-q", "--verify",
		"HEAD") != nil:
		found = append(found, finding{"look",
			"the home's repository has no commits yet"})
	}
	if len(found) == 0 {
		found = append(found, finding{"ok",
			"home, its repository, and record are there"})
	}
	return found
}

// hookFile is the part of a settings file that the integrity check reads: each
// hook's command, by event.
type hookFile struct {
	//ninja:vow gate json reads this field; it is the wire
	Hooks map[string][]struct {
		Hooks []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	} `json:"hooks"`
}

// integritySettings checks that the home's settings parse and that every
// program a hook runs by absolute path exists and is executable. A hook that
// runs fence also needs the owner's roots file, or fence refuses every call.
//
// It reads hooks from settings.json and from the optional settings.local.json,
// which the harness merges in.
func integritySettings(agent homes.Agent) []finding {
	dir := filepath.Join(agent.Home(), ".claude")
	programs := map[string]string{}
	for _, name := range []string{"settings.json", "settings.local.json"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if os.IsNotExist(err) && name == "settings.local.json" {
			continue
		}
		var settings hookFile
		if err == nil {
			err = json.Unmarshal(raw, &settings)
		}
		if err != nil {
			return []finding{{"fix", name + ": " + err.Error()}}
		}
		hookPrograms(programs, settings)
	}
	found := integrityPrograms(programs)
	if programs["fence"] != "" {
		found = append(found, integrityRoots()...)
	}
	if len(found) == 0 {
		found = append(found, finding{"ok", fmt.Sprintf(
			"settings: every program its hooks run is there (%d)",
			len(programs))})
	}
	return found
}

// hookPrograms adds each program the hooks run by absolute path, keyed by base
// name.
func hookPrograms(programs map[string]string, settings hookFile) {
	for _, groups := range settings.Hooks {
		for _, group := range groups {
			for _, hook := range group.Hooks {
				addProgram(programs, hook.Command)
			}
		}
	}
}

// addProgram adds the program a hook command runs, if the command names it by
// absolute path.
func addProgram(programs map[string]string, command string) {
	words := strings.Fields(command)
	if len(words) > 0 && filepath.IsAbs(words[0]) {
		programs[filepath.Base(words[0])] = words[0]
	}
}

// integrityPrograms returns a fix for each program that is missing or cannot
// be run.
func integrityPrograms(programs map[string]string) []finding {
	var names []string
	for name := range programs {
		names = append(names, name)
	}
	sort.Strings(names)
	var found []finding
	for _, name := range names {
		// The current user must be able to execute it (X_OK), as the
		// hook will. Directories can pass X_OK too but cannot be run.
		info, err := os.Stat(programs[name])
		if err != nil || !info.Mode().IsRegular() ||
			syscall.Access(programs[name], 0x1) != nil {
			found = append(found, finding{"fix",
				"a hook runs " + programs[name] +
					", which is not there or cannot run"})
		}
	}
	return found
}

// integrityRoots checks that the owner's fence roots file exists.
func integrityRoots() []finding {
	userHome, _ := os.UserHomeDir()
	roots := filepath.Join(userHome, ".config", "fence", "roots")
	if _, err := os.Stat(roots); err != nil {
		return []finding{{"fix", "no " + roots +
			": the fence refuses every Bash, Edit and Write"}}
	}
	return nil
}

// integritySkel reports what update-agent-homes would change, using a dry run.
// A home behind the skel still starts, but not as the skel specifies.
func integritySkel(theVorrh homes.Vorrh, agent homes.Agent) []finding {
	changes, err := theVorrh.Update(agent, keelDoc, false, true)
	if err != nil {
		return []finding{{"look", "the skel could not be compared: " +
			err.Error()}}
	}
	var found []finding
	for _, change := range changes {
		switch {
		case change.What() == "unchanged":
		case strings.Contains(change.What(), "kept"):
			found = append(found, finding{"look", change.Path() +
				" differs from the skel and is kept; --force " +
				"replaces it"})
		default:
			found = append(found, finding{"look", change.Path() +
				": keel update-agent-homes " + agent.Name() +
				" would say " + change.What()})
		}
	}
	if len(found) == 0 {
		found = append(found,
			finding{"ok", "the home matches the skel"})
	}
	return found
}

// integrityHello checks that HELLO.md exists and was written by the owner
// rather than being keel's placeholder.
func integrityHello(agent homes.Agent) []finding {
	file := filepath.Join(agent.Data(), "wake", "HELLO.md")
	raw, err := os.ReadFile(file)
	switch {
	case err != nil:
		return []finding{{"fix", "no hello at " + file}}
	case strings.Contains(string(raw), "hers to write; keel wake"):
		return []finding{{"look", "the hello is keel's placeholder: " +
			"write " + file}}
	}
	return []finding{{"ok", "the hello is hers"}}
}

// integrityRecord reports anything that would stop a new session's compactions
// from being recorded, and each window that has no handoff.
func integrityRecord(record *paths) []finding {
	var found []finding
	if record.session != "" {
		found = append(found, finding{"look", "keel/SESSION pins " +
			short(record.session, 8) + ": a new session started " +
			"in the home is not kept while it does"})
	}
	for _, gap := range recordGaps(record, nil) {
		found = append(found,
			finding{"look", gap.kind + ": " + gap.what})
	}
	count := len(windowNumbers(record))
	if len(found) == 0 {
		found = append(found, finding{"ok", fmt.Sprintf(
			"record: %d window(s), each with its handoff", count)})
	}
	return found
}

// windowNumbers returns the paths of the window files on disk.
func windowNumbers(record *paths) []string {
	return windows.Paths(windows.Files(record.windows, "-window.md"))
}

// integrityWake checks that the wake page builds and fits what a hook delivers
// whole. The page is discarded, and the themes file that a real wake writes is
// left alone.
func integrityWake(record *paths) []finding {
	page, err := buildWake(record, false)
	if err != nil {
		return []finding{{"fix", "the wake page does not build: " +
			err.Error()}}
	}
	size := selectors.Len(page)
	if size > hookCap {
		return []finding{{"look", fmt.Sprintf("the wake page is %d "+
			"characters, over the %d a hook delivers whole",
			size, hookCap)}}
	}
	return []finding{{"ok", fmt.Sprintf("the wake page builds (%d "+
		"characters)", size)}}
}
