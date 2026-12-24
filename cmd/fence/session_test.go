package main

import (
	"strings"
	"testing"
)

// TestSetsSession checks that a shell command that sets the session id is
// refused, whatever else it does. One that only reads it, or sets a variable
// with a longer name, is judged as usual.
func TestSetsSession(t *testing.T) {
	roots, log := files(t)
	args := []string{"--roots", roots, "--log", log}
	call := func(command string) string {
		quoted := strings.ReplaceAll(command, `"`, `\"`)
		return `{"session_id":"s1","tool_name":"Bash",` +
			`"tool_input":{"command":"` + quoted + `"}}`
	}
	for _, command := range []string{
		"CLAUDE_CODE_SESSION_ID=x fence vulture use --sessions a",
		"CLAUDE_CODE_SESSION_ID= fence vulture use --sessions a",
		"export CLAUDE_CODE_SESSION_ID=x; ls",
		"env CLAUDE_CODE_SESSION_ID=x ls",
		"CLAUDE_CODE_SESSION_ID+=x ls",
		"echo ${CLAUDE_CODE_SESSION_ID:=x}",
		"cd /tmp && CLAUDE_CODE_SESSION_ID=x ls",
	} {
		code, _, errs := drive(t, args, call(command))
		if code != 2 || !strings.Contains(errs, "refused Bash: it "+
			"sets the session id, which is the harness's to say") {
			t.Errorf("%s: %d %q", command, code, errs)
		}
	}
	crush := `{"session_id":"s1","tool_name":"bash","tool_input":` +
		`{"command":"CRUSH_SESSION_ID=x ls"}}`
	if code, _, errs := drive(t, args, crush); code != 2 ||
		!strings.Contains(errs, "refused bash: it sets the session id") {
		t.Errorf("crush's bash setting its own: %d %q", code, errs)
	}
	for _, command := range []string{
		"echo $CLAUDE_CODE_SESSION_ID",
		"MY_CLAUDE_CODE_SESSION_ID=x ls",
		"ls",
	} {
		if code, _, errs := drive(t, args, call(command)); code != 0 {
			t.Errorf("%s: %d %q", command, code, errs)
		}
	}
	write := `{"session_id":"s1","tool_name":"Write","tool_input":` +
		`{"file_path":"/tmp/x","content":"CLAUDE_CODE_SESSION_ID=x"}}`
	if code, _, _ := drive(t, args, write); code != 0 {
		t.Error("a write whose content names the variable is not a shell")
	}
}
