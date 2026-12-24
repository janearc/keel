# handoff

Defines the handoff format, writes handoffs from a window, and decides which
ones appear in full on the current page. No model is involved.

    Mechanical(turns, label)    writes the handoff for one window
    ReadPins(path)              windows that are always shown in full
    ReadWeights(path)           overrides for the ranking weights
    Signals(windowsDir, cache)  per-window signals, cached in scores.json
    Significance(sig, w)        a window's score
    Current(...)                builds the current page

## What goes into a handoff

- The owner's turns are quoted verbatim, sorted into praise, corrections and
  tone.
- The agent's turns are kept when they commit to something.
- The last exchange is kept whole.
- Open threads are left blank for the agent, since rules cannot tell what is
  still open.

Long typed turns come first and are never cut. After that the limits are 14
lines of tone, 12 commitments, 16 corrections and 12 vocabulary words. Praise
has no limit. A turn already quoted in full is cited elsewhere by its first
120 characters.

## What goes on the current page

The page has a budget of 340,000 characters, filled in this order: pinned
windows, the newest windows and `now.md`, then the rest by score. Windows that
do not fit are reduced to their header and tone lines.

A score is a weighted sum, with each signal scaled to the highest window. How
recent a window is does not affect its score.

| Weight | Default |
| --- | --- |
| `typed_count` | 0.30 |
| `typed_bytes` | 0.30 |
| `marks` | 0.25 |
| `praise` | 0.15 |
| `always_newest` | 2 windows |

Hooks deliver at most 10,000 characters, so a session reads `now.md` when it
starts, not the current page.

## Compatibility

The writer is a port of an earlier Python version and deliberately keeps its
quirks, which are listed in [../selectors/README.md](../selectors/README.md).
Set `KEEL_PARITY_WINDOWS` and `KEEL_PARITY_PY` to have
`TestParityWithPython` compare the two.
