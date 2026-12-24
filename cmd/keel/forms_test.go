package main

// The command lines in use are run through the built keel and fence on made-up
// records, and compared with testdata/forms.golden, which was recorded before
// keel moved to puzzlemouth. Agents' hooks call these commands, so any change
// in behavior here affects running agents.
//
// KEEL_RECORD_FORMS=1 go test -run TestCommandForms re-records the forms that
// are listed as changed. The original recording is never rewritten.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

const formsSession = "made-up-session-0001"

const formsTranscript = `{"type":"user","timestamp":"2026-10-08T07:03:00.000Z","message":{"role":"user","content":"please keep the build read-only"}}
{"type":"assistant","timestamp":"2026-10-08T07:03:30.000Z","message":{"role":"assistant","content":[{"type":"text","text":"I will keep it read-only."},{"type":"tool_use","id":"t1","name":"Write","input":{"file_path":"/made/up/notes.md","content":"x"}}]}}
{"type":"user","timestamp":"2026-10-08T07:03:40.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T08:00:00.000Z","compactMetadata":{"trigger":"manual"}}
{"type":"user","timestamp":"2026-10-08T08:00:02.000Z","message":{"role":"user","content":"This session is being continued from a previous conversation. Summary."}}
{"type":"user","timestamp":"2026-10-08T08:01:00.000Z","message":{"role":"user","content":"thanks, rose bed perfect"}}
{"type":"assistant","timestamp":"2026-10-08T08:01:30.000Z","message":{"role":"assistant","content":[{"type":"text","text":"Twelve packages built, lint clean."}]}}
{"type":"user","timestamp":"2026-10-08T08:20:00.000Z","message":{"role":"user","content":"now write the notes file and tell me what changed, and keep it short"}}
{"type":"assistant","timestamp":"2026-10-08T08:21:00.000Z","message":{"role":"assistant","content":[{"type":"text","text":"Done. The notes file has the three changes."}]}}
`

// form is one command line.
type form struct {
	// bin defaults to "keel". dir is relative to the made-up world.
	bin, dir, stdin string
	env             []string
	args            []string
}

// formsWorld is a made-up machine: a home, a record, a vorrh and the
// binaries.
type formsWorld struct {
	t    *testing.T
	at   string
	base []string
}

// write puts a file in the world.
func (world formsWorld) write(name, body string) {
	world.t.Helper()
	path := filepath.Join(world.at, name)
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err == nil {
		err = os.WriteFile(path, []byte(body), 0o644)
	}
	if err != nil {
		world.t.Fatal(err)
	}
}

// mangle turns a path into the folder name the harness uses for it.
func mangle(path string) string {
	return regexp.MustCompile(`[^A-Za-z0-9-]`).ReplaceAllString(path, "-")
}

// transcript puts the made-up transcript where the harness would keep it for
// a working directory.
func (world formsWorld) transcript(dir, session string) {
	mangled := mangle(filepath.Join(world.at, dir))
	world.write(filepath.Join("projects", mangled, session+".jsonl"),
		formsTranscript)
}

// binaries holds keel and fence, built once and shared by every world.
var binaries struct {
	once sync.Once
	all  map[string][]byte
	err  error
}

func buildBinaries() {
	dir, err := os.MkdirTemp("", "keel-forms-bin-")
	if err != nil {
		binaries.err = err
		return
	}
	defer os.RemoveAll(dir)
	build := exec.Command("go", "build", "-o", dir+string(filepath.Separator),
		".", "../fence")
	if out, err := build.CombinedOutput(); err != nil {
		binaries.err = fmt.Errorf("build: %w\n%s", err, out)
		return
	}
	binaries.all = map[string][]byte{}
	for _, name := range []string{"keel", "fence"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		binaries.all[name] = raw
		binaries.err = errors.Join(binaries.err, err)
	}
}

