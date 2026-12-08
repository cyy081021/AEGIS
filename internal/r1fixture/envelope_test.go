package r1fixture

import (
	"strings"
	"testing"
	"time"
)

// The digest decides whether a grant still covers what will run, so every field
// that changes behaviour has to enter it. A grant issued for one envelope must
// not authorise a wider one.
func TestDigestCoversTheDeclaredEnvelope(t *testing.T) {
	base := ToolDeclaration{
		Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture,
		Roles: []string{"program", "protocol", "fixture-input"},
		Format: FormatRaw, Observation: ObserveCounts,
	}
	mutate := map[string]func(*ToolDeclaration){
		"timeout":      func(d *ToolDeclaration) { d.TimeoutMS = 15000 },
		"output cap":   func(d *ToolDeclaration) { d.MaxOutputBytes = 4 << 20 },
		"environment":  func(d *ToolDeclaration) { d.Env = []string{"PATH=/usr/bin"} },
		"arguments":    func(d *ToolDeclaration) { d.Args = []string{"--inspect-elf-fd3"} },
		"observation":  func(d *ToolDeclaration) { d.Observation = ObserveJSON },
		"input format": func(d *ToolDeclaration) { d.Format = FormatJSONRecords },
	}
	seen := map[string]string{"base": base.Digest()}
	for name, change := range mutate {
		changed := base
		changed.Env = append([]string(nil), base.Env...)
		changed.Args = append([]string(nil), base.Args...)
		change(&changed)
		digest := changed.Digest()
		for otherName, other := range seen {
			if other == digest {
				t.Fatalf("changing the %s left the digest equal to %s", name, otherName)
			}
		}
		seen[name] = digest
	}
}

// Reordering the same environment is not a capability change, the same way
// reordering roles is not.
func TestDigestSortsTheEnvironment(t *testing.T) {
	first := ToolDeclaration{Protocol: "p", Adapter: "a", Mode: ModeCapture,
		Roles: []string{"program", "protocol"}, Format: FormatRaw, Observation: ObserveJSON,
		Env: []string{"A=1", "B=2"}}
	second := first
	second.Env = []string{"B=2", "A=1"}
	if first.Digest() != second.Digest() {
		t.Fatal("the same environment in a different order changed the digest")
	}
}

// A fixture that declares nothing must keep the historic limits exactly, because
// every already-recorded run was made under them. The digest check lives in Run,
// so this asserts the resolved declaration, not a refused registration.
func TestAnUndeclaredEnvelopeKeepsTheHistoricLimits(t *testing.T) {
	decl, err := (ToolConfig{Path: "/bin/true", SHA256: strings.Repeat("a", 64)}).ResolveDeclaration(ToolBCounter)
	if err != nil {
		t.Fatalf("a legacy tool must still resolve: %v", err)
	}
	if decl.TimeoutMS != 0 || decl.MaxOutputBytes != 0 || len(decl.Env) != 0 {
		t.Fatalf("a registration that declares no envelope gained one: %+v", decl)
	}
	legacy, ok := LegacyDeclaration(ToolBCounter)
	if !ok {
		t.Fatal("the legacy declaration is missing")
	}
	if legacy.TimeoutMS != 0 || legacy.MaxOutputBytes != 0 || len(legacy.Env) != 0 {
		t.Fatalf("the legacy declaration gained an envelope: %+v", legacy)
	}
}

func TestOutOfRangeEnvelopesAreRefused(t *testing.T) {
	cases := map[string]ToolConfig{
		"timeout too large": {Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture,
			Roles: []string{"program", "protocol"}, Format: FormatRaw, Observe: ObserveCounts,
			TimeoutMS: int(MaxDeclaredTimeout/time.Millisecond) + 1},
		"negative timeout": {Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture,
			Roles: []string{"program", "protocol"}, Format: FormatRaw, Observe: ObserveCounts,
			TimeoutMS: -1},
		"output too large": {Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture,
			Roles: []string{"program", "protocol"}, Format: FormatRaw, Observe: ObserveCounts,
			MaxOutputBytes: MaxDeclaredOutputBytes + 1},
		"environment without a value": {Protocol: "counter", Adapter: "r1@1", Mode: ModeCapture,
			Roles: []string{"program", "protocol"}, Format: FormatRaw, Observe: ObserveCounts,
			Env: []string{"NOVALUE"}},
	}
	for name, cfg := range cases {
		if _, err := cfg.ResolveDeclaration("probe-" + name); err == nil {
			t.Fatalf("%s must be refused", name)
		}
	}
}

// LANG and LC_ALL are set by the runner and must not be replaced by a
// declaration, so the locale a tool records cannot be made to disagree with the
// locale it ran under.
func TestDeclaredEnvironmentCannotReplaceTheLocale(t *testing.T) {
	got := declaredEnv(ToolDeclaration{Env: []string{
		"LANG=fr_FR.UTF-8", "LC_ALL=fr_FR.UTF-8", "PATH=/usr/bin", "bad", "=novalue",
	}})
	if len(got) != 1 || got[0] != "PATH=/usr/bin" {
		t.Fatalf("only the well-formed non-locale entry should survive: %v", got)
	}
}

// The widest declarable envelope is what the fixture ceiling used to forbid, so
// this records the deliberate change rather than leaving it implicit.
func TestTheDeclarableEnvelopeIsWiderThanTheFixtureCeiling(t *testing.T) {
	if MaxDeclaredTimeout <= 10*time.Second {
		t.Fatalf("a declared timeout could never exceed the fixture ceiling: %v", MaxDeclaredTimeout)
	}
	if MaxDeclaredOutputBytes <= MaxOutputBytes {
		t.Fatalf("a declared output cap could never exceed the fixture ceiling: %d", MaxDeclaredOutputBytes)
	}
}
