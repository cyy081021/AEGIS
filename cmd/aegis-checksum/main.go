//go:build linux

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	expected := flag.String("expected", "", "expected SHA-256; empty prints computed digest")
	paceMS := flag.Int("pace-ms", 0, "delay after each 64 KiB read (0..25)")
	flag.Parse()
	if flag.NArg() != 0 || *paceMS < 0 || *paceMS > 25 || (*expected != "" && (len(*expected) != 64 || strings.Trim(*expected, "0123456789abcdefABCDEF") != "")) {
		fmt.Fprintln(os.Stderr, "invalid fixed checksum arguments")
		os.Exit(2)
	}
	// Go reserves virtual address ranges before main. Cap further growth separately
	// from those existing mappings; a limit below VmSize breaks ordinary timer allocations.
	debug.SetMemoryLimit(32 << 20)
	stat, err := os.ReadFile("/proc/self/statm")
	if err != nil || len(strings.Fields(string(stat))) == 0 {
		fmt.Fprintln(os.Stderr, "cannot measure initial address space")
		os.Exit(125)
	}
	pages, err := strconv.ParseUint(strings.Fields(string(stat))[0], 10, 64)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid initial address space")
		os.Exit(125)
	}
	addressLimit := pages*uint64(os.Getpagesize()) + (64 << 20)
	limits := []struct {
		resource int
		cur, max uint64
	}{{syscall.RLIMIT_CPU, 2, 2}, {syscall.RLIMIT_AS, addressLimit, addressLimit}, {syscall.RLIMIT_NOFILE, 8, 8}, {syscall.RLIMIT_FSIZE, 0, 0}, {syscall.RLIMIT_CORE, 0, 0}}
	for _, l := range limits {
		var inherited syscall.Rlimit
		if err := syscall.Getrlimit(l.resource, &inherited); err != nil {
			fmt.Fprintln(os.Stderr, "cannot inspect resource limit")
			os.Exit(125)
		}
		l.cur = min(l.cur, inherited.Cur)
		l.max = min(l.max, inherited.Max)
		if err := syscall.Setrlimit(l.resource, &syscall.Rlimit{Cur: l.cur, Max: l.max}); err != nil {
			fmt.Fprintln(os.Stderr, "resource limit unavailable:", err)
			os.Exit(125)
		}
	}
	h := sha256.New()
	buf := make([]byte, 64*1024)
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
			if *paceMS > 0 {
				time.Sleep(time.Duration(*paceMS) * time.Millisecond)
			}
		}
		if err != nil {
			if err != io.EOF {
				fmt.Fprintln(os.Stderr, "input read error:", err)
				os.Exit(2)
			}
			break
		}
	}
	got := hex.EncodeToString(h.Sum(nil))
	fmt.Println(got)
	if *expected != "" && !strings.EqualFold(got, *expected) {
		fmt.Fprintln(os.Stderr, "checksum mismatch")
		os.Exit(1)
	}
}
