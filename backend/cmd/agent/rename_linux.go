//go:build linux

package main

import (
	"golang.org/x/sys/unix"
	"os"
	"path"
)

func moveInRoot(root *os.Root, from, to string) error {
	source, err := root.Open(path.Dir(from))
	if err != nil {
		return err
	}
	defer source.Close()
	destination, err := root.Open(path.Dir(to))
	if err != nil {
		return err
	}
	defer destination.Close()
	return unix.Renameat2(int(source.Fd()), path.Base(from), int(destination.Fd()), path.Base(to), unix.RENAME_NOREPLACE)
}
