package exportcheck

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

// A review draft displays the union of recommendation and statement citations,
// once each and in ledger order, with the fixed version and byte provenance intact.
func TestCitedReviewSourcesPreserveFixedProvenance(t *testing.T) {
	refs := []ReviewSource{
		{Citation: 1, Kind: "artifact", ID: 41, Version: 3, Role: "reference"},
		{Citation: 2, Kind: "artifact", ID: 41, Version: 2},
		{Citation: 3, Kind: "artifact", ID: 22, Version: 1, Representation: "excerpt", Range: &contextmanager.ByteRange{Start: 2, End: 9}, Output: &contextmanager.FixedOutputRef{ExecutionID: 8, Role: "stdout", Ordinal: 0}},
	}
	ledger, err := json.Marshal(refs)
	if err != nil {
		t.Fatal(err)
	}
	draft := agentruntime.ExportDecision{References: []int{3}, Statements: []agentruntime.ResearchStatement{{Refs: []int{1, 3}}}}
	got, ok := citedReviewSources(ledger, draft, 3)
	if !ok || !reflect.DeepEqual(got, []ReviewSource{refs[0], refs[2]}) {
		t.Fatalf("cited sources: %+v, ok=%t", got, ok)
	}
}

// Even an uncited ledger entry must have a valid identity, version and ordinal.
func TestReviewRejectsInvalidSourceLedger(t *testing.T) {
	draft := agentruntime.ExportDecision{References: []int{1}}
	for _, tc := range []struct {
		name, ledger string
		count        int
	}{
		{"malformed", "{", 1},
		{"empty", "[]", 0},
		{"missing member", `[{"citation_index":1,"kind":"material","id":"1","version":1}]`, 2},
		{"uncited member repeated ordinal", `[{"citation_index":1,"kind":"material","id":"1","version":1},{"citation_index":1,"kind":"material","id":"2","version":1}]`, 2},
		{"no version", `[{"citation_index":1,"kind":"artifact","id":"1"}]`, 1},
		{"no identity", `[{"citation_index":1,"kind":"artifact","version":1}]`, 1},
		{"no kind", `[{"citation_index":1,"id":"1","version":1}]`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := citedReviewSources([]byte(tc.ledger), draft, tc.count); ok || got != nil {
				t.Fatalf("invalid ledger returned %+v, ok=%t", got, ok)
			}
		})
	}
}

func TestReviewLedgerSourceCountBoundary(t *testing.T) {
	refs := make([]ReviewSource, 17)
	for i := range refs {
		refs[i] = ReviewSource{Citation: i + 1, Kind: "material", ID: int64(i + 1), Version: 1}
	}
	for _, n := range []int{16, 17} {
		body, err := json.Marshal(refs[:n])
		if err != nil {
			t.Fatal(err)
		}
		got, ok := citedReviewSources(body, agentruntime.ExportDecision{References: []int{n}}, n)
		if n == 16 && (!ok || len(got) != 1 || got[0].Citation != n) {
			t.Fatalf("last in-range citation lost: %+v", got)
		}
		if n == 17 && (ok || got != nil) {
			t.Fatal("over-limit ledger accepted")
		}
	}
}

// Checkpoints created before the per-tool map retain their two known fences.
// A recorded per-tool fence takes precedence, including its declaration digest.
func TestCheckpointSelectsRecordedFixtureFence(t *testing.T) {
	fallback := execution.FixtureFence{Member: 1, Tool: 2, Execution: 3, Deployment: "old"}
	structure := execution.FixtureFence{Member: 4, Tool: 5, Execution: 6, Deployment: "structure"}
	recorded := structure
	recorded.Declaration = "changed"
	r := run{checkpoint: checkpoint{Fence: fallback, StructureFence: &structure}}
	if r.fixtureFence(r1fixture.ToolBStructure) != structure || r.fixtureFence("counter") != fallback {
		t.Fatal("legacy checkpoint lost a fence")
	}
	r.Fences = map[string]execution.FixtureFence{r1fixture.ToolBStructure: recorded}
	if r.fixtureFence(r1fixture.ToolBStructure) != recorded || r.fixtureFence("counter") != fallback {
		t.Fatal("recorded fence did not survive lookup")
	}
}
