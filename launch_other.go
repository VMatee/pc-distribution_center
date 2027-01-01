//go:build !linux

package main

import (
	"os"
	"os/exec"
)

func launchNode(path, config string) error {
	cmd := exec.Command(path, "node-local", config)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := cmd.Wait(); err != nil {
		os.Exit(cmd.ProcessState.ExitCode())
	}
	return nil
}
