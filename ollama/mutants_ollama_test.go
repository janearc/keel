package ollama

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The defaults match the Python version's.
func TestDefaultsAreTheDocumentedNumbers(t *testing.T) {
	if defaultChunk != 10000 {
		t.Errorf("chunk is %d", defaultChunk)
	}
	if quietFor != 45*time.Minute {
		t.Errorf("quiet is %v", quietFor)
	}
}

// Guard refuses until the whole quiet period has passed.
func TestGuardEdge(t *testing.T) {
	t.Setenv("KEEL_FORCE", "")
	if err := Guard(quietFor); err != nil {
		t.Errorf("exactly quiet enough: %v", err)
	}
	if err := Guard(quietFor - time.Nanosecond); err == nil {
		t.Error("a moment short of quiet enough")
	}
}

// FromEnv reads the endpoint and model from the environment and keeps the
// defaults for blank values.
func TestFromEnv(t *testing.T) {
	t.Setenv("KEEL_OLLAMA", "")
	t.Setenv("KEEL_MODEL", "")
	client := FromEnv()
	if client.url != defaultURL || client.model != defaultModel ||
		client.timeout != 15*time.Minute {
		t.Errorf("defaults: %+v", client)
	}
	t.Setenv("KEEL_OLLAMA", "http://127.0.0.1:1/x")
	t.Setenv("KEEL_MODEL", "tiny")
	client = FromEnv()
	if client.url != "http://127.0.0.1:1/x" || client.model != "tiny" {
		t.Errorf("from env: %+v", client)
	}
}

// The request carries the context size the Python version used.
func TestGenerateSendsContextSize(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(
		http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
			json.NewDecoder(req.Body).Decode(&got)
			out.Write([]byte(`{"response":"ok"}`))
		}),
	)
	defer srv.Close()
	client := &Client{url: srv.URL, model: "m", timeout: time.Second}
	if _, err := client.Generate("q", 5); err != nil {
		t.Fatal(err)
	}
	opts, _ := got["options"].(map[string]any)
	if opts["num_ctx"] != float64(12288) {
		t.Errorf("options: %v", opts)
	}
}

// A URL that cannot form a request is an error that does not mention the model.
func TestGenerateBadURL(t *testing.T) {
	client := &Client{url: "http://a\x7fb/", model: "m", timeout: time.Second}
	_, err := client.Generate("q", 1)
	if err == nil || strings.Contains(err.Error(), "is ollama running") {
		t.Errorf("got %v", err)
	}
}

// A truncated reply is an error, even if what arrived parses as a reply.
func TestGenerateTruncatedBody(t *testing.T) {
	srv := httptest.NewServer(
		http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
			out.Header().Set("Content-Length", "1000")
			out.Write([]byte(`{"response":"hi"}`))
		}),
	)
	defer srv.Close()
	client := &Client{url: srv.URL, model: "m", timeout: time.Second}
	out, err := client.Generate("q", 1)
	if err == nil || out != "" {
		t.Errorf("got %q %v", out, err)
	}
}

// A non-200 status is an error that includes the status and body.
func TestGenerateStatus(t *testing.T) {
	srv := httptest.NewServer(
		http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
			out.WriteHeader(404)
			out.Write([]byte(`{"response":"x"} no such model` + "\n"))
		}),
	)
	defer srv.Close()
	client := &Client{url: srv.URL, model: "m", timeout: time.Second}
	out, err := client.Generate("q", 1)
	if err == nil || out != "" ||
		!strings.Contains(err.Error(), "404") ||
		!strings.HasSuffix(err.Error(), "no such model") {
		t.Errorf("got %q %v", out, err)
	}
}

// A reply that is not JSON is an error saying so.
func TestGenerateNotJSON(t *testing.T) {
	srv := httptest.NewServer(
		http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
			out.Write([]byte("this is not json"))
		}),
	)
	defer srv.Close()
	client := &Client{url: srv.URL, model: "m", timeout: time.Second}
	_, err := client.Generate("q", 1)
	if err == nil || !strings.Contains(err.Error(), "bad reply") {
		t.Errorf("got %v", err)
	}
}

// Up queries the tags endpoint and is true only for a 200.
func TestUpStatuses(t *testing.T) {
	status := 200
	var path string
	srv := httptest.NewServer(
		http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
			path = req.URL.Path
			out.WriteHeader(status)
		}),
	)
	defer srv.Close()
	client := &Client{url: srv.URL + "/api/generate"}
	for code, want := range map[int]bool{
		200: true, 201: false, 204: false, 404: false, 500: false,
	} {
		status = code
		if got := client.Up(); got != want {
			t.Errorf("status %d: got %v", code, got)
		}
		if path != "/api/tags" {
			t.Errorf("asked %q", path)
		}
	}
}

// Up gives up after two seconds on an endpoint that never answers.
func TestUpTimesOut(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(
		http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
			select {
			case <-release:
			case <-time.After(6 * time.Second):
			}
		}),
	)
	defer srv.Close()
	defer close(release)
	client := &Client{url: srv.URL}
	start := time.Now()
	up := client.Up()
	took := time.Since(start)
	if up {
		t.Error("an endpoint that never answers is not up")
	}
	if took < time.Second || took > 2600*time.Millisecond {
		t.Errorf("gave up after %v, want about two seconds", took)
	}
}

const head1 = "### 2026-10-08T07:00:00  OPERATOR\n\naa"
const head2 = "### 2026-10-08T07:01:00  assistant\n\nbb"

// Two turns whose lengths add up to the size share a chunk. One character less
// and they do not.
func TestChunksSizeEdge(t *testing.T) {
	text := head1 + "\n" + head2
	size := len(head1) + len(head2)
	if got := chunkWindow(text, size); len(got) != 1 {
		t.Errorf("at the size: %q", got)
	}
	if got := chunkWindow(text, size-1); len(got) != 2 {
		t.Errorf("one under: %q", got)
	}
}

// Joining the chunks with one newline restores the turns.
func TestChunksRejoin(t *testing.T) {
	text := "intro\n" + head1 + "\n" + head2
	got := chunkWindow(text, 1000)
	if len(got) != 1 || got[0] != text {
		t.Errorf("got %q", got)
	}
}

// A window that starts with a newline before its first heading loses that
// newline, since the split falls there.
func TestChunksLeadingNewline(t *testing.T) {
	got := chunkWindow("\n"+head1, 1000)
	if len(got) != 1 || got[0] != head1 {
		t.Errorf("got %q", got)
	}
}

// A heading counts only at the start of a line and only if it is exactly a
// heading.
func TestChunksOnlyRealHeadings(t *testing.T) {
	inline := "some words " + head1
	if got := chunkWindow(inline, 5); len(got) != 1 || got[0] != inline {
		t.Errorf("inline: %q", got)
	}
	longer := "x\n#" + head1
	if got := chunkWindow(longer, 5); len(got) != 1 || got[0] != longer {
		t.Errorf("four hashes: %q", got)
	}
}
