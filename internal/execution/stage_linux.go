//go:build linux

package execution

import (
	"os"
	"syscall"
)

// O_TMPFILE creates an unnamed inode. The kernel reclaims it on normal close and SIGKILL alike.
func stageFile(dir string) (*os.File, error) {
	const tmpfile = 020000000 | syscall.O_DIRECTORY
	fd, err := syscall.Open(dir, tmpfile|syscall.O_RDWR|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "execution-input"), nil
}
