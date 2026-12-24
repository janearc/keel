# fence

fence stops coding agents from writing to files you want left alone. When a
write really is needed, you approve it once, with a signature.

It runs as a `PreToolUse` hook, so it judges each tool call before the call
happens. It is a single static Go binary, and the only thing it depends on at
run time is `ssh-keygen`.

## Why

Instructions are not access control. An agent can miss a rule, lose it in a
compaction, or decide that this case is different. Afterward it may not
remember making the change at all.

fence moves the check out of the conversation. Listed paths are refused every
time, whatever the agent remembers. Each refusal, and each exception you
grant, is written to a log.

It is a guardrail against accidents, not a sandbox. An agent that sets out to
get around it can; see [What fence does not catch](#what-fence-does-not-catch).

## Install

Do this part yourself. An agent should not install its own guardrail.

**1. List the paths to protect.** Put them in `~/.config/fence/roots`, one per
line:

    # protect the fence's own files, and mine
    ~/.config/fence
    ~/.config/game/config
    ~/.claude/settings.json

    # commands that may mention a protected path
    allow keel touched
    allow fence grant
    allow fence grants

**2. Set up a signing key,** if you want to be able to approve exceptions. See
[Grants](#grants).

**3. Add the hook** to `~/.claude/settings.json`. At user level it covers every
session and every subagent:

    "hooks": {
      "PreToolUse": [
        {
          "matcher": "Bash|Edit|Write|MultiEdit|NotebookEdit",
          "hooks": [
            { "type": "command", "command": "/path/to/fence" }
          ]
        }
      ]
    }

Use the full path to the binary. If you already have a `hooks` key, add the
`PreToolUse` entry to it.

**4. Check it.** `fence --show` prints every protected path in every spelling
it recognizes. You can also hand it a call directly:

    echo '{"tool_name":"Bash","tool_input":{"command":"cat ~/.config/fence"}}' \
      | fence; echo "exit $?"

That call should be refused, with exit code 2.

## The roots file

- One file or directory per line, absolute or starting with `~/`.
- A directory protects everything under it. A file protects only itself.
- Blank lines and `#` comments are ignored.
- `allow WORDS` lets a command through when it starts with those words, even if
  it names a protected path.

The roots file always protects itself. Keep it outside any repository an agent
can commit to: a `git checkout` there could replace the list.

`~` is the home of the Unix user running the session. If you run agents as
another user, that user needs its own roots file, and shared paths should be
written out in full.

## How a call is judged

The harness sends each call to fence as JSON on stdin. fence answers with an
exit code:

| Exit | Meaning |
| --- | --- |
| 0 | Allowed. Prints nothing. |
| 2 | Refused. One line on stderr says why, and the agent sees it. |
| 1 | The call could not be parsed. Nothing was refused. |

If the roots file is missing or unreadable, fence refuses everything. If
deleting the list turned the fence off, the list would not protect much.

On exit 1 the harness shows you the message and lets the call through. Claude
Code 2.1.295 and later can block instead, with `"onFailure": "block"`.

### Which tools

fence looks at Claude Code's `Bash`, `Edit`, `Write`, `MultiEdit` and
`NotebookEdit`, and Crush's `bash`, `edit`, `write`, `multiedit`, `download`,
`lsp_rename` and `lsp_replace_symbol`. It lets every other tool through.

- For file tools it checks only the fields that name a file. Writing a note
  that mentions a protected path is fine.
- For shell commands it checks the command text.
- Crush's `lsp_rename` names no file, so fence checks the directory it
  searches. It refuses one inside a protected path, or one that contains one.

### How paths are matched

- **Spellings.** `~/x`, `$HOME/x`, `${HOME}/x`, `~user/x` and the absolute path
  are all the same path. Quotes, `//`, `/./` and `/../` are resolved first.
- **Case.** Matching ignores ASCII case, as the default macOS file system does.
- **Boundaries.** Protecting `~/.config` does not protect `~/.configs`.
- **Relative paths.** These are resolved from the session's working directory,
  and from any directory a `cd` or `pushd` in the command could lead to.

Two rules err on the side of refusing:

- A shell command that names a protected path is refused even if it only reads.
  fence cannot reliably tell a read from a write.
- A session whose working directory is inside a protected path cannot run shell
  commands at all.

### Session ids

A shell command that sets `CLAUDE_CODE_SESSION_ID` or `CRUSH_SESSION_ID` is
always refused, and no grant can allow it. Commits and read grants are tied to
the session id, so an agent must not be able to change its own.

### Commands on the allow list

An allowed command must be a single simple command, with no pipes, `&&` or
other shell operators. That lets an agent look something up with
`keel touched`, or ask you for a grant, without bringing anything else along.

## Grants

A grant approves one write to one path. The agent asks for it:

    fence grant ~/.config/game/config add the puzzlemouth block

This is what happens next:

1. fence writes the request to disk: the path, the session, the reason and an
   expiry. The default is 10 minutes; `--minutes` takes 1 to 60.
2. It asks `ssh-keygen` to sign the request through your ssh agent. With
   1Password, that is the prompt you see. Approve or decline.
3. If you approve, the next call that names that path goes through, and the
   grant is spent. A second call is refused as usual.
4. If you decline, the request stays on file as asked for and not signed.

The granted path has to be the only protected path in the call. If the call
names another one, it is refused and the grant is not spent. Agents should
write the granted path out in full, with no globs, braces or `..` after it.

`fence grants` lists every request and its state.

A grant covers a path and a time limit, not the content of the write. Read the
reason before you approve, and the diff afterward.

### Set up the key

Create an ssh key in 1Password and use it only for fence. The prompt shows the
key's name, so a dedicated key tells you what you are being asked to sign.

Then record its public half in `~/.config/fence/allowed_signers`:

    SOCK="$HOME/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock"
    SSH_AUTH_SOCK="$SOCK" ssh-add -L
    printf 'owner namespaces="fence" %s\n' "ssh-ed25519 AAAA... fence" \
      > ~/.config/fence/allowed_signers

The first word is the name signatures are checked against. Any single word
will do.

The prompt shows the key, not the path; the agent prints the path when it asks.
By default 1Password may sign again in the same session without prompting. To
be asked every time, change that in 1Password's ssh agent settings.

## Read grants

[vulture](https://github.com/janearc/vulture) reads session transcripts. An
agent may read its own, and needs your approval to read another agent's. fence
handles that approval too:

    fence vulture grant --sessions ID,ID REASON
    fence vulture grant --search "WORDS" REASON

Quote the search. Without quotes only the first word is searched for, and one
common word can match nearly every transcript.

Before it reads, vulture spends the grant:

    fence vulture use --sessions ID,ID
    fence vulture use --search "WORDS"

This succeeds once, and only if the grant names exactly those sessions or that
search, came from the same session, has not expired, and has a valid
signature. If two processes race for one grant, only one gets it.

`fence vulture grants` lists read grants. fence cannot see what a search
returns, so keeping results within the granted sessions is up to vulture.

Read grants and write grants are signed in separate namespaces, so neither can
be used as the other. To allow both with one key, name both:

    owner namespaces="fence,vulture" ssh-ed25519 AAAA... fence

## What fence does not catch

- `cd` into a directory held in a variable other than `HOME`
- `cd -`, `popd` and a bare `pushd`
- globs and braces, such as `~/.conf*/x` or `~/.{config,cache}/x`
- a home directory spelled with `$USER`, or with a backslash inside a name
- symlinks and hard links to a protected file under another name
- `$XDG_CONFIG_HOME`, or any variable other than `HOME`
- a path written into a script that is run later
- writes from tools not listed above, such as MCP file tools
- a program that writes to the path by itself
- relative paths, when the call has no working directory
- an `lsp_rename` with neither a path nor a working directory
- a grant used for a different write than the reason gave
- a different program with the same name as one on the allow list
- the flags of an allowed command, such as a log file `fence grant` writes to
- a session id set by `printf -v`, `read` or a `for` loop
- a spent grant put back by an agent that can write to the grants directory

## Files and flags

The log and the grants live in the vorrh's `data/` directory. fence finds the
vorrh from `KEEL_VORRH`, or from the `bin/` directory it is installed in. The
roots file and `allowed_signers` are found from your home directory.

Without a vorrh, pass `--log`, `--grants` and `--read-grants` yourself.

| Flag | Meaning |
| --- | --- |
| `--roots FILE` | The roots file |
| `--signers FILE` | The allowed signers |
| `--grants DIR` | Where write grants are kept |
| `--read-grants DIR` | Where read grants are kept |
| `--log FILE` | The log |
| `--signer FILE` | Sign with this key file instead of the ssh agent |
| `--agent SOCKET` | The ssh agent to sign with |

`fence --age` says which commit the binary was built from, and when.

## Development

fence is a package of keel, and the command is in `cmd/fence`. From the root of
the repository:

    go test ./fence ./cmd/fence
    go build ./cmd/fence
