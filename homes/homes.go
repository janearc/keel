// Package homes creates agent homes in a vorrh. For each agent it copies the
// skel into the home with its tokens filled in, makes a record directory,
// writes a CLAUDE.local.md whose keel block includes what keel needs the agent
// to load, and adds the agent to a register.
//
// It deals only with files and layout and never reads a transcript. It is meant
// for the owner to run.
package homes

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/janearc/keel/internal/disk"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Vorrh is the root directory that homes and records are laid out under.
type Vorrh struct {
	root string
}

// Root returns the vorrh's root directory.
func (vorrh Vorrh) Root() string { return vorrh.root }

// Beside returns the root of the vorrh whose bin/ directory contains exe, or ""
// if there is none. A vorrh's bin/ is a directory named bin whose parent has a
// config directory. It follows symlinks one step at a time and checks each.
//
// That is how the vorrh's bin/keel and bin/fence find their vorrh, as does a
// keel on the PATH that links to one of them. A test binary, built in a
// temporary directory, finds none.
//
// A symlink loop ends the search when a path repeats. A chain whose paths keep
// growing ends when the kernel can no longer read the next link.
func Beside(exe string) string {
	seen := map[string]bool{}
	for !seen[exe] {
		seen[exe] = true
		if root := inBin(exe); root != "" {
			return root
		}
		next, err := os.Readlink(exe)
		if err != nil {
			return ""
		}
		if !filepath.IsAbs(next) {
			next = filepath.Join(filepath.Dir(exe), next)
		}
		exe = next
	}
	return ""
}

// inBin returns the vorrh whose bin/ directly contains exe, or "".
func inBin(exe string) string {
	bin := filepath.Dir(exe)
	if filepath.Base(bin) != "bin" {
		return ""
	}
	root := filepath.Dir(bin)
	if _, err := os.Stat(filepath.Join(root, "config")); err != nil {
		return ""
	}
	return root
}

// Open returns the vorrh at root. A root without a config directory is not a
// vorrh and returns an error.
func Open(root string) (Vorrh, error) {
	if root == "" {
		return Vorrh{}, fmt.Errorf("no vorrh root")
	}
	if _, err := os.Stat(filepath.Join(root, "config")); err != nil {
		return Vorrh{}, fmt.Errorf("%s is not a vorrh: no config "+
			"directory", root)
	}
	return Vorrh{root: root}, nil
}

// Agent is one entry in the register.
type Agent struct {
	name    string
	hood    string // its neighborhood, or "" if it is not in one
	home    string
	data    string
	created time.Time
}

// Name returns the agent's registered name.
func (agent Agent) Name() string { return agent.name }

// Home returns the agent's home directory.
func (agent Agent) Home() string { return agent.home }

// Data returns the agent's data directory.
func (agent Agent) Data() string { return agent.data }

// Change is what an install did with one file or git setting.
type Change struct {
	path string
	what string
}

// Path returns the file, relative to the home, or the git setting.
func (change Change) Path() string { return change.path }

// What returns what happened: written, updated, unchanged or a conflict.
func (change Change) What() string { return change.what }

// Conflict is a setting that an imported home and the skel set to different
// values. keel reports it and never resolves it.
type Conflict struct {
	file   string
	key    string
	theirs string
	skel   string
}

// File returns the settings file that has the conflict.
func (conflict Conflict) File() string { return conflict.file }

// Key returns the setting both sides set.
func (conflict Conflict) Key() string { return conflict.key }

// Theirs returns a short form of the imported home's value.
func (conflict Conflict) Theirs() string { return conflict.theirs }

// Skel returns a short form of the skel's value.
func (conflict Conflict) Skel() string { return conflict.skel }

// errNotEmpty means the target home already has something in it.
var errNotEmpty = errors.New("the home is not empty")

// ErrNotEmpty returns the error AddSession and Import give for a home or record
// that is not empty, for use with errors.Is.
func ErrNotEmpty() error { return errNotEmpty }

// recordDirs lists the directories every agent's record needs.
var recordDirs = []string{"keel/handoffs", "themes", "ledger",
	"handshakes", "asks", "windows", "summaries", "days", "wake"}

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// skel returns the vorrh's skel directory, the template for every new home.
func (vorrh Vorrh) skel() string {
	return filepath.Join(vorrh.root, "config", "skel")
}

