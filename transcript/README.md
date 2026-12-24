# transcript

Reads a session transcript and returns its turns, compactions and tool calls.
The parsing is done by [vulture](https://github.com/janearc/vulture).

    Find(sid)          finds the transcript for a session id
    Newest(cwd)        finds the newest session for a directory
    SessionOf(path)    gets the session id from a file name
    Scan(path)         reads a whole file
    Quiet(path, now)   how long since the owner last typed

It supports two harnesses:

- Claude Code: `~/.claude/projects/<project>/<session-id>.jsonl`
- Codex: `$CODEX_HOME/sessions/YYYY/MM/DD/rollout-<time>-<thread>.jsonl`

## Finding the session

`Newest` is what lets keel work without a session id. `/clear` starts a new id,
and the newest transcript is still the right one. If two agents share a
directory and neither sets an id, both get whichever wrote last.

## What counts as a turn

An owner turn is a user record that the owner typed. That leaves out meta
records, sidechains, tool results, text added by the harness and messages from
other sessions. An agent turn is its text blocks. Compaction summaries are a
separate kind.

A compaction is a record with the subtype `compact_boundary`, or one that has
`compactMetadata`. Records without a readable time are skipped.

## Codex differences

Codex transcripts have no record ids, so there is no history tree and no way
to detect rewinds, jumps or forks. The session id is the thread id in the file
name.

`Quiet` reads only the last 2 MiB of a file. It cannot do that inside a larger
compressed file, so it returns 9999 minutes. Codex compresses only archived
sessions, so this rarely matters.

All test fixtures are synthetic.
