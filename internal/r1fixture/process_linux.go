//go:build linux

package r1fixture

import (
	"os/exec"
	"syscall"
)

func processUsage(cmd *exec.Cmd) (int64, int64) {
	state := cmd.ProcessState
	if state != nil {
		if u, ok := state.SysUsage().(*syscall.Rusage); ok {
			return (state.UserTime() + state.SystemTime()).Microseconds(), u.Maxrss
		}
	}
	return 0, 0
}

func configureCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