// owner returns the owner's name, read from config/owner so that no source file
// has to contain it. It returns "the owner" if the file is missing or empty.
func (vorrh Vorrh) owner() string {
	raw, err := os.ReadFile(filepath.Join(vorrh.root, "config", "owner"))
	if err != nil || strings.TrimSpace(string(raw)) == "" {
		return "the owner"
	}
	return strings.TrimSpace(string(raw))
}

// registerFile returns the path of the file that lists every agent.
func (vorrh Vorrh) registerFile() string {
	return filepath.Join(vorrh.root, "config", "agents")
}

// Hood returns a neighborhood's directory.
func (vorrh Vorrh) Hood(hood string) string {
	return filepath.Join(vorrh.root, "neighborhoods", hood)
}

// hoodSkel returns a neighborhood's skel, which is applied over the vorrh's.
func (vorrh Vorrh) hoodSkel(hood string) string {
	return filepath.Join(vorrh.Hood(hood), "config", "skel")
}

// home returns an agent's home: homes/NAME, under the neighborhood's directory
// if it has one.
func (vorrh Vorrh) home(name, hood string) string {
	if hood != "" {
		return filepath.Join(vorrh.Hood(hood), "homes", name)
	}
	return filepath.Join(vorrh.root, "homes", name)
}

// data returns an agent's record directory: data/NAME or data/HOOD/NAME.
func (vorrh Vorrh) data(name, hood string) string {
	if hood != "" {
		return filepath.Join(vorrh.root, "data", hood, name)
	}
	return filepath.Join(vorrh.root, "data", name)
}

// Agents reads the register, oldest first. A missing register means no agents.
func (vorrh Vorrh) Agents() ([]Agent, error) {
	raw, err := os.ReadFile(vorrh.registerFile())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var agents []Agent
	for index, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 5 {
			return nil, fmt.Errorf("%s line %d: want five "+
				"tab-separated fields, got %d",
				vorrh.registerFile(), index+1, len(fields))
		}
		at, _ := time.Parse(time.RFC3339, fields[4])
		agents = append(agents, Agent{name: fields[0], hood: fields[1],
			home: fields[2], data: fields[3], created: at})
	}
	return agents, nil
}

// find returns the registered agent with the given name.
func (vorrh Vorrh) find(name string) (Agent, bool) {
	agents, _ := vorrh.Agents()
	for _, agent := range agents {
		if agent.name == name {
			return agent, true
		}
	}
	return Agent{}, false
}

// ByDir returns the agent whose home contains dir. keel uses it to tell which
// agent is calling.
func (vorrh Vorrh) ByDir(dir string) (Agent, bool) {
	dir = filepath.Clean(dir)
	agents, _ := vorrh.Agents()
	for _, agent := range agents {
		if dir == agent.home || strings.HasPrefix(dir, agent.home+"/") {
			return agent, true
		}
	}
	return Agent{}, false
}

