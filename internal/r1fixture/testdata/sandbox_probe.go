// Probe used only by the local test suite to inspect enforcement in a child.
package main

import (
	"encoding/json"
	"os"
	"syscall"
	"unsafe"

	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

const sysIoUringSetup = 425 // Linux amd64 __NR_io_uring_setup

type report struct {
	CPU, AddressSpace, OpenFiles, FileSize, Core              uint64
	NoNewPrivs, Seccomp, SocketErrno, ExecErrno, IOUringErrno int64
	LargeMmapBlocked, FileWriteBlocked                        bool
}

func main() {
	if r1fixture.HardenSelf() != nil {
		os.Exit(125)
	}
	r := report{}
	for _, item := range []struct {
		resource int
		dst      *uint64
	}{
		{syscall.RLIMIT_CPU, &r.CPU}, {syscall.RLIMIT_AS, &r.AddressSpace}, {syscall.RLIMIT_NOFILE, &r.OpenFiles},
		{syscall.RLIMIT_FSIZE, &r.FileSize}, {syscall.RLIMIT_CORE, &r.Core},
	} {
		var lim syscall.Rlimit
		if syscall.Getrlimit(item.resource, &lim) != nil {
			os.Exit(126)
		}
		*item.dst = lim.Cur
	}
	if v, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, 39, 0, 0, 0, 0, 0); e == 0 {
		r.NoNewPrivs = int64(v)
	} else {
		os.Exit(126)
	}
	if v, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, 21, 0, 0, 0, 0, 0); e == 0 {
		r.Seccomp = int64(v)
	} else {
		os.Exit(126)
	}
	fd, _, e := syscall.RawSyscall(syscall.SYS_SOCKET, uintptr(syscall.AF_INET), uintptr(syscall.SOCK_STREAM), uintptr(syscall.IPPROTO_TCP))
	if e != 0 {
		r.SocketErrno = int64(e)
	} else {
		_ = syscall.Close(int(fd))
		r.SocketErrno = 0
	}
	path, _ := syscall.BytePtrFromString("/bin/true")
	argv := []*byte{path, nil}
	env := []*byte{nil}
	_, _, e = syscall.RawSyscall6(syscall.SYS_EXECVE, uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&argv[0])), uintptr(unsafe.Pointer(&env[0])), 0, 0, 0)
	r.ExecErrno = int64(e)
	_, _, e = syscall.RawSyscall(sysIoUringSetup, 0, 0, 0)
	r.IOUringErrno = int64(e)
	region, err := syscall.Mmap(-1, 0, 1<<30, syscall.PROT_READ, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		r.LargeMmapBlocked = true
	} else {
		_ = syscall.Munmap(region)
	}
	f, err := os.CreateTemp("", "aegis-r1-sandbox-probe-")
	if err == nil {
		_, writeErr := f.Write([]byte("x"))
		r.FileWriteBlocked = writeErr != nil
		name := f.Name()
		_ = f.Close()
		_ = os.Remove(name)
	}
	_ = json.NewEncoder(os.Stdout).Encode(r)
}
