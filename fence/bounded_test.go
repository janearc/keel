package fence

import (
	"testing"
	"time"
)

// This file's name sorts before the other test files here, so its test runs
// first. game runs a mutant's tests with -failfast, so a mutant that makes one
// of fence's loops spin fails here within the deadline and counts as killed.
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

// TestLoopsEnd checks that normalise stops after a pass that changes nothing,
// and that indexPath stops after the last position where form could be.
func TestLoopsEnd(test *testing.T) {
	var got string
	ends(test, "normalise", func() {
		got = normalise(`"$HOME"//./a/../.config`)
	})
	if got != "$HOME/.config" {
		test.Errorf("normalise: %q", got)
	}
	var at int
	ends(test, "indexPath", func() { at = indexPath("xx/ab /a", "/a") })
	if at != 6 {
		test.Errorf("indexPath: %d", at)
	}
}
