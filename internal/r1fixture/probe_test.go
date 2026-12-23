package r1fixture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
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
	var legacyFields map[string]json.RawMessage
	if err := json.Unmarshal(result.Observation, &legacyFields); err != nil {
		t.Fatalf("observation fields are not JSON: %v", err)
	}
	if _, ok := legacyFields["response_body_contract"]; ok {
		t.Fatal("legacy probe output unexpectedly advertises the opt-in contract")
	}
	if _, ok := legacyFields["response_body_base64"]; ok {
		t.Fatal("legacy probe output unexpectedly includes response bytes")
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

func runProbeInput(t *testing.T, binary string, program []byte, registry Registry, digest string, input map[string]any) Result {
	t.Helper()
	target, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal target: %v", err)
	}
	result, err := Run(context.Background(), binary, digest, probeTool, []Input{
		{ArtifactID: "program", Version: "1", SHA256: digest, Data: program, Role: "program"},
		{ArtifactID: "target", Version: "1", SHA256: sha256Hex(target), Data: target, Role: "target"},
	}, registry)
	if err != nil {
		t.Fatalf("probe rejected: %v", err)
	}
	return result
}

func TestHTTPResponseBodyContract(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildProbe(t, dir)
	registry, digest := probeRegistry(binary)
	large := bytes.Repeat([]byte("x"), 5000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/exact":
			_, _ = w.Write([]byte(`{"value":"worker-visible"}`))
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		case "/large":
			_, _ = w.Write(large)
		case "/error":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("denied"))
		case "/short":
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 12\r\nConnection: close\r\n\r\nshort"))
			_ = conn.Close()
		}
	}))
	defer server.Close()
	allow := []string{strings.TrimPrefix(server.URL, "http://")}
	decode := func(path string) map[string]json.RawMessage {
		t.Helper()
		result := runProbeInput(t, binary, program, registry, digest, map[string]any{
			"url": server.URL + path, "method": "GET", "timeout_ms": 2000, "allow": allow, "response_body_contract": "http-response-body@1",
		})
		if result.ExitCode != 0 || len(result.Observation) == 0 {
			t.Fatalf("probe did not return observation: exit=%d stderr=%s", result.ExitCode, result.Stderr)
		}
		if len(result.Observation) >= 32768 {
			t.Fatalf("observation exceeds model message budget: %d", len(result.Observation))
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(result.Observation, &fields); err != nil {
			t.Fatalf("decode observation: %v", err)
		}
		return fields
	}
	var exact string
	fields := decode("/exact")
	if err := json.Unmarshal(fields["response_body_utf8"], &exact); err != nil || exact != `{"value":"worker-visible"}` {
		t.Fatalf("UTF-8 body missing: %q, %v", exact, err)
	}
	var encoded string
	_ = json.Unmarshal(fields["response_body_base64"], &encoded)
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || string(raw) != exact {
		t.Fatalf("base64 body mismatch: %v", err)
	}
	var digestValue string
	_ = json.Unmarshal(fields["body_sha256"], &digestValue)
	if digestValue != sha256Hex(raw) {
		t.Fatalf("captured body digest mismatch: %s", digestValue)
	}
	var complete, truncated bool
	_ = json.Unmarshal(fields["body_complete"], &complete)
	_ = json.Unmarshal(fields["body_truncated"], &truncated)
	if !complete || truncated {
		t.Fatalf("exact body flags: complete=%t truncated=%t", complete, truncated)
	}
	fields = decode("/empty")
	var empty string
	if err := json.Unmarshal(fields["response_body_utf8"], &empty); err != nil || empty != "" {
		t.Fatalf("empty UTF-8 body not represented: %q %v", empty, err)
	}
	_ = json.Unmarshal(fields["body_complete"], &complete)
	if !complete {
		t.Fatal("empty response was not marked complete")
	}
	fields = decode("/error")
	_ = json.Unmarshal(fields["body_truncated"], &truncated)
	_ = json.Unmarshal(fields["body_complete"], &complete)
	var status int
	_ = json.Unmarshal(fields["status"], &status)
	if truncated || !complete || status != http.StatusForbidden {
		t.Fatalf("error response byte completeness/status wrong: truncated=%t complete=%t status=%d", truncated, complete, status)
	}
	fields = decode("/large")
	_ = json.Unmarshal(fields["response_body_base64"], &encoded)
	raw, err = base64.StdEncoding.DecodeString(encoded)
	_ = json.Unmarshal(fields["body_truncated"], &truncated)
	_ = json.Unmarshal(fields["body_complete"], &complete)
	if err != nil || len(raw) != 1024 || !truncated || complete {
		t.Fatalf("truncated body flags/size: bytes=%d truncated=%t complete=%t err=%v", len(raw), truncated, complete, err)
	}
	fields = decode("/short")
	_ = json.Unmarshal(fields["body_truncated"], &truncated)
	_ = json.Unmarshal(fields["body_complete"], &complete)
	if truncated || complete {
		t.Fatalf("incomplete read misreported: truncated=%t complete=%t", truncated, complete)
	}
	if _, ok := fields["error"]; !ok {
		t.Fatal("incomplete body read did not retain error")
	}
}

