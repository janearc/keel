// Package fence decides whether a tool call names a path the agent is not
// allowed to touch. It holds all of the PreToolUse hook's decision logic.
// cmd/fence handles stdin, the exit code and the log.
package fence

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// shells lists the tools that run a shell command: Claude Code's Bash and
// Crush's bash.
var shells = map[string]bool{
	"Bash": true,
	"bash": true,
}

// protected lists the tools whose calls fence checks, first by Claude Code's
// names and then by Crush's, which are lower case. Calls from any other tool
// pass. Keeping the agent from reading the owner's config with one of those
// is left to game.
var protected = map[string]bool{
	"Bash":               true,
	"Edit":               true,
	"Write":              true,
	"MultiEdit":          true,
	"NotebookEdit":       true,
	"bash":               true,
	"edit":               true,
	"write":              true,
	"multiedit":          true,
	"download":           true,
	"lsp_rename":         true,
	"lsp_replace_symbol": true,
}

// pathTools lists the protected tools whose target file is named in a field.
// fence checks only the fields that name a path, so writing content that
// mentions a root (a note saying never to edit it) is not treated as a write
// to it. A download's URL is not checked, since it is not the destination.
var pathTools = map[string]bool{
	"Edit":               true,
	"Write":              true,
	"MultiEdit":          true,
	"NotebookEdit":       true,
	"edit":               true,
	"write":              true,
	"multiedit":          true,
	"download":           true,
	"lsp_replace_symbol": true,
}

// renames is Crush's lsp_rename, which names no file. It renames a symbol in
// every file its language server finds under the directory it searches, which
// is its path or else the working directory. fence checks that directory.
const renames = "lsp_rename"

// Root is one protected path, with the spellings a command might use for it.
type Root struct {
	path  string   // absolute, as expanded from the roots file
	forms []string // the path, then ~, $HOME, ${HOME} and ~user forms
}

// Path returns the root's absolute path, as expanded from the roots file.
func (root Root) Path() string { return root.path }

// Forms returns every spelling of the root that fence looks for: the path,
// then the ~, $HOME, ${HOME} and ~user forms.
func (root Root) Forms() []string { return root.forms }

// Rules is the parsed roots file: the roots, and the commands that are allowed
// to name them.
type Rules struct {
	file  string
	roots []Root
	allow []string // command prefixes from "allow ..." lines
}

// Roots returns the roots in the order the file lists them.
func (rules Rules) Roots() []Root { return rules.roots }

// Allow returns the command prefixes from the file's allow lines.
func (rules Rules) Allow() []string { return rules.allow }

// Hit describes a refusal: the root a call named, the spelling it used, the
// surrounding text, and the full text that was checked, which a grant is
// matched against.
type Hit struct {
	root    string
	form    string
	snippet string
	text    string
}

// Root returns the root the call named.
func (hit Hit) Root() string { return hit.root }

// Form returns the spelling the call used for the root.
func (hit Hit) Form() string { return hit.form }

// Snippet returns the text around the match, for the log.
func (hit Hit) Snippet() string { return hit.snippet }

// forms returns the ways a shell or a tool input might spell an absolute path:
// as given, and, for a path under home, with the home directory written as ~,
// $HOME, ${HOME} and ~user. A path outside home has only one form.
func forms(path, home string) []string {
	path = filepath.Clean(path)
	forms := []string{path}
	home = filepath.Clean(home)
	if home == "." || !strings.HasPrefix(path, home+"/") {
		return forms
	}
	rel := strings.TrimPrefix(path, home)
	prefixes := []string{"~", "$HOME", "${HOME}", "~" + filepath.Base(home)}
	for _, prefix := range prefixes {
		forms = append(forms, prefix+rel)
	}
	return forms
}

// Read parses the roots file. Each line is a path, absolute or starting with
// ~/, or "allow words", which names a command that may mention a root. Blank
// lines and # comments, full-line or trailing, are skipped. The roots file
// itself is always the first root.
func Read(file, home string) (Rules, error) {
	if abs, err := filepath.Abs(file); err == nil {
		file = abs
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return Rules{}, err
	}
	rules := Rules{file: file}
	paths := []string{file}
	for lineNo, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(uncomment(line))
		if line == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "allow "); ok {
			words := strings.Fields(rest)
			if len(words) == 0 {
				return Rules{}, fmt.Errorf(
					"%s line %d: allow needs a command",
					file, lineNo+1)
			}
			allow := strings.Join(words, " ")
			rules.allow = append(rules.allow, allow)
			continue
		}
		if strings.HasPrefix(line, "~/") {
			line = home + line[1:]
		}
		if !filepath.IsAbs(line) {
			return Rules{}, fmt.Errorf(
				"%s line %d: %q is not an absolute path "+
					"(write it as /... or ~/...)",
				file, lineNo+1, line)
		}
		paths = append(paths, line)
	}
	for _, path := range paths {
		rules.roots = append(rules.roots, Root{
			path:  filepath.Clean(path),
			forms: forms(path, home),
		})
	}
	return rules, nil
}

