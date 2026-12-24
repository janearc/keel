package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/keel/selectors"
)

// wakeCap is the most hook output the harness delivers whole. It is written out
// here so that a change to the constant does not change the tests with it.
const wakeCap = 10000

// wakeThemesHead is the heading wake prints above its themes.
const wakeThemesHead = "\n\n# themes, the running threads (whole in " +
	"handoffs/themes.md when they do not fit here)\n\n"

// wakeRecord is setupWake with nothing outside the temp directories in reach.
func wakeRecord(t *testing.T, hello, handoff, now string) *paths {
	t.Helper()
	t.Setenv("KEEL_PROJECTS", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	return setupWake(t, hello, handoff, now)
}

// wakePage returns what wake prints and what it writes to stderr.
func wakePage(t *testing.T, home *paths) (page, errs string) {
	t.Helper()
	pipeRead, pipeWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = pipeWrite
	var out bytes.Buffer
	failed := wake(home, &out)
	os.Stderr = saved
	pipeWrite.Close()
	raw, _ := io.ReadAll(pipeRead)
	pipeRead.Close()
	if failed != nil {
		t.Fatal(failed)
	}
	return out.String(), string(raw)
}

// wakeBudgetRecord makes a record with no themes, whose HELLO.md is padded so
// that exactly budget characters are left for themes.
func wakeBudgetRecord(t *testing.T, budget int) *paths {
	t.Helper()
	home := wakeRecord(t, "h", goodHandoff, "")
	page, _ := wakePage(t, home)
	room := wakeCap - selectors.Len(wakeThemesHead) - selectors.Len(page)
	if room < budget {
		t.Fatalf("no room for a budget of %d: %d", budget, room)
	}
	hello := "h" + strings.Repeat("x", room-budget)
	err := os.WriteFile(filepath.Join(wakeDir(home), "HELLO.md"),
		[]byte(hello), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	return home
}

// wakeTheme writes a live theme whose block in the wake page is exactly size
// characters. All are touched the same day, so they stay in name order.
func wakeTheme(t *testing.T, home *paths, index, size int) string {
	t.Helper()
	name := fmt.Sprintf("t%03d", index)
	head := fmt.Sprintf("## %s  (touched 2026-10-08)\n", name)
	if size < len(head)+2 {
		t.Fatalf("a block of %d characters has no room for a body", size)
	}
	body := strings.Repeat("x", size-len(head)-1)
	text := "# " + name + "\nstate: live\nopened: 2026-10-08\n" +
		"touched: 2026-10-08\n\n" + body + "\n"
	os.MkdirAll(themesDir(home), 0o755)
	err := os.WriteFile(filepath.Join(themesDir(home), name+".md"),
		[]byte(text), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	return name
}

// wakeShape returns one character per theme: o if the page has it whole, n if
// only named, - if not mentioned.
func wakeShape(page string, count int) string {
	var shape strings.Builder
	for i := 0; i < count; i++ {
		head := fmt.Sprintf("## t%03d  (touched 2026-10-08)\n", i)
		name := fmt.Sprintf("- t%03d  (touched 2026-10-08)\n", i)
		switch {
		case strings.Contains(page, head):
			shape.WriteString("o")
		case strings.Contains(page, name):
			shape.WriteString("n")
		default:
			shape.WriteString("-")
		}
	}
	return shape.String()
}

// wakeThemesFile returns handoffs/themes.md after a wake. It must exist.
func wakeThemesFile(t *testing.T, home *paths) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(home.handoffs, "themes.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// TestWakeThemesWholeOrNamed checks that live themes are included whole when
// the page fits under the cap, and only named, with a pointer, when it does
// not. The page never exceeds the cap, and themes.md always has every theme.
func TestWakeThemesWholeOrNamed(t *testing.T) {
	const budget = 9000
	for _, scenario := range []struct {
		name  string
		sizes []int
		shape string
	}{
		{"one that fills the room", []int{budget}, "o"},
		{"one over the room", []int{budget + 1}, "n"},
		{"several that fit", []int{1225, 945, 2479, 3087}, "oooo"},
		{"several that do not",
			[]int{1225, 945, 2479, 3087, 1862, 1032, 3568, 1500, 4052,
				2483}, "nnnnnnnnnn"},
	} {
		home := wakeBudgetRecord(t, budget)
		for i, size := range scenario.sizes {
			wakeTheme(t, home, i, size)
		}
		page, errs := wakePage(t, home)
		if got := wakeShape(page, len(scenario.sizes)); got != scenario.shape {
			t.Errorf("%s: shape %s, want %s", scenario.name, got, scenario.shape)
		}
		if count := selectors.Len(page); count > wakeCap || errs != "" {
			t.Errorf("%s: %d characters, stderr %q", scenario.name, count, errs)
		}
		named := strings.Contains(scenario.shape, "n")
		if strings.Contains(page, "read it whole, with the Read tool, "+
			"before answering her.)") != named {
			t.Errorf("%s: pointer when named only:\n%s", scenario.name, page)
		}
		file := wakeThemesFile(t, home)
		head := fmt.Sprintf("# the live themes, whole: %d of them",
			len(scenario.sizes))
		if !strings.HasPrefix(file, head) ||
			wakeShape(file, len(scenario.sizes)) != strings.Repeat("o",
				len(scenario.sizes)) {
			t.Errorf("%s: themes.md:\n%.300s", scenario.name, file)
		}
	}
}

// TestWakeThemesEdges checks that a theme that exactly fills the room is kept
// whole, and one a character longer is only named.
func TestWakeThemesEdges(t *testing.T) {
	home := wakeBudgetRecord(t, 9000)
	wakeTheme(t, home, 0, 9000)
	page, _ := wakePage(t, home)
	if count := selectors.Len(page); count != wakeCap || wakeShape(page, 1) != "o" {
		t.Errorf("a theme that fills the room: %d characters", count)
	}
	home = wakeBudgetRecord(t, 9000)
	wakeTheme(t, home, 0, 9001)
	page, _ = wakePage(t, home)
	if count := selectors.Len(page); count >= wakeCap || wakeShape(page, 1) != "n" {
		t.Errorf("one over the room is named: %d characters", count)
	}
}

// TestWakeThemesPointerAlone checks that when even the names do not fit, only
// the pointer is printed.
func TestWakeThemesPointerAlone(t *testing.T) {
	home := wakeBudgetRecord(t, 300)
	for i := 0; i < 40; i++ {
		wakeTheme(t, home, i, 40)
	}
	page, errs := wakePage(t, home)
	if !strings.Contains(page, "# themes, the running") ||
		!strings.Contains(page, "read it whole") ||
		strings.Contains(page, "- t000") || errs != "" ||
		selectors.Len(page) > wakeCap {
		t.Errorf("the pointer alone:\n%s\n%s", page, errs)
	}
}

// TestWakeThemesFileUnwritable checks that when themes.md cannot be written,
// the page says so instead of pointing to it, and themes that fit stay whole.
func TestWakeThemesFileUnwritable(t *testing.T) {
	home := wakeBudgetRecord(t, 9000)
	wakeTheme(t, home, 0, 9001)
	os.MkdirAll(filepath.Join(home.handoffs, "themes.md"), 0o755)
	page, errs := wakePage(t, home)
	if !strings.Contains(errs, "themes.md not written") ||
		!strings.Contains(page, "could not be written") ||
		strings.Contains(page, "read it whole") || wakeShape(page, 1) != "n" {
		t.Errorf("unwritable, named:\n%s\n%s", page, errs)
	}
	home = wakeBudgetRecord(t, 9000)
	wakeTheme(t, home, 0, 100)
	os.MkdirAll(filepath.Join(home.handoffs, "themes.md"), 0o755)
	page, errs = wakePage(t, home)
	if !strings.Contains(errs, "themes.md not written") ||
		wakeShape(page, 1) != "o" {
		t.Errorf("unwritable, whole:\n%s\n%s", page, errs)
	}
}

// TestWakeNoLiveThemes checks that with no live theme there is no themes
// heading.
func TestWakeNoLiveThemes(t *testing.T) {
	home := wakeRecord(t, "hello", goodHandoff, "")
	page, _ := wakePage(t, home)
	if strings.Contains(page, "# themes") {
		t.Errorf("themes heading without themes:\n%s", page)
	}
	os.MkdirAll(themesDir(home), 0o755)
	os.WriteFile(filepath.Join(themesDir(home), "old.md"),
		[]byte("# old\nstate: closed\ntouched: 2026-10-01\n\nbody\n"),
		0o644)
	page, _ = wakePage(t, home)
	if strings.Contains(page, "# themes") {
		t.Errorf("themes heading with only closed themes:\n%s", page)
	}
}

// wakeHead returns the hello and the handoff as wake joins them.
func wakeHead(hello, handoff string) string {
	return strings.TrimRight(hello, "\n") + "\n\n" +
		strings.TrimRight(handoff, "\n")
}

// TestWakeNowRidesWhenItFits checks that now.md is included whole when the
// page stays within the cap, to the character, and is only pointed to when it
// is one character over.
func TestWakeNowRidesWhenItFits(t *testing.T) {
	head := selectors.Len(wakeHead("hello", goodHandoff))
	fits := strings.Repeat("n", wakeCap-head-3) + "\n"
	home := wakeRecord(t, "hello", goodHandoff, fits)
	page, errs := wakePage(t, home)
	if !strings.Contains(page, "\n\n"+fits) ||
		strings.Contains(page, "read it whole") ||
		selectors.Len(page) != wakeCap || errs != "" {
		t.Errorf("fits: %d characters, stderr %q", selectors.Len(page), errs)
	}
	over := strings.Repeat("n", wakeCap-head-2) + "\n"
	home = wakeRecord(t, "hello", goodHandoff, over)
	page, _ = wakePage(t, home)
	if strings.Contains(page, "nnnn") ||
		!strings.Contains(page, "read it whole") {
		t.Errorf("one over is pointed to, not carried:\n%.200s", page)
	}
}

// TestWakeNowPointerSize checks that the pointer gives the size in kilobytes.
func TestWakeNowPointerSize(t *testing.T) {
	big := strings.Repeat("n", 20480)
	home := wakeRecord(t, "hello", goodHandoff, big)
	page, _ := wakePage(t, home)
	if !strings.Contains(page, ", 20 KB: her words verbatim") {
		t.Errorf("pointer:\n%s", page)
	}
}

// TestWakeOverCapIsSaid checks that a page over the cap is reported on stderr
// with its length, and that a page within it reports nothing.
func TestWakeOverCapIsSaid(t *testing.T) {
	home := wakeRecord(t, strings.Repeat("h", 11000), goodHandoff, "")
	page, errs := wakePage(t, home)
	want := fmt.Sprintf("keel wake: %d characters, over the %d the "+
		"harness delivers whole; run keel check\n",
		selectors.Len(page), wakeCap)
	if errs != want {
		t.Errorf("stderr %q, want %q", errs, want)
	}
	home = wakeRecord(t, "hello", goodHandoff, "")
	if _, errs := wakePage(t, home); errs != "" {
		t.Errorf("a page within the cap said %q", errs)
	}
}

// TestWakeDirOverride checks that KEEL_WAKE overrides the record's wake
// directory.
func TestWakeDirOverride(t *testing.T) {
	home := wakeRecord(t, "from the record", goodHandoff, "")
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "HELLO.md"), []byte("from the "+
		"override\n"), 0o644)
	t.Setenv("KEEL_WAKE", other)
	if wakeDir(home) != other {
		t.Errorf("wakeDir: %s", wakeDir(home))
	}
	page, _ := wakePage(t, home)
	if !strings.HasPrefix(page, "from the override") {
		t.Errorf("page:\n%s", page)
	}
}

// wakeLedger writes a ledger entry for a session, dated that day of October.
func wakeLedger(t *testing.T, home *paths, day int, session, what string) {
	t.Helper()
	dir := filepath.Join(home.root, "ledger")
	os.MkdirAll(dir, 0o755)
	text := fmt.Sprintf("---\nat: 2026-10-%02dT10:00:00-07:00\nkind: "+
		"edit\nby: owner\nsession: %s\nfrom: 2026-10-%02dT09:00:00-07:00"+
		"\nto: 2026-10-%02dT09:30:00-07:00\n---\n\n## what\n\n%s\n",
		day, session, day, day, what)
	name := fmt.Sprintf("202610%02d-1000-edit.md", day)
	err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	if err != nil {
		t.Fatal(err)
	}
}

// TestWakeLedgerOfOthersIsNotCarried checks that entries for other sessions
// do not add the interventions heading.
func TestWakeLedgerOfOthersIsNotCarried(t *testing.T) {
	home := wakeRecord(t, "hello", goodHandoff, "")
	wakeLedger(t, home, 3, "elsewhere", "rows removed.")
	page, _ := wakePage(t, home)
	if strings.Contains(page, "# interventions") {
		t.Errorf("another session's heading:\n%s", page)
	}
}

// TestWakeLedgerCarriesThree checks that only the three newest entries are
// included.
func TestWakeLedgerCarriesThree(t *testing.T) {
	home := wakeRecord(t, "hello", goodHandoff, "")
	for day := 1; day <= 5; day++ {
		wakeLedger(t, home, day, "x", fmt.Sprintf("change %d.", day))
	}
	page, _ := wakePage(t, home)
	if count := strings.Count(page, " edit by owner"); count != 3 {
		t.Errorf("want three entries, got %d:\n%s", count, page)
	}
	for _, want := range []string{"change 5.", "change 4.", "change 3."} {
		if !strings.Contains(page, want) {
			t.Errorf("lacks %s:\n%s", want, page)
		}
	}
	if strings.Contains(page, "change 2.") {
		t.Errorf("a fourth entry rode:\n%s", page)
	}
}

// TestWakeLedgerLongEntry checks that a long entry shows four lines and counts
// the rest.
func TestWakeLedgerLongEntry(t *testing.T) {
	home := wakeRecord(t, "hello", goodHandoff, "")
	var lines []string
	for i := 1; i <= 7; i++ {
		lines = append(lines, fmt.Sprintf("- line %d", i))
	}
	wakeLedger(t, home, 6, "x", strings.Join(lines, "\n"))
	wakeLedger(t, home, 2, "x", strings.Join(lines[:4], "\n"))
	page, _ := wakePage(t, home)
	if !strings.Contains(page, "  - line 4\n  (and 3 more lines in "+
		"20261006-1000-edit.md)\n") || strings.Contains(page, "- line 5") {
		t.Errorf("long entry:\n%s", page)
	}
	if strings.Count(page, "more lines") != 1 {
		t.Errorf("an entry of exactly four lines has no more:\n%s", page)
	}
}

// TestWakeCheckMissingFiles checks that check names the files it cannot find.
func TestWakeCheckMissingFiles(t *testing.T) {
	home := wakeRecord(t, "hello", goodHandoff, "")
	dir := wakeDir(home)
	os.Remove(filepath.Join(dir, "HELLO.md"))
	var out bytes.Buffer
	if err := check(home, &out); err == nil ||
		!strings.Contains(out.String(), "NO-GO: HELLO.md missing from "+
			dir+"\n") {
		t.Errorf("no hello: %v\n%s", err, out.String())
	}
	os.WriteFile(filepath.Join(dir, "HELLO.md"), []byte("hello"), 0o644)
	os.Remove(filepath.Join(dir, "HANDOFF.md"))
	out.Reset()
	if err := check(home, &out); err == nil ||
		!strings.Contains(out.String(), "NO-GO: HANDOFF.md missing from "+
			dir+" (write it by hand at the seam)\n") {
		t.Errorf("no handoff: %v\n%s", err, out.String())
	}
}

// wakeCheck returns what check reports for a hello and a handoff.
func wakeCheck(t *testing.T, hello, handoff string) string {
	t.Helper()
	home := wakeRecord(t, hello, handoff, "x")
	var out bytes.Buffer
	check(home, &out)
	return out.String()
}

// TestWakeCheckSizeEdge checks that the hello and handoff together may be
// exactly the cap and no more, counting the two newlines that join them.
func TestWakeCheckSizeEdge(t *testing.T) {
	pad := func(total int) string {
		fill := total - selectors.Len(goodHandoff)
		return goodHandoff + strings.Repeat("x", fill)
	}
	// The hello is one character, two join them, and the handoff is the rest.
	if out := wakeCheck(t, "h", pad(wakeCap-3)); strings.Contains(out,
		"together are") {
		t.Errorf("exactly the cap is within it:\n%s", out)
	}
	out := wakeCheck(t, "h", pad(wakeCap-2))
	want := fmt.Sprintf(tooBig, wakeCap+1, wakeCap)
	if !strings.Contains(out, want) {
		t.Errorf("one over the cap:\n%s", out)
	}
}

// TestWakeCheckSectionAtTheStart checks that a section at the very start of
// the file counts as in order.
func TestWakeCheckSectionAtTheStart(t *testing.T) {
	id := "12345678" + "-1234-1234-1234-" + "123456789abc"
	text := "## now " + id + "\nbuilding.\n\n## parked\n- x\n\n" +
		"## her words\n- y\n\n## pointers\n- z\n"
	out := wakeCheck(t, "hello", text)
	if strings.Contains(out, "no section") ||
		strings.Contains(out, "out of order") {
		t.Errorf("sections at the start:\n%s", out)
	}
}

// TestWakeCheckPathsInTheHandoff checks that check looks for paths the handoff
// names, but not slash commands, patterns or placeholders.
func TestWakeCheckPathsInTheHandoff(t *testing.T) {
	extra := "\n/compact then /clear\nwake/<name>.md and data/keel/*\n" +
		"$HOME/x ~/y\n"
	out := wakeCheck(t, "hello", goodHandoff+extra)
	if strings.Contains(out, "does not exist") {
		t.Errorf("slash commands and patterns are not paths:\n%s", out)
	}
	out = wakeCheck(t, "hello", goodHandoff+"\nsee /no/such/place now\n")
	if !strings.Contains(out, "HANDOFF.md names /no/such/place and it "+
		"does not exist") {
		t.Errorf("an absolute path that is not there:\n%s", out)
	}
	if strings.Contains(out, "names /compact") {
		t.Errorf("the slash command was taken for a path:\n%s", out)
	}
}

// TestWakeThemesPointerSize checks that the pointer gives the file's size in
// whole kilobytes.
func TestWakeThemesPointerSize(t *testing.T) {
	home := wakeBudgetRecord(t, 4000)
	// A file of 8,196 bytes: 8 KB dividing by 1024, 7 dividing by 1025.
	head := len(fmt.Sprintf(themesFileHead, 1))
	wakeTheme(t, home, 0, 8196-head)
	page, _ := wakePage(t, home)
	if !strings.Contains(page, "themes.md, 8 KB: read it whole") {
		t.Errorf("the size in kilobytes:\n%s", page)
	}
}

// TestWakeThemesNamesFillTheRoom checks that the names are included when they
// exactly fill the room, and that one character over leaves only the pointer.
func TestWakeThemesNamesFillTheRoom(t *testing.T) {
	home := wakeBudgetRecord(t, 2000)
	wakeTheme(t, home, 0, 3000)
	file := filepath.Join(home.handoffs, "themes.md")
	rendered := len(fmt.Sprintf(themesFileHead, 1)) + 3000
	// Pad HELLO.md until the room left is exactly the names and the pointer.
	named := "- t000  (touched 2026-10-08)\n" +
		fmt.Sprintf(themesPointer, file, rendered/1024)
	helloFile := filepath.Join(wakeDir(home), "HELLO.md")
	hello, err := os.ReadFile(helloFile)
	if err != nil {
		t.Fatal(err)
	}
	pad := strings.Repeat("x", 2000-selectors.Len(named))
	os.WriteFile(helloFile, append(hello, pad...), 0o644)
	page, _ := wakePage(t, home)
	if count := selectors.Len(page); count != wakeCap || wakeShape(page, 1) != "n" {
		t.Errorf("names that fill the room: %d characters, shape %s",
			count, wakeShape(page, 1))
	}
	os.WriteFile(helloFile, append(hello, pad+"x"...), 0o644)
	page, _ = wakePage(t, home)
	if wakeShape(page, 1) != "-" || !strings.Contains(page, "read it whole") {
		t.Errorf("one over: the pointer alone:\n%s", page)
	}
}
