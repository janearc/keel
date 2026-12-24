package main

import (
	"strings"
	"testing"
)

// TestGrantFlowOnePathOnly checks that a grant does not carry a second
// protected path along in the same command, before or after the granted one,
// and that the refused call does not spend the grant.
func TestGrantFlowOnePathOnly(t *testing.T) {
	flow := setupGrantFlow(t)
	drive(t, flow.with("grant", flow.target, "add"), "")
	first := "printf 'x' >> " + flow.target
	second := first + "-other"
	for _, command := range []string{
		first + "; " + second,
		second + "; " + first,
	} {
		both := strings.Replace(flow.write, first, command, 1)
		if both == flow.write {
			t.Fatal("the call was not changed")
		}
		if code, _, errs := drive(t, flow.base, both); code != 2 ||
			!strings.Contains(errs, "refused Bash") {
			t.Errorf("%s: %d %q", command, code, errs)
		}
	}
	if code, _, errs := drive(t, flow.base, flow.write); code != 0 {
		t.Errorf("the grant is still open: %d %q", code, errs)
	}
}
