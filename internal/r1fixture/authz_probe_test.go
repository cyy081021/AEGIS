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

const matrixTool = "authz-matrix"

func buildMatrix(t *testing.T, dir string) (string, []byte) {
	t.Helper()
	binary := filepath.Join(dir, "authz-matrix")
	cmd := exec.Command("go", "build", "-trimpath", "-o", binary, filepath.Join("testdata", "authz_matrix.go"))
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build authz matrix: %v: %s", err, out)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatalf("read authz matrix: %v", err)
	}
	return binary, data
}

func matrixRegistry(binary string) (Registry, string) {
	data, _ := os.ReadFile(binary)
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	return Registry{matrixTool: {
		Path:     binary,
		SHA256:   digest,
		Protocol: "authz-matrix",
		Adapter:  "probe@1",
		Mode:     ModeCapture,
		Roles:    []string{"program", "protocol", "target"},
		Format:   FormatRaw,
		Observe:  ObserveJSON,
	}}, digest
}

func runMatrix(t *testing.T, binary string, program []byte, registry Registry, digest string, inputs map[string]any) Result {
	t.Helper()
	target, err := json.Marshal(inputs)
	if err != nil {
		t.Fatalf("marshal target: %v", err)
	}
	result, err := Run(context.Background(), binary, digest, matrixTool, []Input{
		{ArtifactID: "program", Version: "1", SHA256: digest, Data: program, Role: "program"},
		{ArtifactID: "target", Version: "1", SHA256: sha256Hex(target), Data: target, Role: "target"},
	}, registry)
	if err != nil {
		t.Fatalf("matrix was rejected: %v", err)
	}
	return result
}

// Two identities, one request shape: the probe reports the difference as facts.
func TestAuthzMatrixReportsDifferences(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Identity") == "alice" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"secret":"value"}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`denied`))
	}))
	defer server.Close()

	result := runMatrix(t, binary, program, registry, digest, map[string]any{
		"url":   server.URL + "/resource/1",
		"allow": []string{strings.TrimPrefix(server.URL, "http://")},
		"identities": []map[string]any{
			{"name": "alice", "headers": map[string]string{"X-Identity": "alice"}},
			{"name": "bob", "headers": map[string]string{"X-Identity": "bob"}},
		},
	})
	if result.ExitCode != 0 || len(result.Observation) == 0 {
		t.Fatalf("no observation: exit=%d stderr=%s", result.ExitCode, result.Stderr)
	}
	var observed struct {
		SameStatus bool `json:"same_status"`
		SameBody   bool `json:"same_body"`
		Identities map[string]struct {
			Status     int    `json:"status"`
			BodySHA256 string `json:"body_sha256"`
		} `json:"identities"`
	}
	if err := json.Unmarshal(result.Observation, &observed); err != nil {
		t.Fatalf("observation is not JSON: %v", err)
	}
	var legacyFields map[string]json.RawMessage
	if err := json.Unmarshal(result.Observation, &legacyFields); err != nil {
		t.Fatalf("observation fields are not JSON: %v", err)
	}
	if _, ok := legacyFields["response_body_contract"]; ok {
		t.Fatal("legacy matrix output unexpectedly advertises the opt-in contract")
	}
	if _, ok := legacyFields["same_body_complete"]; ok {
		t.Fatal("legacy matrix output unexpectedly includes the opt-in comparison field")
	}
	if observed.SameStatus || observed.SameBody {
		t.Fatalf("the difference was not reported: %+v", observed)
	}
	if observed.Identities["alice"].Status != http.StatusOK || observed.Identities["bob"].Status != http.StatusForbidden {
		t.Fatalf("per-identity status is wrong: %+v", observed.Identities)
	}
	if observed.Identities["alice"].BodySHA256 == observed.Identities["bob"].BodySHA256 {
		t.Fatalf("distinct bodies produced the same digest")
	}
}

