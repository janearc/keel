# ledger

Reads the ledger: short notes, written by the agent or the owner, that explain
the breaks in a session.

A harness rewrites its transcript when a session is rewound, so the discarded
part leaves no trace there. An unexplained gap also invites a model to make up
an explanation. A ledger entry says what really happened.

    Read(dir)                     all entries, oldest first, plus any files
                                  that could not be read and why
    Covers(entries, session, t)   the entry that explains a break at time t
    ForSession(entries, session)  one session's entries, newest first
    Ask(owner)                    what to print when nothing explains a break

Entries live in `ledger/` in the record, one file each. An entry needs `at`,
`kind`, `session`, `from` and `to`. Entries without them are skipped and
reported.

An entry covers a break in the same session, up to 15 minutes either side of
its range. A missing directory counts as no entries.
