package disk_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janearc/keel/internal/disk"
)

// A real run writes. A dry run reports each write and makes none.
func TestDryRunsWriteNothing(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	all := func() error {
		for _, err := range []error{
			disk.MkdirAll(at("sub"), 0o755),
			disk.WriteFile(at("sub/a"), []byte("one"), 0o644),
			disk.Append(at("sub/a"), []byte(" two"), 0o644),
			disk.Rename(at("sub/a"), at("sub/b")),
		} {
			if err != nil {
				return err
			}
		}
		return nil
	}
	var said strings.Builder
	done := disk.Dry(&said)
	err := all()
	if err == nil {
		err = disk.Remove(at("sub/b"))
	}
	left, _ := os.ReadDir(dir)
	if err != nil || len(left) != 0 || !disk.IsDry() {
		t.Fatal(err, left)
	}
	done()
	for _, want := range []string{"would write", "would add 4",
		"would rename", "would remove"} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("not said: %s in %q", want, said.String())
		}
	}
	if err := all(); err != nil || disk.IsDry() {
		t.Fatal(err)
	}
	got, err := os.ReadFile(at("sub/b"))
	if err != nil || string(got) != "one two" {
		t.Error(string(got), err)
	}
	if err := disk.Remove(at("sub/b")); err != nil {
		t.Error(err)
	}
	if disk.Append(at("none/a"), nil, 0o644) == nil {
		t.Error("added to a file in no folder")
	}
}
