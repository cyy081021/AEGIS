package agentconfig

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/cyy081021/AEGIS/internal/componentgraph"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// RedTeamComponentSpec defines one built-in standard red-team component that
// can be seeded into a project's Agent Factory component registry.
type RedTeamComponentSpec struct {
	Kind  string          `json:"kind"`
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
	Rules AssemblyRules   `json:"assembly_rules,omitempty"`
}

// SeededComponent reports one component processed by SeedRedTeamCatalogTx.
type SeededComponent struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"`
	Version int64  `json:"version"`
	Created bool   `json:"created"`
}

func jsonString(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

func jsonAny(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// RedTeamCatalog returns the standard governed red-team assembly components
// (roles, domains, templates, workflows, budgets, and tier parameters) with
// explicit requires/conflicts rules enforced by componentgraph.Resolve.
func RedTeamCatalog() []RedTeamComponentSpec {
	req := func(kind, key string, v int64) componentgraph.Requirement {
		return componentgraph.Requirement{Ref: componentgraph.Ref{Identity: componentgraph.Identity{Kind: kind, Key: key}, Version: v}, MaxVersion: v}
	}
	return []RedTeamComponentSpec{
		// Templates
		{Kind: "template", Key: "redteam-research-step", Value: jsonString("research-step@1")},
		{Kind: "template", Key: "adversarial-verifier", Value: jsonString("finding-verification@1")},
		// Domains
		{Kind: "domain", Key: "web-api-redteam", Value: jsonString("web-api-security")},
		{Kind: "domain", Key: "wordpress-php-audit", Value: jsonString("wordpress-php-security")},
		{Kind: "domain", Key: "static-only-audit", Value: jsonString("static-source-audit")},
		{Kind: "domain", Key: "binary-research", Value: jsonString("binary-security")},
		// Workflows (3 first-class mission modes)
		{Kind: "workflow", Key: "vuln-research", Value: jsonString("vuln_research@1")},
		{Kind: "workflow", Key: "specialized-audit", Value: jsonString("specialized_audit@1")},
		{Kind: "workflow", Key: "comprehensive-redteam", Value: jsonString("comprehensive_redteam@1")},
		// Budgets
		{Kind: "budget", Key: "redteam-standard-256k", Value: jsonAny(262144)},
		{Kind: "budget", Key: "redteam-deep-384k", Value: jsonAny(393216)},
		// Tiered reasoning / execution parameters
		{Kind: "parameters", Key: "tier-coord-max", Value: jsonAny(map[string]any{"tier": "coordinator", "reasoning_effort": "max", "depth": 0})},
		{Kind: "parameters", Key: "tier-lead-high", Value: jsonAny(map[string]any{"tier": "domain_lead", "reasoning_effort": "high", "depth": 1})},
		{Kind: "parameters", Key: "tier-micro-medium", Value: jsonAny(map[string]any{"tier": "micro_worker", "reasoning_effort": "medium", "depth": 2})},
		// Roles with governed requires/conflicts assembly rules
		{Kind: "role", Key: "redteam-coordinator", Value: jsonString("redteam-coordinator"),
			Rules: AssemblyRules{Requires: []componentgraph.Requirement{req("template", "redteam-research-step", 1)}}},
		{Kind: "role", Key: "docs-logic-lead", Value: jsonString("docs-logic-lead"),
			Rules: AssemblyRules{Requires: []componentgraph.Requirement{req("template", "redteam-research-step", 1)}}},
		{Kind: "role", Key: "source-static-lead", Value: jsonString("source-static-lead"),
			Rules: AssemblyRules{Requires: []componentgraph.Requirement{req("template", "redteam-research-step", 1)}}},
		{Kind: "role", Key: "binary-analyst-lead", Value: jsonString("binary-analyst-lead"),
			Rules: AssemblyRules{Requires: []componentgraph.Requirement{req("template", "redteam-research-step", 1)}}},
		{Kind: "role", Key: "binary-dynamic-lead", Value: jsonString("binary-dynamic-lead"),
			Rules: AssemblyRules{
				Requires:  []componentgraph.Requirement{req("template", "redteam-research-step", 1)},
				Conflicts: []componentgraph.Requirement{req("domain", "static-only-audit", 1)},
			}},
		{Kind: "role", Key: "dynamic-http-lead", Value: jsonString("dynamic-http-lead"),
			Rules: AssemblyRules{
				Requires:  []componentgraph.Requirement{req("template", "redteam-research-step", 1)},
				Conflicts: []componentgraph.Requirement{req("domain", "static-only-audit", 1)},
			}},
		{Kind: "role", Key: "static-micro", Value: jsonString("static-micro"),
			Rules: AssemblyRules{Requires: []componentgraph.Requirement{req("template", "redteam-research-step", 1)}}},
		{Kind: "role", Key: "dynamic-micro", Value: jsonString("dynamic-micro"),
			Rules: AssemblyRules{
				Requires:  []componentgraph.Requirement{req("template", "redteam-research-step", 1)},
				Conflicts: []componentgraph.Requirement{req("domain", "static-only-audit", 1)},
			}},
		{Kind: "role", Key: "independent-verifier", Value: jsonString("independent-verifier"),
			Rules: AssemblyRules{Requires: []componentgraph.Requirement{req("template", "adversarial-verifier", 1)}}},
	}
}

// SeedRedTeamCatalogTx idempotently installs v1 of every standard red-team
// component into a project's Agent Factory registry. Existing components are
// preserved untouched and reported with Created=false.
func SeedRedTeamCatalogTx(ctx context.Context, tx *sql.Tx, project int64, actor string) ([]SeededComponent, error) {
	if project <= 0 || tx == nil || actor == "" {
		return nil, platform.ErrInvalid
	}
	catalog := RedTeamCatalog()
	out := make([]SeededComponent, 0, len(catalog))
	for _, spec := range catalog {
		if !ValidComponentKind(spec.Kind) || spec.Key == "" || !json.Valid(spec.Value) {
			return nil, platform.ErrInvalid
		}
		var current int64
		err := tx.QueryRowContext(ctx, `SELECT current_version FROM agent_config_components WHERE project_id=$1 AND kind=$2 AND component_key=$3 FOR UPDATE`,
			project, spec.Kind, spec.Key).Scan(&current)
		if err == nil {
			out = append(out, SeededComponent{Kind: spec.Kind, Key: spec.Key, Version: current, Created: false})
			continue
		}
		if err != sql.ErrNoRows {
			return nil, err
		}
		ref := componentgraph.Ref{Identity: componentgraph.Identity{Kind: spec.Kind, Key: spec.Key}, Version: 1}
		if err := spec.Rules.Validate(ref); err != nil {
			return nil, err
		}
		rulesJSON, err := json.Marshal(spec.Rules)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_config_components(project_id,kind,component_key,current_version,created_by) VALUES($1,$2,$3,1,$4)`,
			project, spec.Kind, spec.Key, actor); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_config_component_versions(project_id,kind,component_key,version,value,created_by,assembly_rules) VALUES($1,$2,$3,1,$4,$5,$6)`,
			project, spec.Kind, spec.Key, spec.Value, actor, rulesJSON); err != nil {
			return nil, err
		}
		out = append(out, SeededComponent{Kind: spec.Kind, Key: spec.Key, Version: 1, Created: true})
	}
	return out, nil
}
