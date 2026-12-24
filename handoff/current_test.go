package handoff

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadPinsAndWeights(t *testing.T) {
	dir := t.TempDir()
	pins := filepath.Join(dir, "PINNED")
	os.WriteFile(
		pins,
		[]byte("# comment\n20\n21 # trailing\n\nnot-a-number\n23\n"),
		0o600,
	)
	got := ReadPins(pins)
	if len(got) != 3 || !got[20] || !got[21] || !got[23] {
		t.Errorf("pins: %v", got)
	}
	if len(ReadPins(filepath.Join(dir, "missing"))) != 0 {
		t.Error("missing PINNED is no pins")
	}
	sig := filepath.Join(dir, "SIGNIFICANCE")
	os.WriteFile(
		sig,
		[]byte(
			"# why\ntyped_count 0.5\nmarks 0.1 # note\nalways_newest 3\nbad line here\n",
		),
		0o600,
	)
	weights := ReadWeights(sig)
	if weights["typed_count"] != 0.5 || weights["marks"] != 0.1 ||
		weights["typed_bytes"] != 0.30 ||
		weights.KeepNewest() != 3 {
		t.Errorf("weights: %v", weights)
	}
	if ReadWeights(filepath.Join(dir, "missing")).KeepNewest() != 2 {
		t.Error("defaults")
	}
}

func TestSignificance(t *testing.T) {
	sig := map[int]signal{
		1: {TypedCount: 2, TypedBytes: 1000, Marks: 0, Praise: 1},
		2: {TypedCount: 4, TypedBytes: 2000, Marks: 2, Praise: 0},
	}
	weights := Weights{
		"typed_count": 0.30,
		"typed_bytes": 0.30,
		"marks":       0.25,
		"praise":      0.15,
	}
	scores := Significance(sig, weights)
	// Window 2 is highest on three signals: 0.3 + 0.3 + 0.25 = 0.85.
	// Window 1 scores 0.15 + 0.15 + 0 + 0.15 = 0.45.
	if diff := scores[2] - 0.85; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("w2: %v", scores[2])
	}
	if diff := scores[1] - 0.45; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("w1: %v", scores[1])
	}
	if len(Significance(nil, weights)) != 0 {
		t.Error("no signals, no scores")
	}
}

func TestSignalsReadsWindowsAndCaches(t *testing.T) {
	dir := t.TempDir()
	long := strings.TrimSpace(
		strings.Repeat("remember the bus is important, i love it ", 14),
	)
	win := "<!-- window 5 -->\n\n### 2026-10-08T07:03:00  OPERATOR\n\n" + long + "\n\n### 2026-10-08T07:04:00  assistant\n\nok\n\n### 2026-10-08T07:05:00  OPERATOR\n\nshort\n\n"
	os.WriteFile(filepath.Join(dir, "05-window.md"), []byte(win), 0o600)
	os.WriteFile(
		filepath.Join(dir, "06-window.md"),
		[]byte("<!-- window 6: NOT KEPT -->\n"),
		0o600,
	)
	cache := filepath.Join(dir, "scores.json")
	got, err := Signals(dir, cache)
	if err != nil {
		t.Fatal(err)
	}
	scored, ok := got[5]
	if !ok || scored.TypedCount != 1 || scored.TypedBytes != len([]rune(long)) ||
		scored.Marks != 1 ||
		scored.Praise != 1 {
		t.Errorf("signals: %+v (ok=%v)", scored, ok)
	}
	if _, ok := got[6]; ok {
		t.Error("a closed window has no signals")
	}
	if _, err := os.Stat(cache); err != nil {
		t.Error("cache not written")
	}
	// A second read with the same size uses the cache, so changing the
	// window without changing its size leaves the numbers as they were.
	raw, _ := os.ReadFile(filepath.Join(dir, "05-window.md"))
	raw[len(raw)-3] = 'x'
	os.WriteFile(filepath.Join(dir, "05-window.md"), raw, 0o600)
	again, _ := Signals(dir, cache)
	if again[5] != scored {
		t.Error("expected the cached signals")
	}
}

