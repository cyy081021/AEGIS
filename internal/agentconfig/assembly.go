package agentconfig

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/componentgraph"
	"github.com/cyy081021/AEGIS/internal/platform"
)

type AssemblyRules struct {
	Requires  []componentgraph.Requirement `json:"requires,omitempty"`
	Conflicts []componentgraph.Requirement `json:"conflicts,omitempty"`
}

type Assembly struct {
	Version    int                   `json:"version"`
	Components []componentgraph.Node `json:"components"`
	SHA256     string                `json:"sha256"`
}

func (r AssemblyRules) Validate(node componentgraph.Ref) error {
	for _, group := range [][]componentgraph.Requirement{r.Requires, r.Conflicts} {
		for _, req := range group {
			if !ValidComponentKind(req.Kind) && req.Kind != agentcap.ReleaseKind {
				return platform.ErrInvalid
			}
		}
	}
	return componentgraph.Normalize(&componentgraph.Node{Ref: node, Requires: r.Requires, Conflicts: r.Conflicts})
}

func resolveConfig(ctx context.Context, tx *sql.Tx, p int64, c *Config, pinned *Assembly) (*Assembly, error) {
	if c.AssemblyVersion == 0 && pinned == nil {
		return nil, resolveLegacyComponents(ctx, tx, p, c)
	}
	if c.AssemblyVersion != 1 || (pinned != nil && pinned.Version != 1) {
		return nil, platform.ErrInvalid
	}
	roots := make([]componentgraph.Ref, 0, len(c.Components))
	for kind, pin := range c.Components {
		if !ValidComponentKind(kind) {
			return nil, platform.ErrInvalid
		}
		roots = append(roots, componentgraph.Ref{Identity: componentgraph.Identity{Kind: kind, Key: pin.Key}, Version: pin.Version})
	}
	pins := make(map[componentgraph.Ref]bool)
	if pinned != nil {
		for _, node := range pinned.Components {
			pins[node.Ref] = true
		}
	} else if len(roots) > 0 {
		if err := agentcap.LockReleases(ctx, tx, p, false); err != nil {
			return nil, err
		}
	}
	values := make(map[componentgraph.Ref]json.RawMessage)
	nodes, err := componentgraph.Resolve(roots, func(ref componentgraph.Ref) (componentgraph.Node, error) {
		if pinned != nil && !pins[ref] {
			return componentgraph.Node{}, componentgraph.ErrMissing
		}
		if ref.Kind == agentcap.ReleaseKind {
			node, err := agentcap.LoadReleaseNode(ctx, tx, p, ref)
			if err != nil {
				return node, err
			}
			if pinned == nil {
				err = agentcap.CheckPinnedRelease(ctx, tx, p, node)
			}
			return node, err
		}
		if !ValidComponentKind(ref.Kind) {
			return componentgraph.Node{}, platform.ErrInvalid
		}
		var raw, rawRules []byte
		var actor string
		err := tx.QueryRowContext(ctx, `SELECT value,assembly_rules,created_by
			FROM agent_config_component_versions WHERE project_id=$1 AND kind=$2 AND component_key=$3 AND version=$4`,
			p, ref.Kind, ref.Key, ref.Version).Scan(&raw, &rawRules, &actor)
		if errors.Is(err, sql.ErrNoRows) {
			return componentgraph.Node{}, componentgraph.ErrMissing
		}
		if err != nil {
			return componentgraph.Node{}, err
		}
		var rules AssemblyRules
		if err = json.Unmarshal(rawRules, &rules); err != nil {
			return componentgraph.Node{}, err
		}
		h := sha256.Sum256(raw)
		values[ref] = raw
		return componentgraph.Node{Ref: ref, Source: "project-component:" + actor, SHA256: hex.EncodeToString(h[:]), Requires: rules.Requires, Conflicts: rules.Conflicts}, nil
	})
	if err != nil {
		return nil, err
	}
	for _, root := range roots {
		if err := applyComponent(c, root.Kind, values[root]); err != nil {
			return nil, platform.ErrInvalid
		}
	}
	body, err := json.Marshal(nodes)
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(body)
	return &Assembly{Version: 1, Components: nodes, SHA256: hex.EncodeToString(h[:])}, nil
}

// RebuildAssembly re-reads immutable component and profile versions. It uses
// the original closure to preserve optional dependencies that were absent.
func RebuildAssembly(ctx context.Context, tx *sql.Tx, p int64, snap Snapshot) (*Assembly, error) {
	if snap.Assembly == nil {
		return nil, nil
	}
	config, _, err := load(ctx, tx, p, Selector{Profile: snap.Profile, Version: snap.Version})
	if err != nil {
		return nil, err
	}
	rebuilt, err := resolveConfig(ctx, tx, p, &config, snap.Assembly)
	if err != nil {
		return nil, err
	}
	want, err := json.Marshal(snap.Config)
	if err != nil {
		return nil, err
	}
	got, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	stored, err := json.Marshal(snap.Assembly)
	if err != nil {
		return nil, err
	}
	reencoded, err := json.Marshal(rebuilt)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(want, got) || !bytes.Equal(stored, reencoded) {
		return nil, platform.Reason(platform.ErrConflict, "manifest_assembly_mismatch")
	}
	return rebuilt, nil
}

func CheckAssembly(ctx context.Context, tx *sql.Tx, p int64, assembly *Assembly) error {
	if assembly == nil {
		return nil
	}
	if assembly.Version != 1 {
		return platform.ErrInvalid
	}
	for _, n := range assembly.Components {
		if n.Kind != agentcap.ReleaseKind {
			continue
		}
		if err := agentcap.LockReleases(ctx, tx, p, false); err != nil {
			return err
		}
		if err := agentcap.CheckPinnedRelease(ctx, tx, p, n); err != nil {
			return err
		}
	}
	return nil
}
