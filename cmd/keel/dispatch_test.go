package main

import (
	"strings"
	"testing"
)

// TestDispatchPassesEveryWord checks that the vorrh commands that take
// arguments get all of them from main's dispatch, the first one included.
// integrity reports on the agent named, and lore reads the file that follows
// the agent's name.
func TestDispatchPassesEveryWord(test *testing.T) {
	tempVorrh(test)
	code, _, errs := drive(test, "", "integrity", "nobody")
	if code != 1 || !strings.Contains(errs, "no agent nobody") {
		test.Errorf("integrity nobody: %d %q", code, errs)
	}
	code, _, errs = drive(test, "", "lore", "nobody", "/no/such/lorrh.md")
	if code != 1 || !strings.Contains(errs, "the lorrh to lay") {
		test.Errorf("lore nobody FILE: %d %q", code, errs)
	}
}