// register appends an agent to the register.
func (vorrh Vorrh) register(agent Agent) error {
	dir := filepath.Dir(vorrh.registerFile())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	fresh := false
	if _, err := os.Stat(vorrh.registerFile()); err != nil {
		fresh = true
	}
	file, err := os.OpenFile(vorrh.registerFile(),
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	if fresh {
		fmt.Fprintln(file, "# the agents keel carved: name, "+
			"neighborhood, home, data, created. keel writes this; "+
			"see README.md")
	}
	_, err = fmt.Fprintf(file, "%s\t%s\t%s\t%s\t%s\n", agent.name,
		agent.hood, agent.home, agent.data,
		agent.created.Format(time.RFC3339))
	return err
}

// Email returns the agent's git address. The domain includes the agent's
// neighborhood, if it is in one.
func (agent Agent) Email() string {
	if agent.hood == "" {
		return agent.name + "@the-vorrh"
	}
	return agent.name + "@" + agent.hood + ".the-vorrh"
}

// tokens returns the values of the skel's placeholders for one agent.
func (agent Agent) tokens(vorrh Vorrh) map[string]string {
	return map[string]string{
		"__NAME__":   agent.name,
		"__HOME__":   agent.home,
		"__DATA__":   agent.data,
		"__VORRH__":  vorrh.root,
		"__HOOD__":   agent.hood,
		"__OWNER__":  vorrh.owner(),
		"__EMAIL__":  agent.Email(),
		"__SIGNER__": signer(),
	}
}

// fill replaces the tokens in text.
func fill(text string, tokens map[string]string) string {
	for token, value := range tokens {
		text = strings.ReplaceAll(text, token, value)
	}
	return text
}

// sumSet records a checksum per file of what the skel last installed, so an
// update can tell a changed skel from a file the home has edited.
type sumSet map[string]string

// readSums reads a sums file. A file that cannot be read gives an empty set.
func readSums(file string) sumSet {
	sums := sumSet{}
	raw, err := os.ReadFile(file)
	if err != nil {
		return sums
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if sum, path, ok := strings.Cut(line, "  "); ok {
			sums[path] = sum
		}
	}
	return sums
}

// write saves the sums to file.
func (sums sumSet) write(file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	paths := make([]string, 0, len(sums))
	for path := range sums {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var out strings.Builder
	for _, path := range paths {
		fmt.Fprintf(&out, "%s  %s\n", sums[path], path)
	}
	return os.WriteFile(file, []byte(out.String()), 0o644)
}

// sum returns the SHA-256 of content in hex.
func sum(content []byte) string {
	hash := sha256.Sum256(content)
	return hex.EncodeToString(hash[:])
}

// install copies a skel into a home. The skel mirrors the home's layout
// (.claude/settings.json, .config/game/config), and every file under src is
// written to the same path under dst with the tokens filled in.
//
// A file that differs from both the new content and what the skel last
// installed was edited in the home. That is a conflict, and the file is kept
// unless force is set. install also updates sums.
func install(src, dst string, tokens map[string]string, sums sumSet,
	force, dry bool) ([]Change, error) {
	var changes []Change
	if _, err := os.Stat(src); err != nil {
		return nil, nil // a missing skel installs nothing
	}
	walk := func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := raw
		if utf8.Valid(raw) {
			content = []byte(fill(string(raw), tokens))
		}
		target := filepath.Join(dst, rel)
		change, err := place(target, content, rel, sums, force, dry)
		if err == nil {
			changes = append(changes, change)
		}
		return err
	}
	return changes, filepath.WalkDir(src, walk)
}

// place writes one file, unless the home has its own version of it.
func place(target string, content []byte, rel string, sums sumSet,
	force, dry bool) (Change, error) {
	existing, err := os.ReadFile(target)
	switch {
	case err == nil && string(existing) == string(content):
		sums[rel] = sum(content)
		return Change{rel, "unchanged"}, nil
	case err == nil && sums[rel] != sum(existing) && !force:
		return Change{rel, "conflict: the home's copy is its own; " +
			"kept (--force overwrites)"}, nil
	}
	what := "written"
	if err == nil {
		what = "updated"
	}
	if !dry {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return Change{}, err
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return Change{}, err
		}
	}
	sums[rel] = sum(content)
	return Change{rel, what}, nil
}

const (
	beginMark = "<!-- keel: begin. keel update-agent-homes rewrites " +
		"this block; the rest of the file is yours -->"
	endMark = "<!-- keel: end -->"
)

// keelBlock builds the keel block for a home's CLAUDE.local.md, with one
// include for each .md file under .claude/keel. That way the agent's own file
// shows what gets loaded.
func keelBlock(home string) string {
	pattern := filepath.Join(home, ".claude", "keel", "*.md")
	files, _ := filepath.Glob(pattern)
	sort.Strings(files)
	var out strings.Builder
	out.WriteString(beginMark + "\n")
	for _, file := range files {
		rel, _ := filepath.Rel(home, file)
		fmt.Fprintf(&out, "@%s\n", rel)
	}
	out.WriteString(endMark + "\n")
	return out.String()
}

// writeLocal puts the keel block at the top of the home's CLAUDE.local.md, or
// replaces the existing block where it is. The rest of the file, whether the
// owner's text or the agent's from before an import, is left as it was.
func writeLocal(home, name string, dry bool) (string, error) {
	block := keelBlock(home)
	file := filepath.Join(home, "CLAUDE.local.md")
	raw, err := os.ReadFile(file)
	var text string
	switch {
	case os.IsNotExist(err):
		text = "# " + name + "\n\n" + block
	case err != nil:
		return "", err
	default:
		old := string(raw)
		beginAt := strings.Index(old, beginMark)
		endAt := strings.Index(old, endMark)
		if beginAt >= 0 && endAt > beginAt {
			after := old[endAt+len(endMark):]
			rest := strings.TrimPrefix(after, "\n")
			text = old[:beginAt] + block + rest
		} else {
			text = block + "\n" + old
		}
	}
	if dry {
		return text, nil
	}
	return text, os.WriteFile(file, []byte(text), 0o644)
}

