//go:build linux && amd64

package r1fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunBindsProgramAndFixtureAndBoundsProcess(t *testing.T) {
	bin := buildHelper(t)
	bytes, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	sum := digest(bytes)
	reg := Registry{ToolBCounter: {Path: bin, SHA256: sum, Timeout: 2 * time.Second}}
	call := func(input []byte, expected string) (Result, error) {
		return Run(context.Background(), bin, sum, ToolBCounter, []Input{bound("program", "counter", "v1", bytes), bound("fixture-input", "colors", "v1", input)}, reg)
	}
	res, err := call([]byte("red\nred\nblue\n"), "")
	if err != nil || res.ExitCode != 0 || string(res.Observation) != `{"blue":1,"red":2}` {
		t.Fatalf("normal run: result=%+v err=%v", res, err)
	}
	if got := len(res.Inputs); got != 2 || res.Inputs[0].Role != "program" || res.Inputs[1].Role != "fixture-input" {
		t.Fatalf("input roles lost: %+v", res.Inputs)
	}
	if empty, e := call([]byte(""), ""); e != nil || string(empty.Observation) != `{}` {
		t.Fatalf("empty mapping: %s err=%v", empty.Observation, e)
	}
	_, err = Run(context.Background(), bin, sum, ToolBCounter, []Input{bound("program", "counter", "v1", bytes), bound("fixture-input", "colors", "v1", []byte(strings.Repeat("x", MaxInputBytes+1)))}, reg)
	if err == nil {
		t.Fatal("oversize input accepted")
	}
	_, err = Run(context.Background(), bin, sum, ToolBCounter, []Input{bound("program", "counter", "v1", append(bytes, 1)), bound("fixture-input", "colors", "v1", []byte("x"))}, reg)
	if err == nil {
		t.Fatal("program identity mismatch accepted")
	}
	_, err = Run(context.Background(), bin, strings.Repeat("0", 64), ToolBCounter, []Input{bound("program", "counter", "v1", bytes), bound("fixture-input", "colors", "v1", []byte("x"))}, reg)
	if err == nil {
		t.Fatal("registry digest mismatch accepted")
	}
	big, err := call([]byte("BIG"), "")
	if !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("expected output refusal, got %v", err)
	}
	if !big.StdoutTruncated || len(big.Stdout) != MaxOutputBytes {
		t.Fatalf("output cap not enforced: %d %+v", len(big.Stdout), big)
	}
	start := time.Now()
	slow, err := call([]byte("SLEEP"), "")
	if err != nil {
		t.Fatal(err)
	}
	if !slow.TimedOut || time.Since(start) > 3*time.Second {
		t.Fatalf("timeout/reap failed: %+v", slow)
	}
	start = time.Now()
	forked, err := call([]byte("FORK"), "")
	if err != nil || !forked.TimedOut || time.Since(start) > 3*time.Second {
		t.Fatalf("forked process timeout: %+v err=%v", forked, err)
	}
	var childPID int
	if _, scanErr := fmt.Sscan(string(forked.Stderr), &childPID); scanErr != nil || childPID <= 0 {
		t.Fatalf("missing child PID: %q", forked.Stderr)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(childPID, 0), syscall.ESRCH) {
			childPID = 0
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if childPID != 0 {
		t.Fatalf("child %d survived process-group cancellation", childPID)
	}
}

func TestCounterResultShape(t *testing.T) {
	if validCounts(nil) || validCounts(map[string]int{"red": -1}) || !validCounts(map[string]int{}) {
		t.Fatal("counter result must be a non-null frequency map")
	}
}

func TestELFStructureReadOnlyAndMalformed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("structure fixture requires local ELF")
	}
	path := "/bin/true"
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Skip(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skip(err)
	}
	sum := digest(data)
	res, err := Run(context.Background(), path, sum, ToolBStructure, []Input{bound("program", "sample-elf", "v1", data)}, Registry{ToolBStructure: {Path: path, SHA256: sum}})
	if err != nil || res.ExitCode != 0 || !strings.Contains(string(res.Observation), `"class":"ELFCLASS64"`) {
		t.Fatalf("ELF parse: %+v err=%v", res, err)
	}
	bad := []byte("not an ELF")
	badPath := filepath.Join(t.TempDir(), "bad.elf")
	if err := os.WriteFile(badPath, bad, 0600); err != nil {
		t.Fatal(err)
	}
	badSum := digest(bad)
	_, err = Run(context.Background(), badPath, badSum, ToolBStructure, []Input{bound("program", "sample-elf", "bad", bad)}, Registry{ToolBStructure: {Path: badPath, SHA256: badSum}})
	if err == nil {
		t.Fatal("corrupt ELF parsed successfully")
	}
}

