package r1fixture

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// An already deployed registry file carries only path and sha256. Decoding it
// must keep yielding the historic declaration, otherwise the change would
// silently alter recorded evidence for existing installations.
func TestDeclarationDigestBindsEveryField(t *testing.T) {
	base := ToolDeclaration{
		Protocol: "counter",
		Adapter:  "r1@1",
		Mode:     ModeCapture,
		Roles:    []string{"program", "protocol", "fixture-input"},
	}
	if len(base.Digest()) != 64 {
		t.Fatalf("digest is not sha-256 hex: %q", base.Digest())
	}
	// Reordering the same role set is not a capability change.
	reordered := base
	reordered.Roles = []string{"fixture-input", "protocol", "program"}
	if reordered.Digest() != base.Digest() {
		t.Fatalf("role order changed the digest")
	}
	// Every security-relevant field must be covered, otherwise a configuration
	// change could keep authorising the old grant.
	variants := map[string]ToolDeclaration{
		"protocol": {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "fixture-input"}},
		"adapter":  {Protocol: "counter", Adapter: "r1@2", Mode: ModeCapture, Roles: []string{"program", "protocol", "fixture-input"}},
		"mode":     {Protocol: "counter", Adapter: "r1@1", Mode: ModeInspect, Roles: []string{"program", "protocol", "fixture-input"}},
		"roles":    {Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "fixture-input", "target"}},
		// The runner acts on these four as well: a grant must not survive them.
		"format":      {Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "fixture-input"}, Format: FormatJSONRecords},
		"args":        {Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "fixture-input"}, Args: []string{"--beta"}},
		"peer_tool":   {Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "fixture-input"}, PeerTool: ToolBCounter},
		"observation": {Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "fixture-input"}, Observation: ObserveELF},
	}
	for name, variant := range variants {
		t.Run(name, func(t *testing.T) {
			if variant.Digest() == base.Digest() {
				t.Fatalf("changing %s did not change the declaration digest", name)
			}
		})
	}
}

func TestDeployedRegistryKeepsHistoricDeclaration(t *testing.T) {
	digest := strings.Repeat("a", 64)
	raw := `{"b-counter":{"path":"/tmp/fixed-counter","sha256":"` + digest + `"}}`
	var registry Registry
	if err := json.Unmarshal([]byte(raw), &registry); err != nil {
		t.Fatalf("deployed registry no longer decodes: %v", err)
	}
	cfg, ok := registry[ToolBCounter]
	if !ok || cfg.SHA256 != digest {
		t.Fatalf("registry entry was not read: %+v", cfg)
	}
	decl, err := cfg.ResolveDeclaration(ToolBCounter)
	if err != nil {
		t.Fatalf("legacy fallback broke: %v", err)
	}
	if decl.Protocol != "counter" || decl.Adapter != "r1@1" || decl.Mode != ModeCapture {
		t.Fatalf("historic declaration changed: %+v", decl)
	}
	if len(decl.Roles) != 3 || decl.Roles[2] != "fixture-input" {
		t.Fatalf("historic roles changed: %+v", decl.Roles)
	}
}

func TestLegacyDeclarationsAreUnchanged(t *testing.T) {
	want := map[string]ToolDeclaration{
		ToolAExportV1:  {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "test-input"}},
		ToolAExportV2:  {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "test-input"}},
		ToolBCounter:   {Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "fixture-input"}},
		ToolBStructure: {Protocol: "counter", Adapter: "r1@2", Mode: ModeInspect, Roles: []string{"program", "protocol"}},
	}
	for tool, expected := range want {
		got, err := (ToolConfig{}).ResolveDeclaration(tool)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tool, err)
		}
		if got.Protocol != expected.Protocol || got.Adapter != expected.Adapter || got.Mode != expected.Mode || len(got.Roles) != len(expected.Roles) {
			t.Fatalf("%s: legacy declaration changed: %+v", tool, got)
		}
		for i, role := range expected.Roles {
			if got.Roles[i] != role {
				t.Fatalf("%s: role %d changed: %q", tool, i, got.Roles[i])
			}
		}
	}
}

func TestNewToolMustDeclareItself(t *testing.T) {
	// A tool the deployment registers without a declaration and without a
	// historic fallback cannot be used.
	if _, err := (ToolConfig{Path: "/bin/true", SHA256: "x"}).ResolveDeclaration("http-probe"); !errors.Is(err, ErrRejected) {
		t.Fatalf("expected rejection, got %v", err)
	}
	declared := ToolConfig{
		Protocol: "export",
		Adapter:  "probe@1",
		Mode:     ModeInspect,
		Roles:    []string{"program", "protocol", "target"},
		Format:   FormatRaw,
		Observe:  ObserveJSON,
	}
	got, err := declared.ResolveDeclaration("http-probe")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Adapter != "probe@1" || got.Mode != ModeInspect || len(got.Roles) != 3 || got.Roles[2] != "target" {
		t.Fatalf("declaration was not honoured: %+v", got)
	}
}

func TestDeclarationRejectsMalformedRegistrations(t *testing.T) {
	cases := map[string]ToolConfig{
		"missing program role":   {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"protocol", "test-input"}, Format: FormatRaw},
		"missing protocol role":  {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "test-input"}, Format: FormatRaw},
		"unknown mode":           {Protocol: "export", Adapter: "r1@1", Mode: "stream", Roles: []string{"program", "protocol"}, Format: FormatRaw},
		"duplicate role":         {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", "program"}, Format: FormatRaw},
		"empty role":             {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol", ""}, Format: FormatRaw},
		"undeclared format":      {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol"}},
		"unknown format":         {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol"}, Format: "protobuf"},
		"blank argument":         {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol"}, Format: FormatRaw, Args: []string{""}},
		"invalid peer":           {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol"}, Format: FormatRaw, PeerTool: "Bad Tool"},
		"undeclared observation": {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol"}, Format: FormatRaw},
		"unknown observation":    {Protocol: "export", Adapter: "r1@1", Mode: ModeCapture, Roles: []string{"program", "protocol"}, Format: FormatRaw, Observe: "trace"},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := cfg.ResolveDeclaration("custom-tool"); !errors.Is(err, ErrRejected) {
				t.Fatalf("expected rejection, got %v", err)
			}
		})
	}
}
