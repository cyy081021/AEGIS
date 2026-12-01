//go:build linux && amd64

package r1fixture

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const (
	prSetNoNewPrivs       = 38
	seccompSetModeFilter  = 1
	seccompFilterTSync    = 1
	seccompRetKillProcess = 0x80000000
	seccompRetErrno       = 0x00050000
	seccompRetAllow       = 0x7fff0000
	seccompDataArchOffset = 4
	seccompDataNRoffset   = 0
	auditArchX8664        = 0xc000003e
	sysSeccomp            = 317 // Linux amd64 __NR_seccomp
	sysExecveat           = 322 // Linux amd64 __NR_execveat
	sysIoUringSetup       = 425 // Linux amd64 __NR_io_uring_setup
	sysClone3             = 435 // Linux amd64 __NR_clone3
	bpfLDWABS             = 0x0020
	bpfJEQK               = 0x0015
	bpfJSETK              = 0x0045
	bpfRETK               = 0x0006
	seccompX32Bit         = 0x40000000
)

// HardenSelf is called at the first line of each authored release fixture's main.
// It fails closed unless resource caps, no-new-privileges, and a synchronized
// seccomp filter blocking networking, process creation, and exec are installed.
func HardenSelf() error { return hardenSelf(false) }

// HardenSelfNetwork is the outbound-only profile. It keeps every restriction of
// HardenSelf except the client side of TCP: a tool that must reach a declared
// target can still not execute, fork, listen or open local sockets.
func HardenSelfNetwork() error { return hardenSelf(true) }

func hardenSelf(allowNetwork bool) error {
	runtime.GOMAXPROCS(1)
	if err := applyRlimits(); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, _, errno := syscall.RawSyscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); errno != 0 {
		return fmt.Errorf("set no_new_privs: %w", errno)
	}
	filters := makeFilter(allowNetwork)
	prog := syscall.SockFprog{Len: uint16(len(filters)), Filter: &filters[0]}
	r, _, errno := syscall.RawSyscall6(sysSeccomp, seccompSetModeFilter, seccompFilterTSync, uintptr(unsafe.Pointer(&prog)), 0, 0, 0)
	runtime.KeepAlive(filters)
	runtime.KeepAlive(&prog)
	if errno != 0 || r != 0 {
		return fmt.Errorf("install synchronized seccomp filter: result=%d errno=%v", r, errno)
	}
	return nil
}

func applyRlimits() error {
	stat, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return fmt.Errorf("read initial address space: %w", err)
	}
	fields := strings.Fields(string(stat))
	if len(fields) == 0 {
		return fmt.Errorf("invalid initial address space")
	}
	pages, err := strconv.ParseUint(fields[0], 10, 64)
	if err != nil {
		return fmt.Errorf("parse initial address space: %w", err)
	}
	address := pages*uint64(os.Getpagesize()) + (64 << 20)
	limits := []struct {
		resource int
		target   uint64
	}{
		{syscall.RLIMIT_CPU, 2},
		{syscall.RLIMIT_AS, address},
		{syscall.RLIMIT_NOFILE, 8},
		{syscall.RLIMIT_FSIZE, 0},
		{syscall.RLIMIT_CORE, 0},
	}
	for _, l := range limits {
		var inherited syscall.Rlimit
		if err := syscall.Getrlimit(l.resource, &inherited); err != nil {
			return fmt.Errorf("inspect rlimit %d: %w", l.resource, err)
		}
		cur, max := min(l.target, inherited.Cur), min(l.target, inherited.Max)
		if cur > max {
			cur = max
		}
		if err := syscall.Setrlimit(l.resource, &syscall.Rlimit{Cur: cur, Max: max}); err != nil {
			return fmt.Errorf("set rlimit %d: %w", l.resource, err)
		}
	}
	return nil
}

func makeFilter(allowNetwork bool) []syscall.SockFilter {
	f := []syscall.SockFilter{
		{Code: bpfLDWABS, K: seccompDataArchOffset},
		{Code: bpfJEQK, Jt: 1, K: auditArchX8664},
		{Code: bpfRETK, K: seccompRetKillProcess},
		{Code: bpfLDWABS, K: seccompDataNRoffset},
		{Code: bpfJSETK, Jf: 1, K: seccompX32Bit},
		{Code: bpfRETK, K: seccompRetKillProcess},
	}
	blocked := []uintptr{
		syscall.SYS_EXECVE, sysExecveat, syscall.SYS_FORK, syscall.SYS_VFORK,
		syscall.SYS_CLONE, sysClone3, sysIoUringSetup,
		// A local socket and a listening socket stay forbidden in every profile.
		syscall.SYS_SOCKETPAIR, syscall.SYS_BIND, syscall.SYS_LISTEN,
		syscall.SYS_ACCEPT, syscall.SYS_ACCEPT4,
	}
	if !allowNetwork {
		blocked = append(blocked,
			syscall.SYS_SOCKET, syscall.SYS_CONNECT,
			syscall.SYS_SENDTO, syscall.SYS_RECVFROM, syscall.SYS_SENDMSG,
			syscall.SYS_RECVMSG, syscall.SYS_SHUTDOWN)
	}
	for _, nr := range blocked {
		f = append(f, syscall.SockFilter{Code: bpfJEQK, Jf: 1, K: uint32(nr)})
		f = append(f, syscall.SockFilter{Code: bpfRETK, K: seccompRetErrno | uint32(syscall.EPERM)})
	}
	f = append(f, syscall.SockFilter{Code: bpfRETK, K: seccompRetAllow})
	return f
}
