# windows

Splits a transcript at its compactions, with one file per window. Each turn
starts with a `### <UTC time>  <speaker>` header.

    Parse(body)                 reads the turns of a window file
    Block(at, who, body)        formats one turn
    NewTurn(hm, who, text)      makes a turn
    NewPeriod(from, to)         makes a closed range; it must not end before
                                it starts
    IsClosed(body)              reports whether a file is a closed range's stub
    Layout(t, root, closed, n)  writes windows/, filtered/ and summaries/ for
                                new compactions, numbered from n
    First(dir, t)               the number of a transcript's first compaction
    ClosedAt(file)              when a window ended, from its header
    Have, Missing               which window numbers are on disk

Windows are numbered across the whole record, not per session. When a new
session compacts for the first time, it gets the next number.

A closed range is a period you have chosen to leave out of the record. Set them
in `config.yml`; there are none by default.
