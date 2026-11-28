package componentgraph

import (
	"fmt"
	"slices"
	"testing"
)

func ref(key string, v int64) Ref { return Ref{Identity: Identity{Kind: "role", Key: key}, Version: v} }

func TestResolve(t *testing.T) {
	a, b1, b2, missing := ref("a", 1), ref("b", 1), ref("b", 2), ref("missing", 1)
	dep := Requirement{Ref: b1, MaxVersion: 2}
	optional := Requirement{Ref: missing, Optional: true}
	for _, tc := range []struct {
		name   string
		roots  []Ref
		nodes  []Node
		want   []Ref
		reason string
	}{
		{"minimum", []Ref{a}, []Node{{Ref: a, Requires: []Requirement{dep, optional}}, {Ref: b1}}, []Ref{b1, a}, ""},
		{"explicit-version", []Ref{b2, a}, []Node{{Ref: a, Requires: []Requirement{dep}}, {Ref: b2}}, []Ref{b2, a}, ""},
		{"incompatible-version", []Ref{a, b2}, []Node{{Ref: a, Requires: []Requirement{{Ref: b1}}}, {Ref: b2}}, nil, "component_version_incompatible"},
		{"different-pins", []Ref{b1, b2}, nil, nil, "component_version_conflict"},
		{"required-missing", []Ref{a}, []Node{{Ref: a, Requires: []Requirement{dep}}}, nil, "component_dependency_missing"},
		{"cycle", []Ref{a}, []Node{{Ref: a, Requires: []Requirement{dep}}, {Ref: b1, Requires: []Requirement{{Ref: a}}}}, nil, "component_dependency_cycle"},
		{"conflict", []Ref{a, b2}, []Node{{Ref: a, Conflicts: []Requirement{dep}}, {Ref: b2}}, nil, "component_dependency_conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			load := func(r Ref) (Node, error) {
				for _, n := range tc.nodes {
					if n.Ref == r {
						return n, nil
					}
				}
				return Node{}, ErrMissing
			}
			res, err := Resolve(tc.roots, load)
			if tc.reason != "" {
				if why, ok := err.(interface{ SafeReason() string }); !ok || why.SafeReason() != tc.reason {
					t.Fatalf("expected %s, got %v", tc.reason, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var refs []Ref
			for _, r := range res {
				refs = append(refs, r.Ref)
			}
			if !slices.Equal(refs, tc.want) {
				t.Fatalf("want %v got %v", tc.want, refs)
			}
		})
	}
}

func BenchmarkResolve(b *testing.B) {
	for _, size := range []int{1, 8, 32, 64} {
		b.Run(fmt.Sprintf("%d", size), func(b *testing.B) {
			nodes := map[Ref]Node{}
			var previous Ref
			for i := range size {
				current := ref(fmt.Sprintf("component-%d", i), 1)
				n := Node{Ref: current}
				if i > 0 {
					n.Requires = []Requirement{{Ref: previous}}
				}
				nodes[current] = n
				previous = current
			}
			load := func(r Ref) (Node, error) { return nodes[r], nil }
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				result, err := Resolve([]Ref{previous}, load)
				if err != nil || len(result) != size {
					b.Fatal(err, len(result))
				}
			}
		})
	}
}
