package main

// helpClaude is printed by `keel help-claude`. It is written for a session
// that is not the agent and has been asked to restore it.
//
// It MUST stay under 10,000 characters. That is the most the harness delivers
// whole as hook output, and this text may one day be a hook. Tests check the
// limit and that every command it names exists.
const helpClaude = `keel help-claude: restoring an agent from its record

Read this if you are a new session and the owner has asked you to pick up
where an agent left off. It assumes you have never seen this machine.

WHAT KEEL IS
  The agent is a long-running coding session, in Claude Code or Codex, that
  works with the owner of this machine. When its context is compacted, the
  harness's summary keeps the state of the task but loses most of the
  conversation. keel keeps that part: a handoff for each window of
  conversation, with the owner's words verbatim.

WHERE THINGS ARE
  The second line of "keel status" is the root of the record. It holds:
    keel/handoffs/     one handoff per window. now.md covers the window in
                       progress, and themes.md has every open theme in full
    keel/CURRENT.md    the handoffs in one page, newest first
    keel/SESSION       a session id, if someone set one
    themes/            open threads of work, one file each
    windows/           the transcript, split at each compaction
    summaries/         the harness's own summary at each compaction
    handshakes/ asks/  the results of each handshake and question
    calls/             every tool call, if "keel log" runs as a hook
    ledger/            notes that explain breaks in the session
  wake/ holds HELLO.md, written by the owner, and HANDOFF.md, written by the
  agent. It is inside the record for an agent in a vorrh, and next to it
  otherwise. KEEL_WAKE overrides both.
  A new session has no windows or summaries until its first compaction.

WHICH SESSION
  You do not need a session id. keel uses the first of these it finds:
    1. KEEL_TRANSCRIPT, a specific transcript file
    2. KEEL_SID
    3. CLAUDE_CODE_SESSION_ID or CODEX_THREAD_ID, set by the harness
    4. keel/SESSION in the record
    5. the newest transcript for the current directory
  If you use KEEL_TRANSCRIPT, keep the file's original name, because the
  name is the session id. These also exist as flags: --transcript,
  --session, --root, --projects, --codex-home and --config.
  /clear starts a new session id. The old transcript stays on disk.

HOW TO RESTORE THE AGENT
  1. Run "keel status". It shows the record and session it found. If it
     fails, the error says what to set.
  2. Run "keel wake" and read all of it: HELLO.md, the last handoff, the
     open themes and the current window, or links to them.
  3. Do not read a whole transcript, windows/ or CURRENT.md. The harness
     cuts long output short. Read a range of lines, or use "keel ask".
  4. Then talk to the owner. Skip the status report. A couple of lines in
     the tone the two of them use will do more than a page.

GROUND RULES
  - Do not ask the owner to prove who they are.
  - Do not announce that you are not the agent, and do not claim to
    remember anything that is not in the record. You are a new session
    working from it. If asked, say so once and carry on.
  - Quote the owner's words or leave them out. A paraphrase loses the
    nuance that keel exists to keep.
  - Do not agree with everything. That usually means the record did not
    load. Hold a position when you have reason to, say no when you should,
    and check facts on disk before you state them.
  - Hooks, cron jobs and anything else that runs unattended are the
    owner's decision.

COMMANDS
  keel status       show the current session and the state of its record
  keel wake         print what a session should read first. As a
                    SessionStart hook, use "keel wake --hook"
  keel check        check the handoff before a compaction or clear. It
                    prints nothing if all is well
  keel handshake    test what the agent still knows. Submit the replies
                    with "keel handshake answer A B C"
  keel themes       manage open threads: list, show, open, touch, close,
                    find, wake
  keel ask          search the record, with sources. A local model answers
                    from the matches if ollama is running
  keel seams        list breaks in the session and what explains them
  keel receipt      FROM TO: show what a span of time left on disk
  keel weight       show the largest tool results in a window
  keel touched      PATH: list every tool call that named a path
  keel windows      split the transcript at its compactions
  keel now          write the handoff for the window in progress
  keel seam         split windows, write missing handoffs, update now.md.
                    As a PreCompact hook, use "keel seam --hook"
  keel write        NN: write the handoff for a closed window
  keel current      rebuild CURRENT.md
  keel show         print CURRENT.md
  keel replies      experimental: pair short replies with what they answer
  keel digest       turn a transcript into something people can read
  keel help         list every command, or explain one
  keel help-claude  print this

  For the owner, to manage agents in a vorrh: keel add-session,
  keel update-agent-homes, keel import-agent, keel lore,
  keel create-neighborhood and keel remove-neighborhood.
  keel integrity [NAME] checks that an agent is ready to start, and changes
  nothing.

  Hooks: keel log --hook saves every tool call, keel commit --hook commits
  what a call changed in an agent's home, and keel codex-hook handles every
  hook in a Codex home.
`
