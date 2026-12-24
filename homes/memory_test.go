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

// fileText returns a file's text, or "" if it cannot be read.
func fileText(file string) string {
	raw, _ := os.ReadFile(file)
	return string(raw)
}

// memorySource creates a two-file memory with one file nested. It returns the
// directory and the first file's SHA-256.
func memorySource(test *testing.T) (string, string) {
	test.Helper()
	src := test.TempDir()
	write(test, filepath.Join(src, "MEMORY.md"), "- [a](a.md)\n")
	write(test, filepath.Join(src, "deep", "a.md"), "a fact\n")
	sum := sha256.Sum256([]byte("- [a](a.md)\n"))
	return src, hex.EncodeToString(sum[:])
}

// readMemory calls ReadMemory and fails the test on error.
func readMemory(test *testing.T, src string) Memory {
	test.Helper()
	memory, err := ReadMemory(src)
	if err != nil {
		test.Fatal(err)
	}
	return memory
}

// imported imports an agent named vera from a nearly empty old home.
func imported(test *testing.T, vorrh Vorrh) Agent {
	test.Helper()
	old := test.TempDir()
	write(test, filepath.Join(old, "notes.md"), "n")
	agent, _, _, err := vorrh.Import("vera", "", old, "", doc,
		time.Now(), false)
	if err != nil {
		test.Fatal(err)
	}
	return agent
}

// TestCopyMemory checks that a memory is copied into the home's memory/ without
// changing the source, and each file is listed with its SHA-256 in import.md.
func TestCopyMemory(test *testing.T) {
	vorrh := tempVorrh(test)
	agent := imported(test, vorrh)
	src, sum := memorySource(test)
	memory := readMemory(test, src)
	if memory.Files() != 2 || memory.files[0].path != "MEMORY.md" ||
		memory.files[0].sum != sum {
		test.Errorf("read %+v", memory)
	}
	err := vorrh.CopyMemory(agent, memory)
	report := fileText(filepath.Join(agent.data, "keel", "import.md"))
	if err != nil ||
		fileText(filepath.Join(agent.home, "memory", "deep", "a.md")) !=
			"a fact\n" ||
		fileText(filepath.Join(src, "deep", "a.md")) != "a fact\n" ||
		!strings.Contains(report, "    "+sum+"  MEMORY.md\n") ||
		!strings.Contains(report, "copied from "+src) {
		test.Errorf("%v\n%s", err, report)
	}
}

// TestCopyMemoryRefused checks that a non-empty memory/ is refused and nothing
// is written to it.
func TestCopyMemoryRefused(test *testing.T) {
	vorrh := tempVorrh(test)
	agent := imported(test, vorrh)
	src, _ := memorySource(test)
	write(test, filepath.Join(agent.memoryDir(), "own.md"), "o")
	if err := vorrh.CopyMemory(agent, readMemory(test,
		src)); err != errMemoryHeld || fileText(filepath.Join(
		agent.memoryDir(), "MEMORY.md")) != "" {
		test.Errorf("over its own: %v", err)
	}
}

// TestReadMemoryBadSources checks that a file, a missing path or an unreadable
// file cannot be read as a memory.
func TestReadMemoryBadSources(test *testing.T) {
	src, _ := memorySource(test)
	for _, bad := range []string{filepath.Join(src, "MEMORY.md"),
		filepath.Join(src, "none")} {
		if _, err := ReadMemory(bad); err == nil {
			test.Errorf("%s was not refused", bad)
		}
	}
	if os.Geteuid() == 0 {
		return
	}
	shut := filepath.Join(src, "deep", "a.md")
	os.Chmod(shut, 0o000)
	defer os.Chmod(shut, 0o644)
	if _, err := ReadMemory(src); err == nil {
		test.Error("an unreadable file")
	}
}

// TestCopyMemoryWrites checks that a failed write reports its own error, not a
// mismatch, and that a successful copy has the expected modes.
func TestCopyMemoryWrites(test *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	vorrh := tempVorrh(test)
	agent := imported(test, vorrh)
	flat := test.TempDir()
	write(test, filepath.Join(flat, "MEMORY.md"), "m")
	if os.Geteuid() != 0 {
		os.Chmod(agent.memoryDir(), 0o555)
		err := vorrh.CopyMemory(agent, readMemory(test, flat))
		os.Chmod(agent.memoryDir(), 0o755)
		if err == nil || strings.Contains(err.Error(), "is not what") {
			test.Errorf("a memory/ it cannot write in: %v", err)
		}
	}
	src, _ := memorySource(test)
	if err := vorrh.CopyMemory(agent, readMemory(test, src)); err != nil {
		test.Fatal(err)
	}
	file, _ := os.Stat(filepath.Join(agent.memoryDir(), "MEMORY.md"))
	dir, _ := os.Stat(filepath.Join(agent.memoryDir(), "deep"))
	if file == nil || file.Mode().Perm() != 0o644 || dir == nil ||
		dir.Mode().Perm() != 0o755 {
		test.Errorf("modes %v %v", file, dir)
	}
}

// TestCompareMemory checks that a memory copied with the home is compared and
// listed, and that a differing file is reported.
func TestCompareMemory(test *testing.T) {
	vorrh := tempVorrh(test)
	agent := imported(test, vorrh)
	src, sum := memorySource(test)
	memory := readMemory(test, src)
	copyTree(src, filepath.Join(agent.home, "kept"))
	err := vorrh.CompareMemory(agent, memory, "kept")
	report := fileText(filepath.Join(agent.data, "keel", "import.md"))
	if err != nil || !strings.Contains(report,
		"came with the home, at kept") || !strings.Contains(report, sum) {
		test.Errorf("%v\n%s", err, report)
	}
	write(test, filepath.Join(agent.home, "kept", "deep", "a.md"), "b")
	if err := vorrh.CompareMemory(agent, memory, "kept"); err == nil ||
		!strings.Contains(err.Error(), "is not what was read") {
		test.Errorf("a file that differs: %v", err)
	}
}

// TestNoMemory checks that import.md records that no memory was found and where
// it looked, and that a record without import.md is an error.
func TestNoMemory(test *testing.T) {
	vorrh := tempVorrh(test)
	agent := imported(test, vorrh)
	if err := vorrh.NoMemory(agent, []string{"/a", "/b"}); err != nil ||
		!strings.Contains(fileText(filepath.Join(agent.data, "keel",
			"import.md")), "no memory found. looked at:\n\n    /a\n    /b\n") {
		test.Errorf("%v", err)
	}
	carved, _, err := vorrh.AddSession("other", "", doc, time.Now(), false)
	if err != nil {
		test.Fatal(err)
	}
	if err := vorrh.NoMemory(carved, nil); err == nil {
		test.Error("a carve has no import.md")
	}
}
