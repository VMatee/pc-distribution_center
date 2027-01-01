package main

import (
	"os"
	"syscall"
)

func launchNode(path, config string) error {
	return syscall.Exec(path, []string{path, "node-local", config}, os.Environ())
}
