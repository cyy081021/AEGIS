// Package componentgraph resolves bounded, exact-version configuration dependencies.
package componentgraph

import (
	"cmp"
	"errors"
	"regexp"
	"slices"

	"github.com/cyy081021/AEGIS/internal/platform"
)

const MaxComponents = 64

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,99}$`)
var ErrMissing = errors.New("component revision missing")

type Identity struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
}

type Ref struct {
	Identity
	Version int64 `json:"version"`
}

type Requirement struct {
	Ref
	MaxVersion int64 `json:"max_version,omitempty"`
	Optional   bool  `json:"optional,omitempty"`
}

type Node struct {
	Ref
	SHA256    string        `json:"sha256"`
	Source    string        `json:"source"`
	Requires  []Requirement `json:"requires,omitempty"`
	Conflicts []Requirement `json:"conflicts,omitempty"`
}

func (r Ref) Valid() bool {
	return identifier.MatchString(r.Kind) && identifier.MatchString(r.Key) && r.Version > 0
}

func (r Requirement) Accepts(v int64) bool {
	return v >= r.Version && v <= max(r.Version, r.MaxVersion)
}

func Compare(a, b Ref) int {
	return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Key, b.Key), cmp.Compare(a.Version, b.Version))
}

func Normalize(n *Node) error {
	if !n.Ref.Valid() || len(n.Requires)+len(n.Conflicts) > MaxComponents {
		return platform.ErrInvalid
	}
	for _, group := range [][]Requirement{n.Requires, n.Conflicts} {
		seen := map[Identity]bool{}
		for _, req := range group {
			if !req.Ref.Valid() || (req.MaxVersion != 0 && req.MaxVersion < req.Version) || seen[req.Identity] {
				return platform.ErrInvalid
			}
			seen[req.Identity] = true
		}
		slices.SortFunc(group, func(a, b Requirement) int { return Compare(a.Ref, b.Ref) })
	}
	for _, req := range n.Conflicts {
		if req.Optional {
			return platform.ErrInvalid
		}
	}
	return nil
}

// Resolve uses explicit root versions when present and otherwise the dependency's
// exact default revision. Ranges validate selected pins and do not float to newer releases.
func Resolve(roots []Ref, load func(Ref) (Node, error)) ([]Node, error) {
	if len(roots) > MaxComponents {
		return nil, platform.Reason(platform.ErrInvalid, "component_limit")
	}
	ordered := slices.Clone(roots)
	slices.SortFunc(ordered, Compare)
	chosen := make(map[Identity]Ref, len(ordered))
	for _, ref := range ordered {
		if !ref.Valid() {
			return nil, platform.ErrInvalid
		}
		if old, ok := chosen[ref.Identity]; ok && old != ref {
			return nil, platform.Reason(platform.ErrConflict, "component_version_conflict")
		}
		chosen[ref.Identity] = ref
	}
	missing := map[Ref]bool{}
	visiting := map[Ref]bool{}
	visited := map[Ref]bool{}
	nodes := make([]Node, 0, len(ordered))
	var visit func(Ref, bool) error
	visit = func(ref Ref, optional bool) error {
		if visiting[ref] {
			return platform.Reason(platform.ErrConflict, "component_dependency_cycle")
		}
		if visited[ref] {
			return nil
		}
		if len(visiting)+len(visited)+len(missing) >= MaxComponents {
			return platform.Reason(platform.ErrConflict, "component_limit")
		}
		if missing[ref] {
			if optional {
				return nil
			}
			return platform.Reason(platform.ErrConflict, "component_dependency_missing")
		}
		node, err := load(ref)
		if errors.Is(err, ErrMissing) {
			if optional {
				missing[ref] = true
				return nil
			}
			return platform.Reason(platform.ErrConflict, "component_dependency_missing")
		}
		if err != nil {
			return err
		}
		if node.Ref != ref {
			return platform.Reason(platform.ErrConflict, "component_identity_mismatch")
		}
		if err = Normalize(&node); err != nil {
			return err
		}
		visiting[ref] = true
		chosen[ref.Identity] = ref
		for _, dep := range node.Requires {
			target, pinned := chosen[dep.Identity]
			if !pinned {
				target = dep.Ref
			}
			if !dep.Accepts(target.Version) {
				return platform.Reason(platform.ErrConflict, "component_version_incompatible")
			}
			if err = visit(target, dep.Optional && !pinned); err != nil {
				return err
			}
		}
		delete(visiting, ref)
		visited[ref] = true
		nodes = append(nodes, node)
		return nil
	}
	for _, ref := range ordered {
		if err := visit(ref, false); err != nil {
			return nil, err
		}
	}
	for _, node := range nodes {
		for _, conflict := range node.Conflicts {
			if target, ok := chosen[conflict.Identity]; ok && conflict.Accepts(target.Version) {
				return nil, platform.Reason(platform.ErrConflict, "component_dependency_conflict")
			}
		}
	}
	return nodes, nil
}
