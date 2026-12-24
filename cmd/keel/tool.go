package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/puzzlemouth/pzm"
	"github.com/janearc/puzzlemouth/verb"
)

// keel is built on puzzlemouth (pzm). Each command is declared here once, with
// its help line, its page, its effects on the machine and its flags, and pzm
// parses the command line. pzm provides --help, --agent-help, --age and --who.

// doing holds what commands run with: a clock and a record. Tests supply
// their own.
type doing struct {
	clock func() time.Time
	// on runs a step on the record.
	on func(step func(home *paths) error) error
	// failed, if set, receives the error a command failed with.
	failed *error
}

// usual returns the doing that keel normally runs with.
func usual() doing { return doing{clock: time.Now, on: withPaths} }

// globals lists the flags every command takes and the variable each one sets.
// Setting the variable means that all code reading it, and every command a
// must runs, sees the flag.
var globals = []struct {
	name, variable string
	help           verb.Help
}{
	{"root", "KEEL_ROOT", "the record"},
	{"session", "KEEL_SID", "the session id"},
	{"transcript", "KEEL_TRANSCRIPT", "a transcript file, named outright"},
	{"projects", "KEEL_PROJECTS", "where Claude Code keeps transcripts"},
	{"codex-home", "CODEX_HOME", "Codex's home"},
	{"config", "KEEL_CONFIG", "keel's config file"},
}

// The facts about keel's commands, based on what each one does.
var (
	readsOnly = verb.NewFacts(verb.WritesNothing, verb.LeavesAlone,
		verb.ThisMachine, verb.NoOne, verb.Light)
	// readsTranscript reads a whole transcript, which can keep a core busy
	// for a few seconds.
	readsTranscript = verb.NewFacts(verb.WritesNothing, verb.LeavesAlone,
		verb.ThisMachine, verb.NoOne, verb.FullCPU)
	writesRecord = verb.NewFacts(verb.WritesTo("the agent's record"),
		verb.Changes, verb.ThisMachine, verb.NoOne, verb.Light)
	writesFromTranscript = verb.NewFacts(
		verb.WritesTo("the agent's record"), verb.Changes,
		verb.ThisMachine, verb.NoOne, verb.FullCPU)
	// wakes writes to the record, and deletes the arrival mark on an
	// imported agent's first resume. A must can run any command.
	wakes = verb.NewFacts(verb.WritesTo("the record, and what a must does"),
		verb.Deletes, verb.ThisMachine, verb.NoOne, verb.Light)
	// asks sends lines of the record to the model server at KEEL_OLLAMA,
	// which may be on another machine.
	asks = verb.NewFacts(verb.WritesTo("the agent's record"), verb.Changes,
		verb.Outside, verb.NoOne, verb.FullGPU)
	logs = verb.NewFacts(
		verb.WritesTo("the record's calls, or the vorrh's"),
		verb.Changes, verb.ThisMachine, verb.NoOne, verb.Light)
	commits = verb.NewFacts(
		verb.WritesTo("git commits in home and vorrh"), verb.Changes,
		verb.ThisMachine, verb.NoOne, verb.Light)
	digests = verb.NewFacts(verb.WritesTo("the vorrh's digests, or --out"),
		verb.Changes, verb.ThisMachine, verb.NoOne, verb.FullCPU)
	// carves and laysLore may make signed commits as the owner, which the
	// owner's ssh agent may ask to approve.
	carves = verb.NewFacts(verb.WritesTo("the vorrh's homes and records"),
		verb.Changes, verb.ThisMachine, verb.Confirmation, verb.Light)
	updatesHomes = verb.NewFacts(verb.WritesTo("every home, as commits"),
		verb.Changes, verb.ThisMachine, verb.Confirmation, verb.Light)
	laysLore = verb.NewFacts(verb.WritesTo("a home or a neighborhood"),
		verb.Changes, verb.ThisMachine, verb.Confirmation, verb.Light)
	makes = verb.NewFacts(verb.WritesTo("the vorrh's neighborhoods"),
		verb.LeavesAlone, verb.ThisMachine, verb.NoOne, verb.Light)
	removes = verb.NewFacts(verb.WritesTo("the vorrh's neighborhoods"),
		verb.Deletes, verb.ThisMachine, verb.NoOne, verb.Light)
)

