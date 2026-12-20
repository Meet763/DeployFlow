//go:build !linux

package main

import (
	"os"
	"path/filepath"
)

// The production agent runs on Linux. This fallback supports local Windows protocol tests.
func moveInRoot(root *os.Root, from, to string) error {
	source := filepath.Join(root.Name(), filepath.FromSlash(from))
	destination := filepath.Join(root.Name(), filepath.FromSlash(to))
	if _, err := os.Lstat(destination); err == nil {
		return os.ErrExist
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(source, destination)
}
