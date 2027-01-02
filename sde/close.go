package sde

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/rusher2004/new-eden-agent-toolkit/sharedfile"
)

// closeInto closes c and joins a failure into *err, for use as
// `defer closeInto(&err, rows, "rows")` in a function with a named error
// result, so a cleanup error is reported rather than dropped.
func closeInto(err *error, c io.Closer, what string) {
	if cerr := c.Close(); cerr != nil {
		*err = errors.Join(*err, fmt.Errorf("close %s: %w", what, cerr))
	}
}

// removeTemp deletes a temp file left by a failed write, returning a
// descriptive error to join into the failure that made it unwanted.
func removeTemp(path string) error {
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove temp file %s: %w", path, err)
	}
	return nil
}

// discardTemp closes f and deletes its file, joining both failures.
func discardTemp(f *os.File, path string) error {
	var cerr error
	if err := f.Close(); err != nil {
		cerr = fmt.Errorf("close temp file %s: %w", path, err)
	}
	return errors.Join(cerr, removeTemp(path))
}

// replaceFile writes data to dst via a temp file beside it and a rename, so a
// process that dies mid-write, or another one reading, never sees half a file.
// Readers take no lock, so the rename waits out one that has dst open on Windows.
func replaceFile(dst string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(fmt.Errorf("write temp file: %w", err), discardTemp(tmp, tmpPath))
	}
	if err := tmp.Close(); err != nil {
		return errors.Join(fmt.Errorf("close temp file: %w", err), removeTemp(tmpPath))
	}
	if err := sharedfile.Rename(tmpPath, dst); err != nil {
		return errors.Join(fmt.Errorf("replace %s: %w", filepath.Base(dst), err), removeTemp(tmpPath))
	}
	return nil
}
