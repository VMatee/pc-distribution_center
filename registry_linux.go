package main

import (
	"os"
	"path/filepath"
	"syscall"
)

// Use the same root-owned lock as the local CLI. Closing it releases flock.
func lockRegistry(config string) (*os.File, error) {
	f, err := os.Open(filepath.Join(filepath.Dir(config), ".lock"))
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
