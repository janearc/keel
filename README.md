# keel

<!-- firehouse: top -->
![keel: agent single-session long-duration persistence and retrieval](doc/assets/banner.png)
<!-- /firehouse: top -->

keel gives a coding agent a durable record of its own sessions, so it can
pick up where it left off after its context is compacted or cleared.

## Why

When a session fills its context window, the harness replaces the history
with a summary. The summary is good at task state: files, branches, commands,
rules. It drops almost everything else, including what you said in your own
words, why a decision went the way it did, and the last exchange.

keel writes that part to disk. It reads the session transcript and produces:

- a **handoff** for each stretch of conversation, with your words verbatim
- **themes**, one file per open thread, updated in place
- commands that answer "what happened?" from the record instead of from the
  model's memory

Handoffs are built by rules, not by a model, so the same transcript always
gives the same handoff. keel works with Claude Code and Codex, and never
modifies their transcripts.

## Install

You need git and Go 1.27.3 or later. From a clone:

    go install ./cmd/keel ./cmd/fence

`keel` is the tool described here. `fence` is an optional hook that blocks
writes to files you list; see [fence/README.md](fence/README.md).

keel is developed and used on macOS. It compiles for Linux, but nobody has run
it there yet.

## Getting started

Choose a directory for the record and point `KEEL_ROOT` at it. Set this
explicitly: the default is `data/` next to the directory the binary is in,
which is rarely what you want after `go install`.

    export KEEL_ROOT=~/keel-record/data
    mkdir -p ~/keel-record/data ~/keel-record/wake
    echo '# hello' > ~/keel-record/wake/HELLO.md

`HELLO.md` is the first thing an agent reads when a session starts, so put
whatever you want it to know there. Then, from a project where you have
already had a session:

    keel status       show which session keel found and what is on disk
    keel seam         split the transcript into windows and write handoffs
    keel wake         print what a new session should read first
    keel show         print the handoffs so far

### Run it automatically

Add two hooks to `~/.claude/settings.json`:

    "hooks": {
      "SessionStart": [
        { "hooks": [ { "type": "command", "command": "keel wake --hook" } ] }
      ],
      "PreCompact": [
        { "hooks": [ { "type": "command", "command": "keel seam --hook" } ] }
      ]
    }

Make sure `KEEL_ROOT` is set where the hooks run. The `env` block in the same
file is a good place for it.

### Before a compaction or a `/clear`

Have the agent write `wake/HANDOFF.md`. The first line is the session id, which
`keel status` prints. The rest is four sections: `## now`, `## parked`,
`## her words` and `## pointers`. Then run:

    keel check

It prints nothing if the handoff is good, and a `NO-GO` line saying what is
missing if it is not. `## her words` is where your own words go. The heading
is currently fixed.

## Concepts

| Term | Meaning |
| --- | --- |
| Record | The directory keel writes to |
| Window | The conversation between two compactions |
| Seam | Any break in a session: a compaction, rewind, jump or fork |
| Handoff | The parts of one window worth keeping, quoted and chosen by rules |
| Theme | One open thread of work or conversation |
| Wake | What a session reads when it starts |

## Where the record lives

keel uses the first of these that applies:

1. `KEEL_ROOT`
2. the calling agent's record, if it lives in a vorrh (see below)
3. a directory set at build time
4. `data/` next to the binary's directory

The layout:

    ROOT/keel/handoffs/    one handoff per window, plus now.md and themes.md
    ROOT/keel/CURRENT.md   the handoffs in one page, newest first
    ROOT/themes/           one file per theme
    ROOT/windows/          the transcript, split at each compaction
    ROOT/summaries/        the harness's own summary at each compaction
    ROOT/handshakes/       results of each handshake
    ROOT/asks/             each question asked, and what was found
    wake/                  HELLO.md and HANDOFF.md

`wake/` sits next to `ROOT`, or inside it for an agent in a vorrh.

## Commands

`keel help` lists every command and `keel help COMMAND` explains one. If you
are an agent restoring a session whose record you have never seen, start with
`keel help-claude`.

**Start and stop a session**

    status       show the current session and the state of the record
    wake         print what a session reads first
    check        verify the handoff before a compaction or clear
    handshake    test what the agent still knows against the record