// Identical responses are reported as identical: the probe does not decide what
// that means.
func TestAuthzMatrixReportsIdenticalResponses(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"tenant":"public"}`))
	}))
	defer server.Close()

	result := runMatrix(t, binary, program, registry, digest, map[string]any{
		"url":   server.URL + "/resource/1",
		"allow": []string{strings.TrimPrefix(server.URL, "http://")},
		"identities": []map[string]any{
			{"name": "alice", "headers": map[string]string{"X-Identity": "alice"}},
			{"name": "bob", "headers": map[string]string{"X-Identity": "bob"}},
		},
	})
	if result.ExitCode != 0 {
		t.Fatalf("matrix failed: exit=%d stderr=%s", result.ExitCode, result.Stderr)
	}
	var observed struct {
		SameStatus bool `json:"same_status"`
		SameBody   bool `json:"same_body"`
	}
	if err := json.Unmarshal(result.Observation, &observed); err != nil {
		t.Fatalf("observation is not JSON: %v", err)
	}
	if !observed.SameStatus || !observed.SameBody {
		t.Fatalf("identical responses were not reported as identical: %+v", observed)
	}
}

func TestAuthzMatrixRefusesOutOfScopeTarget(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)

	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	result := runMatrix(t, binary, program, registry, digest, map[string]any{
		"url":   server.URL + "/resource/1",
		"allow": []string{"example.com"},
		"identities": []map[string]any{
			{"name": "alice", "headers": map[string]string{"X-Identity": "alice"}},
			{"name": "bob", "headers": map[string]string{"X-Identity": "bob"}},
		},
	})
	if result.ExitCode == 0 || len(result.Observation) != 0 {
		t.Fatalf("out-of-scope target was not refused: exit=%d", result.ExitCode)
	}
	if calls.Load() != 0 {
		t.Fatalf("the matrix reached the target %d time(s) despite being out of scope", calls.Load())
	}
	if !strings.Contains(string(result.Stderr), "outside the declared scope") {
		t.Fatalf("refusal reason was not recorded: %s", result.Stderr)
	}
}

// A matrix with one identity would silently compare something with nothing.
func TestAuthzMatrixRequiresTwoIdentities(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)

	result := runMatrix(t, binary, program, registry, digest, map[string]any{
		"url":   "http://127.0.0.1:1/",
		"allow": []string{"127.0.0.1:1"},
		"identities": []map[string]any{
			{"name": "alice", "headers": map[string]string{}},
		},
	})
	if result.ExitCode == 0 {
		t.Fatalf("a single identity must be refused")
	}
}

func TestAuthzMatrixResponseBodyContractIsPerIdentity(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Identity") == "alice" {
			_, _ = w.Write([]byte("alice-private"))
			return
		}
		_, _ = w.Write(bytes.Repeat([]byte("b"), 5000))
	}))
	defer server.Close()
	result := runMatrix(t, binary, program, registry, digest, map[string]any{
		"url": server.URL, "allow": []string{strings.TrimPrefix(server.URL, "http://")}, "response_body_contract": "http-response-body@1",
		"identities": []map[string]any{
			{"name": "alice", "headers": map[string]string{"X-Identity": "alice"}},
			{"name": "bob", "headers": map[string]string{"X-Identity": "bob"}},
		},
	})
	if result.ExitCode != 0 || len(result.Observation) >= 32768 {
		t.Fatalf("matrix output invalid/too large: exit=%d bytes=%d", result.ExitCode, len(result.Observation))
	}
	var observed struct {
		Contract   string `json:"response_body_contract"`
		Identities map[string]struct {
			BodyBase64 string  `json:"response_body_base64"`
			BodyUTF8   *string `json:"response_body_utf8"`
			BodySHA256 string  `json:"body_sha256"`
			Truncated  bool    `json:"body_truncated"`
			Complete   bool    `json:"body_complete"`
		} `json:"identities"`
	}
	if err := json.Unmarshal(result.Observation, &observed); err != nil {
		t.Fatalf("invalid observation: %v", err)
	}
	if observed.Contract != "http-response-body@1" {
		t.Fatalf("missing response body contract identifier: %q", observed.Contract)
	}
	alice, bob := observed.Identities["alice"], observed.Identities["bob"]
	aliceBytes, err := base64.StdEncoding.DecodeString(alice.BodyBase64)
	if err != nil || string(aliceBytes) != "alice-private" || alice.BodyUTF8 == nil || *alice.BodyUTF8 != "alice-private" || alice.Truncated || !alice.Complete || alice.BodySHA256 != sha256Hex(aliceBytes) {
		t.Fatalf("alice body fields mismatch: %+v err=%v", alice, err)
	}
	bobBytes, err := base64.StdEncoding.DecodeString(bob.BodyBase64)
	if err != nil || len(bobBytes) != 1024 || !bob.Truncated || bob.Complete || bob.BodyUTF8 == nil || bob.BodySHA256 != sha256Hex(bobBytes) {
		t.Fatalf("bob body fields mismatch: %+v err=%v", bob, err)
	}
}

func TestAuthzMatrixValidatesBothIdentitiesBeforeFirstRequest(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(http.StatusOK) }))
	defer server.Close()
	for _, identities := range [][]map[string]any{
		{{"name": "alice", "headers": map[string]string{}}, {"name": "bob", "headers": map[string]string{"Bad(Header)": "x"}}},
		{{"name": "alice", "headers": map[string]string{}}, {"name": "bob", "headers": map[string]string{"X-Valid": "bad\x01value"}}},
		{{"name": "same", "headers": map[string]string{}}, {"name": "same", "headers": map[string]string{}}},
	} {
		result := runMatrix(t, binary, program, registry, digest, map[string]any{
			"url": server.URL, "allow": []string{strings.TrimPrefix(server.URL, "http://")}, "identities": identities,
		})
		if result.ExitCode == 0 || calls.Load() != 0 {
			t.Fatalf("invalid second identity was not rejected before any request: exit=%d calls=%d", result.ExitCode, calls.Load())
		}
	}
}

func TestAuthzMatrixTruncatedPrefixComparisonIsMarkedIncomplete(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)
	prefix := bytes.Repeat([]byte("x"), 1024)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(prefix)
		if r.Header.Get("X-Identity") == "alice" {
			_, _ = w.Write([]byte("A"))
		} else {
			_, _ = w.Write([]byte("B"))
		}
	}))
	defer server.Close()
	result := runMatrix(t, binary, program, registry, digest, map[string]any{
		"url": server.URL, "allow": []string{strings.TrimPrefix(server.URL, "http://")}, "response_body_contract": "http-response-body@1",
		"identities": []map[string]any{
			{"name": "alice", "headers": map[string]string{"X-Identity": "alice"}},
			{"name": "bob", "headers": map[string]string{"X-Identity": "bob"}},
		},
	})
	if result.ExitCode != 0 {
		t.Fatalf("matrix failed: exit=%d stderr=%s", result.ExitCode, result.Stderr)
	}
	var observed struct {
		SameBody         bool  `json:"same_body"`
		SameBodyComplete *bool `json:"same_body_complete"`
	}
	if err := json.Unmarshal(result.Observation, &observed); err != nil {
		t.Fatalf("invalid observation: %v", err)
	}
	if !observed.SameBody || observed.SameBodyComplete == nil || *observed.SameBodyComplete {
		t.Fatalf("matching truncated prefixes were presented as a complete comparison: %+v", observed)
	}
}

func TestAuthzMatrixUnknownResponseBodyContractMakesNoRequest(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(http.StatusOK) }))
	defer server.Close()
	result := runMatrix(t, binary, program, registry, digest, map[string]any{
		"url": server.URL, "allow": []string{strings.TrimPrefix(server.URL, "http://")}, "response_body_contract": "future-contract",
		"identities": []map[string]any{{"name": "alice", "headers": map[string]string{}}, {"name": "bob", "headers": map[string]string{}}},
	})
	if result.ExitCode == 0 || calls.Load() != 0 {
		t.Fatalf("unknown contract not rejected before requests: exit=%d calls=%d", result.ExitCode, calls.Load())
	}
}

func TestAuthzMatrixWorstCaseJSONEncodingFitsObservationBudget(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(bytes.Repeat([]byte{0}, 1024)) }))
	defer server.Close()
	url := server.URL + "/" + strings.Repeat("a", 900)
	result := runMatrix(t, binary, program, registry, digest, map[string]any{
		"url": url, "allow": []string{strings.TrimPrefix(server.URL, "http://")}, "response_body_contract": "http-response-body@1",
		"identities": []map[string]any{{"name": "alice", "headers": map[string]string{}}, {"name": "bob", "headers": map[string]string{}}},
	})
	if result.ExitCode != 0 {
		t.Fatalf("matrix failed: %s", result.Stderr)
	}
	if len(result.Observation) >= 32768 {
		t.Fatalf("worst-case escaped observation exceeds model budget: %d bytes", len(result.Observation))
	}
}

func TestAuthzMatrixThreeIdentitiesAndPOSTBody(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMatrix(t, dir)
	registry, digest := matrixRegistry(binary)

	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var b bytes.Buffer
		_, _ = b.ReadFrom(r.Body)
		if r.Method != http.MethodPost || b.String() != "action=wp_test" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.Header.Get("X-Role") {
		case "admin":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"role":"admin"}`))
		case "subscriber":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"ok":false,"role":"subscriber"}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"ok":false,"role":"anon"}`))
		}
	}))
	defer server.Close()
	allow := []string{strings.TrimPrefix(server.URL, "http://")}

	res := runMatrix(t, binary, program, registry, digest, map[string]any{
		"url":                    server.URL + "/wp-admin/admin-ajax.php",
		"method":                 "POST",
		"body":                   "action=wp_test",
		"allow":                  allow,
		"response_body_contract": "http-response-body@1",
		"identities": []map[string]any{
			{"name": "anon", "headers": map[string]string{}},
			{"name": "subscriber", "headers": map[string]string{"X-Role": "subscriber"}},
			{"name": "admin", "headers": map[string]string{"X-Role": "admin"}},
		},
	})
	if res.ExitCode != 0 {
		t.Fatalf("3-identity POST matrix failed: exit=%d stderr=%s", res.ExitCode, res.Stderr)
	}
	var observed struct {
		Method           string `json:"method"`
		SameStatus       bool   `json:"same_status"`
		SameBody         bool   `json:"same_body"`
		SameBodyComplete *bool  `json:"same_body_complete"`
		Identities       map[string]struct {
			Status int `json:"status"`
		} `json:"identities"`
	}
	if err := json.Unmarshal(res.Observation, &observed); err != nil {
		t.Fatalf("decode observation: %v", err)
	}
	if observed.Method != "POST" || observed.SameStatus || observed.SameBody || observed.SameBodyComplete == nil || !*observed.SameBodyComplete {
		t.Fatalf("unexpected 3-identity result: %+v", observed)
	}
	if observed.Identities["anon"].Status != 401 || observed.Identities["subscriber"].Status != 403 || observed.Identities["admin"].Status != 200 {
		t.Fatalf("unexpected per-identity statuses: %+v", observed.Identities)
	}

	// Reject >4 identities, body on GET, oversized body, Host header smuggling before any request.
	before := calls.Load()
	for _, bad := range []map[string]any{
		{"url": server.URL, "allow": allow, "method": "GET", "body": "a=1", "identities": []map[string]any{{"name": "a", "headers": map[string]string{}}, {"name": "b", "headers": map[string]string{}}}},
		{"url": server.URL, "allow": allow, "method": "POST", "body": strings.Repeat("x", 4097), "identities": []map[string]any{{"name": "a", "headers": map[string]string{}}, {"name": "b", "headers": map[string]string{}}}},
		{"url": server.URL, "allow": allow, "identities": []map[string]any{{"name": "a", "headers": map[string]string{"Host": "evil"}}, {"name": "b", "headers": map[string]string{}}}},
		{"url": server.URL, "allow": allow, "identities": []map[string]any{{"name": "a"}, {"name": "b"}, {"name": "c"}, {"name": "d"}, {"name": "e"}}},
	} {
		out := runMatrix(t, binary, program, registry, digest, bad)
		if out.ExitCode == 0 {
			t.Fatalf("invalid matrix input accepted: %+v", bad)
		}
	}
	if calls.Load() != before {
		t.Fatalf("rejected matrix inputs reached server %d time(s)", calls.Load()-before)
	}
}
