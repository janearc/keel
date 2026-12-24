// Package testhome provides the home directory a keel test binary runs in. It
// is created in the temporary directory and removed when the binary exits.
//
// A binary that dies abnormally, from a panic in a test or a mutation run
// killing it at its timeout, leaves its home behind. So each new home first
// removes those of earlier runs. Only homes older than stale are removed, and
// no live run is that old.
package testhome

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// prefix starts the name of every keel test home.
const prefix = "keel-test-home-"

// stale is the age at which a test home is removed. keel's whole test suite
// runs in a minute, and a mutant's tests are stopped after five.
const stale = 3 * time.Hour

// Make removes stale test homes and returns a new one.
func Make() (string, error) {
	sweep(os.TempDir(), time.Now())
	return os.MkdirTemp("", prefix)
}

// sweep removes test homes in dir that were last modified more than stale ago.
// It removes nothing else, and leaves any home it cannot remove.
func sweep(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil || now.Sub(info.ModTime()) < stale {
			continue
		}
		os.RemoveAll(filepath.Join(dir, entry.Name()))
	}
}
