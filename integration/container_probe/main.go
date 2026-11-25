//go:build linux

// This fixture runs only inside the scratch-image experiment.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
)

func main() {
	status, err := os.ReadFile("/proc/self/status")
	must(err == nil, "proc status")
	fields := map[string]string{}
	for _, line := range strings.Split(string(status), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok {
			fields[k] = strings.TrimSpace(v)
		}
	}
	must(os.Getuid() == 65532 && os.Getgid() == 65532, "unprivileged uid/gid")
	must(fields["NoNewPrivs"] == "1" && strings.Trim(fields["CapEff"], "0") == "", "no new privileges and zero effective capabilities")
	ifaces, err := net.Interfaces()
	must(err == nil && len(ifaces) == 1 && ifaces[0].Name == "lo", "loopback only")
	_, err = os.OpenFile("/aegis-probe", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	must(errors.Is(err, syscall.EROFS), "read-only root")
	for path, want := range map[string]string{"memory.max": "100663296", "pids.max": "32", "cpu.max": "25000 100000"} {
		value, err := os.ReadFile("/sys/fs/cgroup/" + path)
		must(err == nil && strings.TrimSpace(string(value)) == want, path)
	}
	fmt.Println("verified uid, capabilities, no-new-privileges, loopback, read-only root and cgroup limits")
}
func must(ok bool, name string) {
	if !ok {
		fmt.Fprintln(os.Stderr, "isolation check failed:", name)
		os.Exit(1)
	}
}