// makeRecord creates an agent's record: its directories, a config.yml naming
// its memory, and a placeholder HELLO.md for the owner to write. It also makes
// the home's scratch/ and memory/ directories. A dry run does nothing.
func (vorrh Vorrh) makeRecord(agent Agent, dry bool) error {
	if dry {
		return nil
	}
	for _, dir := range recordDirs {
		err := os.MkdirAll(filepath.Join(agent.data, dir), 0o755)
		if err != nil {
			return err
		}
	}
	config := filepath.Join(agent.data, "keel", "config.yml")
	if _, err := os.Stat(config); err != nil {
		text := "# keel's config for " + agent.name + ". trees: the " +
			"git working trees receipt searches;\n# memory: the " +
			"auto-memory directory the handshake measures.\n" +
			"owner: " + vorrh.owner() + "\n" +
			"agent: " + agent.name + "\n" +
			"memory: " + filepath.Join(agent.home, "memory") +
			"\ntrees:\n  - " + agent.home + "\n"
		err := os.WriteFile(config, []byte(text), 0o644)
		if err != nil {
			return err
		}
	}
	hello := filepath.Join(agent.data, "wake", "HELLO.md")
	if _, err := os.Stat(hello); err != nil {
		err := os.WriteFile(hello, []byte(agent.placeholderHello()),
			0o644)
		if err != nil {
			return err
		}
	}
	if err := makeScratch(agent.home); err != nil {
		return err
	}
	return os.MkdirAll(filepath.Join(agent.home, "memory"), 0o755)
}

// scratchIgnore is the .gitignore line that keeps the home's scratch directory
// out of the repository.
const scratchIgnore = "/scratch/"

// makeScratch creates the home's scratch directory, which is for the agent and
// never committed, and ensures .gitignore lists it. An existing .gitignore
// keeps its lines and gains this one. A new one also ignores .DS_Store.
func makeScratch(home string) error {
	err := os.MkdirAll(filepath.Join(home, "scratch"), 0o755)
	if err != nil {
		return err
	}
	ignore := filepath.Join(home, ".gitignore")
	raw, err := os.ReadFile(ignore)
	text := string(raw)
	if os.IsNotExist(err) {
		text = ".DS_Store\n"
	} else if err != nil {
		return err
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == scratchIgnore {
			return nil
		}
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return os.WriteFile(ignore, []byte(text+scratchIgnore+"\n"), 0o644)
}

// sumsFile returns the path of an agent's skel sums.
func sumsFile(agent Agent) string {
	return filepath.Join(agent.data, "keel", "skel.sums")
}

// lay applies the vorrh's skel, then the neighborhood's, then keel's own doc to
// a home, and rewrites the keel block. The doc is overwritten even without
// force.
func (vorrh Vorrh) lay(agent Agent, doc func(Agent) string, sums sumSet,
	force, dry bool) ([]Change, error) {
	tokens := agent.tokens(vorrh)
	dst := agent.home
	changes, err := install(vorrh.skel(), dst, tokens, sums, force, dry)
	if err != nil {
		return changes, err
	}
	if agent.hood != "" {
		hood := vorrh.hoodSkel(agent.hood)
		more, err := install(hood, dst, tokens, sums, force, dry)
		changes = append(changes, more...)
		if err != nil {
			return changes, err
		}
	}
	if doc != nil {
		rel := filepath.Join(".claude", "keel", "keel.md")
		change, err := place(filepath.Join(dst, rel),
			[]byte(fill(doc(agent), tokens)), rel, sums, true, dry)
		if err != nil {
			return changes, err
		}
		changes = append(changes, change)
	}
	if !dry {
		if err := sums.write(sumsFile(agent)); err != nil {
			return changes, err
		}
	}
	_, err = writeLocal(agent.home, agent.name, dry)
	return changes, err
}

// check validates what every command that creates an agent requires.
func (vorrh Vorrh) check(name, hood string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%q is not a name: lowercase letters, "+
			"digits and dashes, starting with a letter", name)
	}
	if hood != "" {
		if _, err := os.Stat(vorrh.Hood(hood)); err != nil {
			return fmt.Errorf("no neighborhood %s: keel "+
				"create-neighborhood %s first", hood, hood)
		}
	}
	if _, ok := vorrh.find(name); ok {
		return fmt.Errorf("%s is already registered; keel "+
			"update-agent-homes brings it up to date", name)
	}
	return nil
}

