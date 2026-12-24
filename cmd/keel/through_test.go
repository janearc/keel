package main

// Tests call commands through the functions below. Each one parses the
// command with pzm, so testing what a command does also tests its flags.

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// through runs a keel command line with do, and returns the command's error,
// or pzm's message if no command ran.
func through(do doing, out io.Writer, words ...string) error {
	var failed error
	do.failed = &failed
	var errs strings.Builder
	code := keelTool(do).RunWith(words, strings.NewReader(""), out, &errs)
	switch {
	case failed != nil:
		return failed
	case code != 0:
		return errors.New(strings.TrimSpace(errs.String()))
	}
	return nil
}

// at is a doing with a fixed clock, on the record keel finds.
func at(now time.Time) doing {
	return doing{clock: func() time.Time { return now }, on: withPaths}
}

// on is a doing with a fixed clock, on a record the test made.
func on(record *paths, now time.Time) doing {
	do := at(now)
	do.on = func(step func(*paths) error) error { return step(record) }
	return do
}

func words(verb string, args []string) []string {
	return append([]string{verb}, args...)
}

func addSession(out io.Writer, args []string, now time.Time) error {
	return through(at(now), out, words("add-session", args)...)
}

func updateHomes(out io.Writer, args []string) error {
	return through(usual(), out, words("update-agent-homes", args)...)
}

func importAgent(out io.Writer, args []string, now time.Time) error {
	return through(at(now), out, words("import-agent", args)...)
}

func createNeighborhood(out io.Writer, args []string) error {
	return through(usual(), out, words("create-neighborhood", args)...)
}

func removeNeighborhood(out io.Writer, args []string) error {
	return through(usual(), out, words("remove-neighborhood", args)...)
}

func loreVerb(out io.Writer, args []string) error {
	return through(usual(), out, words("lore", args)...)
}

func digestVerb(record *paths, out io.Writer, args []string,
	now time.Time) error {
	return through(on(record, now), out, words("digest", args)...)
}

func themesVerb(record *paths, out io.Writer, args []string,
	now time.Time) error {
	return through(on(record, now), out, words("themes", args)...)
}

// TestToolDeclares checks that the command declarations are valid. An invalid
// one would otherwise only show as every command, hooks included, exiting 2.
func TestToolDeclares(t *testing.T) {
	if err := keelTool(usual()).Check(); err != nil {
		t.Fatal(err)
	}
}
