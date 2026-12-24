package handoff

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/janearc/keel/windows"
)

// window is a synthetic window: made-up text in the real format.
var window = `<!-- window 7 -->

### 2026-10-08T07:03:00  OPERATOR

haha, long timetable

### 2026-10-08T07:04:00  assistant

I'll rerun the parser tests after this change.

### 2026-10-08T07:05:00  OPERATOR

no, that's not the one. the garden-shaped plan is in your scratch-dir. thanks

### 2026-10-08T08:06:00  OPERATOR

` + lowercaseLong + `

### 2026-10-08T08:07:00  assistant

Read it.
`

var lowercaseLong = strings.TrimSpace(
	strings.Repeat(
		"and then the bus left the depot and reached the square a few minutes late ",
		8,
	),
)

// mechanicalWanted is lines the handoff of the synthetic window must contain.
var mechanicalWanted = []string{
	"# handoff w07 (mechanical; the agent refines THREAD and REGISTER by hand)",
	"TYPED AT LENGTH (hand-written, kept whole, never clipped)",
	"J turns(3) hours(07,08) [w07]",
	`J ="haha, long timetable" [w07 07:03]`,
	`P ="I'll rerun the parser tests after this change." [w07 07:04]`,
	"J vocab(garden-shaped, scratch-dir) [w07]",
	"- (the agent writes this section by hand)",
	`P ="Read it." [w07 08:07]`,
}

// checkWantedLines fails the test for each wanted line that is not a whole line
// of got.
func checkWantedLines(t *testing.T, got string, wanted []string) {
	must := map[string]bool{}
	for _, line := range wanted {
		must[line] = false
	}
	for _, line := range strings.Split(got, "\n") {
		if _, ok := must[line]; ok {
			must[line] = true
		}
	}
	for line, seen := range must {
		if !seen {
			t.Errorf("missing line %q\n%s", line, got)
		}
	}
}

func TestMechanical(t *testing.T) {
	got := Mechanical(windows.Parse(window), "w07")
	checkWantedLines(t, got, mechanicalWanted)
	// Praise wins over correct: "thanks" puts the turn under PRAISE only.
	if !strings.Contains(got, "J→P praise =\"no, that's not the one.") ||
		strings.Contains(got, "J→P correct =\"no, that's not") {
		t.Errorf("praise/correct precedence\n%s", got)
	}
	// The long lowercase turn is under TYPED AT LENGTH in full, and its
	// length is in characters.
	if !strings.Contains(
		got,
		"J TYPED("+itoa(
			len([]rune(lowercaseLong)),
		)+"b) =\""+lowercaseLong+"\" [w07 08:06]",
	) {
		t.Errorf("typed block\n%s", got)
	}
	// Every section is present, in order.
	idx := -1
	for _, section := range sectionNames {
		i := strings.Index(got, "\n"+section+"\n")
		if i <= idx {
			t.Errorf("section %s missing or out of order", section)
		}
		idx = i
	}
	if !strings.HasSuffix(got, "\n") || strings.HasSuffix(got, "\n\n") {
		t.Error("ends with exactly one newline")
	}
}

// capsWindow is a window with more turns of each kind than a section may keep,
// and turns at the edges of the typed rule.
func capsWindow() string {
	var sb strings.Builder
	sb.WriteString("<!-- window 8 -->\n\n")
	turn := func(min int, who, text string) {
		sb.WriteString(
			"### 2026-10-08T07:" + itoa2(
				min,
			) + ":00  " + who + "\n\n" + text + "\n\n",
		)
	}
	for i := 0; i < 15; i++ { // 13 fit, plus the stats line
		turn(i, "OPERATOR", "dude "+itoa(i))
	}
	for i := 0; i < 13; i++ { // 13 commits: 12 fit
		turn(15+i, "assistant", "I will do thing "+itoa(i))
	}
	for i := 0; i < 17; i++ { // 16 fit
		turn(28+i, "OPERATOR", "do not do thing "+itoa(i))
	}
	for i := 0; i < 20; i++ { // 20 praises: all kept, since praise has no limit
		turn(45+i, "OPERATOR", "thanks for thing "+itoa(i))
	}
	// 13 vocabulary words over two turns, one repeated: 12 are kept,
	// without duplicates.
	turn(
		5,
		"OPERATOR",
		"alpha-beta gamma-delta epsilon-zeta eta-theta iota-kappa lambda-mu nu-xi",
	)
	turn(
		6,
		"OPERATOR",
		"alpha-beta omicron-pi rho-sigma tau-upsilon phi-chi psi-omega one-more-word",
	)
	turn(7, "OPERATOR", strings.Repeat("a", 499)) // too short to be typed
	turn(8, "OPERATOR", strings.Repeat("a", 500)) // typed
	turn(
		9,
		"OPERATOR",
		"A"+strings.Repeat("a", 1498),
	) // 1499 with a capital: not typed
	turn(
		10,
		"OPERATOR",
		"A"+strings.Repeat("a", 1499),
	) // 1500 with a capital: typed by length
	return sb.String()
}