// empty reports whether dir has no entries or cannot be read.
func empty(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err != nil || len(entries) == 0
}

// AddSession creates a new home. The home must be absent or empty. Otherwise it
// returns ErrNotEmpty, and the existing home should be imported instead.
func (vorrh Vorrh) AddSession(name, hood string, doc func(Agent) string,
	now time.Time, dry bool) (Agent, []Change, error) {
	if err := vorrh.check(name, hood); err != nil {
		return Agent{}, nil, err
	}
	if err := needSigner(); err != nil {
		return Agent{}, nil, err
	}
	agent := Agent{name: name, hood: hood, home: vorrh.home(name, hood),
		data: vorrh.data(name, hood), created: now}
	if !empty(agent.home) {
		return agent, nil, errNotEmpty
	}
	if err := vorrh.makeRecord(agent, dry); err != nil {
		return agent, nil, err
	}
	changes, err := vorrh.lay(agent, doc, sumSet{}, false, dry)
	if err != nil || dry {
		return agent, changes, err
	}
	if err := vorrh.register(agent); err != nil {
		return agent, changes, err
	}
	return agent, changes, initRepo(agent)
}

// Update applies the skel to a registered agent's home again.
func (vorrh Vorrh) Update(agent Agent, doc func(Agent) string, force,
	dry bool) ([]Change, error) {
	if err := needSigner(); err != nil {
		return nil, err
	}
	if err := vorrh.makeRecord(agent, dry); err != nil {
		return nil, err
	}
	changes, err := vorrh.lay(agent, doc, readSums(sumsFile(agent)),
		force, dry)
	if err != nil {
		return changes, err
	}
	return append(changes, repoIdentity(agent, dry)...), nil
}

// repoIdentity sets the home repository's git identity to what a new home would
// get. This is needed because the skel's git config cannot override a setting
// in the repository's own config. It returns one change per setting that
// differed, and none if the home has no repository.
func repoIdentity(agent Agent, dry bool) []Change {
	if !isRepo(agent.home) {
		return nil
	}
	var changes []Change
	for _, pair := range identity(agent, signer()) {
		raw, _ := exec.Command("git", "-C", agent.home, "config",
			"--local", pair[0]).Output()
		if strings.TrimSpace(string(raw)) == pair[1] {
			continue
		}
		what := "updated"
		if !dry {
			err := Git(agent.home, "config", pair[0], pair[1])
			if err != nil {
				what = "conflict: " + err.Error()
			}
		}
		changes = append(changes,
			Change{".git/config " + pair[0], what})
	}
	return changes
}

// isRepo reports whether dir has its own git repository.
func isRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// Import brings in an existing agent. It copies the home (never moves it) to
// the new location, and the record too if one is given. It applies the skel but
// keeps the home's own files, apart from keel's doc and the keel block, and
// reports the conflicts.
//
// It also compares the home's settings with the skel's, keeps the existing
// CLAUDE.local.md text below keel's block, and writes a report to
// keel/import.md in the record. Nothing at the source is changed.
func (vorrh Vorrh) Import(name, hood, from, data string,
	doc func(Agent) string, now time.Time,
	dry bool) (Agent, []Change, []Conflict, error) {
	if err := vorrh.check(name, hood); err != nil {
		return Agent{}, nil, nil, err
	}
	if err := needSigner(); err != nil {
		return Agent{}, nil, nil, err
	}
	if _, err := os.Stat(from); err != nil {
		return Agent{}, nil, nil, fmt.Errorf("nothing to import: %v",
			err)
	}
	agent := Agent{name: name, hood: hood, home: vorrh.home(name, hood),
		data: vorrh.data(name, hood), created: now}
	if !empty(agent.home) || (data != "" && !empty(agent.data)) {
		return agent, nil, nil, errNotEmpty
	}
	if !dry {
		if err := copyTree(from, agent.home); err != nil {
			return agent, nil, nil, err
		}
		if data != "" {
			if err := copyTree(data, agent.data); err != nil {
				return agent, nil, nil, err
			}
		}
	}
	conflicts := settingsConflicts(vorrh, agent)
	if err := vorrh.makeRecord(agent, dry); err != nil {
		return agent, nil, conflicts, err
	}
	changes, err := vorrh.lay(agent, doc, sumSet{}, false, dry)
	if err != nil || dry {
		return agent, changes, conflicts, err
	}
	report := importReport(agent, from, data, changes, conflicts, now)
	if err := arrive(agent, from, report, now); err != nil {
		return agent, changes, conflicts, err
	}
	if err := vorrh.register(agent); err != nil {
		return agent, changes, conflicts, err
	}
	identity, err := settleRepo(agent)
	return agent, append(changes, identity...), conflicts, err
}

