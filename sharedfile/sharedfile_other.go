//go:build !windows

package sharedfile

import "os"

// Rename moves oldPath over newPath.
func Rename(oldPath, newPath string) error { return os.Rename(oldPath, newPath) }

// ReadFile reads a file another process may be replacing.
func ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
