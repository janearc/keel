package testhome

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// sweep removes stale test homes and leaves everything else: a fresh home, a
// stale directory with another name, and a stale file with the prefix.
func TestSweepTakesOnlyStaleHomes(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)
	made := func(name string, dirs bool, old time.Duration) string {
		path := filepath.Join(dir, name)
		if dirs {
			os.MkdirAll(filepath.Join(path, "inside"), 0o755)
		} else {
			os.WriteFile(path, []byte("x"), 0o644)
		}
		when := now.Add(-old)
		os.Chtimes(path, when, when)
		return path
	}
	staleHome := made(prefix+"old", true, stale+time.Minute)
	freshHome := made(prefix+"new", true, stale-time.Minute)
	other := made("other-old", true, 2*stale)
	file := made(prefix+"file", false, 2*stale)
	sweep(dir, now)
	if _, err := os.Stat(staleHome); err == nil {
		t.Error("a stale home was left")
	}
	for _, kept := range []string{freshHome, other, file} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s was taken: %v", filepath.Base(kept), err)
		}
	}
}

// A directory that cannot be read is not swept and is not an error.
func TestSweepOfNothing(t *testing.T) {
	sweep(filepath.Join(t.TempDir(), "none"), time.Now())
}

// Make creates a new home with the prefix in the temporary directory.
func TestMakeIsANewHome(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	home, err := Make()
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	info, err := os.Stat(home)
	if err != nil || !info.IsDir() ||
		filepath.Dir(home) != filepath.Clean(os.TempDir()) ||
		filepath.Base(home)[:len(prefix)] != prefix {
		t.Errorf("%s: %v", home, err)
	}
}
