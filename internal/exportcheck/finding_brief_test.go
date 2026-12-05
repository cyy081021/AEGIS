package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

// A worker assigned to check a finding has to see what the finding asserts and
// what it rests on. It used to see only the title, question and identity, so it
// could not say whether the saved evidence supports the saved claim.
func TestFindingBriefCarriesTheClaimAndItsSavedEvidence(t *testing.T) {
	r := run{
		plan: Plan{FindingsContract: FindingAssessmentContractV2, RevisionContract: ResearchRevisionContract},
		checkpoint: checkpoint{ModelFindings: []ModelFinding{{
			Contract: FindingAssessmentContractV2,
			Assessment: FindingAssessment{
				QuestionKey: "q-1", Title: "A guest reads a reviewer note", Severity: "medium",
				Impact:     "guest carol received internal_note on document ziuWn92ku3hz9I8T",
				Conditions: []string{"X-Lab-Identity: carol"},
			},
			Record: research.AgentFindingRecord{FindingID: 7, ConclusionVersion: 3, FindingRevision: 2},
			Evidence: []FindingEvidence{
				{Kind: "material", ID: 2, Version: 1},
				{Kind: "observation", ID: 3, Version: 1},
			},
		}}},
		ledger: question.NewLedger(),
	}
	briefs := r.findingBriefs()
	if len(briefs) != 1 {
		t.Fatalf("expected one brief, got %d", len(briefs))
	}
	b := briefs[0]
	if b.Claim == "" || !strings.Contains(b.Claim, "ziuWn92ku3hz9I8T") {
		t.Fatalf("the brief does not carry the claim: %+v", b)
	}
	if len(b.Evidence) != 2 || b.Evidence[1].Kind != "observation" || b.Evidence[1].ID != 3 {
		t.Fatalf("the brief does not carry the saved evidence: %+v", b.Evidence)
	}
	raw, err := json.Marshal(briefs)
	if err != nil {
		t.Fatal(err)
	}
	// A reviewer must not be handed a replayable citation position.
	for _, forbidden := range []string{"citation_index", "source_index", "invocation_id", "snapshot_id"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("the brief leaked a historical locator (%s): %s", forbidden, raw)
		}
	}
}

func TestFindingBriefWithoutFindingsIsEmpty(t *testing.T) {
	r := run{plan: Plan{FindingsContract: FindingAssessmentContractV2}}
	if got := r.findingBriefs(); len(got) != 0 {
		t.Fatalf("expected no briefs, got %+v", got)
	}
}
