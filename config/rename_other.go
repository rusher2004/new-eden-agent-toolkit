//go:build !windows

package config

import "os"

// rename moves oldPath over newPath. See rename_windows.go for why Windows
// needs its own.
func rename(oldPath, newPath string) error { return os.Rename(oldPath, newPath) }

// readShared reads a file another neat may be replacing.
func readShared(path string) ([]byte, error) { return os.ReadFile(path) }
