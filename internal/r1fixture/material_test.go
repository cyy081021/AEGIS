package r1fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The corpus feature is only real if some action can read an authorised material.
// This is that action: it reports what the bytes are, not what they mean.
const materialTool = "material-read"

func buildMaterialReader(t *testing.T, dir string) (string, []byte) {
	t.Helper()
	binary := filepath.Join(dir, "material-read")
	cmd := exec.Command("go", "build", "-trimpath", "-o", binary, filepath.Join("testdata", "material_read.go"))
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build material reader: %v: %s", err, out)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatalf("read material reader: %v", err)
	}
	return binary, data
}

func materialRegistry(binary string) (Registry, string) {
	data, _ := os.ReadFile(binary)
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	return Registry{materialTool: {
		Path:     binary,
		SHA256:   digest,
		Protocol: "material-read",
		Adapter:  "r1@1",
		Mode:     ModeCapture,
		Roles:    []string{"program", "protocol", "target"},
		Format:   FormatRaw,
		Observe:  ObserveJSON,
	}}, digest
}

func TestMaterialReadReportsWhatTheBytesAre(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMaterialReader(t, dir)
	registry, digest := materialRegistry(binary)
	body := []byte("2026-11-30T09:41:00Z admin session established\n")

	result, err := Run(context.Background(), binary, digest, materialTool, []Input{
		{ArtifactID: "program", Version: "1", SHA256: digest, Data: program, Role: "program"},
		{ArtifactID: "material", Version: "1", SHA256: sha256Hex(body), Data: body, Role: "target"},
	}, registry)
	if err != nil {
		t.Fatalf("material read was rejected: %v", err)
	}
	if result.ExitCode != 0 || len(result.Observation) == 0 {
		t.Fatalf("no observation: exit=%d stderr=%s", result.ExitCode, result.Stderr)
	}
	var observed struct {
		SHA256    string `json:"sha256"`
		Bytes     int    `json:"bytes"`
		Truncated bool   `json:"truncated"`
		Excerpt   string `json:"excerpt"`
		Binary    bool   `json:"binary"`
	}
	if err := json.Unmarshal(result.Observation, &observed); err != nil {
		t.Fatalf("observation is not JSON: %v", err)
	}
	if observed.SHA256 != sha256Hex(body) || observed.Bytes != len(body) {
		t.Fatalf("the digest or length is wrong: %+v", observed)
	}
	if observed.Truncated || observed.Binary {
		t.Fatalf("a small text material must not be truncated or marked binary: %+v", observed)
	}
	if !strings.Contains(observed.Excerpt, "admin session established") {
		t.Fatalf("the excerpt does not show the content: %q", observed.Excerpt)
	}
}

// Binary material is reported as binary rather than mangled into text: an
// observation that silently corrupts bytes is worse than one that says "binary".
func TestMaterialReadMarksBinaryContent(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture execution requires Linux fd pinning")
	}
	dir := t.TempDir()
	binary, program := buildMaterialReader(t, dir)
	registry, digest := materialRegistry(binary)
	body := []byte{0x7f, 'E', 'L', 'F', 0x00, 0x01, 0x02}

	result, err := Run(context.Background(), binary, digest, materialTool, []Input{
		{ArtifactID: "program", Version: "1", SHA256: digest, Data: program, Role: "program"},
		{ArtifactID: "material", Version: "1", SHA256: sha256Hex(body), Data: body, Role: "target"},
	}, registry)
	if err != nil {
		t.Fatalf("material read was rejected: %v", err)
	}
	var observed struct {
		Binary  bool   `json:"binary"`
		Excerpt string `json:"excerpt"`
	}
	if err := json.Unmarshal(result.Observation, &observed); err != nil {
		t.Fatalf("observation is not JSON: %v", err)
	}
	if !observed.Binary || observed.Excerpt != "" {
		t.Fatalf("binary material was mishandled: %+v", observed)
	}
}
