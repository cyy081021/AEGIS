//go:build !linux

package r1fixture

import "os/exec"

func processUsage(*exec.Cmd) (int64, int64) { return 0, 0 }

func configureCommand(cmd *exec.Cmd) {}