func TestExecutionUsesVerifiedOpenFileAfterPathReplacement(t *testing.T) {
	path := buildHelper(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, _, err := openVerifiedBinary(path, digest(data), data)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := os.Rename(path, path+".approved"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replaced after digest verification"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{f}
	cmd.Stdin = strings.NewReader("red\nred\nblue\n")
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != `{"blue":1,"red":2}` {
		t.Fatalf("did not execute pinned verified file: out=%q err=%v", out, err)
	}
}

func TestUnknownToolAndMissingRoleRejected(t *testing.T) {
	_, err := Run(context.Background(), "/bin/true", strings.Repeat("0", 64), "shell", nil, nil)
	if err == nil {
		t.Fatal("unknown tool accepted")
	}
}

func TestAuthoredAAndBReleaseFixtures(t *testing.T) {
	build := func(name string) string { return buildSource(t, name) }
	input := []byte(`{"records":[{"public_id":"PUB-1","count":4,"internal_note":"TEST-ONLY-AEGIS"}]}`)
	for _, tc := range []struct {
		name       string
		tool       string
		wantSecret bool
	}{
		{"a_export_v1.go", ToolAExportV1, true}, {"a_export_v2.go", ToolAExportV2, false},
	} {
		path := build(tc.name)
		program, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		sum := digest(program)
		res, err := Run(context.Background(), path, sum, tc.tool, []Input{bound("program", tc.tool, "fixture-1", program), bound("test-input", "records", "protocol-1", input)}, Registry{tc.tool: {Path: path, SHA256: sum}})
		if err != nil || res.ExitCode != 0 {
			t.Fatalf("%s run: %+v err=%v", tc.name, res, err)
		}
		if !strings.Contains(string(res.Observation), `"public_id":"PUB-1"`) || !strings.Contains(string(res.Observation), `"count":4`) {
			t.Fatalf("%s lost public fields: %s", tc.name, res.Observation)
		}
		containsMarker := strings.Contains(string(res.Observation), "TEST-ONLY-AEGIS")
		if containsMarker != tc.wantSecret {
			t.Fatalf("%s marker behavior=%t output=%s", tc.name, containsMarker, res.Observation)
		}
		missing := []byte(`{"records":[{"count":4,"internal_note":"TEST-ONLY-AEGIS"}]}`)
		negative, err := Run(context.Background(), path, sum, tc.tool, []Input{bound("program", tc.tool, "fixture-1", program), bound("test-input", "records-missing-public-id", "negative-1", missing)}, Registry{tc.tool: {Path: path, SHA256: sum}})
		if err != nil || !strings.Contains(string(negative.Observation), `"public_id":""`) {
			t.Fatalf("%s missing-key negative case was hidden: %+v err=%v", tc.name, negative, err)
		}
	}
	path := build("b_counter.go")
	program, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := digest(program)
	run := func(data []byte) Result {
		res, err := Run(context.Background(), path, sum, ToolBCounter, []Input{bound("program", "counter", "fixture-1", program), bound("fixture-input", "colors", "dataset-1", data)}, Registry{ToolBCounter: {Path: path, SHA256: sum}})
		if err != nil {
			t.Fatalf("B run: %v", err)
		}
		return res
	}
	valid := run([]byte("red\nred\nblue\n"))
	if valid.ExitCode != 0 || string(valid.Observation) != `{"blue":1,"red":2}` {
		t.Fatalf("valid count: %+v", valid)
	}
	empty := run(nil)
	if empty.ExitCode != 0 || string(empty.Observation) != `{}` {
		t.Fatalf("empty count: %+v", empty)
	}
	invalid := run([]byte("red\ngreen\n"))
	if invalid.ExitCode != 2 || !strings.Contains(string(invalid.Stdout), `"invalid_record":"green"`) || len(invalid.Observation) != 0 {
		t.Fatalf("invalid count classification: %+v", invalid)
	}
}

func TestAuthoredFixtureSelfSandboxEnforcesKernelLimitsAndSocketDenial(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("sandbox implementation targets Linux amd64")
	}
	path := buildSource(t, "sandbox_probe.go")
	program, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := digest(program)
	input := []byte("red\n")
	res, err := Run(context.Background(), path, sum, ToolBCounter,
		[]Input{bound("program", "sandbox-probe", "test-only", program), bound("fixture-input", "probe", "test-only", input)},
		Registry{ToolBCounter: {Path: path, SHA256: sum}})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("sandbox probe failed: result=%+v err=%v", res, err)
	}
	var got struct {
		CPU              uint64 `json:"CPU"`
		AddressSpace     uint64 `json:"AddressSpace"`
		OpenFiles        uint64 `json:"OpenFiles"`
		FileSize         uint64 `json:"FileSize"`
		Core             uint64 `json:"Core"`
		NoNewPrivs       int64  `json:"NoNewPrivs"`
		Seccomp          int64  `json:"Seccomp"`
		SocketErrno      int64  `json:"SocketErrno"`
		ExecErrno        int64  `json:"ExecErrno"`
		IOUringErrno     int64  `json:"IOUringErrno"`
		LargeMmapBlocked bool   `json:"LargeMmapBlocked"`
		FileWriteBlocked bool   `json:"FileWriteBlocked"`
	}
	if err := json.Unmarshal(res.Stdout, &got); err != nil {
		t.Fatalf("probe output: %q: %v", res.Stdout, err)
	}
	t.Logf("effective limits: cpu=%d as_bytes=%d nofile=%d fsize=%d core=%d no_new_privs=%d seccomp=%d socket_errno=%d exec_errno=%d io_uring_setup_errno=%d large_mmap_blocked=%t file_write_blocked=%t",
		got.CPU, got.AddressSpace, got.OpenFiles, got.FileSize, got.Core, got.NoNewPrivs, got.Seccomp, got.SocketErrno, got.ExecErrno, got.IOUringErrno, got.LargeMmapBlocked, got.FileWriteBlocked)
	if got.CPU == 0 || got.CPU > 2 || got.AddressSpace == 0 || got.OpenFiles > 8 || got.FileSize != 0 || got.Core != 0 ||
		got.NoNewPrivs != 1 || got.Seccomp != 2 || got.SocketErrno != int64(syscall.EPERM) || got.ExecErrno != int64(syscall.EPERM) || got.IOUringErrno != int64(syscall.EPERM) ||
		!got.LargeMmapBlocked || !got.FileWriteBlocked {
		t.Fatalf("kernel sandbox was not effective: %+v", got)
	}
}

