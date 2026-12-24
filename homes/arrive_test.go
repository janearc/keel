package homes

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestImportArrives checks that an import marks the agent's arrival, so that
// its first resume in the home wakes, and copies the old home's HELLO.md into
// wake/ byte for byte with its SHA-256 listed.
func TestImportArrives(test *testing.T) {
	old022 := syscall.Umask(0o022)
	defer syscall.Umask(old022)
	vorrh := tempVorrh(test)
	old := test.TempDir()
	write(test, filepath.Join(old, "HELLO.md"), "her words\n")
	agent, _, _, err := vorrh.Import("vera", "", old, "", doc,
		time.Now(), false)
	if err != nil {
		test.Fatal(err)
	}
	sum := sha256.Sum256([]byte("her words\n"))
	report := fileText(filepath.Join(agent.data, "keel", "import.md"))
	if fileText(filepath.Join(agent.data, "wake", "HELLO.md")) !=
		"her words\n" || !strings.Contains(report, "## hello") ||
		!strings.Contains(report, hex.EncodeToString(sum[:])+
			"  HELLO.md") {
		test.Errorf("hello:\n%s", report)
	}
	if !strings.Contains(fileText(agent.arrivalFile()), "the first "+
		"resume in the home wakes") {
		test.Error("no arrival mark")
	}
	for _, file := range []string{agent.arrivalFile(),
		filepath.Join(agent.data, "wake", "HELLO.md")} {
		if info, err := os.Stat(file); err != nil ||
			info.Mode().Perm() != 0o644 {
			test.Errorf("%s: %v %v", file, info, err)
		}
	}
}

// TestImportWithoutHello checks that keel's placeholder stays, and the report
// says so, when the old home has no HELLO.md. It also checks that AddSession
// leaves no arrival marker, since a new home's first session wakes anyway.
func TestImportWithoutHello(test *testing.T) {
	vorrh := tempVorrh(test)
	old := test.TempDir()
	write(test, filepath.Join(old, "notes.md"), "n")
	agent, _, _, err := vorrh.Import("vera", "", old, "", doc,
		time.Now(), false)
	if err != nil {
		test.Fatal(err)
	}
	if !strings.Contains(fileText(filepath.Join(agent.data, "keel",
		"import.md")), "the old home has no HELLO.md") ||
		strings.Contains(fileText(filepath.Join(agent.data, "wake",
			"HELLO.md")), "her words") {
		test.Error("the report does not say there was no hello")
	}
	carved, _, err := vorrh.AddSession("other", "", doc, time.Now(),
		false)
	if err != nil {
		test.Fatal(err)
	}
	if _, err := os.Stat(carved.arrivalFile()); err == nil {
		test.Error("a carve marked an arrival")
	}
}

// TestImportKeepsTheRecordsHello checks that an imported record's own HELLO.md
// is kept. Only keel's placeholder is replaced.
func TestImportKeepsTheRecordsHello(test *testing.T) {
	vorrh := tempVorrh(test)
	old := test.TempDir()
	write(test, filepath.Join(old, "HELLO.md"), "the home's\n")
	data := test.TempDir()
	write(test, filepath.Join(data, "wake", "HELLO.md"), "her words\n")
	agent, _, _, err := vorrh.Import("vera", "", old, data, doc,
		time.Now(), false)
	if err != nil {
		test.Fatal(err)
	}
	if got := fileText(filepath.Join(agent.data, "wake",
		"HELLO.md")); got != "her words\n" {
		test.Errorf("the record's hello became %q", got)
	}
	if !strings.Contains(fileText(filepath.Join(agent.data, "keel",
		"import.md")), "the record brought a hello of its own") {
		test.Error("the report does not say the record's hello was kept")
	}
}

// TestImportReplacesAnotherNamesPlaceholder checks that a placeholder carrying
// another agent's name is still replaced by the old home's HELLO.md.
func TestImportReplacesAnotherNamesPlaceholder(test *testing.T) {
	vorrh := tempVorrh(test)
	old := test.TempDir()
	write(test, filepath.Join(old, "HELLO.md"), "the home's\n")
	data := test.TempDir()
	write(test, filepath.Join(data, "wake", "HELLO.md"),
		placeholderOpen+"other"+placeholderClose)
	agent, _, _, err := vorrh.Import("vera", "", old, data, doc,
		time.Now(), false)
	if err != nil {
		test.Fatal(err)
	}
	if got := fileText(filepath.Join(agent.data, "wake",
		"HELLO.md")); got != "the home's\n" {
		test.Errorf("another name's placeholder became %q", got)
	}
}

// TestIsPlaceholder checks that only keel's whole text around one name counts.
// A HELLO.md that keeps just the opening or the closing is the owner's.
func TestIsPlaceholder(test *testing.T) {
	for text, want := range map[string]bool{
		placeholderOpen + "vera" + placeholderClose:   true,
		placeholderOpen + "other" + placeholderClose:  true,
		placeholderOpen + "vera, and her own words\n": false,
		"# hello\n\nher words" + placeholderClose:     false,
		"": false,
	} {
		if isPlaceholder(text) != want {
			test.Errorf("%q: want %v", text, want)
		}
	}
}

// TestImportMarkInTheWay checks that the import fails if a directory in the
// imported record occupies the arrival marker's path.
func TestImportMarkInTheWay(test *testing.T) {
	vorrh := tempVorrh(test)
	old := test.TempDir()
	write(test, filepath.Join(old, "HELLO.md"), "her words\n")
	data := test.TempDir()
	write(test, filepath.Join(data, "keel", Arriving, "inside"), "x\n")
	if _, _, _, err := vorrh.Import("vera", "", old, data, doc,
		time.Now(), false); err == nil {
		test.Error("a mark in the way was not said")
	}
}

// TestImportReadOnlyPlaceholder checks that the import fails if the placeholder
// cannot be overwritten, and that the report does not claim a copy.
func TestImportReadOnlyPlaceholder(test *testing.T) {
	if os.Geteuid() == 0 {
		test.Skip("root writes read-only files")
	}
	vorrh := tempVorrh(test)
	old := test.TempDir()
	write(test, filepath.Join(old, "HELLO.md"), "her words\n")
	data := test.TempDir()
	hello := filepath.Join(data, "wake", "HELLO.md")
	write(test, hello, placeholderOpen+"vera"+placeholderClose)
	if err := os.Chmod(hello, 0o444); err != nil {
		test.Fatal(err)
	}
	agent, _, _, err := vorrh.Import("vera", "", old, data, doc,
		time.Now(), false)
	report := fileText(filepath.Join(agent.data, "keel", "import.md"))
	if err == nil || strings.Contains(report, "byte for byte") {
		test.Errorf("a refused copy was not said: %v\n%s", err, report)
	}
}

// TestImportHelloUnreadable checks that an unreadable HELLO.md is an error.
// Here it is a directory, which the tree copy accepts, so only reading it as
// the hello fails.
func TestImportHelloUnreadable(test *testing.T) {
	vorrh := tempVorrh(test)
	old := test.TempDir()
	write(test, filepath.Join(old, "HELLO.md", "inside"), "h")
	if _, _, _, err := vorrh.Import("vera", "", old, "", doc, time.Now(),
		false); err == nil {
		test.Error("a hello that is a directory was not said")
	}
}
