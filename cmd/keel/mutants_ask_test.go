package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// askBare returns a record with no themes or handoffs and no model to reach.
func askBare(t *testing.T) *paths {
	t.Helper()
	data := filepath.Join(t.TempDir(), "data")
	t.Setenv("KEEL_ROOT", data)
	t.Setenv("KEEL_SID", "ask-2")
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	t.Setenv("KEEL_OLLAMA", "http://127.0.0.1:1")
	t.Setenv("KEEL_FORCE", "")
	os.MkdirAll(filepath.Join(data, "keel", "handoffs"), 0o755)
	os.MkdirAll(filepath.Join(data, "themes"), 0o755)
	home, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

// askHandoff writes a handoff file with the given lines.
func askHandoff(t *testing.T, home *paths, name string, lines ...string) {
	t.Helper()
	body := "# handoff " + name + "\n\n" + strings.Join(lines, "\n") + "\n"
	err := os.WriteFile(filepath.Join(home.handoffs, name+".md"),
		[]byte(body), 0o644)
	if err != nil {
		t.Fatal(err)
	}
}

// askTheme writes a live theme with the given lines.
func askTheme(t *testing.T, home *paths, name string, lines ...string) {
	t.Helper()
	body := "# " + name + "\nstate: live\nopened: 2026-09-19\n" +
		"touched: 2026-09-19\n\n" + strings.Join(lines, "\n") + "\n"
	err := os.WriteFile(filepath.Join(themesDir(home), name+".md"),
		[]byte(body), 0o644)
	if err != nil {
		t.Fatal(err)
	}
}

// askClock is a fixed time, used to name the ask record.
var askClock = time.Date(2026, 10, 12, 9, 30, 0, 0, time.UTC)

// TestAskTermsLength checks that search terms need at least three letters.
func TestAskTermsLength(t *testing.T) {
	got := askTerms("ox cat Dogs")
	if strings.Join(got, ",") != "cat,dogs" {
		t.Errorf("terms: %v", got)
	}
}

// TestAskSearchSpeakerFilter checks that filtering by speaker keeps that
// speaker's handoff lines, lines with no speaker, and every theme line.
func TestAskSearchSpeakerFilter(t *testing.T) {
	home := askBare(t)
	askTheme(t, home, "plans", "Plain licence note")
	askHandoff(t, home, "11", "J licence one", "P licence two",
		"plain licence three")
	hits, err := askSearch(home, []string{"licence"}, "J")
	if err != nil || len(hits) != 2 {
		t.Fatalf("hits: %v %v", hits, err)
	}
	by := map[string]askHit{}
	for _, hit := range hits {
		by[hit.source] = hit
	}
	theme := by["theme plans"]
	if theme.score != 1 || len(theme.lines) != 1 {
		t.Errorf("a theme keeps every line: %+v", theme)
	}
	hand := by["handoff w11"]
	if hand.score != 2 || strings.Join(hand.lines, "|") !=
		"J licence one|plain licence three" {
		t.Errorf("speaker J: %+v", hand)
	}
	hits, _ = askSearch(home, []string{"licence"}, "")
	for _, hit := range hits {
		if hit.source == "handoff w11" && hit.score != 3 {
			t.Errorf("no speaker keeps all three: %+v", hit)
		}
	}
}

// TestAskSearchScoreAndLines checks that the score counts every occurrence,
// that only matching lines are kept, at most twelve, and that a file with no
// match is not a hit.
func TestAskSearchScoreAndLines(t *testing.T) {
	home := askBare(t)
	var lines []string
	for i := 0; i < 14; i++ {
		lines = append(lines, "the licence again", "an idle line")
	}
	lines = append(lines, "licence licence licence")
	askHandoff(t, home, "12", lines...)
	askHandoff(t, home, "13", "nothing of note")
	hits, err := askSearch(home, []string{"licence"}, "")
	if err != nil || len(hits) != 1 {
		t.Fatalf("hits: %+v %v", hits, err)
	}
	hit := hits[0]
	if hit.score != 17 || len(hit.lines) != 12 {
		t.Errorf("score %d, %d lines", hit.score, len(hit.lines))
	}
	for _, line := range hit.lines {
		if !strings.Contains(line, "licence") {
			t.Errorf("a line that matches nothing was kept: %q", line)
		}
	}
	none, _ := askSearch(home, []string{"absent"}, "")
	if len(none) != 0 {
		t.Errorf("nothing matches: %+v", none)
	}
}

// TestAskSearchOrderAndCap checks that the eight best files are returned,
// highest score first.
func TestAskSearchOrderAndCap(t *testing.T) {
	home := askBare(t)
	for k := 1; k <= 9; k++ {
		lines := make([]string, k)
		for i := range lines {
			lines[i] = "licence"
		}
		askHandoff(t, home, fmt.Sprintf("%02d", k), lines...)
	}
	hits, err := askSearch(home, []string{"licence"}, "")
	if err != nil || len(hits) != 8 {
		t.Fatalf("want 8 hits: %d %v", len(hits), err)
	}
	for i, hit := range hits {
		want := fmt.Sprintf("handoff w%02d", 9-i)
		if hit.source != want || hit.score != 9-i {
			t.Errorf("hit %d: %s %d, want %s", i, hit.source, hit.score, want)
		}
	}
}

// TestAskSearchEqualScores checks that equal scores keep the order the files
// are read in: themes, then handoffs by number, then now.md.
func TestAskSearchEqualScores(t *testing.T) {
	home := askBare(t)
	askTheme(t, home, "alpha", "licence")
	askHandoff(t, home, "05", "licence")
	askHandoff(t, home, "06", "licence")
	askHandoff(t, home, "now", "licence")
	hits, _ := askSearch(home, []string{"licence"}, "")
	var got []string
	for _, hit := range hits {
		got = append(got, hit.source)
	}
	want := "theme alpha,handoff w05,handoff w06,handoff now"
	if strings.Join(got, ",") != want {
		t.Errorf("order: %v", got)
	}
}

// TestAskSearchNowHandoff checks that now.md is searched when it exists and
// that its absence is not an error.
func TestAskSearchNowHandoff(t *testing.T) {
	home := askBare(t)
	askHandoff(t, home, "07", "licence")
	hits, err := askSearch(home, []string{"sgtm"}, "")
	if err != nil || len(hits) != 0 {
		t.Errorf("without now.md: %+v %v", hits, err)
	}
	askHandoff(t, home, "now", "J sgtm")
	hits, err = askSearch(home, []string{"sgtm"}, "")
	if err != nil || len(hits) != 1 || hits[0].source != "handoff now" {
		t.Errorf("with now.md: %+v %v", hits, err)
	}
}

// TestAskThemesUnreadable checks that an unreadable themes directory fails the
// search.
func TestAskThemesUnreadable(t *testing.T) {
	home := askBare(t)
	os.RemoveAll(themesDir(home))
	os.WriteFile(themesDir(home), []byte("a file"), 0o644)
	if _, err := askSearch(home, []string{"licence"}, ""); err == nil {
		t.Error("search must fail")
	}
	var out bytes.Buffer
	if err := ask(home, &out, "licence", askClock); err == nil {
		t.Error("ask must fail")
	}
}

// TestAskNoTerms checks that a question made only of stop words and short
// words has nothing to search for and is an error.
func TestAskNoTerms(t *testing.T) {
	home := askBare(t)
	var out bytes.Buffer
	err := ask(home, &out, "what did she say?", askClock)
	if err == nil || !strings.Contains(err.Error(), "no words to search") {
		t.Errorf("no terms: %v", err)
	}
}

// TestAskRecordHeader checks that the output names the terms and the speaker
// and says when nothing matched. With no matches, the model is not tried.
func TestAskRecordHeader(t *testing.T) {
	home := askBare(t)
	askHandoff(t, home, "08", "J licence")
	var out bytes.Buffer
	if err := ask(home, &out, "what did she say about licence", askClock); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "terms: licence; speaker: J\n") ||
		strings.Contains(text, "nothing in the themes") ||
		!strings.Contains(text, "the local model is not running") {
		t.Errorf("one hit:\n%s", text)
	}
	out.Reset()
	if err := ask(home, &out, "unrelated words", askClock); err != nil {
		t.Fatal(err)
	}
	text = out.String()
	if !strings.Contains(text, "terms: unrelated, words; speaker: either\n") ||
		!strings.Contains(text, "nothing in the themes or the handoffs "+
			"matches those words.\n") ||
		strings.Contains(text, "not running") {
		t.Errorf("no hits:\n%s", text)
	}
}