// uncomment removes a # comment, either a whole line or one that follows a
// space or tab at the end of a line.
func uncomment(line string) string {
	if strings.HasPrefix(strings.TrimSpace(line), "#") {
		return ""
	}
	for _, mark := range []string{" #", "\t#"} {
		if i := strings.Index(line, mark); i >= 0 {
			line = line[:i]
		}
	}
	return line
}

// texts returns the parts of a call that fence checks: the command for a shell
// tool, the path fields for a file tool, and every string in the input for any
// other tool.
func texts(tool string, input any) []string {
	fields, isMap := input.(map[string]any)
	switch {
	case shells[tool] && isMap:
		if command, ok := fields["command"].(string); ok {
			return []string{command}
		}
		return nil
	case pathTools[tool]:
		return pathFields(input)
	}
	return stringsOf(input)
}

// pathFields collects, at any depth, the string values of keys that end in
// "path", such as file_path and notebook_path.
func pathFields(value any) []string {
	var out []string
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			out = append(out, pathFields(item)...)
		}
	case map[string]any:
		for _, key := range sortedKeys(v) {
			if text, ok := v[key].(string); ok &&
				strings.HasSuffix(key, "path") {
				out = append(out, text)
			}
			out = append(out, pathFields(v[key])...)
		}
	}
	return out
}

// stringsOf collects every string in a decoded JSON value, both keys and
// values.
func stringsOf(value any) []string {
	switch v := value.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, item := range v {
			out = append(out, stringsOf(item)...)
		}
		return out
	case map[string]any:
		var out []string
		for _, key := range sortedKeys(v) {
			out = append(out, key)
			out = append(out, stringsOf(v[key])...)
		}
		return out
	}
	return nil
}

