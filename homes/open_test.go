package homes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOpenRefusesWhatIsNotAVorrh checks that an empty root, and a root with no
// config directory, are refused with distinct errors.
func TestOpenRefusesWhatIsNotAVorrh(t *testing.T) {
	if _, err := Open(""); err == nil ||
		!strings.Contains(err.Error(), "no vorrh root") {
		t.Errorf("no root: %v", err)
	}
	bare := t.TempDir()
	if _, err := Open(bare); err == nil ||
		!strings.Contains(err.Error(), bare+" is not a vorrh") {
		t.Errorf("no config directory: %v", err)
	}
	os.MkdirAll(filepath.Join(bare, "config"), 0o755)
	vorrh, err := Open(bare)
	if err != nil || vorrh.root != bare {
		t.Errorf("a vorrh: %+v %v", vorrh, err)
	}
}
