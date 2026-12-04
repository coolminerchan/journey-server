//go:build !windows

package main

import (
	"os"
	"os/exec"
)

func configureLoloProcess(_ *exec.Cmd) error { return nil }

func interruptLolo(cmd *exec.Cmd) error {
	return cmd.Process.Signal(os.Interrupt)
}
