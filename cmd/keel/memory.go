package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/janearc/keel/homes"
	"github.com/janearc/keel/transcript"
)

// An imported agent brings its memory. ../../homes/memory.go does the work, and
// this file finds where the memory is.

// found is an import's memory, fully read. src is where it was found. rel is
// set if src is inside the old home, which the import copies whole. looked
// lists every place tried, for reporting when none had a memory.
type found struct {
	memory   homes.Memory
	src, rel string
	looked   []string
}

// memorySource finds and reads the memory of an agent imported from `from`. It
// uses the --memory directory if given, resolved against the current
// directory, or else the first of memoryPlaces that exists.
//
// Every problem is detected before anything is imported: --memory not naming a
// directory, a memory that cannot be read, and an old home with its own
// memory/ when the memory is somewhere else.
func memorySource(given, from string) (found, error) {
	home, err := filepath.Abs(from)
	if err != nil {
		return found{}, err
	}
	places := memoryPlaces(home)
	if given != "" {
		// If Abs fails it returns "", which is not a directory.
		where, _ := filepath.Abs(given)
		info, err := os.Stat(where)
		if err != nil || !info.IsDir() {
			return found{}, fmt.Errorf("--memory %s is not a "+
				"directory", given)
		}
		places = []string{where}
	}
	for _, place := range places {
		if info, err := os.Stat(place); err == nil && info.IsDir() {
			return readFound(place, home, places)
		}
	}
	return found{looked: places}, nil
}

// readFound reads the memory at place. It refuses if the old home has its own
// memory/ but the memory is elsewhere, because the import would copy both and
// one would overwrite the other.
func readFound(place, home string, looked []string) (found, error) {
	rel := inside(home, place)
	own, _ := os.ReadDir(filepath.Join(home, "memory"))
	if rel == "" && len(own) > 0 {
		return found{}, fmt.Errorf("%s brings a memory/ of its own, "+
			"and the memory found is %s; one would go over the "+
			"other, so nothing is imported", home, place)
	}
	memory, err := homes.ReadMemory(place)
	if err != nil {
		return found{}, err
	}
	return found{memory, place, rel, looked}, nil
}

// memoryPlaces returns where the harness may keep the memory of a session run
// in home, most certain first. It lists the autoMemoryDirectory from
// settings.local.json and then settings.json, followed by the harness's
// default directory for that path.
func memoryPlaces(home string) []string {
	var places []string
	for _, name := range []string{"settings.local.json", "settings.json"} {
		raw, err := os.ReadFile(filepath.Join(home, ".claude", name))
		if err != nil {
			continue
		}
		var settings struct {
			Memory string `json:"autoMemoryDirectory"`
		}
		err = json.Unmarshal(raw, &settings)
		if err == nil && settings.Memory != "" {
			places = append(places, absolute(settings.Memory, home))
		}
	}
	return append(places, filepath.Join(transcript.Projects(),
		transcript.ProjectDir(home), "memory"))
}

// absolute resolves a path from home's settings: ~ is the user's home, and a
// relative path is under home.
func absolute(path, home string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		user, _ := os.UserHomeDir()
		return filepath.Join(user, rest)
	}
	if !filepath.IsAbs(path) {
		return filepath.Join(home, path)
	}
	return filepath.Clean(path)
}

// inside returns path relative to home, or "" if it is not under home.
func inside(home, path string) string {
	rel, err := filepath.Rel(home, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel,
		".."+string(filepath.Separator)) {
		return ""
	}
	return rel
}

// bringMemory copies the imported memory into the agent's home. If the memory
// came with the old home, it verifies that copy instead. It reports what it
// did, or where it looked if no memory was found.
func bringMemory(out io.Writer, theVorrh homes.Vorrh, agent homes.Agent,
	memory found, dry bool) error {
	var err error
	switch {
	case memory.src == "":
		fmt.Fprintf(out, "  memory  no Claude Code memory folder "+
			"found (a Codex agent has none); looked at %s\n",
			strings.Join(memory.looked, ", "))
		if dry {
			return nil
		}
		return theVorrh.NoMemory(agent, memory.looked)
	case dry && memory.rel != "":
		fmt.Fprintf(out, "  memory  would come with the home, at %s\n",
			memory.rel)
		return nil
	case dry:
		fmt.Fprintf(out, "  memory  would copy %d files from %s\n",
			memory.memory.Files(), memory.src)
		return nil
	case memory.rel != "":
		err = theVorrh.CompareMemory(agent, memory.memory, memory.rel)
	default:
		err = theVorrh.CopyMemory(agent, memory.memory)
	}
	if err != nil {
		return fmt.Errorf("the memory at %s: %w", memory.src, err)
	}
	fmt.Fprintf(out, "  memory  %d files from %s, each compared byte "+
		"for byte; each sha256 is in the report\n",
		memory.memory.Files(), memory.src)
	return nil
}
