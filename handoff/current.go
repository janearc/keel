package handoff

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/keel/selectors"
	"github.com/janearc/keel/windows"
)

// Budget is the size of the current page in characters, about 85k tokens. The
// value comes from the Python writer, for parity. A hook delivers only 10,000
// characters, so a wake reads now.md instead of this page. See the readme.
const Budget = 340_000

// pinSet holds the window numbers kept whole on the current page however old
// they are. The owner edits the pinned list, with one number per line. '#'
// starts a comment.
type pinSet map[int]bool

// ReadPins reads the pinned list. A missing file means no pins.
func ReadPins(path string) pinSet {
	pins := pinSet{}
	file, err := os.Open(path)
	if err != nil {
		return pins
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		ln := strings.TrimSpace(strings.SplitN(sc.Text(), "#", 2)[0])
		if number, err := strconv.Atoi(ln); err == nil && ln != "" &&
			isDigits(ln) {
			pins[number] = true
		}
	}
	return pins
}

// isDigits reports whether text is non-empty and all digits.
func isDigits(text string) bool {
	for _, char := range text {
		if char < '0' || char > '9' {
			return false
		}
	}
	return text != ""
}

// Weights rank windows when the budget runs out. There are four signal weights
// and the number of newest windows to keep, and a file can override the
// defaults.
type Weights map[string]float64

// ReadWeights reads a weights file over the defaults. A missing file gives the
// defaults.
func ReadWeights(path string) Weights {
	weights := Weights{
		"typed_count":   0.30,
		"typed_bytes":   0.30,
		"marks":         0.25,
		"praise":        0.15,
		"always_newest": 2,
	}
	file, err := os.Open(path)
	if err != nil {
		return weights
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		fields := strings.Fields(strings.SplitN(sc.Text(), "#", 2)[0])
		if len(fields) != 2 {
			continue
		}
		if value, err := strconv.ParseFloat(fields[1], 64); err == nil {
			weights[fields[0]] = value
		}
	}
	return weights
}

// KeepNewest returns how many of the newest windows stay whole whatever their
// score, so that recent work can be resumed.
func (weights Weights) KeepNewest() int {
	return int(weights["always_newest"])
}

// signal is one window's raw ranking signals. They are cached in scores.json
// with the window's size in bytes, so a rebuild does not rescore it.
type signal struct {
	//ninja:vow gate json reads this field; it is the wire
	Size int64 `json:"size"`
	//ninja:vow gate json reads this field; it is the wire
	TypedCount int `json:"typed_count"`
	//ninja:vow gate json reads this field; it is the wire
	TypedBytes int `json:"typed_bytes"`
	//ninja:vow gate json reads this field; it is the wire
	Marks int `json:"marks"`
	//ninja:vow gate json reads this field; it is the wire
	Praise int `json:"praise"`
}

// Signals returns every window's signals, using the cache where the file size
// matches. It rewrites the cache, and ignores a failure to write it.
func Signals(windowsDir, cachePath string) (map[int]signal, error) {
	cache := readSignalCache(cachePath)
	signals := map[int]signal{}
	for _, each := range windows.Files(windowsDir, "-window.md") {
		number, file := each.Number, each.Path
		info, err := os.Stat(file)
		if err != nil {
			continue
		}
		key := strconv.Itoa(number)
		if cached, ok := cache[key]; ok && cached.Size == info.Size() {
			signals[number] = cached
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		body := string(raw)
		if windows.IsClosed(body) {
			continue
		}
		scored := scoreWindow(body, info.Size())
		signals[number] = scored
		cache[key] = scored
	}
	writeSignalCache(cachePath, cache)
	return signals, nil
}

// readSignalCache reads the cached signals, keyed by window number. A missing
// or unreadable cache is treated as empty.
func readSignalCache(cachePath string) map[string]signal {
	cache := map[string]signal{}
	if raw, err := os.ReadFile(cachePath); err == nil {
		_ = json.Unmarshal(raw, &cache)
	}
	return cache
}

// writeSignalCache saves the cache and ignores errors.
func writeSignalCache(cachePath string, cache map[string]signal) {
	if raw, err := json.MarshalIndent(cache, "", " "); err == nil {
		_ = disk.WriteFile(cachePath, raw, 0o644)
	}
}

// scoreWindow counts the signals in one window: the operator's long typed
// turns, marks and praise. size is the window's size in bytes, stored so the
// cache can detect a change.
func scoreWindow(body string, size int64) signal {
	scored := signal{Size: size}
	for _, turn := range windows.Parse(body) {
		if turn.Who() != "OPERATOR" {
			continue
		}
		// Use the raw text rather than the normalised text, as the
		// Python writer did.
		if selectors.TypedAtLength(turn.Raw()) {
			scored.TypedCount++
			scored.TypedBytes += selectors.Len(turn.Raw())
		}
		if selectors.MarkHer().MatchString(turn.Raw()) {
			scored.Marks++
		}
		if selectors.PraiseHer().MatchString(turn.Raw()) {
			scored.Praise++
		}
	}
	return scored
}

// Significance scores each window. Each signal is scaled to the highest window,
// weighted and summed. Recency is deliberately left out: the windows the owner
// said mattered were not the newest ones.
func Significance(sig map[int]signal, weights Weights) map[int]float64 {
	score := map[int]float64{}
	if len(sig) == 0 {
		return score
	}
	get := func(scored signal, k string) float64 {
		switch k {
		case "typed_count":
			return float64(scored.TypedCount)
		case "typed_bytes":
			return float64(scored.TypedBytes)
		case "marks":
			return float64(scored.Marks)
		case "praise":
			return float64(scored.Praise)
		}
		return 0
	}
	for _, k := range signalKeys {
		mx := 0.0
		for _, scored := range sig {
			if value := get(scored, k); value > mx {
				mx = value
			}
		}
		if mx == 0 {
			mx = 1
		}
		for number, scored := range sig {
			score[number] += weights[k] * (get(scored, k) / mx)
		}
	}
	return score
}

// nowNum stands in for a window number for files such as now.md.
const nowNum = 1_000_000

// num returns the window number in a handoff's name, or nowNum for any other
// file, such as now.md.
func num(path string) int {
	if number, ok := windows.Numbered(path, ".md"); ok {
		return number
	}
	return nowNum
}

var sectionLine = regexp.MustCompile(`^[A-Z]{4,8}\s*$`)

// registerOnly cuts a handoff down to its header line and register section, for
// when the budget is spent. It scans lines to match the Python writer's regex,
// which needed a section heading after register. Without one, the header line
// is used instead.
func registerOnly(text string) string {
	lines := strings.Split(text, "\n")
	head := lines[0]
	body := head
	start := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "REGISTER") {
			start = i
			break
		}
	}
	if start >= 0 {
		for index := start + 1; index < len(lines); index++ {
			if sectionLine.MatchString(lines[index]) {
				body = strings.TrimSpace(
					strings.Join(lines[start:index], "\n"),
				)
				break
			}
		}
	}
	return head + "\n" + body + "\n(older; whole handoff in handoffs/)\n"
}