// checkCaps fails the test unless every section is within its limit.
func checkCaps(t *testing.T, got string) {
	count := func(prefix string) int {
		matches := 0
		for _, line := range strings.Split(got, "\n") {
			if strings.HasPrefix(line, prefix) {
				matches++
			}
		}
		return matches
	}
	if matches := count(`J ="dude`); matches != 13 {
		t.Errorf(
			"REGISTER markers kept: %d, want 13 (14 minus the stats line)",
			matches,
		)
	}
	if matches := count(`P ="I will`); matches != 12 {
		t.Errorf("COMMIT kept: %d, want 12", matches)
	}
	if matches := count("J→P correct"); matches != 16 {
		t.Errorf("CORRECT kept: %d, want 16", matches)
	}
	if matches := count("J→P praise"); matches != 20 {
		t.Errorf("PRAISE kept: %d, want 20 (never capped)", matches)
	}
	if !strings.Contains(
		got,
		"J vocab(alpha-beta, gamma-delta, epsilon-zeta, eta-theta, iota-kappa, lambda-mu, omicron-pi, rho-sigma, tau-upsilon, phi-chi, psi-omega, one-more-word) [w08]",
	) {
		t.Errorf(
			"vocab line wrong (nu-xi is six characters and excluded; alpha-beta once):\n%s",
			got,
		)
	}
	if matches := count("J TYPED("); matches != 2 {
		t.Errorf(
			"TYPED lines: %d, want 2 (500 lowercase; 1500 with a capital)",
			matches,
		)
	}
	if !strings.Contains(got, "J TYPED(500b)") ||
		!strings.Contains(got, "J TYPED(1500b)") ||
		strings.Contains(got, "J TYPED(499b)") ||
		strings.Contains(got, "J TYPED(1499b)") {
		t.Errorf("typed edges:\n%s", got)
	}
}

// The per-section limits, the 1500-character rule for text with capitals, a
// window with only assistant turns, vocabulary deduplication across turns, and
// the 499/500 edge.
func TestMechanicalCapsAndEdges(t *testing.T) {
	checkCaps(t, Mechanical(windows.Parse(capsWindow()), "w08"))

	// A window with only assistant turns has no owner turns or hours, and
	// LAST is the agent's.
	got := Mechanical(
		windows.Parse(
			"<!-- w -->\n\n### 2026-10-08T07:00:00  assistant\n\nI'll go.\n\n### 2026-10-08T07:01:00  assistant\n\nDone.\n\n",
		),
		"w09",
	)
	if !strings.Contains(got, "J turns(0) hours() [w09]") ||
		!strings.Contains(
			got,
			"LAST\nP =\"I'll go.\" [w09 07:00]\nP =\"Done.\" [w09 07:01]\n",
		) {
		t.Errorf("assistant-only:\n%s", got)
	}
}

func itoa2(number int) string {
	if number < 10 {
		return "0" + itoa(number)
	}
	return itoa(number)
}

func TestMechanicalEmptyWindow(t *testing.T) {
	got := Mechanical(nil, "w00")
	for _, part := range []string{"REGISTER\nJ turns(0) hours() [w00]", "COMMIT\n-", "CORRECT\n-", "PRAISE\n-", "VOCAB\n-", "LAST\n"} {
		if !strings.Contains(got, part) {
			t.Errorf("empty window: missing %q\n%s", part, got)
		}
	}
}

// firstDifference returns the zero-based line and column where got and want
// first differ.
func firstDifference(got, want string) (line, col int) {
	gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
	for line < len(gl) && line < len(wl) && gl[line] == wl[line] {
		line++
	}
	if line < len(gl) && line < len(wl) {
		for col < len(gl[line]) && col < len(wl[line]) && gl[line][col] == wl[line][col] {
			col++
		}
	}
	return line, col
}

// Parity test against the Python writer's output, run when the data is
// present. KEEL_PARITY_WINDOWS is a directory of NN-window.md files and
// KEEL_PARITY_PY holds the Python handoffs for them. A mismatch reports where
// it is but not the text, since the windows hold the owner's words.
func TestParityWithPython(t *testing.T) {
	wdir, pdir := os.Getenv(
		"KEEL_PARITY_WINDOWS",
	), os.Getenv(
		"KEEL_PARITY_PY",
	)
	if wdir == "" || pdir == "" {
		t.Skip(
			"set KEEL_PARITY_WINDOWS and KEEL_PARITY_PY to run the parity diff",
		)
	}
	wins, _ := filepath.Glob(filepath.Join(wdir, "[0-9][0-9]-window.md"))
	if len(wins) == 0 {
		t.Fatalf("no windows under %s", wdir)
	}
	checked := 0
	for _, window := range wins {
		number := filepath.Base(window)[:2]
		body, err := os.ReadFile(window)
		if err != nil {
			t.Fatal(err)
		}
		if windows.IsClosed(string(body)) {
			continue
		}
		want, err := os.ReadFile(filepath.Join(pdir, number+".md"))
		if err != nil {
			t.Errorf("w%s: no python handoff: %v", number, err)
			continue
		}
		got := Mechanical(windows.Parse(string(body)), "w"+number)
		checked++
		if got == string(want) {
			continue
		}
		line, col := firstDifference(got, string(want))
		t.Errorf(
			"w%s: differs at line %d col %d (go %d lines/%d bytes, python %d lines/%d bytes)",
			number,
			line+1,
			col+1,
			len(strings.Split(got, "\n")),
			len(got),
			len(strings.Split(string(want), "\n")),
			len(want),
		)
	}
	t.Logf("parity: %d windows checked", checked)
}

func itoa(number int) string { return strconv.Itoa(number) }