func TestHTTPResponseBodyUnknownContractMakesNoRequest(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildProbe(t, dir)
	registry, digest := probeRegistry(binary)
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(http.StatusOK) }))
	defer server.Close()
	result := runProbeInput(t, binary, program, registry, digest, map[string]any{
		"url": server.URL, "allow": []string{strings.TrimPrefix(server.URL, "http://")}, "response_body_contract": "future-contract",
	})
	if result.ExitCode == 0 || calls.Load() != 0 {
		t.Fatalf("unknown contract was not rejected before request: exit=%d calls=%d", result.ExitCode, calls.Load())
	}
}

func TestHTTPProbeBoundedPOSTWithHeadersAndBody(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildProbe(t, dir)
	registry, digest := probeRegistry(binary)

	var seenMethod, seenCT, seenCookie, seenNonce, seenBody string
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		seenMethod = r.Method
		seenCT = r.Header.Get("Content-Type")
		seenCookie = r.Header.Get("Cookie")
		seenNonce = r.Header.Get("X-WP-Nonce")
		var b bytes.Buffer
		_, _ = b.ReadFrom(r.Body)
		seenBody = b.String()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"posted":true}`))
	}))
	defer server.Close()
	allow := []string{strings.TrimPrefix(server.URL, "http://")}

	// POST with default form content-type + headers.
	res := runProbeInput(t, binary, program, registry, digest, map[string]any{
		"url":                    server.URL + "/wp-admin/admin-ajax.php",
		"method":                 "POST",
		"allow":                  allow,
		"headers":                map[string]string{"Cookie": "wordpress_logged_in=abc", "X-WP-Nonce": "n123"},
		"body":                   "action=heartbeat&_nonce=n123",
		"response_body_contract": "http-response-body@1",
	})
	if res.ExitCode != 0 {
		t.Fatalf("POST probe failed: exit=%d stderr=%s", res.ExitCode, res.Stderr)
	}
	if seenMethod != http.MethodPost || seenCT != "application/x-www-form-urlencoded" ||
		seenCookie != "wordpress_logged_in=abc" || seenNonce != "n123" || seenBody != "action=heartbeat&_nonce=n123" {
		t.Fatalf("unexpected POST wire: method=%q ct=%q cookie=%q nonce=%q body=%q", seenMethod, seenCT, seenCookie, seenNonce, seenBody)
	}

	// Custom Content-Type overrides default.
	res = runProbeInput(t, binary, program, registry, digest, map[string]any{
		"url":     server.URL + "/wp-json/wp/v2/posts",
		"method":  "POST",
		"allow":   allow,
		"headers": map[string]string{"Content-Type": "application/json"},
		"body":    `{"title":"draft"}`,
	})
	if res.ExitCode != 0 || seenCT != "application/json" || seenBody != `{"title":"draft"}` {
		t.Fatalf("custom content-type POST failed: exit=%d ct=%q body=%q", res.ExitCode, seenCT, seenBody)
	}

	// PUT with JSON body is allowed for REST experimentation.
	res = runProbeInput(t, binary, program, registry, digest, map[string]any{
		"url":     server.URL + "/wp-json/wp/v2/posts/5",
		"method":  "PUT",
		"allow":   allow,
		"headers": map[string]string{"Content-Type": "application/json"},
		"body":    `{"status":"publish"}`,
	})
	if res.ExitCode != 0 || seenMethod != http.MethodPut || seenCT != "application/json" || seenBody != `{"status":"publish"}` {
		t.Fatalf("PUT probe failed: exit=%d method=%q ct=%q body=%q", res.ExitCode, seenMethod, seenCT, seenBody)
	}

	// Reject invalid inputs before any network request.
	before := calls.Load()
	for _, bad := range []map[string]any{
		{"url": server.URL, "method": "GET", "allow": allow, "body": "x=1"},
		{"url": server.URL, "method": "TRACE", "allow": allow},
		{"url": server.URL, "method": "POST", "allow": allow, "body": strings.Repeat("a", 4097)},
		{"url": server.URL, "method": "GET", "allow": allow, "headers": map[string]string{"Host": "evil.example"}},
		{"url": server.URL, "method": "GET", "allow": allow, "headers": map[string]string{"Bad(Header)": "v"}},
		{"url": server.URL, "method": "GET", "allow": allow, "headers": map[string]string{"X-Test": "bad\r\nheader"}},
	} {
		out := runProbeInput(t, binary, program, registry, digest, bad)
		if out.ExitCode == 0 {
			t.Fatalf("invalid probe input accepted: %+v", bad)
		}
	}
	if calls.Load() != before {
		t.Fatalf("rejected inputs reached server %d time(s)", calls.Load()-before)
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
