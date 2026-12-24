package ollama

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGuard(t *testing.T) {
	t.Setenv("KEEL_FORCE", "")
	if err := Guard(10 * time.Minute); err == nil {
		t.Error("ten minutes is not quiet")
	}
	if err := Guard(46 * time.Minute); err != nil {
		t.Errorf("forty-six minutes is quiet: %v", err)
	}
	t.Setenv("KEEL_FORCE", "1")
	if err := Guard(0); err != nil {
		t.Errorf("her override: %v", err)
	}
}

func TestGenerate(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(
		http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
			json.NewDecoder(req.Body).Decode(&got)
			json.NewEncoder(out).
				Encode(map[string]string{"response": "<think>pondering</think>\n  the answer  \n"})
		}),
	)
	defer srv.Close()
	client := &Client{
		url:     srv.URL + "/api/generate",
		model:   "m",
		timeout: time.Second,
	}
	out, err := client.Generate("q", 50)
	if err != nil || out != "the answer" {
		t.Errorf("got %q %v", out, err)
	}
	if got["model"] != "m" || got["stream"] != false ||
		got["think"] != false {
		t.Errorf("request: %v", got)
	}
	if opts := got["options"].(map[string]any); opts["num_predict"].(float64) != 50 ||
		opts["temperature"].(float64) != 0.2 {
		t.Errorf("options: %v", opts)
	}
}

func TestGenerateErrors(t *testing.T) {
	srv := httptest.NewServer(
		http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
			json.NewEncoder(out).
				Encode(map[string]string{"error": "model not found"})
		}),
	)
	defer srv.Close()
	client := &Client{url: srv.URL, model: "m", timeout: time.Second}
	if _, err := client.Generate("q", 1); err == nil ||
		!strings.Contains(err.Error(), "model not found") {
		t.Errorf("got %v", err)
	}
	down := &Client{
		url:     "http://127.0.0.1:1/api/generate",
		model:   "m",
		timeout: time.Second,
	}
	if _, err := down.Generate("q", 1); err == nil ||
		!strings.Contains(err.Error(), "is ollama running") {
		t.Errorf("got %v", err)
	}
	if down.Up() {
		t.Error("nothing listens on port 1")
	}
}

func TestChunks(t *testing.T) {
	turn := func(number int, body string) string {
		return "### 2026-10-08T07:0" + string(
			rune('0'+number),
		) + ":00  OPERATOR\n\n" + body + "\n"
	}
	text := "<!-- window -->\n\n" + turn(
		1,
		strings.Repeat("a", 40),
	) + "\n" + turn(
		2,
		strings.Repeat("b", 40),
	) + "\n" + turn(
		3,
		strings.Repeat("c", 40),
	)
	// The comment and first two turns are 157 characters. The third would
	// go past 160, so it starts the second chunk.
	chunks := chunkWindow(text, 160)
	if len(chunks) != 2 {
		t.Fatalf("got %d chunks: %q", len(chunks), chunks)
	}
	if count := len(chunkWindow(text, 120)); count != 3 {
		t.Errorf("at 120 each turn is its own chunk: got %d", count)
	}
	// A chunk never cuts a turn: each turn header starts a line in exactly
	// one chunk.
	for _, chunk := range chunks {
		if strings.Count(
			chunk,
			"\n### ",
		)+boolToInt(
			strings.HasPrefix(chunk, "### "),
		) == 0 &&
			!strings.HasPrefix(chunk, "<!--") {
			t.Errorf("chunk without a whole turn: %q", chunk)
		}
	}
	if !strings.Contains(chunks[0], "aaaa") ||
		!strings.Contains(chunks[1], "cccc") ||
		strings.Contains(chunks[1], "aaaa") {
		t.Errorf("chunks: %q", chunks)
	}
}

func boolToInt(flag bool) int {
	if flag {
		return 1
	}
	return 0
}