// sortedKeys returns a map's keys in order, so that the same call always gets
// the same result.
func sortedKeys(fields map[string]any) []string {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

var (
	slashes = regexp.MustCompile(`//+`)
	dotDot  = regexp.MustCompile(`/[^/]+/\.\./`)
)

// normalise removes what a shell would resolve before a write: quote
// characters, doubled slashes, /./ and /name/../. That way "$HOME"/.config,
// ~/./.config, ~//.config and /srv/owner/mesh/../.config all match the root
// they lead to.
func normalise(text string) string {
	text = strings.NewReplacer(`"`, "", `'`, "").Replace(text)
	for {
		next := slashes.ReplaceAllString(text, "/")
		next = strings.ReplaceAll(next, "/./", "/")
		next = dotDot.ReplaceAllString(next, "/")
		if next == text {
			return text
		}
		text = next
	}
}

// Find looks for any form of any root in a string, both as written and after
// normalise. It ignores ASCII case, as the owner's file system does. A match
// must end at a path boundary: /srv/owner/.config is a hit, and
// /srv/owner/.configs is not. What comes before the match is not checked.
func Find(text string, roots []Root) (Hit, bool) {
	for _, candidate := range []string{text, normalise(text)} {
		lower := asciiLower(candidate)
		for _, root := range roots {
			for _, form := range root.forms {
				at := indexPath(lower, asciiLower(form))
				if at < 0 {
					continue
				}
				shown := snippet(candidate, at, len(form))
				return Hit{root.path, form, shown, text}, true
			}
		}
	}
	return Hit{}, false
}

// allowed reports whether the roots file lets a Bash command name a root. It
// must be a single command with no shell operators, and its first words must
// match an allow line, ignoring the program's directory. "allow keel touched"
// lets bin/keel touched ~/.config/x run.
func allowed(command string, allow []string) bool {
	if strings.ContainsAny(command, ";|&<>`\n") ||
		strings.Contains(command, "$(") {
		return false
	}
	words := strings.Fields(command)
	if len(words) == 0 {
		return false
	}
	words[0] = filepath.Base(words[0])
	for _, prefix := range allow {
		want := strings.Fields(prefix)
		if len(want) > len(words) {
			continue
		}
		if strings.Join(words[:len(want)], " ") == prefix {
			return true
		}
	}
	return false
}

// setsSession matches an assignment to the session id variable of Claude Code
// or Crush in a shell command: NAME=, NAME+=, export NAME=, env NAME= and
// ${NAME:=}.
var setsSession = regexp.MustCompile(
	`(^|[^A-Za-z0-9_])(CLAUDE_CODE|CRUSH)_SESSION_ID[:+]?=`)

// SetsSession reports whether a call is a shell command that assigns
// CLAUDE_CODE_SESSION_ID or CRUSH_SESSION_ID. Only the harness should set the
// session id: read grants are tied to it, and commits are signed with it.
//
// This is deliberately one cheap check, at the owner's direction. No agent has
// been seen trying it, and an attempt would be obvious. It does not catch ways
// of setting a variable that do not use one of the assignments above.
func SetsSession(tool string, input any) bool {
	fields, _ := input.(map[string]any)
	command, _ := fields["command"].(string)
	return shells[tool] && setsSession.MatchString(command)
}

// Decide judges one tool call, given the tool's name, its input as decoded
// JSON, the session's working directory and the owner's home directory. The
// directories let it resolve relative paths.
//
// Tools that are not protected pass, as do allowed commands. A protected call
// that names or reaches a root returns a Hit.
func Decide(tool string, input any, cwd, home string,
	rules Rules) (Hit, bool) {
	return decide(tool, input, cwd, home, rules, asWritten)
}

// asWritten is the change Decide makes to a call's text: none.
func asWritten(text string) string { return text }

// decide is Decide with each text passed through edit before it is searched.
// Working directories always come from the text as written.
func decide(tool string, input any, cwd, home string, rules Rules,
	edit func(string) string) (Hit, bool) {
	if !protected[tool] {
		return Hit{}, false
	}
	if tool == renames {
		return searchHit(input, cwd, home, rules.roots)
	}
	texts := texts(tool, input)
	if shells[tool] && len(texts) == 1 && allowed(texts[0], rules.allow) {
		return Hit{}, false
	}
	if shells[tool] {
		if hit, ok := insideRoot(cwd, rules.roots); ok {
			return hit, true
		}
	} else {
		texts = append(texts, joined(texts, cwd)...)
	}
	dirs := workingDirs(tool, texts, cwd, home)
	for _, text := range texts {
		text = edit(text)
		if hit, ok := Find(text, rules.roots); ok {
			return hit, true
		}
		if hit, ok := findRelative(text, rules.roots, dirs); ok {
			return hit, true
		}
	}
	return Hit{}, false
}

// asciiLower lowercases ASCII letters only, so that offsets into the result
// are also offsets into the original text. Lowercasing other letters can
// change their length in bytes.
func asciiLower(text string) string {
	bytesOf := []byte(text)
	for i, char := range bytesOf {
		if 'A' <= char && char <= 'Z' {
			bytesOf[i] = char + 'a' - 'A'
		}
	}
	return string(bytesOf)
}

// indexPath returns the index of the first occurrence of form that ends at a
// path boundary (the end of the text, or a byte that cannot be part of a file
// name), or -1 if there is none.
func indexPath(text, form string) int {
	from := 0
	for {
		at := strings.Index(text[from:], form)
		if at < 0 {
			return -1
		}
		at += from
		end := at + len(form)
		if end == len(text) || !nameByte(text[end]) {
			return at
		}
		from = end
	}
}

// nameByte reports whether a byte can be part of a file name: an ASCII letter
// or digit, a dot, a dash or an underscore. Anything else, such as a slash,
// quote, space or shell operator, ends the name.
func nameByte(char byte) bool {
	switch {
	case char == '.' || char == '-' || char == '_':
		return true
	case '0' <= char && char <= '9':
		return true
	case 'a' <= char && char <= 'z', 'A' <= char && char <= 'Z':
		return true
	}
	return false
}

// snippet returns a match with up to forty bytes of context on each side and
// whitespace collapsed. That is enough to identify the call without copying
// much else into the log.
func snippet(text string, at, length int) string {
	start, end := at-40, at+length+40
	if start < 0 {
		start = 0
	}
	if start > len(text) {
		start = len(text)
	}
	if end > len(text) {
		end = len(text)
	}
	joined := strings.Join(strings.Fields(text[start:end]), " ")
	if start > 0 {
		joined = "..." + joined
	}
	if end < len(text) {
		joined += "..."
	}
	return joined
}
