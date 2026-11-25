//go:build linux

package checktool

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildTool(t *testing.T) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "checksum")
	cmd := exec.Command("go", "build", "-trimpath", "-o", dst, "../../cmd/aegis-checksum")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build helper: %v: %s", err, out)
	}
	return dst
}

func inputFile(t *testing.T, content []byte) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestRunKnownHashMismatchAndHealthy(t *testing.T) {
	path := buildTool(t)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	r, err := New(path, hex.EncodeToString(sum[:]))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Healthy(); err != nil {
		t.Fatal(err)
	}
	input := "a deterministic fixture"
	want := sha256.Sum256([]byte(input))
	good := r.Run(context.Background(), inputFile(t, []byte(input)), hex.EncodeToString(want[:]), 0)
	if good.Err != nil || good.ExitCode != 0 || strings.TrimSpace(good.Stdout) != hex.EncodeToString(want[:]) || good.StartupMicros <= 0 {
		t.Fatalf("good result: %+v", good)
	}
	bad := r.Run(context.Background(), inputFile(t, []byte(input)), strings.Repeat("0", 64), 0)
	if bad.ExitCode != 1 || !strings.Contains(bad.Stderr, "checksum mismatch") {
		t.Fatalf("mismatch result: %+v", bad)
	}
	if got := r.Run(context.Background(), inputFile(t, nil), "", 26); got.Err == nil {
		t.Fatal("accepted pace above limit")
	}
}

func TestCancellationKillsAndReaps(t *testing.T) {
	path := buildTool(t)
	b, _ := os.ReadFile(path)
	sum := sha256.Sum256(b)
	r, err := New(path, hex.EncodeToString(sum[:]))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	input := inputFile(t, bytes.Repeat([]byte("x"), 1024*1024))
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	got := r.Run(ctx, input, "", 25)
	if got.Err == nil || got.ExitCode != -1 {
		t.Fatalf("expected cancellation: %+v", got)
	}
}

func TestNewRejectsWrongDigest(t *testing.T) {
	if _, err := New(filepath.Join(t.TempDir(), "absent"), strings.Repeat("a", 64)); err == nil {
		t.Fatal("accepted absent executable")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if _, err = New(self, hex.EncodeToString(sum[:])); err == nil {
		t.Fatal("accepted a non-checksum Go executable")
	}
}

func TestMissingInputRejectedBeforeLaunch(t *testing.T) {
	result := (*Runner)(nil).Run(context.Background(), nil, "", 0)
	if result.Err == nil || result.StartupMicros != 0 || result.ExitCode != -1 {
		t.Fatalf("missing file accepted: %+v", result)
	}
}
