# cmd/keel

The `keel` command. To install it, run `go install ./cmd/keel` from the root of
the repository.

    main.go         finds the record and the session; status
    tool.go         declares every command and flag
    pages.go        the text of `keel help COMMAND`
    helpclaude.go   the text of `keel help-claude`
    verbs.go        windows, now, write, current and themes
    wake.go         wake and check
    musts.go        commands that run at every wake
    handshake.go    handshake
    ask.go          ask
    homes.go        commands for a vorrh
    calls.go        the log and commit hooks
    codexhook.go    the Codex hook
    integrity.go    integrity

## The command line

Each command is declared once, in `tool.go`, along with what it is allowed to
do to the machine. There are two exceptions to know about, both because of
names that puzzlemouth reserves:

- keel handles `help-claude` itself.
- `lore` is declared as `lay-lore`, with `lore` as an alias.

`testdata/forms.golden` records how each command behaved before keel moved to
puzzlemouth. Agents' hooks call these commands, so `forms_test.go` lists every
difference and the reason for it.

## Design notes

**`seams` never fails.** Whatever it cannot read becomes one line of output,
and the rest still runs.

**`receipt` never reads the transcript.** A rewind rewrites it, so receipt uses
only the record and git history.

**`touched` lists calls, not their results.** It answers "did you write to my
file?", for the session and its subagents.

**`check` looks at freshness as well as format.** It fails if `HANDOFF.md` is
older than the last compaction, or if no theme has been updated since then.
`seam --hook` prints the same warning and carries on.

**`seam` is safe to run twice.** It splits new windows, writes any missing
handoffs and refreshes `now.md`. It never replaces a `now.md` written by hand.
With `--hook` it writes only for the session that the record belongs to.

**A vorrh is never guessed from the home directory.** keel uses `KEEL_VORRH`,
then a path set at build time, then the vorrh whose `bin/` it is in.

**`help-claude` must stay under 10,000 characters.** That is the most a hook
can deliver. A test enforces it.

## Commands that run at every wake

Add lines like this to keel's config, which is `KEEL_CONFIG` or
`~/.config/keel/config`:

    must NAME :: COMMAND

keel runs each one at every wake and includes its output. If the page would be
too long, the output goes to a file and the page links to it. A command that
fails is reported on the page.
