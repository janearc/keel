# selectors

The rules that decide which turns a handoff keeps. They are all in one place,
so changing a rule changes it for every command.

    TypedAtLength(t)  500+ characters, no capitals, not code. Almost always
                      typed by hand, and the strongest signal we have
    Praise()          something went well
    Correct()         a correction
    Commit()          the agent says it will, or never will, do something
    Mark()            a marker of tone, such as "lol"
    Vocab(t, seen)    hyphenated lowercase words over six characters
    MarkHer()         the owner says something matters; used for ranking
    PraiseHer()       a second list of praise, also used for ranking
    Meta()            the agent talking about how the two work together

There are also a few string helpers: `Normalise` collapses whitespace, `Quote`
writes the `="..."` form, `Len` counts characters rather than bytes, and
`Truncate` keeps the first n characters.

## Known issues

The rules are an exact port of an earlier Python version, including its
mistakes:

- `Correct` matches too much, and misses corrections not phrased as a rule.
- `Praise` recognizes praise for the work but not for the person.
- The rule for warm lines never matches.
- The label on typed turns says `b` for bytes but counts characters.

Non-ASCII text can match differently than it did in Python, because `\b` and
`\s` are ASCII-only in Go and `unicode.IsUpper` is narrower than
`str.isupper`.
