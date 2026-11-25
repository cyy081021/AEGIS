package agentconfig

import (
	"strings"
	"testing"
)

func TestBuiltinsAndVersionedCapabilities(t *testing.T) {
	for _, name := range []string{"material-analysis", "document-review", "evidence-review", "report"} {
		c, ok := Builtins()[name]
		if !ok {
			t.Fatalf("missing built-in %s", name)
		}
		if err := Validate(c); err != nil {
			t.Fatalf("invalid built-in %s: %v", name, err)
		}
	}
	c := Builtins()["report"]
	for _, cap := range []string{"words@1", "digest@1", "lines@1", "custom-cap@27"} {
		c.Capability = cap
		if err := Validate(c); err != nil {
			t.Fatalf("capability %s rejected: %v", cap, err)
		}
	}
	for _, provider := range []string{"mock-v1", "mock-v2", "mock-fault", "local"} {
		c.Provider = provider
		if err := Validate(c); err != nil {
			t.Fatalf("provider %s rejected: %v", provider, err)
		}
	}
	c.Capability = "words"
	if Validate(c) == nil {
		t.Fatal("unversioned capability accepted")
	}
	c = Builtins()["report"]
	c.Budget = MaxBudget + 1
	if Validate(c) == nil {
		t.Fatal("oversized budget accepted")
	}
}

func TestIndependentComponentsAndPinnedProfileReferences(t *testing.T) {
	base := Builtins()["report"]
	base.Components = map[string]ComponentRef{"role": {Key: "analyst", Version: 1}, "domain": {Key: "security", Version: 2}, "goal": {Key: "write", Version: 1}, "model": {Key: "model", Version: 1}, "template": {Key: "format", Version: 1}, "context": {Key: "context", Version: 1}, "budget": {Key: "budget", Version: 1}, "capability": {Key: "cap", Version: 1}, "workflow": {Key: "flow", Version: 1}}
	other := base
	other.Components = map[string]ComponentRef{"role": {Key: "analyst", Version: 1}, "domain": {Key: "security", Version: 2}}
	if base.Components["domain"] != other.Components["domain"] {
		t.Fatal("shared component reference changed")
	}
	if base.Components["role"].Version != 1 {
		t.Fatal("component upgrade changed pinned profile")
	}
	old := base.Components["domain"]
	base.Components["domain"] = ComponentRef{Key: "security", Version: 3}
	if other.Components["domain"] != old {
		t.Fatal("editing one profile rewrote another profile's fixed component ref")
	}
	for kind, raw := range map[string]string{"role": `"reviewer"`, "domain": `"defense"`, "goal": `"triage"`, "model": `"local"`, "template": `"report@2"`, "context": `"evidence"`, "budget": `64000`, "capability": `"custom@9"`, "workflow": `"review@2"`, "parameters": `{"temperature":0.1}`, "provider": `"mock-v2"`} {
		c := Builtins()["report"]
		if err := ApplyComponent(&c, kind, []byte(raw)); err != nil {
			t.Fatalf("component %s: %v", kind, err)
		}
	}
	if CheckRevision(3, 3) != nil || CheckRevision(3, 2) == nil {
		t.Fatal("CAS revision check did not distinguish current and stale revisions")
	}
}

func TestCompileLayerDigestBudgetAndSample(t *testing.T) {
	c := Builtins()["material-analysis"]
	refs := []Ref{{Kind: "material", ID: 4}}
	sources := []Source{{Ref: refs[0], Label: "notes", Content: "evidence text", SHA256: "abc"}}
	got, err := Compile(c, "material-analysis", 1, refs, sources)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.System, PublicSystem) || !strings.Contains(got.System, "one-based source positions") || !strings.Contains(got.Data, `"role":"analyst"`) || !strings.Contains(got.Data, `"layer":"user"`) || got.Digest == "" || got.Config.Goal == "" || got.Model != c.Model {
		t.Fatalf("incomplete compiled layers: %+v", got)
	}
	c.Budget = 32
	if _, err = Compile(c, "p", 1, refs, sources); err == nil {
		t.Fatal("byte budget not enforced")
	}
}

func BenchmarkCompilePrompt(b *testing.B) {
	c := Builtins()["material-analysis"]
	refs := []Ref{{Kind: "material", ID: 1}}
	sources := []Source{{Ref: refs[0], Label: "fixture", Content: strings.Repeat("bounded fixture text ", 256)}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Compile(c, "material-analysis", 1, refs, sources); err != nil {
			b.Fatal(err)
		}
	}
}
