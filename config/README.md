# config

Loads a record's settings from `keel/config.yml`. If the file is missing you
get the defaults. If it is there but invalid, the error names the field.

    Load(path)   parses the file

| Field | Meaning |
| --- | --- |
| `closed` | Time ranges to leave out of the record, in RFC 3339 with an offset |
| `trees` | Git working trees that `keel receipt` searches for commits |
| `agent` | The agent's name, as keel prints it |
| `owner` | The owner's name, as keel prints it |
| `memory` | The harness's memory directory, used by `keel handshake` |

A window that overlaps a closed range is replaced by a stub, and its summary is
not kept.
