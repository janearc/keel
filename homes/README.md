# homes

Creates and maintains agent homes in a vorrh. It only deals with files and
layout, and never reads a transcript.

## API

| Function | Purpose |
| --- | --- |
| `Open(root)` | Opens a vorrh. The root must have a `config` directory. |
| `Agents`, `Named`, `ByDir` | Look up agents, by name or by directory |
| `AddSession` | Creates an agent's home and record |
| `Update` | Reapplies the template to existing homes |
| `Import` | Copies in an agent that already exists elsewhere |
| `CreateNeighborhood` | Creates a group of agents with its own template |
| `Install` | Copies a template into a home |
| `WriteLocal` | Writes keel's block at the top of `CLAUDE.local.md` |
| `MakeRecord` | Creates the directories and files of a record |
| `CopyMemory`, `CompareMemory`, `NoMemory` | Handle an imported memory |
| `SetLore`, `SetHoodLore` | Install standing text for an agent or a group |

## Behavior worth knowing

**Local edits win.** `Install` records a checksum of everything it writes, in
`keel/skel.sums`. If a home has changed a file since, that is a conflict, and
the home's version stays unless you force it.

**Import copies and never moves.** The original home is left alone. Settings
that differ between the two sides are listed in `keel/import.md`, along with
the checksum of every memory file.

An import never overwrites a memory directory that has anything in it. It also
leaves a `keel/ARRIVING` marker, so that the agent's first resumed session in
the new home reads its record.

**Lore is not replaced silently.** If different text is already in place you
get `ErrLoreDiffers`, unless you ask for it to be replaced.

**`scratch/` is never committed.** `MakeRecord` adds it to the home's
`.gitignore`.

## Template tokens

| Token | Value |
| --- | --- |
| `__NAME__` | The agent's name |
| `__HOME__` | Its home directory |
| `__DATA__` | Its record |
| `__VORRH__` | The vorrh |
| `__HOOD__` | Its neighborhood |
| `__OWNER__` | The owner |
| `__EMAIL__` | The agent's git address, under its neighborhood's domain |
| `__SIGNER__` | `user.name` from the git config of whoever runs keel |

## Commit identity

Commits in a home are authored by the agent and signed off with the owner's
initials and the session id. The initials come from `user.name`, so keel
refuses to create, import or update a home when the global git config has no
name set.