// hook is the --hook flag of commands that hooks run.
var hook = pzm.Switch("hook", verb.NoShort,
	"run as a hook, with its payload on stdin")

// value declares a flag that takes a value.
func value(name verb.Name, help verb.Help) pzm.Flag {
	return pzm.Value(name, verb.NoShort, help)
}

// declaring holds the tool that commands are declared on.
type declaring struct {
	tool *pzm.Tool
	do   doing
}

// verb declares one command. Before it runs, the global flags set their
// variables, and with --dry-run writes are reported instead of made.
func (d declaring) verb(name verb.Name, help verb.Help, facts verb.Facts,
	run pzm.Do, flags ...pzm.Flag) {
	example := verb.Example("Example_" + strings.ReplaceAll(string(name),
		"-", ""))
	d.tool.Declare(pzm.NewCommand(name, help, pages[string(name)], example,
		facts, func(call pzm.Call) error {
			err := d.ran(call, run)
			if d.do.failed != nil {
				*d.do.failed = err
			}
			return err
		}).WithFlags(flags...))
}

// ran runs a command with the flags it was given.
func (d declaring) ran(call pzm.Call, run pzm.Do) error {
	for _, global := range globals {
		if !call.Given(global.name) {
			continue
		}
		given := call.Value(global.name)
		if given == "" {
			return fmt.Errorf("--%s needs a value", global.name)
		}
		if err := os.Setenv(global.variable, given); err != nil {
			return err
		}
	}
	if call.DryRun() {
		defer disk.Dry(call.Out())()
	}
	return run(call)
}

// record wraps a step on the record as a command.
func (d declaring) record(step func(home *paths, call pzm.Call) error) pzm.Do {
	return func(call pzm.Call) error {
		return d.do.on(func(home *paths) error {
			return step(home, call)
		})
	}
}

// printed wraps a command that only prints from the record.
func (d declaring) printed(print func(*paths, io.Writer) error) pzm.Do {
	return d.record(func(home *paths, call pzm.Call) error {
		return print(home, call.Out())
	})
}

// keelTool builds keel as a pzm tool.
func keelTool(do doing) *pzm.Tool {
	tool := pzm.New("keel", "an agent's own record of its sessions",
		pzm.Build(build), pzm.Built(built), pzm.Who(who),
		pzm.Sessions(sids))
	tool.LegacyUnpaced()
	flags := make([]pzm.Flag, len(globals))
	for i, global := range globals {
		flags[i] = value(verb.Name(global.name), global.help)
	}
	tool.Flags(flags...)
	d := declaring{tool: tool, do: do}
	d.reading()
	d.keeping()
	d.hooks()
	d.carving()
	return tool
}

// reading declares the commands that answer from the record.
func (d declaring) reading() {
	d.verb("status", "show the current session and the state of its record",
		readsTranscript, func(call pzm.Call) error {
			return status(call.Out())
		})
	d.verb("wake", "print what a session should read first", wakes,
		d.record(func(home *paths, call pzm.Call) error {
			if call.On("hook") {
				source := hookSource(call.In())
				return wakeHook(home, source, call.Out())
			}
			return wake(home, call.Out())
		}), hook)
	d.verb("check", "check the handoff before a compaction or clear",
		readsTranscript, d.printed(check))
	d.verb("integrity", "check that an agent is ready to start", readsOnly,
		func(call pzm.Call) error {
			return integrity(call.Out(), call.Args())
		})
	d.verb("touched", "list every tool call that named a path",
		readsTranscript,
		d.record(func(home *paths, call pzm.Call) error {
			return touched(home, call.Out(), call.Args(),
				d.do.clock())
		}))
	d.verb("seams", "list breaks in the session and what explains them",
		readsTranscript,
		d.record(func(home *paths, call pzm.Call) error {
			return seams(home, call.Out(), d.do.clock())
		}))
	d.verb("receipt", "show what a span of time left on disk", readsOnly,
		d.record(func(home *paths, call pzm.Call) error {
			return receiptWords(home, call.Out(), call.Args(),
				d.do.clock())
		}))
	d.verb("weight", "show the largest tool results in a window",
		readsTranscript,
		d.record(func(home *paths, call pzm.Call) error {
			which := ""
			if args := call.Args(); len(args) > 0 {
				which = args[0]
			}
			if call.On("all") {
				which = "--all"
			}
			return weight(home, call.Out(), which)
		}), pzm.Switch("all", verb.NoShort, "show every window"))
	d.verb("show", "print CURRENT.md", readsOnly,
		d.record(func(home *paths, call pzm.Call) error {
			return show(home, call.Out())
		}))
	d.verb("replies", "pair short replies with what they answered",
		readsTranscript, d.printed(replies))
}

