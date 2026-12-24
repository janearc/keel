package fence

import (
	"path/filepath"
	"strings"
)

// Crush's lsp_rename names no file. It renames a symbol in every file its
// language server finds under a directory: its path, or the working directory
// if it has none.
//
// So fence checks that directory, and refuses a search that is inside a root
// or contains one. Treating the path as the only file written would let a
// rename into a root through.

// searchHit judges a rename. It is a hit if the path names a root in any
// spelling, or if the searched directory is inside a root or contains one.
func searchHit(input any, cwd, home string, roots []Root) (Hit, bool) {
	fields, _ := input.(map[string]any)
	path, _ := fields["path"].(string)
	if hit, ok := Find(path, roots); ok {
		return hit, true
	}
	dir := searched(path, cwd, home)
	if hit, ok := insideRoot(dir, roots); ok {
		hit.form = "the directory it searches"
		return hit, true
	}
	if dir == "" {
		return Hit{}, false
	}
	under := asciiLower(strings.TrimSuffix(dir, "/")) + "/"
	for _, root := range roots {
		if strings.HasPrefix(asciiLower(root.path)+"/", under) {
			form := "a search over " + dir
			return Hit{root.path, form, dir, dir}, true
		}
	}
	return Hit{}, false
}

// searched returns the absolute directory a rename searches. That is its path,
// with ~, $HOME, ${HOME} and ~user expanded to the owner's home and relative
// paths resolved against cwd, or cwd if there is no path. It returns "" if the
// directory cannot be determined.
func searched(path, cwd, home string) string {
	user := "~" + filepath.Base(filepath.Clean(home))
	for _, form := range []string{"~", "${HOME}", "$HOME", user} {
		if path == form || strings.HasPrefix(path, form+"/") {
			path = home + strings.TrimPrefix(path, form)
			break
		}
	}
	switch {
	case path == "":
		path = cwd
	case !filepath.IsAbs(path) && cwd != "":
		path = filepath.Join(cwd, path)
	case !filepath.IsAbs(path):
		return ""
	}
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}
