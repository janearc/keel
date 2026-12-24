// Package disk does keel's writes. In a dry run (--dry-run) nothing is
// written, and each write is reported instead.
//
// Otherwise, each function behaves like the os function of the same name.
// Append has no os equivalent: it opens the file for appending and writes.
package disk

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// said is where a dry run reports its writes. It is nil when writes are real.
// One run of keel is one command, so dry run applies to the whole process.
var said io.Writer

// Dry reports writes to out instead of making them, until the returned
// function is called.
func Dry(out io.Writer) func() {
	before := said
	said = out
	return func() { said = before }
}

// IsDry reports whether this is a dry run.
func IsDry() bool { return said != nil }

// Would reports one action that a dry run skips.
func Would(format string, args ...any) {
	if said != nil {
		fmt.Fprintf(said, "would "+format+"\n", args...)
	}
}

// WriteFile is os.WriteFile.
func WriteFile(path string, data []byte, mode fs.FileMode) error {
	if IsDry() {
		Would("write %s (%d bytes)", path, len(data))
		return nil
	}
	return os.WriteFile(path, data, mode)
}

// MkdirAll is os.MkdirAll. A dry run does not report directories, only the
// files that would be written in them.
func MkdirAll(path string, mode fs.FileMode) error {
	if IsDry() {
		return nil
	}
	return os.MkdirAll(path, mode)
}

// Rename is os.Rename.
func Rename(from, to string) error {
	if IsDry() {
		Would("rename %s to %s", from, to)
		return nil
	}
	return os.Rename(from, to)
}

// Remove is os.Remove.
func Remove(path string) error {
	if IsDry() {
		Would("remove %s", path)
		return nil
	}
	return os.Remove(path)
}

// Append adds data to the end of the file at path, creating it if needed.
func Append(path string, data []byte, mode fs.FileMode) error {
	if IsDry() {
		Would("add %d bytes to %s", len(data), path)
		return nil
	}
	const adding = os.O_APPEND | os.O_CREATE | os.O_WRONLY
	file, err := os.OpenFile(path, adding, mode)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	return errors.Join(err, file.Close())
}
