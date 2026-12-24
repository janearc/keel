package homes

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// An imported session reaches its new home by being resumed. A resume does not
// normally wake, since the session still has its conversation. So an import
// leaves a marker, and the first resume in the home wakes and removes it.
//
// The import also brings over the old home's HELLO.md, written by the owner, to
// replace keel's placeholder in wake/.

// Arriving is the name of the marker an import leaves in the record's keel
// directory. While it exists, the next resume in the home wakes.
const Arriving = "ARRIVING"

// arrivalFile returns the path of the agent's arrival marker.
func (agent Agent) arrivalFile() string {
	return filepath.Join(agent.data, "keel", Arriving)
}

// arrive writes the import report, leaves the arrival marker, and brings over
// the old home's HELLO.md, noting in the report what it did.
func arrive(agent Agent, from, report string, now time.Time) error {
	file := filepath.Join(agent.data, "keel", "import.md")
	if err := os.WriteFile(file, []byte(report), 0o644); err != nil {
		return err
	}
	mark := "imported " + now.Format(time.RFC3339) + ": the first " +
		"resume in the home wakes, and takes this file away\n"
	err := os.WriteFile(agent.arrivalFile(), []byte(mark), 0o644)
	if err != nil {
		return err
	}
	return bringHello(agent, filepath.Join(from, "HELLO.md"))
}

// The placeholder HELLO.md is the agent's name between these two strings.
const (
	placeholderOpen  = "# hello\n\n(the owner's words for "
	placeholderClose = ", read first after a compaction. hers to " +
		"write; keel wake prints this file before anything else.)\n"
)

// placeholderHello returns the HELLO.md used until the owner writes one.
func (agent Agent) placeholderHello() string {
	return placeholderOpen + agent.name + placeholderClose
}

// isPlaceholder reports whether text is keel's placeholder for any name. A
// record brought over from an agent with another name has that name in it.
func isPlaceholder(text string) bool {
	return strings.HasPrefix(text, placeholderOpen) &&
		strings.HasSuffix(text, placeholderClose)
}

// bringHello copies the old home's HELLO.md byte for byte over keel's
// placeholder in wake/, and records its SHA-256 in import.md.
//
// If the old home has none, the report says the placeholder is in place. If the
// imported record already has its own HELLO.md, that one is kept and the report
// says so.
func bringHello(agent Agent, old string) error {
	raw, err := os.ReadFile(old)
	if errors.Is(err, fs.ErrNotExist) {
		return appendReport(agent, "\n## hello\n\nthe old home has no "+
			"HELLO.md; the wake's is keel's placeholder, hers to "+
			"write.\n")
	}
	if err != nil {
		return err
	}
	hello := filepath.Join(agent.data, "wake", "HELLO.md")
	if have, _ := os.ReadFile(hello); !isPlaceholder(string(have)) {
		return appendReport(agent, "\n## hello\n\nthe record "+
			"brought a hello of its own, and it is kept; "+old+
			" was not copied.\n")
	}
	if err := os.WriteFile(hello, raw, 0o644); err != nil {
		return err
	}
	return appendReport(agent, fmt.Sprintf("\n## hello\n\ncopied from "+
		"%s to %s, byte for byte.\n\n    %x  HELLO.md\n", old, hello,
		sha256.Sum256(raw)))
}
