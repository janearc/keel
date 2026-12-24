package digest

import (
	"testing"
	"time"
)

// This file's name sorts before every test file that passes a directory to the
// transcript readers, so its test runs first. game runs a mutant's tests with
// -failfast. A mutant that ignores read errors loops forever on a directory,
// and here it fails within the deadline and is killed. Otherwise it would hang
// until game's timeout, and a timed-out mutant counts as neither killed nor
// survived.

// ends runs work and fails the test if it does not return within two seconds.
func ends(t *testing.T, name string, work func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		work()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s did not end", name)
	}
}

// Each reader rejects a directory as its transcript and returns.
func TestReadersEnd(t *testing.T) {
	dir := t.TempDir()
	walker := &reader{names: names}
	for name, read := range map[string]func() error{
		"each": func() error {
			return walker.each(dir, func(turn) bool { return true })
		},
		"CutAll": func() error {
			_, err := CutAll(dir, t.TempDir(), names, when)
			return err
		},
		"sessionActions": func() error {
			_, err := sessionActions(dir)
			return err
		},
		"Seams": func() error {
			_, err := Seams(dir)
			return err
		},
	} {
		var err error
		ends(t, name, func() { err = read() })
		if err == nil {
			t.Errorf("%s read a directory", name)
		}
	}
}