// TestAskLongLines checks that a line is cut only past 400 bytes.
func TestAskLongLines(t *testing.T) {
	home := askBare(t)
	exact := "licence " + strings.Repeat("a", 392)
	over := "licence " + strings.Repeat("b", 393)
	askHandoff(t, home, "09", exact)
	askHandoff(t, home, "10", over)
	var out bytes.Buffer
	if err := ask(home, &out, "licence", askClock); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "  "+exact+"\n") {
		t.Errorf("a line of exactly 400 bytes must stay whole")
	}
	if !strings.Contains(text, "  "+over[:400]+"...\n") {
		t.Errorf("a line of 401 bytes is cut at 400")
	}
}

// askModel starts a fake ollama server that records the request it gets.
func askModel(t *testing.T, reply map[string]string, got *map[string]any) {
	t.Helper()
	srv := httptest.NewServer(
		http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			if strings.HasSuffix(req.URL.Path, "/api/tags") {
				resp.WriteHeader(200)
				return
			}
			json.NewDecoder(req.Body).Decode(got)
			json.NewEncoder(resp).Encode(reply)
		}),
	)
	t.Cleanup(srv.Close)
	t.Setenv("KEEL_OLLAMA", srv.URL+"/api/generate")
	t.Setenv("KEEL_MODEL", "fake")
}