**Look things up**

    ask          search the record, with sources
    touched      list every tool call that named a path
    themes       list, show, open, update, close or search themes
    seams        list every break in the session and what explains it
    receipt      show what a span of time left on disk
    weight       show which tool results filled a window
    show         print CURRENT.md

**Build the record**

    seam         split windows, write missing handoffs, refresh now.md
    windows      split the transcript at its compactions
    now          write the handoff for the window in progress
    write        write the handoff for one closed window
    current      rebuild CURRENT.md

**Hooks**

    log          save every tool call to disk
    commit       commit what a tool call changed in an agent's home (vorrh)
    codex-hook   handle every hook in a Codex home

**Run several agents** (needs a vorrh)

    add-session          create a home and a record for an agent
    update-agent-homes   reapply the template to every home
    import-agent         copy in an existing agent
    lore                 install text that every session of an agent reads
    create-neighborhood  create a group of agents with its own template
    remove-neighborhood  remove an empty group
    integrity            check that an agent is ready to start
    digest               turn a transcript into something people can read

`replies` is an experiment. It pairs short replies with what they answered,
and only prints.

`ask` always prints its matches with their sources. If
[ollama](https://ollama.com) is running, a local model then answers using only
those lines. Nothing leaves your machine unless you point `KEEL_OLLAMA` at
another one.

## Running several agents

A **vorrh** is a directory that holds a home and a record for each of several
agents. Any directory with a `config/` folder will do. Name it with
`KEEL_VORRH`, or run the copy of keel in its `bin/`.

    export KEEL_VORRH=~/agents
    mkdir -p ~/agents/config/skel/.claude
    echo yourname > ~/agents/config/owner
    keel add-session quill

`config/skel` is a template copied into every home, so the hooks above belong
in `config/skel/.claude/settings.json`. Write `data/quill/wake/HELLO.md`, then
start a session in `homes/quill`. keel finds the record from the working
directory, so there is nothing else to set.

Two things to watch for:

- Each home is a git repository, so git needs `user.name` and `user.email`.
- Use the vorrh's real path. keel compares paths as text and will not
  recognize a home reached through a symlink.

## Configuration

Every setting is an environment variable, and most have a matching flag. A
flag wins over its variable, and the variable wins over the default.

| Variable | Flag | Meaning |
| --- | --- | --- |
| `KEEL_ROOT` | `--root` | The record |
| `KEEL_VORRH` | | The vorrh |
| `KEEL_WAKE` | | The wake directory |
| `KEEL_SID` | `--session` | Session id; defaults to the harness's own |
| `KEEL_TRANSCRIPT` | `--transcript` | A specific transcript file |
| `KEEL_PROJECTS` | `--projects` | Default `~/.claude/projects` |
| `CODEX_HOME` | `--codex-home` | Default `~/.codex` |
| `KEEL_CONFIG` | `--config` | Default `~/.config/keel/config` |
| `KEEL_OLLAMA` | | Address of the local model server |
| `KEEL_MODEL` | | Name of the local model |

If there is no session id, keel uses the newest transcript for the current
directory.

The command line is built on
[puzzlemouth](https://github.com/janearc/puzzlemouth). Commands that write
accept `--dry-run`, which reports what would change without changing it. Put
arguments that begin with `-` after `--`.

## Known limitations

- Times are shown in America/Los_Angeles.
- Handoffs label your turns `J` and the agent's turns `P`.
- keel was built for one owner and one agent, and some output still calls the
  owner "she" and the agent "he".

## Development

    go test ./...
    go vet ./...

Plain Go is all you need. The `.game5` directory configures game, the build
tool we use for linting and releases.

    cmd/keel/     the keel command
    cmd/fence/    the fence command
    transcript/   reads session transcripts
    selectors/    decides which turns a handoff keeps
    windows/      splits a transcript at its compactions
    handoff/      the handoff format and the code that writes it
    themes/       open threads
    ledger/       notes that explain breaks in a session
    digest/       turns a transcript into something people can read
    homes/        agent homes in a vorrh
    fence/        fence rules and grants
    config/       per-record settings
    ollama/       client for the local model
    internal/     file writing, and helpers for tests

## License

Apache 2.0. See [LICENSE.txt](LICENSE.txt).

<!-- firehouse: bottom -->
![small. practical. miracles.](doc/assets/closing.png)
<!-- /firehouse: bottom -->