// keeping declares the commands that maintain the record.
func (d declaring) keeping() {
	d.tool.Arguments("handshake", pzm.Text("WORDS").Optional())
	d.verb("handshake", "test what the agent still knows",
		writesFromTranscript, d.record(d.handshake), hook)
	d.verb("themes", "manage open threads", writesRecord,
		d.record(func(home *paths, call pzm.Call) error {
			budget := ""
			if call.Given("budget") {
				budget = call.Value("budget")
			}
			return themesRun(home, call.Out(), call.Args(), budget,
				d.do.clock())
		}), value("budget",
			"the most characters themes wake may print"))
	d.tool.Arguments("ask", pzm.Text("QUESTION").Optional())
	d.verb("ask", "answer a question from the record", asks,
		func(call pzm.Call) error {
			words := call.Args()
			if len(words) == 0 {
				return fmt.Errorf("ask needs a question")
			}
			return d.do.on(func(home *paths) error {
				question := strings.Join(words, " ")
				now := d.do.clock()
				return ask(home, call.Out(), question, now)
			})
		})
	d.verb("windows", "split the transcript at its compactions",
		writesFromTranscript,
		d.record(func(home *paths, call pzm.Call) error {
			return layout(home, call.Out(), call.On("list"))
		}), pzm.Switch("list", verb.NoShort,
			"show which windows exist, and write nothing"))
	d.verb("now", "write the handoff for the window in progress",
		writesFromTranscript,
		d.record(func(home *paths, call pzm.Call) error {
			return now(home, call.Out(), d.do.clock())
		}))
	d.verb("seam", "bring the record up to date before a compaction",
		writesFromTranscript, func(call pzm.Call) error {
			from := ""
			if call.On("hook") {
				var err error
				from, err = hookSession(call.In())
				if err != nil {
					return err
				}
			}
			return d.do.on(func(home *paths) error {
				return seamFor(home, call.Out(), d.do.clock(),
					from)
			})
		}, hook)
	d.verb("write", "write the handoff for a closed window",
		writesFromTranscript, d.writing)
	d.verb("current", "rebuild CURRENT.md", writesRecord,
		d.printed(current))
	d.verb("digest", "turn a transcript into something people can read",
		digests,
		d.record(d.digest),
		value("name", "the agent's name"),
		value("voice", "the name for the agent's side"),
		value("asker", "the name for the other side"),
		value("day", "the day to cut from"),
		value("out", "the file to write a cut to"),
		value("chars", "the most characters to quote from a result"))
}

// handshake implements the handshake command. "answer" files the owner's
// answers, --hook reads the session source from the hook payload, and with
// neither it is a manual handshake.
func (d declaring) handshake(home *paths, call pzm.Call) error {
	words := call.Args()
	if len(words) > 0 && words[0] == "answer" {
		return handshakeAnswer(home, call.Out(), words[1:])
	}
	source := "manual"
	if call.On("hook") {
		source = hookSource(call.In())
	}
	return handshake(home, call.Out(), source, d.do.clock())
}

// writing implements the write command. It takes a window number of at least
// 1, writes that window's handoff and rebuilds the current page.
func (d declaring) writing(call pzm.Call) error {
	words := call.Args()
	if len(words) < 1 {
		return fmt.Errorf("write needs a window number")
	}
	window, err := strconv.Atoi(words[0])
	if err != nil || window < 1 {
		return fmt.Errorf("write: %q is not a window number", words[0])
	}
	return d.do.on(func(home *paths) error {
		if err := write(home, call.Out(), window); err != nil {
			return err
		}
		return current(home, call.Out())
	})
}

