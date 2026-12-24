package fence

import (
	"path/filepath"
	"strings"
)

// A path written relative to where a call runs can reach a root just as an
// absolute one can: `cd ~ && echo x > .config/x`, or a Write to .config/x from
// the home directory. The hook's payload gives the session's working
// directory, and the functions here use it to resolve such paths.

// insideRoot returns a hit if the working directory is inside a root, where
// any relative path a shell command writes could change protected files.
func insideRoot(cwd string, roots []Root) (Hit, bool) {
	if cwd == "" {
		return Hit{}, false
	}
	place := asciiLower(filepath.Clean(cwd))
	for _, root := range roots {
		path := asciiLower(root.path)
		if place == path || strings.HasPrefix(place, path+"/") {
			hit := Hit{root.path, "the working directory", cwd, cwd}
			return hit, true
		}
	}
	return Hit{}, false
}

// joined returns the relative paths among a file tool's fields, each joined to
// the working directory.
func joined(texts []string, cwd string) []string {
	if cwd == "" {
		return nil
	}
	var whole []string
	for _, text := range texts {
		if text == "" || strings.ContainsAny(text[:1], "/~$") {
			continue
		}
		whole = append(whole, filepath.Join(cwd, text))
	}
	return whole
}

// workingDirs returns the directories a call's relative paths may be resolved
// from: the working directory and, for a shell command, each directory it
// changes into.
func workingDirs(tool string, texts []string,
	cwd, home string) []string {
	var dirs []string
	if cwd != "" {
		dirs = append(dirs, filepath.Clean(cwd))
	}
	if !shells[tool] {
		return dirs
	}
	for _, text := range texts {
		for _, target := range cdTargets(text) {
			dirs = addDirs(dirs, target, home)
		}
	}
	return dirs
}

// maxDirs is the most directories one command is checked against. Directories
// past the limit are dropped.
const maxDirs = 64

// addDirs adds the directories that one cd may lead to. A relative target is
// resolved from every directory collected so far, since cd commands can chain
// or run in a subshell. An extra directory the command never reaches can only
// cause more refusals, which is the safe direction.
func addDirs(dirs []string, target, home string) []string {
	bases := dirs
	if len(bases) == 0 {
		bases = []string{""}
	}
	seen := map[string]bool{}
	for _, dir := range dirs {
		seen[dir] = true
	}
	var added []string
	for _, base := range bases {
		dir := resolveDir(target, base, home)
		if dir != "" && !seen[dir] {
			seen[dir] = true
			added = append(added, dir)
		}
	}
	dirs = append(dirs, added...)
	if len(dirs) > maxDirs {
		dirs = dirs[:maxDirs]
	}
	return dirs
}

// cdTargets returns the target of every cd and pushd in a command, in order.
// Options such as -P and -L are skipped, a bare cd means "~", and a bare
// pushd, which swaps the directory stack, adds nothing. The command is split
// at shell separators, and cd or pushd must be the first word of a segment.
func cdTargets(command string) []string {
	cut := strings.NewReplacer(";", "\n", "&", "\n", "|", "\n", "(", "\n",
		")", "\n").Replace(command)
	var targets []string
	for _, segment := range strings.Split(cut, "\n") {
		words := strings.Fields(segment)
		if len(words) == 0 || !changesDir(words[0]) {
			continue
		}
		args := withoutOptions(words[1:])
		switch {
		case len(args) > 0:
			targets = append(targets, strings.Trim(args[0], `"'`))
		case words[0] == "cd":
			targets = append(targets, "~")
		}
	}
	return targets
}

// withoutOptions drops the options from a command's arguments. An option is a
// word of two or more bytes that starts with a dash, so the "-" in cd - stays.
func withoutOptions(words []string) []string {
	var args []string
	for _, word := range words {
		if len(word) > 1 && word[0] == '-' {
			continue
		}
		args = append(args, word)
	}
	return args
}

// resolveDir turns a cd target into an absolute path. It expands ~, $HOME,
// ${HOME} and ~user to the home directory and resolves relative targets
// against cwd. It returns "" if the target cannot be known, as with cd -.
func resolveDir(target, cwd, home string) string {
	for _, prefix := range []string{"${HOME}", "$HOME", "~" +
		filepath.Base(home), "~"} {
		named := target == prefix ||
			strings.HasPrefix(target, prefix+"/")
		if home != "" && named {
			rest := strings.TrimPrefix(target, prefix)
			return filepath.Join(home, rest)
		}
	}
	switch {
	case target == "-" || strings.ContainsAny(target, "$~"):
		return ""
	case filepath.IsAbs(target):
		return filepath.Clean(target)
	case cwd != "":
		return filepath.Join(cwd, target)
	}
	return ""
}

// findRelative looks for each root written relative to each directory the call
// works from, such as .config or ./.config from the home directory, or
// ../.config from a directory one level below it.
func findRelative(text string, roots []Root, dirs []string) (Hit, bool) {
	for _, candidate := range []string{text, normalise(text)} {
		for _, dir := range dirs {
			hit, ok := relativeIn(candidate, dir, roots)
			if ok {
				hit.text = text
				return hit, true
			}
		}
	}
	return Hit{}, false
}

// relativeIn looks in one candidate text for each root written relative to one
// directory.
func relativeIn(candidate, dir string, roots []Root) (Hit, bool) {
	lower := asciiLower(candidate)
	for _, root := range roots {
		for _, form := range relativeForms(dir, root.path) {
			at := indexRelative(lower, asciiLower(form))
			if at >= 0 {
				shown := snippet(candidate, at, len(form))
				hit := Hit{root.path, form, shown, candidate}
				return hit, true
			}
		}
	}
	return Hit{}, false
}

// relativeForms returns a root's path relative to dir, with and without a
// leading ./. It returns nothing if dir is the root itself. insideRoot or the
// root's own spellings cover that case.
func relativeForms(dir, root string) []string {
	rel, err := filepath.Rel(dir, root)
	if err != nil || rel == "." {
		return nil
	}
	return []string{rel, "./" + rel}
}

// indexRelative finds a relative form where it starts a path, meaning at the
// start of the text or after a byte that is not part of a name or a slash.
// That way .config in foo/.config does not match the root ~/.config. The match
// must also end at a path boundary, as in indexPath.
func indexRelative(text, form string) int {
	for start := 0; start+len(form) <= len(text); start++ {
		if !strings.HasPrefix(text[start:], form) {
			continue
		}
		end := start + len(form)
		if end < len(text) && nameByte(text[end]) {
			continue
		}
		if start > 0 && continuesName(text[start-1]) {
			continue
		}
		return start
	}
	return -1
}

// continuesName reports whether a byte before a name makes it part of a longer
// path: a name byte or a slash.
func continuesName(char byte) bool {
	return nameByte(char) || char == '/'
}

// changesDir reports whether a command word changes the shell's directory.
func changesDir(word string) bool {
	return word == "cd" || word == "pushd"
}