// settleRepo makes sure the home has a git repository. One that came with its
// own history also has its own identity, which is replaced with the one a new
// home gets.
func settleRepo(agent Agent) ([]Change, error) {
	if err := initRepo(agent); err != nil {
		return nil, err
	}
	return repoIdentity(agent, false), nil
}

// copyTree copies a directory, keeping symlinks as symlinks and file modes.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry,
		err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, info.Mode().Perm())
	})
}

// settingsConflicts compares the vorrh skel's settings.json, filled in for the
// agent, with the imported home's settings files. It reports each top-level key
// and each hook event that both set to different values.
func settingsConflicts(vorrh Vorrh, agent Agent) []Conflict {
	raw, err := os.ReadFile(filepath.Join(vorrh.skel(), ".claude",
		"settings.json"))
	if err != nil {
		return nil
	}
	var skel map[string]any
	filled := []byte(fill(string(raw), agent.tokens(vorrh)))
	if json.Unmarshal(filled, &skel) != nil {
		return nil
	}
	var conflicts []Conflict
	for _, name := range []string{"settings.json", "settings.local.json"} {
		file := filepath.Join(agent.home, ".claude", name)
		theirsRaw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var theirs map[string]any
		if json.Unmarshal(theirsRaw, &theirs) != nil {
			conflicts = append(conflicts, Conflict{file: name,
				key: "(whole file)", theirs: "not json"})
			continue
		}
		conflicts = append(conflicts, compare(name, skel, theirs)...)
	}
	return conflicts
}

// compare compares two settings objects key by key.
func compare(file string, skel, theirs map[string]any) []Conflict {
	var out []Conflict
	keys := make([]string, 0, len(skel))
	for key := range skel {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		mine, ok := theirs[key]
		if !ok || reflect.DeepEqual(mine, skel[key]) {
			continue
		}
		if key == "hooks" {
			hooks := hookConflicts(file, skel[key], mine)
			out = append(out, hooks...)
			continue
		}
		out = append(out, Conflict{file: file, key: key,
			theirs: brief(mine), skel: brief(skel[key])})
	}
	return out
}

// hookConflicts lists the hook events both sides set differently.
func hookConflicts(file string, skel, theirs any) []Conflict {
	skelHooks, _ := skel.(map[string]any)
	theirHooks, _ := theirs.(map[string]any)
	var out []Conflict
	events := make([]string, 0, len(skelHooks))
	for event := range skelHooks {
		events = append(events, event)
	}
	sort.Strings(events)
	for _, event := range events {
		if mine, ok := theirHooks[event]; ok &&
			!reflect.DeepEqual(mine, skelHooks[event]) {
			out = append(out, Conflict{file: file,
				key: "hooks." + event, theirs: brief(mine),
				skel: brief(skelHooks[event])})
		}
	}
	return out
}

// brief formats a setting's value as one short line.
func brief(value any) string {
	raw, _ := json.Marshal(value)
	text := string(raw)
	if len(text) > 120 {
		text = text[:117] + "..."
	}
	return text
}