// writeHandoffs writes four numbered handoffs and a now.md into dir.
func writeHandoffs(dir string) {
	mk := func(name, body string) {
		os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600)
	}
	handoff := func(number, filler string) string {
		return "# handoff w" + number + "\n\nREGISTER\nJ turns(1) [w" + number + "]\n\nCOMMIT\n-\n\nLAST\nJ =\"" + filler + "\" [w" + number + " 00:00]\n"
	}
	mk("01.md", handoff("01", "one"))
	mk("02.md", handoff("02", "two"))
	mk("03.md", handoff("03", strings.Repeat("three ", 40)))
	mk("04.md", handoff("04", "four"))
	mk("now.md", "# handoff now\n\nREGISTER\n-\n")
}

// checkPageOrder fails the test unless the handoffs in text are in the order
// of the current page.
func checkPageOrder(t *testing.T, text string) {
	// Pinned 01 first. Then now.md and the newest, 04, with now.md first
	// since its number sorts highest. Then 02 and 03 by score.
	order := []string{
		"# handoff w01",
		"# handoff now",
		"# handoff w04",
		"# handoff w02",
		"# handoff w03",
	}
	last := -1
	for _, heading := range order {
		i := strings.Index(text, heading)
		if i <= last {
			t.Errorf("order wrong at %q\n%s", heading, text)
		}
		last = i
	}
}

func TestCurrentOrderAndBudget(t *testing.T) {
	dir := t.TempDir()
	writeHandoffs(dir)
	pins := pinSet{1: true}
	score := map[int]float64{2: 0.9, 3: 0.1}
	built := time.Date(
		2026,
		10,
		8,
		10,
		30,
		0,
		0,
		time.FixedZone("PDT", -7*3600),
	)
	text, seen, _, err := Current(dir, pins, score, 1, 100000, built)
	if err != nil {
		t.Fatal(err)
	}
	if seen != 5 {
		t.Errorf("saw %d files", seen)
	}
	checkPageOrder(t, text)
	if !strings.HasPrefix(
		text,
		"# the agent's handoffs, newest first; built 2026-10-08 10:30 PDT; 5 windows\n\n",
	) {
		t.Errorf("header: %q", strings.SplitN(text, "\n", 2)[0])
	}
	// A budget too small for w03 cuts it to its header and REGISTER.
	text, _, _, err = Current(dir, pins, score, 1, 400, built)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(
		text,
		"# handoff w03\nREGISTER\nJ turns(1) [w03]\n(older; whole handoff in handoffs/)\n",
	) {
		t.Errorf("reduction:\n%s", text)
	}
	if strings.Contains(text, "three three") {
		t.Error("the reduced handoff still carries its LAST section")
	}
}

func TestRegisterOnly(t *testing.T) {
	// With no REGISTER section the header stands in, as when the Python
	// regex did not match.
	got := registerOnly("# handoff w09\n\nCOMMIT\n-\n")
	if got != "# handoff w09\n# handoff w09\n(older; whole handoff in handoffs/)\n" {
		t.Errorf("no register: %q", got)
	}
	// The same when REGISTER is the last section.
	got = registerOnly(
		"# handoff w09\n\nCOMMIT\n-\n\nREGISTER\nJ turns(1)\n",
	)
	if got != "# handoff w09\n# handoff w09\n(older; whole handoff in handoffs/)\n" {
		t.Errorf("register last: %q", got)
	}
	// The usual case.
	got = registerOnly(
		"# handoff w09\n\nREGISTER\nJ turns(1)\nJ =\"dude\" [w09 00:00]\n\nCOMMIT\n-\n",
	)
	if got != "# handoff w09\nREGISTER\nJ turns(1)\nJ =\"dude\" [w09 00:00]\n(older; whole handoff in handoffs/)\n" {
		t.Errorf("usual: %q", got)
	}
}

// Handoffs are ordered newest first by number, so 100 comes before 99, with
// now.md in front.
func TestHandoffFilesPast99(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"98.md", "99.md", "100.md", "116.md",
		"now.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil,
			0o644); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, file := range handoffFiles(dir) {
		got = append(got, filepath.Base(file))
	}
	if strings.Join(got, " ") != "now.md 116.md 100.md 99.md 98.md" {
		t.Errorf("handoffs: %v", got)
	}
}
