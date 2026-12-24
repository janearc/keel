# ollama

A small client for a local model served by [ollama](https://ollama.com). The
default address is `http://localhost:11434`, so what it sends stays on your
machine. It keeps no record of its own.

    FromEnv()            builds a client from KEEL_OLLAMA and KEEL_MODEL
    Guard(quiet)         refuses to run while the owner is active
    Generate(prompt, n)  returns one answer of at most n tokens
    Legend               explains a handoff's J and P labels to the model
    Up()                 reports whether ollama is answering

A large model can slow the whole machine down, so `Guard` waits until the owner
has been quiet for 45 minutes. Set `KEEL_FORCE=1` to override it.

## What it is used for

`keel ask` finds the relevant lines with a word search, then has the model
answer from those lines alone. The sources are always printed with the answer
so that you can check it.

We do not use a local model to write handoffs. The small ones we tried mixed
up who said what, and did not keep to the format.

## Request format

    POST /api/generate
    {"model": "qwen3-14b-12k", "prompt": "...", "stream": false,
     "think": false,
     "options": {"temperature": 0.2, "num_ctx": 12288, "num_predict": N}}

A successful reply is `{"response": "..."}`, and an error is
`{"error": "..."}`.