// Current builds the current page under the budget: pinned windows, then the
// newest, then the rest by score. A window that does not fit is cut down to
// its register section. It returns the text, the number of handoffs, and the
// characters kept.
func Current(
	handoffsDir string,
	pins pinSet,
	score map[int]float64,
	keepNew int,
	budget int,
	built time.Time,
) (string, int, int, error) {
	files := handoffFiles(handoffsDir)
	rankHandoffs(files, pins, score, keepNew)
	parts, size, err := fitBudget(files, budget)
	if err != nil {
		return "", 0, 0, err
	}
	// The zone, such as PDT or PST, is that of the built time.
	head := fmt.Sprintf(
		"# the agent's handoffs, newest first; built %s; "+
			"%d windows\n\n",
		built.Format("2006-01-02 15:04 MST"),
		len(files),
	)
	return head + strings.Join(parts, "\n\n") + "\n", len(files), size, nil
}

// handoffFiles lists the numbered handoffs newest first, with now.md first if
// it exists.
func handoffFiles(handoffsDir string) []string {
	files := windows.Paths(windows.Files(handoffsDir, ".md"))
	slices.Reverse(files)
	if nowFile := filepath.Join(handoffsDir, "now.md"); exists(nowFile) {
		files = append([]string{nowFile}, files...)
	}
	return files
}

// rankHandoffs sorts files into page order in place: pinned first, then the
// newest keepNew and now.md, then the rest. Within each group, higher scores
// come first, then higher window numbers.
func rankHandoffs(
	files []string,
	pins pinSet,
	score map[int]float64,
	keepNew int,
) {
	var numbers []int
	for _, file := range files {
		if number := num(file); number != nowNum {
			numbers = append(numbers, number)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(numbers)))
	newest := map[int]bool{}
	for index := 0; index < keepNew && index < len(numbers); index++ {
		newest[numbers[index]] = true
	}
	group := func(number int) int {
		switch {
		case pins[number]:
			return 0
		case newest[number] || number == nowNum:
			return 1
		}
		return 2
	}
	sort.SliceStable(files, func(left, right int) bool {
		first, second := num(files[left]), num(files[right])
		firstGroup, secondGroup := group(first), group(second)
		if firstGroup != secondGroup {
			return firstGroup < secondGroup
		}
		firstScore, secondScore := score[first], score[second]
		if firstScore != secondScore {
			return firstScore > secondScore
		}
		return first > second
	})
}

// fitBudget reads the files in order and keeps each one whole if it fits in
// what is left of the budget, and only its register section otherwise. It
// returns the pieces and their total characters.
func fitBudget(files []string, budget int) ([]string, int, error) {
	var parts []string
	size := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, 0, err
		}
		text := string(raw)
		if count := selectors.Len(text); size+count <= budget {
			parts = append(parts, text)
			size += count
		} else {
			piece := registerOnly(text)
			parts = append(parts, piece)
			size += selectors.Len(piece)
		}
	}
	return parts, size, nil
}

// exists reports whether path exists.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// signalKeys are the counted signals, in the order they are scored.
var signalKeys = []string{"typed_count", "typed_bytes", "marks", "praise"}
