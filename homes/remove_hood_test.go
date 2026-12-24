package homes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRemoveNeighborhoodEmpty checks that an empty neighborhood is removed, and
// kept on a dry run.
func TestRemoveNeighborhoodEmpty(t *testing.T) {
	vorrh := tempVorrh(t)
	if err := vorrh.CreateNeighborhood("ambergis"); err != nil {
		t.Fatal(err)
	}
	if err := vorrh.RemoveNeighborhood("ambergis", true); err != nil {
		t.Fatalf("dry: %v", err)
	}
	if _, err := os.Stat(vorrh.Hood("ambergis")); err != nil {
		t.Fatal("a dry run removed it")
	}
	if err := vorrh.RemoveNeighborhood("ambergis", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(vorrh.Hood("ambergis")); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
}

// removeRefusals lists everything keel did not create that a neighborhood can
// hold, with the expected message for each.
var removeRefusals = []struct {
	name string
	hold func(t *testing.T, vorrh Vorrh)
	says string
}{
	{"an agent", func(t *testing.T, vorrh Vorrh) {
		_, _, err := vorrh.AddSession("marigold", "hood", doc,
			time.Now(), false)
		if err != nil {
			t.Fatal(err)
		}
	}, "marigold is registered in it"},
	{"a skel file", func(t *testing.T, vorrh Vorrh) {
		write(t, filepath.Join(vorrh.hoodSkel("hood"), "x.md"), "x")
	}, "its config has files in it"},
	{"a file in config beside no skel", func(t *testing.T, vorrh Vorrh) {
		os.RemoveAll(vorrh.hoodSkel("hood"))
		write(t, filepath.Join(vorrh.Hood("hood"), "config", "x"), "x")
	}, "its config has files in it"},
	{"a plain file named skel", func(t *testing.T, vorrh Vorrh) {
		os.RemoveAll(vorrh.hoodSkel("hood"))
		write(t, vorrh.hoodSkel("hood"), "x")
	}, "its config has files in it"},
	{"a second config directory", func(t *testing.T, vorrh Vorrh) {
		os.MkdirAll(filepath.Join(vorrh.Hood("hood"), "config", "o"),
			0o755)
	}, "its config has files in it"},
	{"a home with no register line", func(t *testing.T, vorrh Vorrh) {
		os.MkdirAll(filepath.Join(vorrh.Hood("hood"), "homes", "x"),
			0o755)
	}, "its homes directory has something in it"},
	{"records", func(t *testing.T, vorrh Vorrh) {
		os.MkdirAll(filepath.Join(vorrh.root, "data", "hood"), 0o755)
	}, "data/hood holds records"},
	{"an edited readme", func(t *testing.T, vorrh Vorrh) {
		write(t, filepath.Join(vorrh.Hood("hood"), "README.md"), "mine")
	}, "its README.md has been edited"},
	{"a file of her own", func(t *testing.T, vorrh Vorrh) {
		write(t, filepath.Join(vorrh.Hood("hood"), "notes"), "mine")
	}, "notes is in it"},
}

// TestRemoveNeighborhoodRefuses checks that a neighborhood holding any of these
// is kept and the error names what it holds.
func TestRemoveNeighborhoodRefuses(t *testing.T) {
	for _, scenario := range removeRefusals {
		vorrh := tempVorrh(t)
		if err := vorrh.CreateNeighborhood("hood"); err != nil {
			t.Fatal(err)
		}
		scenario.hold(t, vorrh)
		err := vorrh.RemoveNeighborhood("hood", false)
		if err == nil || !strings.Contains(err.Error(), scenario.says) ||
			!strings.Contains(err.Error(), "is not empty, so it stays") {
			t.Errorf("%s: %v", scenario.name, err)
		}
		if _, err := os.Stat(vorrh.Hood("hood")); err != nil {
			t.Errorf("%s: removed anyway", scenario.name)
		}
	}
}

// TestRemoveNeighborhoodErrors checks that an invalid name, a missing
// neighborhood and an unreadable register are reported.
func TestRemoveNeighborhoodErrors(t *testing.T) {
	vorrh := tempVorrh(t)
	if err := vorrh.RemoveNeighborhood("Not a name", false); err == nil ||
		!strings.Contains(err.Error(), "is not a name") {
		t.Errorf("bad name: %v", err)
	}
	if err := vorrh.RemoveNeighborhood("none", false); err == nil ||
		!strings.Contains(err.Error(), "no neighborhood none at ") {
		t.Errorf("missing: %v", err)
	}
	vorrh.CreateNeighborhood("hood")
	os.MkdirAll(vorrh.registerFile(), 0o755)
	if err := vorrh.RemoveNeighborhood("hood", false); err == nil {
		t.Error("a register that is a directory")
	}
}