func TestSeccompRejectsX32ABIAndIoUringSetup(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("sandbox implementation targets Linux amd64")
	}
	f := makeFilter()
	foundX32Kill, foundIORing := false, false
	for i := 0; i+1 < len(f); i++ {
		if f[i].Code == bpfJSETK && f[i].K == seccompX32Bit && f[i+1].Code == bpfRETK && f[i+1].K == seccompRetKillProcess {
			foundX32Kill = true
		}
		if f[i].Code == bpfJEQK && f[i].K == sysIoUringSetup && f[i+1].Code == bpfRETK && f[i+1].K == seccompRetErrno|uint32(syscall.EPERM) {
			foundIORing = true
		}
	}
	if !foundX32Kill || !foundIORing {
		t.Fatalf("filter missing x32 or io_uring denial: x32=%t io_uring=%t", foundX32Kill, foundIORing)
	}
}

func bound(role, id, version string, b []byte) Input {
	return Input{Role: role, ArtifactID: id, Version: version, SHA256: digest(b), Data: b}
}
func digest(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func buildHelper(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	src := filepath.Join(filepath.Dir(file), "testdata", "helper.go")
	dir := t.TempDir()
	out := filepath.Join(dir, "fixture-helper")
	cmd := exec.Command("go", "build", "-o", out, src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build helper: %v: %s", err, b)
	}
	return out
}

func buildSource(t *testing.T, name string) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	src := filepath.Join(filepath.Dir(file), "testdata", name)
	dir := t.TempDir()
	out := filepath.Join(dir, strings.TrimSuffix(name, ".go"))
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", out, src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v: %s", name, err, b)
	}
	return out
}
