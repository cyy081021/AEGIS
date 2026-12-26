package agentconfig

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/cyy081021/AEGIS/internal/componentgraph"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func TestRedTeamCatalogRulesAndGraphGovernance(t *testing.T) {
	catalog := RedTeamCatalog()
	if len(catalog) < 15 {
		t.Fatalf("expected at least 15 standard red-team components, got %d", len(catalog))
	}
	byRef := map[componentgraph.Ref]componentgraph.Node{}
	for _, spec := range catalog {
		if !ValidComponentKind(spec.Kind) {
			t.Fatalf("invalid component kind: %s", spec.Kind)
		}
		ref := componentgraph.Ref{Identity: componentgraph.Identity{Kind: spec.Kind, Key: spec.Key}, Version: 1}
		if err := spec.Rules.Validate(ref); err != nil {
			t.Fatalf("rules validation failed for %+v: %v", ref, err)
		}
		h := sha256.Sum256(spec.Value)
		byRef[ref] = componentgraph.Node{
			Ref: ref, Source: "builtin-redteam", SHA256: hex.EncodeToString(h[:]),
			Requires: spec.Rules.Requires, Conflicts: spec.Rules.Conflicts,
		}
	}
	load := func(ref componentgraph.Ref) (componentgraph.Node, error) {
		n, ok := byRef[ref]
		if !ok {
			return componentgraph.Node{}, componentgraph.ErrMissing
		}
		return n, nil
	}

	// 1. Valid verifier assembly auto-pulls required template:adversarial-verifier@1.
	verifierRoots := []componentgraph.Ref{
		{Identity: componentgraph.Identity{Kind: "role", Key: "independent-verifier"}, Version: 1},
		{Identity: componentgraph.Identity{Kind: "domain", Key: "web-api-redteam"}, Version: 1},
		{Identity: componentgraph.Identity{Kind: "workflow", Key: "comprehensive-redteam"}, Version: 1},
		{Identity: componentgraph.Identity{Kind: "budget", Key: "redteam-deep-384k"}, Version: 1},
	}
	nodes, err := componentgraph.Resolve(verifierRoots, load)
	if err != nil {
		t.Fatalf("valid verifier assembly failed: %v", err)
	}
	foundTemplate := false
	for _, n := range nodes {
		if n.Ref.Kind == "template" && n.Ref.Key == "adversarial-verifier" {
			foundTemplate = true
		}
	}
	if !foundTemplate {
		t.Fatalf("expected required template:adversarial-verifier in closure, got %+v", nodes)
	}

	// 2. Conflicting assembly (dynamic-http-lead + static-only-audit) must fail closed!
	conflictRoots := []componentgraph.Ref{
		{Identity: componentgraph.Identity{Kind: "role", Key: "dynamic-http-lead"}, Version: 1},
		{Identity: componentgraph.Identity{Kind: "domain", Key: "static-only-audit"}, Version: 1},
	}
	if _, err := componentgraph.Resolve(conflictRoots, load); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("expected platform.ErrConflict for dynamic-http-lead + static-only-audit, got %v", err)
	}

	// 3. Binary research assembly resolves role:binary-analyst-lead + domain:binary-research cleanly.
	binaryRoots := []componentgraph.Ref{
		{Identity: componentgraph.Identity{Kind: "role", Key: "binary-analyst-lead"}, Version: 1},
		{Identity: componentgraph.Identity{Kind: "domain", Key: "binary-research"}, Version: 1},
		{Identity: componentgraph.Identity{Kind: "workflow", Key: "vuln-research"}, Version: 1},
	}
	if _, err := componentgraph.Resolve(binaryRoots, load); err != nil {
		t.Fatalf("valid binary-research assembly failed: %v", err)
	}

	// 4. Conflicting assembly (binary-dynamic-lead + static-only-audit) must fail closed!
	binConflict := []componentgraph.Ref{
		{Identity: componentgraph.Identity{Kind: "role", Key: "binary-dynamic-lead"}, Version: 1},
		{Identity: componentgraph.Identity{Kind: "domain", Key: "static-only-audit"}, Version: 1},
	}
	if _, err := componentgraph.Resolve(binConflict, load); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("expected platform.ErrConflict for binary-dynamic-lead + static-only-audit, got %v", err)
	}
}