// importReport builds the report Import writes into the record.
func importReport(agent Agent, from, data string, changes []Change,
	conflicts []Conflict, now time.Time) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# import of %s, %s\n\ncopied %s to %s", agent.name,
		now.Format("2006-01-02 15:04 MST"), from, agent.home)
	if data != "" {
		fmt.Fprintf(&out, ", and %s to %s", data, agent.data)
	}
	out.WriteString(". nothing at the source was changed; retiring it is " +
		"hers.\n\n## settings both sides set, to different values\n\n")
	if len(conflicts) == 0 {
		out.WriteString("none.\n")
	}
	for _, conflict := range conflicts {
		fmt.Fprintf(&out, "- %s %s\n  theirs: %s\n  skel:   %s\n",
			conflict.file, conflict.key, conflict.theirs,
			conflict.skel)
	}
	out.WriteString("\nthe home's own files were kept; the skel's " +
		"version of each is not installed until she resolves it " +
		"(keel update-agent-homes --force overwrites).\n\n" +
		"## files\n\n")
	for _, change := range changes {
		fmt.Fprintf(&out, "- %s: %s\n", change.path, change.what)
	}
	out.WriteString("\nthe home's CLAUDE.local.md keeps its words below " +
		"keel's block; read the two together once for rules that " +
		"disagree, which keel cannot see.\n")
	return out.String()
}

// CreateNeighborhood creates a neighborhood: a skel overlay, a homes directory
// and a readme.
func (vorrh Vorrh) CreateNeighborhood(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%q is not a name", name)
	}
	dir := vorrh.Hood(name)
	if !empty(dir) {
		return fmt.Errorf("%s exists and is not empty", dir)
	}
	for _, sub := range []string{"config/skel", "homes"} {
		err := disk.MkdirAll(filepath.Join(dir, sub), 0o755)
		if err != nil {
			return err
		}
	}
	return disk.WriteFile(filepath.Join(dir, "README.md"),
		[]byte(hoodReadme(name)), 0o644)
}

// hoodReadme returns the readme for a new neighborhood.
func hoodReadme(name string) string {
	return "# " + name + "\n\na neighborhood of the vorrh: agents " +
		"with their own set of configs.\n\n    config/skel/  laid " +
		"over the vorrh's skel for every home here\n    homes/NAME/" +
		"   an agent's home: keel add-session NAME --neighborhood " +
		name + "\n\nits agents' records are data/" + name +
		"/NAME in the vorrh.\n"
}

// RemoveNeighborhood deletes a neighborhood that holds only what creating it
// made: no registered agent, home, skel file or record, and an unedited readme.
// With dry set, it only checks whether it would.
//
// Otherwise it refuses and lists what the neighborhood holds. This makes a
// mistyped name easy to undo without risking anything else.
func (vorrh Vorrh) RemoveNeighborhood(name string, dry bool) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%q is not a name", name)
	}
	dir := vorrh.Hood(name)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("no neighborhood %s at %s", name, dir)
	}
	held, err := vorrh.hoodHolds(name)
	if err != nil {
		return err
	}
	if len(held) > 0 {
		return fmt.Errorf("%s is not empty, so it stays: %s", name,
			strings.Join(held, "; "))
	}
	if dry {
		return nil
	}
	return os.RemoveAll(dir)
}

// onlySkel reports whether a neighborhood's config directory is empty or holds
// only its skel directory.
func onlySkel(config string) bool {
	entries, _ := os.ReadDir(config)
	for _, entry := range entries {
		if entry.Name() != "skel" || !entry.IsDir() {
			return false
		}
	}
	return true
}

// hoodHolds describes everything in a neighborhood that creating it did not
// make, one phrase for each.
func (vorrh Vorrh) hoodHolds(name string) ([]string, error) {
	agents, err := vorrh.Agents()
	if err != nil {
		return nil, err
	}
	var held []string
	for _, agent := range agents {
		if agent.hood == name {
			held = append(held, agent.name+" is registered in it")
		}
	}
	dir := vorrh.Hood(name)
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		switch entry.Name() {
		case "README.md", "config", "homes":
		default:
			held = append(held, entry.Name()+" is in it")
		}
	}
	readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err == nil && string(readme) != hoodReadme(name) {
		held = append(held, "its README.md has been edited")
	}
	if !onlySkel(filepath.Join(dir, "config")) ||
		!empty(vorrh.hoodSkel(name)) {
		held = append(held, "its config has files in it")
	}
	if !empty(filepath.Join(dir, "homes")) {
		held = append(held, "its homes directory has something in it")
	}
	records := filepath.Join(vorrh.root, "data", name)
	if _, err := os.Stat(records); err == nil {
		held = append(held, "data/"+name+" holds records")
	}
	return held, nil
}
