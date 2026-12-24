package homes

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// An imported agent uses the memory directory the skel names, memory/ in its
// home. Its memory from before the import is wherever the old home kept it.
//
// So the import brings it over. It is copied, never moved, compared byte for
// byte afterward, and listed with each file's SHA-256 in keel/import.md in the
// record.

// errMemoryHeld means the home's memory directory is not empty. An imported
// memory is never copied over an existing one.
var errMemoryHeld = errors.New("the home's memory/ holds something " +
	"already, and a memory is never copied over another")

// memoryFile is one file of an imported memory: its path within the memory
// directory, its SHA-256 and its contents. The source is read once, and the
// copy is both written from and compared against these bytes.
type memoryFile struct {
	path, sum string
	raw       []byte
}

// Memory is a memory read completely before anything is created, so that an
// unreadable memory stops an import before it starts.
type Memory struct {
	src   string
	files []memoryFile
}

// ReadMemory reads every regular file under src, with its SHA-256. src must be
// a directory.
func ReadMemory(src string) (Memory, error) {
	files, err := memoryFiles(src)
	return Memory{src, files}, err
}

// Files returns the number of files in the memory.
func (memory Memory) Files() int { return len(memory.files) }

// memoryDir returns the home's memory directory. The skel points the harness at
// __HOME__/memory.
func (agent Agent) memoryDir() string {
	return filepath.Join(agent.home, "memory")
}

// CopyMemory writes a memory into the agent's memory/ directory, compares each
// file byte for byte with what was read, and lists the files in keel/import.md.
// It refuses a memory/ that is not empty.
func (vorrh Vorrh) CopyMemory(agent Agent, memory Memory) error {
	if !empty(agent.memoryDir()) {
		return errMemoryHeld
	}
	if err := writeFiles(agent.memoryDir(), memory.files); err != nil {
		return err
	}
	if err := sameFiles(agent.memoryDir(), memory.files); err != nil {
		return err
	}
	return reportMemory(agent, "copied from "+memory.src+" to "+
		agent.memoryDir()+", never moved", memory.files)
}

// writeFiles writes each file under dst, with the mode the harness uses for
// memory.
func writeFiles(dst string, files []memoryFile) error {
	for _, file := range files {
		target := filepath.Join(dst, file.path)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, file.raw, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// CompareMemory handles a memory that was already copied as part of the home,
// at rel within it. It compares that copy byte for byte with what was read and
// lists the files, without copying anything.
func (vorrh Vorrh) CompareMemory(agent Agent, memory Memory,
	rel string) error {
	err := sameFiles(filepath.Join(agent.home, rel), memory.files)
	if err != nil {
		return err
	}
	return reportMemory(agent, "came with the home, at "+rel+
		", compared with "+memory.src, memory.files)
}

// NoMemory records in keel/import.md that no memory was found, and where it
// looked.
func (vorrh Vorrh) NoMemory(agent Agent, looked []string) error {
	return appendReport(agent, "\n## memory\n\nno memory found. looked "+
		"at:\n\n    "+strings.Join(looked, "\n    ")+"\n")
}

// memoryFiles returns every regular file under src with its SHA-256, keyed by
// its path relative to src. src must be a directory.
func memoryFiles(src string) ([]memoryFile, error) {
	info, err := os.Stat(src)
	if err != nil {
		return nil, fmt.Errorf("the memory to bring: %v", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("the memory to bring, %s, is not a "+
			"directory", src)
	}
	var files []memoryFile
	err = filepath.WalkDir(src, func(path string, entry fs.DirEntry,
		err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		sum := sha256.Sum256(raw)
		files = append(files, memoryFile{rel,
			hex.EncodeToString(sum[:]), raw})
		return nil
	})
	return files, err
}

// sameFiles returns nil if every file exists under dst with the same bytes that
// were read from the source.
func sameFiles(dst string, files []memoryFile) error {
	for _, file := range files {
		got, err := os.ReadFile(filepath.Join(dst, file.path))
		if err != nil || !bytes.Equal(file.raw, got) {
			return fmt.Errorf("%s is not what was read from the "+
				"memory", filepath.Join(dst, file.path))
		}
	}
	return nil
}

// reportMemory adds a memory section to keel/import.md that says what was done
// and lists each file with its SHA-256.
func reportMemory(agent Agent, done string, files []memoryFile) error {
	var out strings.Builder
	fmt.Fprintf(&out, "\n## memory\n\n%s. each file compared byte for "+
		"byte.\n\n", done)
	for _, file := range files {
		fmt.Fprintf(&out, "    %s  %s\n", file.sum, file.path)
	}
	return appendReport(agent, out.String())
}

// appendReport appends text to keel/import.md, which Import must already have
// written.
func appendReport(agent Agent, text string) error {
	file := filepath.Join(agent.data, "keel", "import.md")
	old, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(old, text...), 0o644)
}
