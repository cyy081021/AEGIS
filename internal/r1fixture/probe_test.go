package r1fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// This tool is not one of the four historical fixtures. It runs with no change
// to the sandbox dispatcher, which is the whole point of the declaration work:
// a new probe is a program plus a declaration.
const probeTool = "http-probe"

func buildProbe(t *testing.T, dir string) (string, []byte) {
	t.Helper()
	binary := filepath.Join(dir, "http-probe")
	source := filepath.Join("testdata", "http_probe.go")
	cmd := exec.Command("go", "build", "-trimpath", "-o", binary, source)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build probe: %v: %s", err, out)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatalf("read probe: %v", err)
	}
	return binary, data
}

func probeRegistry(binary string) (Registry, string) {
	data, _ := os.ReadFile(binary)
	digest := sha256.Sum256(data)
	hexDigest := hex.EncodeToString(digest[:])
	return Registry{probeTool: {
		Path:     binary,
		SHA256:   hexDigest,
		Protocol: "http-probe",
		Adapter:  "probe@1",
		Mode:     ModeCapture,
		Roles:    []string{"program", "protocol", "target"},
		Format:   FormatRaw,
		Observe:  ObserveJSON,
	}}, hexDigest
}

func TestDeclaredProbeRunsWithoutDispatcherChanges(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildProbe(t, dir)
	registry, digest := probeRegistry(binary)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	scope := strings.TrimPrefix(server.URL, "http://")
	target, err := json.Marshal(map[string]any{
		"url": server.URL + "/ping", "method": "GET", "timeout_ms": 2000, "allow": []string{scope},
	})
	if err != nil {
		t.Fatalf("marshal target: %v", err)
	}
	result, err := Run(context.Background(), binary, digest, probeTool, []Input{
		{ArtifactID: "program", Version: "1", SHA256: digest, Data: program, Role: "program"},
		{ArtifactID: "target", Version: "1", SHA256: sha256Hex(target), Data: target, Role: "target"},
	}, registry)
	if err != nil {
		t.Fatalf("declared probe was rejected: %v", err)
	}
	if result.ExitCode != 0 || len(result.Observation) == 0 {
		t.Fatalf("probe produced no observation: exit=%d stdout=%s stderr=%s", result.ExitCode, result.Stdout, result.Stderr)
	}
	var observed struct {
		Status     int    `json:"status"`
		BodySHA256 string `json:"body_sha256"`
		BodyBytes  int    `json:"body_bytes"`
	}
	if err := json.Unmarshal(result.Observation, &observed); err != nil {
		t.Fatalf("observation is not JSON: %v", err)
	}
	if observed.Status != http.StatusOK || observed.BodyBytes != len(`{"ok":true}`) {
		t.Fatalf("unexpected observation: %+v", observed)
	}
	if observed.BodySHA256 != sha256Hex([]byte(`{"ok":true}`)) {
		t.Fatalf("body digest mismatch: %s", observed.BodySHA256)
	}
}

// A target outside the declared scope must be refused before any request is
// made, so the far side never observes the attempt.
func TestDeclaredProbeRefusesTargetOutsideScope(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildProbe(t, dir)
	registry, digest := probeRegistry(binary)

	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	target, err := json.Marshal(map[string]any{
		"url": server.URL + "/ping", "method": "GET", "timeout_ms": 2000,
		"allow": []string{"example.com"},
	})
	if err != nil {
		t.Fatalf("marshal target: %v", err)
	}
	result, err := Run(context.Background(), binary, digest, probeTool, []Input{
		{ArtifactID: "program", Version: "1", SHA256: digest, Data: program, Role: "program"},
		{ArtifactID: "target", Version: "1", SHA256: sha256Hex(target), Data: target, Role: "target"},
	}, registry)
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	if result.ExitCode == 0 || len(result.Observation) != 0 {
		t.Fatalf("out-of-scope target was not refused: exit=%d observation=%s", result.ExitCode, result.Observation)
	}
	if calls.Load() != 0 {
		t.Fatalf("the probe reached the target %d time(s) despite being out of scope", calls.Load())
	}
	if !strings.Contains(string(result.Stderr), "outside the declared scope") {
		t.Fatalf("refusal reason was not recorded: %s", result.Stderr)
	}
}

// An empty scope is a missing authorisation, not a wildcard.
func TestDeclaredProbeRefusesEmptyScope(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildProbe(t, dir)
	registry, digest := probeRegistry(binary)
	target, err := json.Marshal(map[string]any{"url": "http://127.0.0.1:1/", "method": "GET"})
	if err != nil {
		t.Fatalf("marshal target: %v", err)
	}
	result, err := Run(context.Background(), binary, digest, probeTool, []Input{
		{ArtifactID: "program", Version: "1", SHA256: digest, Data: program, Role: "program"},
		{ArtifactID: "target", Version: "1", SHA256: sha256Hex(target), Data: target, Role: "target"},
	}, registry)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.ExitCode == 0 {
		t.Fatalf("an undeclared scope must fail closed")
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
