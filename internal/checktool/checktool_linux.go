//go:build linux

package checktool

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var digestPattern = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

func New(path, digest string) (*Runner, error) {
	if !filepath.IsAbs(path) || !digestPattern.MatchString(digest) {
		return nil, errors.New("checktool: absolute path and SHA-256 digest required")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || info.Mode().Perm()&0022 != 0 {
		f.Close()
		return nil, errors.New("checktool: executable regular file required; group/world writable files are rejected")
	}
	bi, err := buildinfo.Read(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("checktool: executable has no Go build identity: %w", err)
	}
	if bi.Path != "github.com/cyy081021/AEGIS/cmd/aegis-checksum" {
		f.Close()
		return nil, errors.New("checktool: executable is not the fixed checksum helper")
	}
	sum, err := hashFile(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	if !strings.EqualFold(sum, digest) {
		f.Close()
		return nil, errors.New("checktool: configured digest mismatch")
	}
	return &Runner{path: path, digest: strings.ToLower(digest), tool: f}, nil
}

func hashFile(f *os.File) (string, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (r *Runner) Healthy() error {
	if r == nil {
		return errors.New("checktool: nil runner")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.healthyLocked()
}

func (r *Runner) healthyLocked() error {
	if r.tool == nil {
		return errors.New("checktool: runner is closed")
	}
	info, err := os.Stat(r.path)
	if err != nil {
		return err
	}
	pinned, err := r.tool.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, pinned) {
		return errors.New("checktool: configured executable was replaced")
	}
	if pinned.Mode().Perm()&0111 == 0 || pinned.Mode().Perm()&0022 != 0 {
		return errors.New("checktool: executable permissions changed")
	}
	sum, err := hashFile(r.tool)
	if err != nil {
		return err
	}
	if !strings.EqualFold(sum, r.digest) {
		return errors.New("checktool: pinned executable digest changed")
	}
	return nil
}

// Close releases the pinned executable descriptor.
func (r *Runner) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tool == nil {
		return nil
	}
	err := r.tool.Close()
	r.tool = nil
	return err
}

func (r *Runner) run(ctx context.Context, input *os.File, expected string, paceMS int) Result {
	out := Result{ExitCode: -1}
	if ctx == nil {
		out.Err = errors.New("checktool: nil context")
		return out
	}
	if input == nil {
		out.Err = errors.New("checktool: missing input file")
		return out
	}
	if paceMS < 0 || paceMS > 25 {
		out.Err = errors.New("checktool: pace_ms outside 0..25")
		return out
	}
	if expected != "" && !digestPattern.MatchString(expected) {
		out.Err = errors.New("checktool: expected must be a SHA-256 digest or empty")
		return out
	}
	if r == nil {
		out.Err = errors.New("checktool: nil runner")
		return out
	}
	r.mu.Lock()
	if err := r.healthyLocked(); err != nil {
		r.mu.Unlock()
		out.Err = err
		return out
	}
	if err := ctx.Err(); err != nil {
		r.mu.Unlock()
		out.Err = err
		return out
	}
	cmd := exec.Command("/proc/self/fd/3", "--expected", strings.ToLower(expected), "--pace-ms", strconv.Itoa(paceMS))
	cmd.ExtraFiles = []*os.File{r.tool}
	cmd.Env = []string{"LANG=C", "GOMAXPROCS=1"}
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	var stdoutBuf, stderrBuf boundedBuffer
	cmd.Stdout, cmd.Stderr = &stdoutBuf, &stderrBuf
	cmd.Stdin = input
	// Linux delivers Pdeathsig when the creating thread exits. Keep that thread
	// alive until Wait has reaped this helper, including during normal Go scheduling.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	startupStart := time.Now()
	if err := cmd.Start(); err != nil {
		r.mu.Unlock()
		out.Err = err
		return out
	}
	out.StartupMicros = time.Since(startupStart).Microseconds()
	r.mu.Unlock()
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()
	var waitErr error
	select {
	case waitErr = <-waitDone:
	case <-ctx.Done():
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		waitErr = <-waitDone
		out.Err = ctx.Err()
	}
	out.Stdout, out.Stderr = stdoutBuf.String(), stderrBuf.String()
	if ps := cmd.ProcessState; ps != nil {
		if status, ok := ps.Sys().(syscall.WaitStatus); ok && status.Exited() {
			out.ExitCode = status.ExitStatus()
		}
		if u, ok := ps.SysUsage().(*syscall.Rusage); ok {
			out.CPUMicros = int64(u.Utime.Sec+u.Stime.Sec)*1e6 + int64(u.Utime.Usec+u.Stime.Usec)
			out.MaxRSSKiB = u.Maxrss
		}
	}
	if out.Err == nil && waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			out.Err = nil
		} else {
			out.Err = fmt.Errorf("checktool: wait: %w", waitErr)
		}
	}
	return out
}

type boundedBuffer struct{ b []byte }

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if len(b.b) < outputLimit {
		take := n
		if take > outputLimit-len(b.b) {
			take = outputLimit - len(b.b)
		}
		b.b = append(b.b, p[:take]...)
	}
	return n, nil
}
func (b *boundedBuffer) String() string { return string(b.b) }
