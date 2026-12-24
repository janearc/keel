// Package ollama is a client for a local model, qwen run by ollama. A local
// model is the only kind of reader allowed to see a raw window, and with the
// default address nothing it reads leaves the machine.
//
// keel does not rely on it. Asked to write a handoff, small local models
// swapped the owner's words with the agent's until the prompt explained the
// speaker labels, and they did not keep to the format.
//
// It is good for reading lines that something else chose and saying what they
// say, with the source kept next to the answer.
package ollama

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// Defaults. KEEL_OLLAMA and KEEL_MODEL override the address and the model.
const (
	defaultURL   = "http://localhost:11434/api/generate"
	defaultModel = "qwen3-14b-12k"
	// Bytes per chunk when reading a whole window, about 2.5k tokens. At
	// 22,000 the 14B model transcribed instead of summarizing.
	defaultChunk = 10000
	// The model runs only after the owner has been quiet this long, because
	// a large model on the GPU slows down the machine.
	quietFor = 45 * time.Minute
)

// Legend goes at the start of every prompt that shows the model a window or a
// handoff. Without it, both sizes of model tried put the agent's words under J.
const Legend = "In what follows, `OPERATOR` and `J` are the person, the " +
	"operator; `assistant` and `P` are the agent. Never swap them: a " +
	"line that files the agent's words under J, or hers under P, is the " +
	"worst error you can make."

// Client talks to one ollama endpoint with one model.
type Client struct {
	url     string
	model   string
	timeout time.Duration
}

// Model returns the name of the model the client uses.
func (client *Client) Model() string { return client.model }

// FromEnv returns a client configured by KEEL_OLLAMA (the endpoint) and
// KEEL_MODEL (the model).
func FromEnv() *Client {
	client := &Client{
		url:     defaultURL,
		model:   defaultModel,
		timeout: 15 * time.Minute,
	}
	if url := os.Getenv("KEEL_OLLAMA"); url != "" {
		client.url = url
	}
	if model := os.Getenv("KEEL_MODEL"); model != "" {
		client.model = model
	}
	return client
}

// errBusy means the owner typed too recently to use the GPU. KEEL_FORCE=1
// overrides it.
var errBusy = errors.New(
	"ollama: she is at the keyboard; the local model waits (KEEL_FORCE=1 " +
		"overrides)",
)

// Guard returns an error unless the owner has been quiet for quietFor or
// KEEL_FORCE is set. quiet is the time since their last typed turn.
func Guard(quiet time.Duration) error {
	if os.Getenv("KEEL_FORCE") != "" {
		return nil
	}
	if quiet < quietFor {
		return fmt.Errorf(
			"%w: %d min ago, needs %d",
			errBusy,
			int(quiet.Minutes()),
			int(quietFor.Minutes()),
		)
	}
	return nil
}

var think = regexp.MustCompile(`(?s)<think>.*?</think>`)

// Generate sends one prompt and returns the model's reply with any thinking
// block removed. It uses a low temperature and a 12k context, as the Python
// version did.
func (client *Client) Generate(prompt string, maxTokens int) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model": client.model, "prompt": prompt,
		"stream": false, "think": false,
		"options": map[string]any{
			"temperature": 0.2,
			"num_ctx":     12288,
			"num_predict": maxTokens,
		},
	})
	req, err := http.NewRequest("POST", client.url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("content-type", "application/json")
	resp, err := (&http.Client{Timeout: client.timeout}).Do(req)
	if err != nil {
		return "", fmt.Errorf("ollama: %w (is ollama running?)", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf(
			"ollama: %s: %s",
			resp.Status,
			strings.TrimSpace(string(raw)),
		)
	}
	var out struct {
		Response string `json:"response"`
		Error    string `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("ollama: bad reply: %w", err)
	}
	if out.Error != "" {
		return "", fmt.Errorf("ollama: %s", out.Error)
	}
	return strings.TrimSpace(think.ReplaceAllString(out.Response, "")), nil
}

// Up reports whether the endpoint answers, using a cheap request.
func (client *Client) Up() bool {
	url := strings.TrimSuffix(client.url, "/api/generate") + "/api/tags"
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Get(url)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

// chunkWindow splits a window on turn boundaries into chunks of about size
// bytes, without cutting a turn.
func chunkWindow(text string, size int) []string {
	var out []string
	cur := ""
	for _, part := range splitTurns(text) {
		if cur != "" && len(cur)+len(part) > size {
			out = append(out, cur)
			cur = ""
		}
		if cur != "" {
			cur += "\n"
		}
		cur += part
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

var turnHeader = regexp.MustCompile(`^### \d{4}-\d\d-\d\dT`)

// splitTurns splits a window into turns at their headings.
func splitTurns(text string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' && i+1 < len(text) &&
			turnHeader.MatchString(text[i+1:]) {
			parts = append(parts, text[start:i])
			start = i + 1
		}
	}
	return append(parts, text[start:])
}
