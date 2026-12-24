package main

import "github.com/janearc/puzzlemouth/verb"

// pages holds the text of `keel help COMMAND`, keyed by command name.
var pages = map[string]verb.Page{
	"status": `# status

Shows which session keel is using, what is in its record and how old it is.

    keel status

keel finds the session from the first of these that is set:

  1. KEEL_TRANSCRIPT, a specific transcript file
  2. KEEL_SID, a session id
  3. CLAUDE_CODE_SESSION_ID or CODEX_THREAD_ID, set by the harness
  4. the id in $KEEL_ROOT/keel/SESSION
  5. the newest transcript for the current directory

You never have to give an id. A transcript is found by its id wherever it is
stored, so an imported session still works. To look at another session from
inside one, set KEEL_SID.

If you use KEEL_TRANSCRIPT, keep the file's original name. The name is the
session id, and seam --hook relies on it.

These settings are also flags. A flag wins over its variable, and the
variable wins over the default:

  --root DIR         KEEL_ROOT         data/ beside the binary's directory
  --session ID       KEEL_SID
  --transcript FILE  KEEL_TRANSCRIPT
  --projects DIR     KEEL_PROJECTS     ~/.claude/projects
  --codex-home DIR   CODEX_HOME        ~/.codex
  --config FILE      KEEL_CONFIG       ~/.config/keel/config
`,
	"wake": `# wake

Prints what a session should read first.

    keel wake
    keel wake --hook    run as a SessionStart hook, with its payload on stdin

The page has wake/HELLO.md, wake/HANDOFF.md, the open themes and the current
handoff. Hooks deliver at most 10,000 characters. If the page is longer,
themes are listed by name and the page links to the full text.

It then runs each "must NAME :: COMMAND" line in keel's config and includes
the output, or links to it in handoffs/musts.md if there is no room. A command
that fails, or a config that does not parse, is reported on the page.

With --hook, every start gets the page except a resume, which still has its
conversation. The first resume after import-agent does get it.
`,
	"check": `# check

Checks that the record is ready for a compaction or a clear.

    keel check

It prints nothing when everything is fine, and a NO-GO line for each problem.
It checks that:

  - HELLO.md and HANDOFF.md are under the size limit
  - the sections of the handoff are present and in order
  - every path the handoff names exists
  - the handoff does not dispute who the reader is
  - HANDOFF.md is newer than the last compaction
  - an open theme has been updated since then

seam --hook runs the last two checks, prints the same line and carries on.
`,
	"integrity": `# integrity

Checks that an agent in a vorrh is ready to start.

    keel integrity [NAME]    one agent, or all of them

It checks the agent's home, repository and record, the programs its hooks run,
the fence's roots file, the template, HELLO.md, and that every window has a
handoff. It also checks that no session is pinned and that wake works.

Each line says ok, fix or look. It changes nothing, and exits 1 if there is
anything to fix.
`,
	"handshake": `# handshake

Tests what the agent still knows against what is on disk.

    keel handshake
    keel handshake answer A B C
    keel handshake --hook

It prints figures from the record and three recall questions. Use answer to
submit the replies, which are scored on what each one has to contain. Results
are saved in data/handshakes/, so each run can be compared with the last.

With --hook it reads the SessionStart payload and says what kind of start
this was.
`,
	"themes": `# themes

Manages themes: open threads of work or conversation, one file each.

    keel themes list
    keel themes show NAME
    keel themes open NAME WORDS
    keel themes touch NAME WORDS
    keel themes close NAME
    keel themes find WORDS
    keel themes wake [--budget N]

touch adds a dated line to a theme. Open themes are part of what keel wake
prints, and are always available in full in handoffs/themes.md.
`,
	"touched": `# touched

Lists every tool call that named a path.

    keel touched PATH [FROM TO]

It searches this session's transcript and those of its subagents, and
recognizes the path however it was spelled. Each result has the time, line,
tool and surrounding text.

Use it to answer "did you change my file?" from the record instead of from
memory.
`,
	"add-session": `# add-session

Creates a home and a record for a new agent in a vorrh.

    keel add-session NAME [--neighborhood N] [--lore FILE] [--dry-run]

The home is homes/NAME, made from the template with its tokens filled in. The
record is data/NAME. The home's CLAUDE.local.md includes the files keel needs
the agent to read.

--lore also installs standing text; see keel help lore. This command is meant
for the owner, not for agents.
`,
	"update-agent-homes": `# update-agent-homes

Reapplies the template to agent homes.

    keel update-agent-homes [NAME] [--dry-run] [--force]

With no name it updates every home. If a home has edited a file, that is a
conflict and the edit is kept. --force overwrites it.

Changes are committed in each home, using the name, email and signing key from
your global git config. If there is no signing key, keel says so.
`,
	"import-agent": `# import-agent

Copies an existing agent into a vorrh.

    keel import-agent NAME --from DIR [--data DIR] [--neighborhood N]
                      [--memory DIR] [--lore FILE]

Nothing is moved, so the original stays as it was. keel reports every setting
that differs between the two sides.

The agent's memory is copied too. It comes from --memory, or else from the old
home's autoMemoryDirectory, or else from where the harness keeps it. keel
checks each copied file, and will not write to a memory directory that already
has something in it.

--lore also installs standing text; see keel help lore.
`,
	"lay-lore": `# lay-lore

Installs standing text that every session of an agent reads.

    keel lore NAME FILE [--replace] [--dry-run]
    keel lore --neighborhood HOOD FILE [--replace] [--dry-run]

For one agent, the text goes in .claude/keel/lore.md in its home. For a
neighborhood, it goes in claude.local.md in the neighborhood's directory,
where every home in it picks it up. keel does not write the vorrh's own
claude.local.md.

If different text is already there, keel shows the diff and stops. --replace
overwrites it. The change is committed with your git identity, and the message
names the source file. This command is meant for the owner, not for agents.
`,
	"create-neighborhood": `# create-neighborhood

Creates a group of agents that share a template.

    keel create-neighborhood NAME
`,
	"remove-neighborhood": `# remove-neighborhood

Removes an empty neighborhood, for example one with a typo in its name.

    keel remove-neighborhood NAME [--dry-run]

keel refuses if the neighborhood has an agent, a template file or a record.
`,
	"digest": `# digest

Turns a transcript into something people can read.

    keel digest cutall       one file per window, and an index
    keel digest index        only the index
    keel digest cut FROM TO  one stretch of time; hh:mm with --day
    keel digest stats FILE   the size of a cut
    keel digest outline      the owner's turns, and what the session did
    keel digest seams        each compaction, with its summary

Output goes in digests/NAME in the vorrh. Times are local. No word of the
transcript is changed.

--name, --voice and --asker set the names used for each side. A session that
is not the agent's own is never labelled as the agent.
`,
	"log": `# log

Hook: saves every tool call to disk.

    keel log --hook

Use it for both PreToolUse and PostToolUse. Each call is one line of JSON in
data/NAME/calls/DAY.jsonl. Sessions with no home are saved under
data/calls/SESSION.
`,
	"commit": `# commit

Hook: commits what a tool call changed.

    keel commit --hook

Use it as a PostToolUse hook on tools that write. It commits changes in the
agent's home, and changes to its record in the vorrh. The agent is the author,
and the message has the session and tool call ids.

An edit commits the file it edited. A shell command commits the files written
since it started, which keel knows from keel log. Without that, it commits
only files that git already tracks. Changes made by anyone else are left
alone.

It never blocks a call. If it cannot commit, it adds a line to
calls/uncommitted.log. That includes a call that seems to have changed
thousands of files, which usually means a cache that git should ignore.
`,
	"codex-hook": `# codex-hook

Handles every hook in a Codex home.

    keel codex-hook [--env FILE]

It reads the event on stdin and does the job of wake, seam, log and commit.
Each file in an apply_patch is committed as its own edit. It never refuses a
call.

If the event has no session id, CODEX_THREAD_ID is used. --env loads the
home's variables from an environment.json file first.
`,
	"seams": `# seams

Lists every break in the session and what explains it.

    keel seams

A break is a compaction, rewind, jump, fork or rewrite, or a window whose
compaction is missing. Each one is shown with the ledger entry that covers it.
If there is none, keel says to ask the owner.

It only reports, and never blocks anything.
`,
	"receipt": `# receipt

Shows what a span of time left on disk.

    keel receipt FROM TO
    keel receipt ENTRY.md

It lists this session's windows, handoffs, themes, questions and handshakes,
and its commits in the repositories listed in config.yml.

It uses the record and never the transcript, because a rewind rewrites the
transcript. The output is suitable for the "## what" section of a ledger
entry.
`,
	"weight": `# weight

Shows which tool results took up the most context.

    keel weight [NN | now | --all]

For each window it lists the largest results, with the tool, the size in bytes
and a rough token count (bytes / 4).
`,
	"ask": `# ask

Answers a question from the record.

    keel ask QUESTION

It searches themes and handoffs by words, and prints the matches with their
sources. If ollama is running, a local model then answers using only those
lines.

The model waits until the owner has been quiet for 45 minutes, because it can
slow the machine down. Set KEEL_FORCE=1 to skip the wait. Every question is
saved in data/asks/.
`,
	"windows": `# windows

Splits the transcript at its compactions.

    keel windows
    keel windows --list    show which windows exist, and write nothing

Windows go in data/windows/ and summaries in data/summaries/. Only new
compactions are processed.
`,
	"now": `# now

Writes the handoff for the window in progress.

    keel now

It writes handoffs/now.md and rebuilds CURRENT.md. A now.md that was written
by hand, or is less than two hours old, is left as it is.
`,
	"seam": `# seam

Brings the record up to date before a compaction.

    keel seam
    keel seam --hook    run as a PreCompact hook, with its payload on stdin

It splits new windows, writes every missing handoff, and then refreshes
now.md. Closed periods get no handoff.

If the new now.md is different, the old one is kept as now.replaced.md.
Existing handoffs, and a now.md written by hand, are never touched. It is safe
to run twice.

With --hook, it writes only for the session that the record belongs to.
`,
	"write": `# write

Writes the handoff for one closed window.

    keel write NN
`,
	"current": `# current

Rebuilds CURRENT.md from the handoffs.

    keel current
`,
	"show": `# show

Prints CURRENT.md.

    keel show
`,
	"replies": `# replies

Experimental: pairs short replies with what they answered.

    keel replies

It also shows mid-length turns as samples of tone. It covers the window in
progress, and only prints.
`,
}
