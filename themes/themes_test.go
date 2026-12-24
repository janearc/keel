package themes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sample = `# the-thing
state: live
opened: 2026-09-19
touched: 2026-09-20

one thread, kept whole.
- 2026-09-19  it began with a question about fences.
- 2026-09-20  and then compost, which is under all of it.
`

var clock = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

func TestParseAndWriteRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "the-thing.md")
	os.WriteFile(path, []byte(sample), 0o644)
	theme, err := parse(path)
	if err != nil {
		t.Fatal(err)
	}
	if theme.name != "the-thing" || theme.State() != "live" ||
		theme.Touched() != "2026-09-20" ||
		theme.summary() != "one thread, kept whole." {
		t.Errorf("parsed: %+v", theme)
	}
	if strings.Join(theme.keys, ",") != "state,opened,touched" {
		t.Errorf("keys: %v", theme.keys)
	}
	if err := theme.write(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != sample {
		t.Errorf("round trip changed the file:\n%s", raw)
	}
}

func TestOpenTouchClose(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "themes")
	msg, err := Open(dir, "Bed Plan!", "the plan for the bed.", clock)
	if err != nil || msg != "opened bed-plan-" {
		t.Fatalf("open: %q %v", msg, err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "bed-plan-.md"))
	if string(
		raw,
	) != "# bed-plan-\nstate: live\nopened: 2026-10-08\ntouched: 2026-10-08\n\nthe plan for the bed.\n" {
		t.Errorf("opened file:\n%s", raw)
	}
	// Open on an existing theme touches it.
	msg, _ = Open(
		dir,
		"bed-plan-",
		"seeds for 3 rows",
		clock.AddDate(0, 0, 1),
	)
	if msg != "touched bed-plan-" {
		t.Errorf("second open: %q", msg)
	}
	raw, _ = os.ReadFile(filepath.Join(dir, "bed-plan-.md"))
	if !strings.HasSuffix(
		string(raw),
		"the plan for the bed.\n- 2026-10-09  seeds for 3 rows\n",
	) ||
		!strings.Contains(string(raw), "touched: 2026-10-09") {
		t.Errorf("touched file:\n%s", raw)
	}
	// Touch on a missing theme opens it.
	if msg, _ := Touch(dir, "new-one", "words", clock); msg != "opened new-one" {
		t.Errorf("touch missing: %q", msg)
	}
	if msg, _ := Close(dir, "new-one", clock); msg != "closed new-one" {
		t.Errorf("close: %q", msg)
	}
	theme, _ := parse(filepath.Join(dir, "new-one.md"))
	if theme.State() != "closed" {
		t.Error("not closed")
	}
	live, _ := Live(dir)
	if len(live) != 1 || live[0].name != "bed-plan-" {
		t.Errorf("live: %v", live)
	}
}

func TestOrderFindWakeList(t *testing.T) {
	dir := t.TempDir()
	writeSampleThemes(t, dir)
	all, err := All(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].name != "beta" || all[1].name != "alpha" ||
		all[2].name != "gamma" {
		t.Errorf("order: %v", names(all))
	}
	findRanksByScore(t, dir)
	wakeLoadsLive(t, dir)
	wakeNamesOverBudget(t, dir)
	if line := ListLine(all[2]); line != "- gamma                        2026-09-18  done thing" {
		t.Errorf("list line: %q", line)
	}
}

// writeSampleThemes writes two live themes, one closed theme and a readme that
// is not a theme into dir.
func writeSampleThemes(t *testing.T, dir string) {
	mk := func(name, touched, state, body string) {
		os.WriteFile(
			filepath.Join(dir, name+".md"),
			[]byte(
				"# "+name+"\nstate: "+state+"\nopened: 2026-09-01\ntouched: "+touched+"\n\n"+body,
			),
			0o644,
		)
	}
	mk(
		"alpha",
		"2026-09-19",
		"live",
		"fences and compost\n- 2026-09-19  compost is under fences.\n",
	)
	mk(
		"beta",
		"2026-09-20",
		"live",
		"the parser\n- 2026-09-20  compost.\n",
	)
	mk(
		"gamma",
		"2026-09-18",
		"closed",
		"done thing\n- 2026-09-18  compost compost compost.\n",
	)
	os.WriteFile(
		filepath.Join(dir, "README.md"),
		[]byte("not a theme"),
		0o644,
	)
}

// findRanksByScore checks that a search drops words too short to count and
// ranks themes by how often the words occur.
func findRanksByScore(t *testing.T, dir string) {
	hits, _ := Find(
		dir,
		[]string{"compost", "of"},
	) // "of" is too short to count
	// gamma scores 3 on one line, alpha scores 2 across its summary and
	// dated line, and beta scores 1.
	if len(hits) != 3 || hits[0].theme.name != "gamma" ||
		hits[0].score != 3 ||
		hits[1].theme.name != "alpha" ||
		len(hits[1].lines) != 2 ||
		hits[2].score != 1 {
		t.Errorf("find: %+v", hits)
	}
}

// wakeLoadsLive checks that a wake with room loads the live themes, newest
// first, and leaves out the closed one.
func wakeLoadsLive(t *testing.T, dir string) {
	text, used, live, _ := Wake(dir, 10000)
	if live != 2 ||
		!strings.HasPrefix(
			text,
			"## beta  (touched 2026-09-20)\nthe parser\n",
		) ||
		strings.Contains(text, "gamma") ||
		used == 0 {
		t.Errorf("wake:\n%s (used %d, live %d)", text, used, live)
	}
}

// wakeNamesOverBudget checks that a budget that fits only the first live theme
// names the second as over budget.
func wakeNamesOverBudget(t *testing.T, dir string) {
	// A budget that fits the first live theme but not the second names the
	// second as over budget instead of cutting it.
	text, _, _, _ := Wake(dir, 90)
	if !strings.Contains(
		text,
		"## alpha  (touched 2026-09-19) -- over budget",
	) ||
		strings.Contains(text, "compost is under fences") {
		t.Errorf("over budget:\n%s", text)
	}
}

func names(ts []*Theme) []string {
	var out []string
	for _, theme := range ts {
		out = append(out, theme.name)
	}
	return out
}

func TestPathFor(t *testing.T) {
	if got := PathFor("/d", "One More Row"); got != "/d/one-more-row.md" {
		t.Errorf("got %q", got)
	}
}