// digest implements the digest command. Here the global --session flag names
// the session to read.
func (d declaring) digest(home *paths, call pzm.Call) error {
	opts := digestOpts{chars: 280, rest: call.Args()}
	if len(opts.rest) > 0 {
		opts.rest = opts.rest[1:]
	}
	for name, to := range map[string]*string{
		"name": &opts.name, "voice": &opts.voice, "asker": &opts.asker,
		"session": &opts.session, "day": &opts.day, "out": &opts.out,
	} {
		if call.Given(name) {
			*to = call.Value(name)
		}
	}
	if call.Given("chars") {
		count, err := strconv.Atoi(call.Value("chars"))
		if err != nil || count < 20 {
			return fmt.Errorf("--chars wants a number of at " +
				"least 20")
		}
		opts.chars = count
	}
	return digestRun(home, call.Out(), call.Args(), opts, d.do.clock())
}

// hooks declares the commands that only hooks run.
func (d declaring) hooks() {
	d.verb("log", "hook: save every tool call to disk", logs,
		func(call pzm.Call) error {
			return logHook(call.In(), d.do.clock())
		}, hook)
	d.verb("commit", "hook: commit what a tool call changed", commits,
		func(call pzm.Call) error {
			return commitHook(call.In(), d.do.clock())
		}, hook)
	d.verb("codex-hook", "hook: handle every hook in a Codex home", commits,
		func(call pzm.Call) error {
			env := call.Value("env")
			given := call.Given("env")
			return codexRun(call.In(), call.Out(), given, env,
				call.Args())
		}, value("env", "a JSON file of variables to set first"))
}

// give copies the named flags that were given into a carving.
func (carve *carving) give(call pzm.Call, flags ...string) {
	to := map[string]*string{
		"neighborhood": &carve.hood, "from": &carve.from,
		"data": &carve.data, "memory": &carve.memory,
		"lore": &carve.lore,
	}
	for _, flag := range flags {
		if call.Given(flag) {
			*to[flag] = call.Value(flag)
		}
	}
}

// carving declares the owner's commands for agent homes.
func (d declaring) carving() {
	neighborhood := value("neighborhood", "the agent's neighborhood")
	lore := value("lore", "text that every session reads")
	// named builds a carving from the single name given and the flags.
	named := func(call pzm.Call, flags ...string) carving {
		carve := carving{dry: call.DryRun()}
		if words := call.Args(); len(words) == 1 {
			carve.name = words[0]
		}
		carve.give(call, flags...)
		return carve
	}
	d.verb("add-session", "create a home and a record for an agent", carves,
		func(call pzm.Call) error {
			return carveHome(call.Out(),
				named(call, "neighborhood", "lore"),
				d.do.clock())
		}, neighborhood, lore)
	d.verb("update-agent-homes", "reapply the template to agent homes",
		updatesHomes, func(call pzm.Call) error {
			if len(call.Args()) > 1 {
				return fmt.Errorf("one name, got %q",
					call.Args())
			}
			carve := named(call)
			carve.force = call.On("force")
			return updateAll(call.Out(), carve)
		}, pzm.Switch("force", verb.NoShort,
			"overwrite files the home has edited"))
	d.verb("import-agent", "copy in an existing agent", carves,
		func(call pzm.Call) error {
			carve := named(call, "from", "data", "memory",
				"neighborhood", "lore")
			return importHome(call.Out(), carve, d.do.clock())
		}, value("from", "the agent's old home"),
		value("data", "its old record"),
		value("memory", "its old memory"),
		neighborhood, lore)
	// The command is lore. pzm does not allow a flag to share a command's
	// name, and two commands take --lore, so it is declared as lay-lore
	// with lore as an alias.
	d.tool.Alias("lore", "lay-lore")
	d.verb("lay-lore", "install text every session reads",
		laysLore,
		func(call pzm.Call) error {
			carve := carving{dry: call.DryRun(),
				replace: call.On("replace")}
			carve.give(call, "neighborhood")
			return layLore(call.Out(), carve, call.Args())
		}, neighborhood,
		pzm.Switch("replace", verb.NoShort, "overwrite different text"))
	d.verb("create-neighborhood",
		"create a group of agents with its own template",
		makes, func(call pzm.Call) error {
			return makeNeighborhood(call.Out(), named(call))
		})
	d.verb("remove-neighborhood", "remove an empty neighborhood",
		removes,
		func(call pzm.Call) error {
			return unmakeNeighborhood(call.Out(), named(call))
		})
}
