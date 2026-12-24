package main

import (
	"testing"
	"time"
)

// This file's name sorts before the other test files here, so its test runs
// first. game runs a mutant's tests with -failfast, so a mutant that makes
// parse's loop spin fails here within the deadline and counts as killed.
// Otherwise the whole suite would time out, which says nothing about it.

// ends runs work and fails the test if it does not return within two seconds.
func ends(test *testing.T, name string, work func()) {
	test.Helper()
	done := make(chan struct{})
	go func() {
		work()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		test.Fatalf("%s did not end", name)
	}
}

// TestParseEnds checks that parse returns when the arguments include both a
// flag that takes a value and a bare word.
func TestParseEnds(test *testing.T) {
	var opts options
	var verb string
	var err error
	ends(test, "parse", func() {
		verb, _, err = parse([]string{"--roots", "r", "vulture"}, &opts)
	})
	if err != nil || verb != "vulture" || opts.roots != "r" {
		test.Errorf("%q %q %v", verb, opts.roots, err)
	}
}
