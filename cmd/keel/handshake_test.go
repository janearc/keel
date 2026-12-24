package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/keel/transcript"
)

const hsFixture = `{"type":"user","timestamp":"2026-10-08T07:03:00.000Z","message":{"role":"user","content":"hello"}}
{"type":"assistant","timestamp":"2026-10-08T07:03:30.000Z","effort":"xhigh","message":{"role":"assistant","model":"claude-fable-5-1","content":[{"type":"text","text":"hi"}]}}
{"type":"system","subtype":"compact_boundary","timestamp":"2026-10-08T08:00:00.000Z","compactMetadata":{"trigger":"manual","preTokens":100000,"postTokens":12500}}
{"type":"assistant","timestamp":"2026-10-08T08:01:00.000Z","isApiErrorMessage":true,"message":{"role":"assistant","content":[{"type":"text","text":"API Error: safeguards flagged this message. Details: ` + "`[cyber]`" + `"}]}}
{"type":"user","timestamp":"2026-10-08T08:02:00.000Z","message":{"role":"user","content":"again"}}
`

func setupHandshake(t *testing.T) *paths {
	t.Helper()
	root := t.TempDir()
	data := filepath.Join(root, "data")
	projects := t.TempDir()
	spoolDir := t.TempDir()
	t.Setenv("KEEL_ROOT", data)
	t.Setenv("KEEL_SID", "hs-1")
	t.Setenv("KEEL_PROJECTS", projects)
	t.Setenv("KEEL_SPOOL", spoolDir)
	t.Setenv("KEEL_WAKE", filepath.Join(root, "wake"))
	os.MkdirAll(filepath.Join(data, "keel", "handoffs"), 0o755)
	os.MkdirAll(filepath.Join(root, "wake"), 0o755)
	pdir := filepath.Join(projects, "-p")
	os.MkdirAll(pdir, 0o755)
	os.WriteFile(
		filepath.Join(pdir, "hs-1.jsonl"),
		[]byte(hsFixture),
		0o600,
	)
	os.WriteFile(
		filepath.Join(spoolDir, "hs-1.json"),
		[]byte(
			`{"model":{"display_name":"Fable 5.1"},"context_window":{"used_percentage":42.5},"cost":{"total_cost_usd":12.345}}`,
		),
		0o600,
	)
	handshakeSeedKeel(root, data)
	handshakeSeedMemory(projects)
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

// handshakeSeedKeel writes the recall questions, the hand-written handoff and
// now.md into a new record.
func handshakeSeedKeel(root, data string) {
	os.WriteFile(
		filepath.Join(data, "keel", "handshake-checks.json"),
		[]byte(
			`[{"q":"where is the handoff by hand?","must_contain":["wake/HANDOFF.md"]},{"q":"what did she plant?","must_contain":["plant"]},{"q":"which verb gates a seam?","must_contain":["check"]}]`,
		),
		0o600,
	)
	os.WriteFile(
		filepath.Join(root, "wake", "HANDOFF.md"),
		[]byte(
			"session 12345678-1234-1234-1234-123456789abc, by hand\n\n## now\n",
		),
		0o644,
	)
	os.WriteFile(
		filepath.Join(data, "keel", "handoffs", "now.md"),
		[]byte("# handoff now\n"),
		0o644,
	)
}

// handshakeSeedMemory creates an auto-memory directory, with a two-line index
// and one file, under the fake projects directory for this process's cwd.
func handshakeSeedMemory(projects string) {
	cwd, _ := os.Getwd()
	mem := filepath.Join(projects, transcript.ProjectDir(cwd), "memory")
	os.MkdirAll(mem, 0o755)
	os.WriteFile(filepath.Join(mem, "one.md"), []byte("x"), 0o644)
	os.WriteFile(
		filepath.Join(mem, "MEMORY.md"),
		[]byte("- [one](one.md)\n- [two](two.md)\n"),
		0o644,
	)
}

// handshakeReportWants are the lines the first report must contain.
var handshakeReportWants = []string{
	"keel handshake (hook: clear)",
	"YOU JUST WOKE FROM A CLEAR",
	"ran as      fable-5-1 x1; effort xhigh x1",
	"context     42% used; cost $12.34",
	"compactions 1; last 2026-10-08T08:00Z manual: 12,500 of 100,000 tokens kept (12.5%)",
	"turns       hers 2, the agent 2", // the API error is an assistant record with text, so it counts
	"by hand", "written from session 12345678",
	"memory      1 files, 2 index lines",
	"REFUSALS    1 new since the last handshake (1 in all; codes cyber)",
	"(1) where is the handoff by hand?",
	"(3) which verb gates a seam?",
}

func TestHandshakeReportsAndRecords(t *testing.T) {
	home := setupHandshake(t)
	clock := time.Date(2026, 10, 8, 20, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	if err := handshake(home, &out, "clear", clock); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range handshakeReportWants {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
	files, _ := filepath.Glob(filepath.Join(home.root, "handshakes", "*.json"))
	if len(files) != 1 {
		t.Fatalf("records: %v", files)
	}
	var rec hsRecord
	raw, _ := os.ReadFile(files[0])
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Compactions != 1 || rec.LastCompaction.Pre != 100000 ||
		rec.Refusals != 1 ||
		rec.RefusalsCodes[0] != "cyber" ||
		rec.Recall != "" ||
		rec.PrevHandshake != "" {
		t.Errorf("record: %+v", rec)
	}
	handshakeSecondRun(t, home, clock)
}

// handshakeSecondRun changes the memory directory and runs the handshake
// again. The report must show the difference from the first run, and must not
// count the earlier refusal as new.
func handshakeSecondRun(t *testing.T, home *paths, clock time.Time) {
	t.Helper()
	cwd, _ := os.Getwd()
	mem := filepath.Join(
		os.Getenv("KEEL_PROJECTS"),
		transcript.ProjectDir(cwd),
		"memory",
	)
	os.WriteFile(filepath.Join(mem, "two.md"), []byte("y"), 0o644)
	os.Remove(filepath.Join(mem, "one.md"))
	var out bytes.Buffer
	if err := handshake(home, &out, "manual", clock.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "+1 -1 (two)") ||
		strings.Contains(text, "REFUSALS") ||
		strings.Contains(text, "YOU JUST WOKE") {
		t.Errorf("second run:\n%s", text)
	}
}

func TestHandshakeAnswer(t *testing.T) {
	home := setupHandshake(t)
	var out bytes.Buffer
	if err := handshakeAnswer(home, &out, []string{"x"}); err == nil {
		t.Error("answering with no handshake recorded should error")
	}
	if err := handshake(home, &out, "manual", time.Now()); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := handshakeAnswer(home, &out, []string{"it is in wake/HANDOFF.md", "she said to plant beans", "the gate is keel wake"}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.HasPrefix(text, "recall 2/3\n") ||
		!strings.Contains(text, "(1) ok") ||
		!strings.Contains(text, "(2) ok") ||
		!strings.Contains(text, "(3) MISS: expected check") {
		t.Errorf("score:\n%s", text)
	}
	rec, _ := lastRecord(home)
	if rec == nil || rec.Recall != "2/3" {
		t.Errorf("recall not written: %+v", rec)
	}
}

func TestHandshakeWithoutSpoolOrChecks(t *testing.T) {
	home := setupHandshake(t)
	os.Remove(filepath.Join(home.keel, "handshake-checks.json"))
	t.Setenv("KEEL_SPOOL", t.TempDir())
	var out bytes.Buffer
	if err := handshake(home, &out, "manual", time.Now()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "context ") ||
		!strings.Contains(out.String(), "no questions") {
		t.Errorf("got:\n%s", out.String())
	}
}

// TestMemoryDirAndIndexCap checks that autoMemoryDirectory in the working
// directory's settings sets the memory directory, and that an index over the
// harness's load limit is reported.
func TestMemoryDirAndIndexCap(t *testing.T) {
	cwd := t.TempDir()
	mem := filepath.Join(t.TempDir(), "elsewhere")
	os.MkdirAll(filepath.Join(cwd, ".claude"), 0o755)
	os.MkdirAll(mem, 0o755)
	t.Setenv("KEEL_MEMORY", "")
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	if got := memoryDir(nil, cwd); got != filepath.Join(
		os.Getenv("KEEL_PROJECTS"),
		transcript.ProjectDir(cwd),
		"memory",
	) {
		t.Errorf("default: %s", got)
	}
	os.WriteFile(
		filepath.Join(cwd, ".claude", "settings.local.json"),
		[]byte(`{"autoMemoryDirectory": "`+mem+`"}`),
		0o644,
	)
	if got := memoryDir(nil, cwd); got != mem {
		t.Errorf("from settings: %s", got)
	}
	os.WriteFile(filepath.Join(mem, "a.md"), []byte("x"), 0o644)
	os.WriteFile(
		filepath.Join(mem, "MEMORY.md"),
		[]byte("- [a](a.md) "+strings.Repeat("hook ", 20)+"\n"),
		0o644,
	)
	files, lines, indexBytes, _ := memory(nil, cwd)
	if len(files) != 1 || lines != 1 || indexBytes < 100 {
		t.Errorf("memory: %v %d %d", files, lines, indexBytes)
	}
	if indexVerdict(156, 20000) != "" ||
		!strings.Contains(indexVerdict(156, 24000), "near") ||
		!strings.Contains(indexVerdict(156, 26451), "OVER") ||
		!strings.Contains(indexVerdict(201, 1000), "OVER") ||
		!strings.Contains(indexVerdict(195, 1000), "near") {
		t.Error(
			"verdict: silent well under, near within 1,500 bytes or 10 lines, OVER past either cap",
		)
	}
}
