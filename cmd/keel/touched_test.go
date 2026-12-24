package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// record builds one transcript line: an assistant tool call if input is set,
// otherwise a user record with the given content.
func record(serial int, parent, stamp, id, name, input, content string) string {
	head := `{"parentUuid":` + parent + `,`
	tail := `,"uuid":"` + uuidN(serial) + `","timestamp":"2026-10-09T` +
		stamp + `.000Z","sessionId":"` + seamsSession + `"}`
	if input != "" {
		return head + `"type":"assistant",` +
			`"message":{"role":"assistant","content":[` +
			`{"type":"tool_use","id":"` + id + `","name":"` + name +
			`","input":` + input + `}]}` + tail
	}
	return head + `"type":"user","message":{"role":"user","content":` +
		content + `}` + tail
}

// quoted returns a uuid as a JSON parent value.
func quoted(serial int) string { return `"` + uuidN(serial) + `"` }

// setupTouched builds a transcript with a Bash append on the live branch, an
// Edit on a branch a rewind left behind, a Read, a tool result that only
// quotes the path and a subagent's cat.
func setupTouched(t *testing.T) (*paths, string) {
	t.Helper()
	home := setupRecord(t)
	userHome, _ := os.UserHomeDir()
	target := userHome + "/.config/game/config"
	result := `[{"type":"tool_result","tool_use_id":"toolu_1",` +
		`"content":"wrote ` + target + `"}]`
	lines := []string{
		record(1, "null", "20:26:00", "", "", "", `"add a block"`),
		record(2, quoted(1), "20:27:00", "toolu_1", "Bash",
			`{"command":"printf 'x' >> `+target+`",`+
				`"description":"add the block"}`, ""),
		record(3, quoted(2), "20:28:00", "toolu_2", "Edit",
			`{"file_path":"$HOME/.config/game/config",`+
				`"old_string":"a","new_string":"b"}`, ""),
		record(4, quoted(2), "20:29:00", "", "", "", result),
		record(5, quoted(4), "23:00:00", "toolu_3", "Read",
			`{"file_path":"~/.config/game/config"}`, ""),
	}
	dir := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p")
	sub := filepath.Join(dir, seamsSession, "subagents")
	os.MkdirAll(sub, 0o755)
	os.WriteFile(filepath.Join(dir, seamsSession+".jsonl"),
		[]byte(strings.Join(lines, "\n")+"\n"), 0o600)
	agent := record(9, "null", "21:00:00", "toolu_9", "Bash",
		`{"command":"cat ${HOME}/.config/game/config"}`, "")
	os.WriteFile(filepath.Join(sub, "agent-abc.jsonl"),
		[]byte(agent+"\n"), 0o600)
	return home, target
}

// touchedWhole checks the report over the whole transcript: the live calls,
// the call a rewind left behind and the subagent's call. A tool result is not
// counted as a call.
func touchedWhole(t *testing.T, home *paths, target string) {
	t.Helper()
	var out bytes.Buffer
	err := touched(home, &out, []string{target}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	report := out.String()
	for _, want := range []string{
		"touched " + target + "  session bbbbbbbb  " +
			"(the whole transcript)",
		"2026-10-09 13:27 PDT  line 2  Bash      printf 'x' >> " +
			target,
		"2026-10-09 13:28 PDT  line 3  Edit      " +
			"$HOME/.config/game/config  (left behind by a rewind)",
		"2026-10-09 16:00 PDT  line 5  Read      ~/.config/game/config",
		"2 on the live branch, 1 on branches a rewind left behind.",
		"2026-10-09 14:00 PDT  agent-abc.jsonl line 1  Bash      " +
			"cat ${HOME}/.config/game/config",
		"subagents: 1 transcripts read, 1 calls name it.",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("touched lacks %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "wrote ") {
		t.Errorf("a tool result is not a call:\n%s", report)
	}
}

// touchedWindow checks a time window that holds only the append.
func touchedWindow(t *testing.T, home *paths) {
	t.Helper()
	var out bytes.Buffer
	window := []string{"~/.config/game/config",
		"2026-10-09 13:00", "2026-10-09 13:27"}
	if err := touched(home, &out, window, time.Now()); err != nil {
		t.Fatal(err)
	}
	report := out.String()
	span := "(2026-10-09 13:00 to 2026-10-09 13:27 PDT)"
	if !strings.Contains(report, "1 on the live branch, 0 on branches") ||
		strings.Contains(report, "Read") ||
		!strings.Contains(report, span) {
		t.Errorf("window:\n%s", report)
	}
}

// touchedNone checks a path that no call names, and that giving no path is an
// error.
func touchedNone(t *testing.T, home *paths) {
	t.Helper()
	var out bytes.Buffer
	touched(home, &out, []string{"/etc/hosts"}, time.Now())
	if !strings.Contains(out.String(), "none: no tool call in the "+
		"transcript names it in these spellings: /etc/hosts.") {
		t.Errorf("none:\n%s", out.String())
	}
	if err := touched(home, &out, nil, time.Now()); err == nil {
		t.Error("no path is an error")
	}
}

func TestTouched(t *testing.T) {
	home, target := setupTouched(t)
	touchedWhole(t, home, target)
	touchedWindow(t, home)
	touchedNone(t, home)
}

func TestPathForms(t *testing.T) {
	got := pathForms("/srv/owner/.config/game/config/", "/srv/owner")
	want := []string{"/srv/owner/.config/game/config",
		"~/.config/game/config", "$HOME/.config/game/config",
		"${HOME}/.config/game/config"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("forms: %v", got)
	}
	if got := pathForms("/etc/hosts", "/srv/owner"); len(got) != 1 {
		t.Errorf("outside home: %v", got)
	}
}
