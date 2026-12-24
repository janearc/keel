package handoff

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// put writes a file under dir and fails the test if it cannot.
func put(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The budget matches the Python writer's.
func TestBudgetValue(t *testing.T) {
	if Budget != 340000 {
		t.Errorf("budget is %d", Budget)
	}
}

// A pin is digits only and must fit in an int. Signed and oversized numbers are
// not pins, and 9 counts as a digit.
func TestReadPinsOnlyDigits(t *testing.T) {
	path := put(t, t.TempDir(), "PINNED",
		"+5\n-3\n99999999999999999999\n9\n 12 # note # more\n")
	got := ReadPins(path)
	if len(got) != 2 || !got[9] || !got[12] {
		t.Errorf("pins: %v", got)
	}
}

// The default weights match the Python writer's.
func TestDefaultWeights(t *testing.T) {
	weights := ReadWeights(filepath.Join(t.TempDir(), "missing"))
	want := Weights{
		"typed_count": 0.30, "typed_bytes": 0.30, "marks": 0.25,
		"praise": 0.15, "always_newest": 2,
	}
	if len(weights) != len(want) {
		t.Errorf("weights: %v", weights)
	}
	for k, value := range want {
		if weights[k] != value {
			t.Errorf("%s: %v want %v", k, weights[k], value)
		}
	}
}

// A weights file with a comment after the value is read.
func TestReadWeightsComment(t *testing.T) {
	path := put(t, t.TempDir(), "SIGNIFICANCE", "marks 0.5 # a # b\n")
	if weights := ReadWeights(path); weights["marks"] != 0.5 {
		t.Errorf("weights: %v", weights)
	}
}

// Signals come from the cache only when its size matches the window's.
func TestSignalsCacheIsTrustedBySize(t *testing.T) {
	dir := t.TempDir()
	win := "<!-- w -->\n\n### 2026-10-08T07:03:00  OPERATOR\n\nshort\n\n"
	put(t, dir, "05-window.md", win)
	put(t, dir, "06-window.md", win)
	cache := put(t, dir, "scores.json", fmt5(len(win), len(win)+1))
	got, err := Signals(dir, cache)
	if err != nil {
		t.Fatal(err)
	}
	if got[5].TypedCount != 99 {
		t.Errorf("the matching cache was not used: %+v", got[5])
	}
	if got[6].TypedCount != 0 || got[6].Size != int64(len(win)) {
		t.Errorf("the stale cache was used: %+v", got[6])
	}
}

// fmt5 returns a cache file with made-up counts for windows 5 and 6, with the
// given sizes.
func fmt5(five, six int) string {
	raw, _ := json.Marshal(map[string]signal{
		"5": {Size: int64(five), TypedCount: 99},
		"6": {Size: int64(six), TypedCount: 99},
	})
	return string(raw)
}

// Agent turns carry no signals, and owner turns without any add nothing.
func TestSignalsCountOnlyWhatMatches(t *testing.T) {
	dir := t.TempDir()
	long := strings.TrimSpace(
		strings.Repeat("remember the bus is important, i love it ", 14),
	)
	win := "<!-- w -->\n\n" +
		"### 2026-10-08T07:00:00  OPERATOR\n\n" + long + "\n\n" +
		"### 2026-10-08T07:01:00  assistant\n\n" + long + "\n\n" +
		"### 2026-10-08T07:02:00  OPERATOR\n\nshort\n\n" +
		"### 2026-10-08T07:03:00  OPERATOR\n\nshorter\n\n"
	put(t, dir, "05-window.md", win)
	got, err := Signals(dir, filepath.Join(dir, "scores.json"))
	if err != nil {
		t.Fatal(err)
	}
	scored := got[5]
	if scored.TypedCount != 1 || scored.Marks != 1 || scored.Praise != 1 ||
		scored.TypedBytes != len(long) {
		t.Errorf("signals: %+v", scored)
	}
}

// A window file that is a dangling symlink is skipped. A directory in place of
// a window cannot be read and is an error.
func TestSignalsUnreadableWindows(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink(
		filepath.Join(dir, "nowhere"), filepath.Join(dir, "05-window.md"),
	); err != nil {
		t.Fatal(err)
	}
	got, err := Signals(dir, filepath.Join(dir, "scores.json"))
	if err != nil || len(got) != 0 {
		t.Errorf("dangling: %v %v", got, err)
	}
	if err := os.Mkdir(filepath.Join(dir, "07-window.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err = Signals(dir, filepath.Join(dir, "scores.json"))
	if err == nil || got != nil {
		t.Errorf("directory: %v %v", got, err)
	}
}

// The cache file is writable by its owner and readable by others.
func TestSignalsCacheMode(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	dir := t.TempDir()
	cache := filepath.Join(dir, "scores.json")
	if _, err := Signals(dir, cache); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(cache)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
}

// Each score is a sum of weights, so a single window with every signal scores
// their total. A signal no window has adds nothing and does not divide by
// zero.
func TestSignificanceOneWindow(t *testing.T) {
	weights := Weights{
		"typed_count": 0.30, "typed_bytes": 0.30, "marks": 0.25,
		"praise": 0.15,
	}
	all := map[int]signal{1: {TypedCount: 1, TypedBytes: 1, Marks: 1, Praise: 1}}
	if score := Significance(all, weights)[1]; !(math.Abs(score-1.0) <= 1e-9) {
		t.Errorf("all signals: %v", score)
	}
	some := map[int]signal{1: {TypedCount: 3, TypedBytes: 7}}
	if score := Significance(some, weights)[1]; !(math.Abs(score-0.6) <= 1e-9) {
		t.Errorf("two signals: %v", score)
	}
}

// The window number is the two or more digits in a handoff's name, three from
// 100 on.
func TestNumOfAName(t *testing.T) {
	cases := map[string]int{
		"07.md": 7, "12.md": 12, "/x/y/05.md": 5, "100.md": 100,
		"116.md": 116, "now.md": nowNum, "5.md": nowNum, "07": nowNum,
	}
	for in, want := range cases {
		if got := num(in); got != want {
			t.Errorf("num(%q) = %d, want %d", in, got, want)
		}
	}
}

// REGISTER may be the first line, with the next section right after it.
func TestRegisterOnlyEdges(t *testing.T) {
	got := registerOnly("REGISTER\nx\n\nCOMMIT\n-\n")
	want := "REGISTER\nREGISTER\nx\n(older; whole handoff in handoffs/)\n"
	if got != want {
		t.Errorf("first line: %q", got)
	}
	got = registerOnly("# h\nREGISTER\nCOMMIT\n-\n")
	want = "# h\nREGISTER\n(older; whole handoff in handoffs/)\n"
	if got != want {
		t.Errorf("empty register: %q", got)
	}
}

// page builds the current page for a directory at a budget.
func page(
	t *testing.T, dir string, keep, budget int,
) (string, int, int, error) {
	t.Helper()
	return Current(dir, pinSet{}, map[int]float64{}, keep, budget,
		time.Date(2026, 10, 8, 10, 30, 0, 0, time.UTC))
}

// Asking to keep more windows than exist is fine.
func TestCurrentKeepMoreThanThereAre(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "01.md", "# one\n\nREGISTER\n-\n")
	put(t, dir, "02.md", "# two\n\nREGISTER\n-\n")
	text, seen, _, err := page(t, dir, 10, 100000)
	if err != nil || seen != 2 || !strings.Contains(text, "# two") {
		t.Errorf("got %d %v\n%s", seen, err, text)
	}
}

// A handoff that cannot be read is an error, and nothing is returned.
func TestCurrentUnreadableHandoff(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "07.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	text, seen, size, err := page(t, dir, 1, 1000)
	if err == nil || text != "" || seen != 0 || size != 0 {
		t.Errorf("got %q %d %d %v", text, seen, size, err)
	}
}

// A handoff that exactly fits the budget is kept whole. A cut one is counted
// at its reduced size, so the next is judged against what was kept.
func TestCurrentBudgetArithmetic(t *testing.T) {
	dir := t.TempDir()
	newest := "# a\n\nREGISTER\nJ x\n\nCOMMIT\n-\n"
	middle := "# b\n\nREGISTER\nJ y\n\nCOMMIT\n" + strings.Repeat("-\n", 40)
	oldest := "# c\n\nREGISTER\nJ z\n\nCOMMIT\n-\n"
	put(t, dir, "03.md", newest)
	put(t, dir, "02.md", middle)
	put(t, dir, "01.md", oldest)
	pieceB := registerOnly(middle)
	exact := len(newest)
	text, _, size, err := page(t, dir, 0, exact)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, newest) {
		t.Errorf("a not whole at an exact budget:\n%s", text)
	}
	if want := len(newest) + len(pieceB) + len(registerOnly(oldest)); size != want {
		t.Errorf("size %d, want %d", size, want)
	}
	// c would fit whole only if b's reduced piece were not counted.
	budget := len(newest) + len(oldest) + len(pieceB) - 1
	text, _, _, err = page(t, dir, 0, budget)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, oldest) {
		t.Errorf("c kept whole past the budget:\n%s", text)
	}
}