func newFormsWorld(t *testing.T) formsWorld {
	t.Helper()
	at, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	world := formsWorld{t: t, at: at}
	binaries.once.Do(buildBinaries)
	if binaries.err != nil {
		t.Fatal(binaries.err)
	}
	for name, built := range binaries.all {
		world.write(filepath.Join("bin", name), string(built))
		if err := os.Chmod(filepath.Join(at, "bin", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	world.base = []string{
		"HOME=" + at + "/home",
		"PATH=" + at + "/bin:/usr/bin:/bin",
		"KEEL_PROJECTS=" + at + "/projects",
		"KEEL_OLLAMA=http://127.0.0.1:9",
		"GIT_CONFIG_NOSYSTEM=1",
	}
	world.write("home/.gitconfig", "[user]\n\tname = Sam Owner\n"+
		"\temail = sam@example.invalid\n[init]\n\tdefaultBranch = main\n")
	world.write("proj/.keep", "")
	world.write("rec/wake/HELLO.md", "# hello\n\nread the handoff.\n")
	world.write("vorrh/config/skel/.claude/settings.json", `{"env":{}}`+"\n")
	world.write("vorrh/config/owner", "sam\n")
	// A home whose pzm config cannot be read.
	world.write("badhome/.config/pzm/config", "no-such-key 1\n")
	world.write("lore.md", "you keep the accounts.\n")
	world.write("finance.md", "finance keeps books.\n")
	world.write("old/.claude/settings.json", `{"env":{"A":"1"}}`+"\n")
	world.write("guarded/.keep", "")
	world.write("roots", at+"/guarded\n")
	world.write("musts", "must greeting :: echo hello-from-a-must\n"+
		"must broken :: exit 3\n")
	world.write("codex-env.json", `{"KEEL_ROOT":"`+at+`/rec/data"}`+"\n")
	world.transcript("proj", formsSession)
	world.transcript("vorrh/homes/quill",
		"made-up-quill-0001")
	return world
}

// sized matches the wake page's reported size.
var sized = regexp.MustCompile(`builds \(\d+ characters\)`)

// stamps replace the parts of the output that differ between runs.
var stamps = []struct {
	of   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(:\d{2})?(\.\d+)?` +
		`(Z|[+-]\d{2}:\d{2})?( P[SD]T)?`), "TIME"},
	{regexp.MustCompile(`\d{8}-\d{6}`), "STAMP"},
	{regexp.MustCompile(`(Mon|Tue|Wed|Thu|Fri|Sat|Sun) `), "DAY "},
	{regexp.MustCompile(`\d{4}-\d{2}-\d{2}`), "DATE"},
	{regexp.MustCompile(`\d+(\.\d+)? ?(min|h|m|days) ago`), "AGO"},
	{regexp.MustCompile(`\d{2}:\d{2} local`), "CLOCK local"},
	// The wake page's size includes the made-up world's path, whose
	// length varies.
	{sized, "builds (N characters)"},
}

// run runs a form and returns what it did, with the parts that vary between
// runs replaced.
func (world formsWorld) run(each form) string {
	bin := each.bin
	if bin == "" {
		bin = "keel"
	}
	place := func(text string) string {
		return strings.ReplaceAll(text, "$T", world.at)
	}
	args := make([]string, len(each.args))
	for i, arg := range each.args {
		args[i] = place(arg)
	}
	command := exec.Command(filepath.Join(world.at, "bin", bin), args...)
	dir := each.dir
	if dir == "" {
		dir = "proj"
	}
	command.Dir = filepath.Join(world.at, dir)
	command.Env = append([]string{}, world.base...)
	for _, set := range each.env {
		command.Env = append(command.Env, place(set))
	}
	command.Stdin = strings.NewReader(place(each.stdin))
	var out, errs bytes.Buffer
	command.Stdout, command.Stderr = &out, &errs
	code := 0
	err := command.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		world.t.Error(err)
	}
	text := fmt.Sprintf("exit %d\n--- out\n%s--- err\n%s", code,
		out.String(), errs.String())
	text = strings.ReplaceAll(text, world.at, "$T")
	text = strings.ReplaceAll(text, mangle(world.at), "$M")
	for _, stamp := range stamps {
		text = stamp.of.ReplaceAllString(text, stamp.with)
	}
	return text
}

// line is the form's name in the golden file.
func (each form) line() string {
	words := []string{each.bin}
	if each.bin == "" {
		words[0] = "keel"
	}
	words = append(words, each.args...)
	line := strings.Join(words, " ")
	if each.dir != "" {
		line = "(in " + each.dir + ") " + line
	}
	if len(each.env) > 0 {
		line = strings.Join(each.env, " ") + " " + line
	}
	if each.stdin != "" {
		line += " < " + each.stdin
	}
	return line
}

// forms returns the command lines in order: later ones read what earlier ones
// wrote.
func forms() []form {
	root := []string{"KEEL_ROOT=$T/rec/data"}
	vorrh := []string{"KEEL_VORRH=$T/vorrh"}
	rec := func(stdin string, args ...string) form {
		return form{env: root, stdin: stdin, args: args}
	}
	in := func(dir, stdin string, args ...string) form {
		return form{env: vorrh, dir: dir, stdin: stdin, args: args}
	}
	v := func(args ...string) form { return in("", "", args...) }
	home := "vorrh/homes/quill"
	call := func(event string) string {
		return `{"session_id":"` + formsSession + `","hook_event_name":"` +
			event + `","tool_name":"Write","tool_use_id":"t9",` +
			`"cwd":"$T/vorrh/homes/quill","tool_input":{"file_path":` +
			`"$T/vorrh/homes/quill/notes.md"}}`
	}
	all := []form{
		{args: nil}, {args: []string{"help"}}, {args: []string{"--help"}},
		{args: []string{"-h"}}, {args: []string{"help-claude"}},
		{args: []string{"--help-claude"}}, {args: []string{"--age"}},
		{args: []string{"frobnicate"}},
		rec("", "status"),
		{args: []string{"--root", "$T/rec/data", "status"}},
		{args: []string{"--root=$T/rec/data", "status"}},
		{args: []string{"--root", "$T/rec/data", "--session", formsSession,
			"--projects", "$T/projects", "status"}},
		rec("", "--transcript", "$T/nowhere.jsonl", "status"),
		rec("", "--codex-home", "$T/codex", "--config", "$T/none", "status"),
		{env: []string{"KEEL_ROOT=$T/rec/data", "KEEL_SID=" + formsSession},
			args: []string{"status"}},
		{args: []string{"--root"}},
		{args: []string{"--root", "$T/rec/data"}},
		rec("", "status", "extra"),
		rec("", "wake"),
		rec("", "check"),
		rec("", "themes"),
		rec("", "themes", "open", "build", "the build stays read-only"),
		rec("", "themes", "touch", "build", "twelve", "packages", "built"),
		rec("", "themes", "list"),
		rec("", "themes", "show", "build"),
		rec("", "themes", "find", "read-only"),
		rec("", "themes", "wake"),
		rec("", "themes", "wake", "--budget", "500"),
		rec("", "themes", "wake", "--budget"),
		rec("", "themes", "bogus"),
		rec("", "windows", "--list"),
		rec("", "seam"),
		rec("", "windows"),
		rec("", "now"),
		rec("", "write", "1"),
		rec("", "write"),
		rec("", "write", "x"),
		rec("", "current"),
		rec("", "show"),
		rec("", "replies"),
		rec("", "seams"),
		rec("", "weight"),
		rec("", "weight", "1"),
		rec("", "weight", "--all"),
		rec("", "touched", "notes.md"),
		rec("", "receipt", "2026-10-08 00:00", "2026-10-08 02:00"),
		rec("", "handshake"),
		rec("", "handshake", "answer", "one", "two", "three"),
		rec("", "ask", "read-only", "build"),
		rec("", "ask"),
		{env: []string{"KEEL_ROOT=$T/rec/data", "KEEL_CONFIG=$T/musts"},
			args: []string{"wake"}},
		rec("", "themes", "close", "build"),
		// The hooks.
		rec(`{"source":"startup"}`, "wake", "--hook"),
		rec(`{"source":"resume"}`, "wake", "--hook"),
		rec("", "wake", "--hook"),
		rec(`{"session_id":"`+formsSession+`"}`, "seam", "--hook"),
		rec(`{"session_id":"some-other-session"}`,
			"seam", "--hook"),
		rec(`{}`, "seam", "--hook"),
		rec(`{"source":"compact"}`, "handshake", "--hook"),
		rec(`{"hook_event_name":"SessionStart","source":"startup"}`,
			"codex-hook"),
		{stdin: `{"hook_event_name":"SessionStart","source":"startup"}`,
			args: []string{"codex-hook", "--env", "$T/codex-env.json"}},
		rec(`not json`, "codex-hook"),
		rec("", "codex-hook", "extra"),
		rec("", "codex-hook", "--env"),
		// The vorrh commands.
		v("add-session", "quill"),
		v("add-session", "quill"),
		v("add-session"),
		v("add-session", "a", "b"),
		v("add-session", "--bogus"),
		v("add-session", "dry", "--dry-run"),
		v("add-session", "--dry-run", "dry", "--lore", "$T/lore.md"),
		v("lore", "quill", "$T/lore.md"),
		v("lore", "quill", "$T/finance.md"),
		v("lore", "quill", "$T/finance.md", "--replace", "--dry-run"),
		v("create-neighborhood", "finance"),
		v("add-session", "penny", "--neighborhood", "finance"),
		v("lore", "--neighborhood", "finance", "$T/finance.md"),
		v("update-agent-homes"),
		v("update-agent-homes", "quill", "--dry-run"),
		v("update-agent-homes", "--force"),
		v("remove-neighborhood", "finance"),
		v("remove-neighborhood", "nothere", "--dry-run"),
		v("integrity", "quill"),
		v("integrity"),
		v("import-agent", "older", "--from", "$T/old", "--dry-run"),
		v("import-agent", "older", "--from", "$T/old"),
		in(home, "", "status"),
		in(home, call("PreToolUse"), "log", "--hook"),
		in(home, call("PostToolUse"), "commit", "--hook"),
		in(home, call("PostToolUse"), "log", "--hook"),
		in(home, "not json", "log", "--hook"),
		in(home, "not json", "commit", "--hook"),
		in(home, `{"hook_event_name":"SessionStart","source":"startup"}`,
			"codex-hook"),
		in(home, call("PreToolUse"), "codex-hook"),
		in(home, "", "digest", "cutall"),
		in(home, "", "digest", "index"),
		in(home, "", "digest", "outline", "--name", "quill", "--voice",
			"quill", "--asker", "sam"),
		in(home, "", "digest", "seams", "--chars", "40"),
		in(home, "", "digest", "cut", "2026-10-08 00:00",
			"2026-10-08 02:00", "--out", "$T/cut.md"),
		in(home, "", "digest", "stats", "$T/cut.md"),
		in(home, "", "digest", "cut", "00:00", "02:00", "--day",
			"2026-10-08"),
		in(home, "", "digest"),
		in(home, "", "digest", "outline", "--chars", "3"),
		// Edge cases in argument parsing.
		rec("", "status", "--root", "$T/elsewhere"),
		rec("", "wake", "--bogus"),
		rec("", "add-session", "--help"),
		rec("", "themes", "open", "dash", "-", "a dash alone"),
		rec("", "themes", "touch", "dash", "-fixed"),
		rec("", "themes", "touch", "dash", "- a bullet"),
		rec("", "ask", "what", "does", "--hook", "do"),
		rec("", "ask", "-x"),
		rec("", "handshake", "answer", "-1", "two", "three"),
		rec("", "--root", "", "status"),
		{env: []string{"KEEL_ROOT=$T/rec/data", "HOME=$T/badhome"},
			stdin: `{"source":"startup"}`,
			args:  []string{"wake", "--hook"}},
		// fence's command line, which did not move to puzzlemouth.
		{bin: "fence", args: []string{"--roots", "$T/roots", "--log",
			"$T/fence.log"}, stdin: `{"tool_name":"Write","tool_input":` +
			`{"file_path":"$T/guarded/x"},"cwd":"$T/proj"}`},
		{bin: "fence", args: []string{"--roots", "$T/roots", "--log",
			"$T/fence.log"}, stdin: `{"tool_name":"Write","tool_input":` +
			`{"file_path":"$T/proj/x"},"cwd":"$T/proj"}`},
		{bin: "fence", env: vorrh, args: []string{"--roots", "$T/roots"},
			stdin: `{"tool_name":"Bash","tool_input":{"command":` +
				`"cat $T/guarded/x"},"cwd":"$T/proj"}`},
		{bin: "fence", args: []string{"--roots", "$T/roots", "--show"}},
		{bin: "fence", args: []string{"grants", "--grants", "$T/grants"}},
		{bin: "fence", args: []string{"--age"}},
		{bin: "fence", args: []string{"frobnicate"}},
	}
	return all
}

// named matches the command name pzm adds to an error, which keel did not.
var named = regexp.MustCompile(`(?m)^keel [a-z-]+: `)

// unnamed removes that command name from stderr. Every error differs from the
// recording in this way.
func unnamed(got string) string {
	out, errs, _ := strings.Cut(got, "--- err\n")
	return out + "--- err\n" + named.ReplaceAllString(errs, "keel: ")
}

// changed lists the forms whose behavior could not be kept, each with the
// reason. Their output now is in testdata/forms.changed.golden. Every other
// form behaves as before, except that errors say "keel VERB:" for "keel:".
var changed = map[string]string{
	"keel":                                 "pzm makes the help",
	"keel help":                            "pzm makes the help",
	"keel --help":                          "pzm makes the help",
	"keel -h":                              "pzm makes the help",
	"keel help-claude":                     "the text is reworded",
	"keel --help-claude":                   "the text is reworded",
	"fence frobnicate":                     "the usage it ends with is reworded",
	"keel --age":                           "--age is pzm's",
	"keel frobnicate":                      "pzm says there is no such verb",
	"keel --root":                          "pzm says the flag wants a value",
	"keel --root $T/rec/data":              "pzm wants a verb after a flag",
	recorded + "keel themes wake --budget": "a flag wants its value",
	recorded + "keel codex-hook --env":     "a flag wants its value",
	recorded + "keel wake --bogus":         "an unknown flag is refused",
	recorded + "keel add-session --help":   "--help is the verb's page",
	recorded + "keel themes touch dash -fixed": "a word led by - wants -- " +
		"before it",
	recorded + "keel themes touch dash - a bullet": "a word led by - " +
		"wants -- before it",
	recorded + "keel ask -x":         "a first word led by - wants -- before it",
	recorded + "keel --root  status": "exit 1, not 2, for an empty value",
	recorded + "keel status --root $T/elsewhere": "a global flag counts " +
		"after the verb too",
	"KEEL_VORRH=$T/vorrh keel add-session --bogus": "an unknown flag is " +
		"refused by pzm, exit 2",
	"KEEL_ROOT=$T/rec/data HOME=$T/badhome keel wake --hook < " +
		`{"source":"startup"}`: "pzm will not run with a config of its " +
		"own that will not read",
}

// recorded is the prefix in the name of a form run on the made-up record.
const recorded = "KEEL_ROOT=$T/rec/data "

// TestCommandForms runs every form and compares each with its recorded output.
func TestCommandForms(t *testing.T) {
	t.Parallel()
	before := golden(t, "testdata/forms.golden")
	after := golden(t, "testdata/forms.changed.golden")
	record := os.Getenv("KEEL_RECORD_FORMS") != ""
	var made strings.Builder
	seen := map[string]int{}
	all := forms()
	for i, got := range sideBySide(t, all) {
		name := all[i].line()
		if seen[name]++; seen[name] > 1 {
			name = fmt.Sprintf("%s (again %d)", name, seen[name])
		}
		if _, ok := before[name]; !ok {
			t.Errorf("%s: nothing was recorded", name)
		}
		want := before[name]
		if changed[name] != "" {
			if unnamed(got) == want {
				t.Errorf("%s: listed as changed, and is not", name)
			}
			made.WriteString(mark + name + "\n" + got)
			want = after[name]
		} else {
			got = unnamed(got)
		}
		if got != want && !(record && changed[name] != "") {
			t.Errorf("%s\ngot:\n%s\nwant:\n%s", name, got, want)
		}
	}
	if record {
		err := os.WriteFile("testdata/forms.changed.golden",
			[]byte(made.String()), 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}
}

// sideBySide runs the forms and returns their output in order. Vorrh forms and
// record forms share no state, so each set has its own world and the two sets
// run concurrently.
func sideBySide(t *testing.T, all []form) []string {
	t.Helper()
	got := make([]string, len(all))
	worlds := []formsWorld{newFormsWorld(t), newFormsWorld(t)}
	var running sync.WaitGroup
	for which, world := range worlds {
		running.Add(1)
		go func() {
			defer running.Done()
			for i, each := range all {
				if each.onVorrh() == (which == 1) {
					got[i] = world.run(each)
				}
			}
		}()
	}
	running.Wait()
	return got
}

// onVorrh reports whether a form runs on the vorrh.
func (each form) onVorrh() bool {
	return len(each.env) > 0 && strings.HasPrefix(each.env[0], "KEEL_VORRH=")
}

// mark starts each form in a golden file.
const mark = "\n=== "

// golden reads a recording, keyed by form name.
func golden(t *testing.T, file string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, one := range strings.Split(string(raw), mark)[1:] {
		name, body, _ := strings.Cut(one, "\n")
		want[name] = sized.ReplaceAllString(body, "builds (N characters)")
	}
	return want
}
