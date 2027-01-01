//go:build !linux

package main

import (
	"errors"
	"os"
)

func lockRegistry(string) (*os.File, error) {
	return nil, errors.New("center administration requires Linux")
}
