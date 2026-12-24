# digest

Turns a session transcript into something two people can read together. It is
purely mechanical; no model is involved.

    Reader.Each   every turn in file order, including turns with images and
                  messages typed while the agent was working
    CutAll        one file per window, plus windows.json
    Cut           one stretch between two times, both sides, verbatim
    Weigh         how much context a cut will cost to load
    Index         a table of the windows
    Outline       the asker's turns, and what the session did on disk
    Seams         each compaction: the /compact line and the summary

Three guarantees hold for every output: no word is changed, the source and
time are always given, and so is the size. Nothing is published.

It reads Claude Code and Codex transcripts through vulture. Codex turns have no
id of their own, so theirs is a hash of the time and the text.
