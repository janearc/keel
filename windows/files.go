package windows

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// File is a record file named for its window: the window number followed by a
// suffix, such as 07-window.md or 116.md.
type File struct {
	Number int    // the window number
	Name   string // the number as written in the file name, such as "07"
	Path   string // path to the file
}

// Files returns the files in dir named with a window number followed by
// suffix, in numeric order, so 99 comes before 100. It returns none if dir
// cannot be read.
func Files(dir, suffix string) []File {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []File
	for _, entry := range entries {
		name, found := strings.CutSuffix(entry.Name(), suffix)
		if !found {
			continue
		}
		if number, ok := numberOf(name); ok {
			path := filepath.Join(dir, entry.Name())
			files = append(files, File{number, name, path})
		}
	}
	slices.SortStableFunc(files, func(one, other File) int {
		return one.Number - other.Number
	})
	return files
}

// Paths returns the paths of files, in the same order.
func Paths(files []File) []string {
	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, file.Path)
	}
	return paths
}

// Numbered returns the window number of a file whose name is a number followed
// by suffix, such as 116 for 116.md with ".md".
func Numbered(name, suffix string) (int, bool) {
	digits, found := strings.CutSuffix(filepath.Base(name), suffix)
	if !found {
		return 0, false
	}
	return numberOf(digits)
}

// numberOf parses a name made only of digits, at least as many as %02d writes.
func numberOf(name string) (int, bool) {
	number, found := leading(name)
	if !found || strings.TrimLeft(name, "0123456789") != "" {
		return 0, false
	}
	return number, true
}
