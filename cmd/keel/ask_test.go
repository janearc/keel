package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupAsk(t *testing.T) *paths {
	t.Helper()
	root := t.TempDir()
	data := filepath.Join(root, "data")
	t.Setenv("KEEL_ROOT", data)
	t.Setenv("KEEL_SID", "ask-1")
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	os.MkdirAll(filepath.Join(data, "keel", "handoffs"), 0o755)
	os.MkdirAll(filepath.Join(data, "themes"), 0o755)
	os.WriteFile(
		filepath.Join(data, "themes", "the-trellis.md"),
		[]byte(
			"# the-trellis\nstate: live\nopened: 2026-09-19\ntouched: 2026-09-19\n\ncedar slats, yard-wide, today.\n- 2026-09-19  she leans cedar slats; a plain trellis that says tbd is fine for now.\n",
		),
		0o644,
	)
	os.WriteFile(
		filepath.Join(data, "keel", "handoffs", "23.md"),
		[]byte(
			"# handoff w23\n\nCORRECT\nJ→P correct =\"i don't want to repaint the lattice right now\" [w23 01:44]\n\nLAST\nJ =\"roses next\" [w23 01:38]\n",
		),
		0o644,
	)
	os.WriteFile(
		filepath.Join(data, "keel", "handoffs", "now.md"),
		[]byte(
			"# handoff now\n\nREGISTER\nJ =\"ok fine\" [now 10:10]\n",
		),
		0o644,
	)
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func TestAskTerms(t *testing.T) {
	got := askTerms("What did she say about the trellis, and when?")
	if strings.Join(got, ",") != "trellis" {
		t.Errorf("terms: %v (stop words and short words dropped)", got)
	}
}

// TestAskSpeaker checks that "she" in the question keeps only the owner's
// lines, and that "he" keeps only the agent's.
func TestAskSpeaker(t *testing.T) {
	if askSpeakerT("what did she say about it", "owner") != "J" ||
		askSpeakerT("what did he commit to", "owner") != "P" ||
		askSpeakerT("the trellis", "owner") != "" ||
		askSpeakerT("what did bramble decide", "owner") != "P" {
		t.Error("speaker from the question")
	}
	home := setupAsk(t)
	os.WriteFile(
		filepath.Join(home.handoffs, "24.md"),
		[]byte(
			"# handoff w24\n\nCOMMIT\nP =\"I will write the trellis page tonight\" [w24 02:00]\n",
		),
		0o644,
	)
	t.Setenv("KEEL_OLLAMA", "http://127.0.0.1:1/api/generate")
	var out bytes.Buffer
	if err := ask(home, &out, "what did she say about the lattice", time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "[w23 01:44]") ||
		strings.Contains(
			out.String(),
			"I will write the trellis page",
		) {
		t.Errorf("her lines kept, his dropped:\n%s", out.String())
	}
	out.Reset()
	if err := ask(home, &out, "what did he say about the trellis", time.Now()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "[w23 01:44]") ||
		!strings.Contains(
			out.String(),
			"I will write the trellis page",
		) {
		t.Errorf("his lines kept, hers dropped:\n%s", out.String())
	}
}

func TestAskLexicalWithoutModel(t *testing.T) {
	home := setupAsk(t)
	t.Setenv(
		"KEEL_OLLAMA",
		"http://127.0.0.1:1/api/generate",
	) // nothing listens here
	var out bytes.Buffer
	if err := ask(home, &out, "what did she say about the lattice and the trellis?", time.Now()); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"theme the-trellis (", "handoff w23 (", `i don't want to repaint the lattice right now" [w23 01:44]`, "cedar", "the local model is not running", "(recorded in "} {
		if !strings.Contains(text, want) {
			t.Errorf("ask lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "ok fine") {
		t.Error("an unmatched handoff line leaked in")
	}
	recs, _ := filepath.Glob(filepath.Join(home.root, "asks", "*.md"))
	if len(recs) != 1 {
		t.Errorf("records: %v", recs)
	}
}

func TestAskWithModel(t *testing.T) {
	home := setupAsk(t)
	var prompt string
	srv := httptest.NewServer(
		http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			if strings.HasSuffix(req.URL.Path, "/api/tags") {
				resp.WriteHeader(200)
				return
			}
			var payload map[string]any
			json.NewDecoder(req.Body).Decode(&payload)
			prompt, _ = payload["prompt"].(string)
			json.NewEncoder(resp).
				Encode(map[string]string{"response": "She leans cedar and did not want to repaint this week [w23 01:44]."})
		}),
	)
	defer srv.Close()
	t.Setenv("KEEL_OLLAMA", srv.URL+"/api/generate")
	t.Setenv("KEEL_MODEL", "fake")
	t.Setenv("KEEL_FORCE", "1") // there is no transcript to measure idle time against
	var out bytes.Buffer
	if err := ask(home, &out, "what did she say about the lattice or trellis?", time.Now()); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "## fake says\n\nShe leans cedar") {
		t.Errorf("answer missing:\n%s", text)
	}
	// The model saw the legend, the question and only the matched lines.
	if !strings.HasPrefix(
		prompt,
		"In what follows, `OPERATOR` and `J` are the person",
	) ||
		!strings.Contains(prompt, "QUESTION: what did she say about the lattice or trellis?") ||
		!strings.Contains(prompt, "[w23 01:44]") ||
		strings.Contains(prompt, "ok fine") {
		t.Errorf("prompt:\n%s", prompt)
	}
	body, _ := os.ReadFile(
		func() string {
			matches, _ := filepath.Glob(filepath.Join(home.root, "asks", "*.md"))
			return matches[0]
		}(),
	)
	if !strings.Contains(string(body), "## fake says") {
		t.Error("the answer was not recorded")
	}
}

func TestAskGuardHolds(t *testing.T) {
	home := setupAsk(t)
	srv := httptest.NewServer(
		http.HandlerFunc(
			func(resp http.ResponseWriter, req *http.Request) { resp.WriteHeader(200) },
		),
	)
	defer srv.Close()
	t.Setenv("KEEL_OLLAMA", srv.URL+"/api/generate")
	t.Setenv("KEEL_FORCE", "")
	// A transcript in which the owner typed a minute ago.
	projects := os.Getenv("KEEL_PROJECTS")
	dir := filepath.Join(projects, "-p")
	os.MkdirAll(dir, 0o755)
	now := time.Now().UTC()
	os.WriteFile(
		filepath.Join(dir, "ask-1.jsonl"),
		[]byte(
			`{"type":"user","timestamp":"`+now.Add(-time.Minute).
				Format(time.RFC3339Nano)+
				`","message":{"role":"user","content":"hi"}}`+"\n",
		),
		0o600,
	)
	var out bytes.Buffer
	if err := ask(home, &out, "trellis", now); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "she is at the keyboard") ||
		strings.Contains(out.String(), " says\n") {
		t.Errorf("the guard did not hold:\n%s", out.String())
	}
}

// askSpeakerT is askSpeaker with "bramble" as the agent's name.
func askSpeakerT(question string, owner string) string {
	return askSpeaker(question, owner, "bramble")
}