// askTypedAgo writes a transcript whose last typed turn was that long ago.
func askTypedAgo(t *testing.T, ago time.Duration) {
	t.Helper()
	dir := filepath.Join(os.Getenv("KEEL_PROJECTS"), "-p")
	os.MkdirAll(dir, 0o755)
	stamp := time.Now().Add(-ago).UTC().Format(time.RFC3339Nano)
	os.WriteFile(filepath.Join(dir, "ask-2.jsonl"), []byte(
		`{"type":"user","timestamp":"`+stamp+`","message":`+
			`{"role":"user","content":"hi"}}`+"\n"), 0o600)
}

// TestAskModelRunsWhenQuiet checks that when the owner has been idle for
// hours, the model runs with its token limit, and its answer is printed.
func TestAskModelRunsWhenQuiet(t *testing.T) {
	home := askBare(t)
	askHandoff(t, home, "14", "J licence")
	var req map[string]any
	askModel(t, map[string]string{"response": "an answer"}, &req)
	askTypedAgo(t, 3*time.Hour)
	var out bytes.Buffer
	if err := ask(home, &out, "licence", time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "## fake says\n\nan answer\n") {
		t.Errorf("no answer:\n%s", out.String())
	}
	opts, _ := req["options"].(map[string]any)
	if predict, _ := opts["num_predict"].(float64); predict != 600 {
		t.Errorf("num_predict: %v", opts)
	}
}

// TestAskModelError checks that a model error is reported, and the matched
// lines are left as the answer.
func TestAskModelError(t *testing.T) {
	home := askBare(t)
	askHandoff(t, home, "15", "J licence")
	var req map[string]any
	askModel(t, map[string]string{"error": "no such model"}, &req)
	t.Setenv("KEEL_FORCE", "1")
	var out bytes.Buffer
	if err := ask(home, &out, "licence", askClock); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "no such model") ||
		!strings.Contains(text, "the lines above are the answer.)") ||
		strings.Contains(text, " says\n") {
		t.Errorf("model error:\n%s", text)
	}
	recs, _ := filepath.Glob(filepath.Join(home.root, "asks", "*.md"))
	raw, _ := os.ReadFile(recs[0])
	if len(recs) != 1 || strings.Contains(string(raw), " says") {
		t.Errorf("the record: %v %s", recs, raw)
	}
}

// TestAskRecordFiles checks that the asks directory gets the same mode as the
// record's other directories, and that a file in the way is an error.
func TestAskRecordFiles(t *testing.T) {
	home := askBare(t)
	askHandoff(t, home, "16", "J licence")
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	var out bytes.Buffer
	if err := ask(home, &out, "licence", askClock); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(home.root, "asks"))
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("asks directory: %v %v", info, err)
	}
	// The record's file name is already taken by a non-empty directory.
	os.RemoveAll(filepath.Join(home.root, "asks"))
	name := askClock.In(local()).Format("20060102-150405") + ".md"
	taken := filepath.Join(home.root, "asks", name)
	os.MkdirAll(filepath.Join(taken, "inside"), 0o755)
	if err := ask(home, &out, "licence", askClock); err == nil {
		t.Error("a record that cannot be written is an error")
	}
	// The asks path is a file.
	os.RemoveAll(filepath.Join(home.root, "asks"))
	os.WriteFile(filepath.Join(home.root, "asks"), []byte("a file"), 0o644)
	if err := ask(home, &out, "licence", askClock); err == nil {
		t.Error("an asks path that is a file is an error")
	}
}
