package exportcheck

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
)

func stateViewLedger(t *testing.T) *question.Ledger {
	t.Helper()
	digest := strings.Repeat("a", 64)
	raised := question.EvidenceRef{
		Kind: "material", ID: 77, Version: 3, Offset: 0, Length: 12,
		ProjectID: 1, RunID: 5, SnapshotID: 21, InvocationID: 34,
		SHA256: digest, ExcerptSHA256: digest,
	}
	checked := question.EvidenceRef{
		Kind: "observation", ID: 81, Version: 1, Offset: 0, Length: 7,
		ProjectID: 1, RunID: 5, SnapshotID: 25, InvocationID: 38,
		SHA256: digest, ExcerptSHA256: digest,
	}
	ledger, err := question.Restore([]question.Question{
		{
			Key: "q-bound", Statement: "The output has the stated property.", Origin: question.OriginAgent,
			RaisedBy: "material:77", RaisedRef: &raised, State: question.Refuted,
			Checks: []question.Check{
				{Kind: question.CheckReproduce, Evidence: "obs:81", Ref: &checked,
					Outcome: question.Contradicts, Basis: "The output differs."},
				{Kind: question.CheckExclude},
			},
		},
		{
			Key: "q-label-only", Statement: "A legacy label has no bound evidence.", Origin: question.OriginAgent,
			RaisedBy: "old label", State: question.Open,
			Checks: []question.Check{{Kind: question.CheckAttribute, Evidence: "obs:999", Outcome: question.Supports}},
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return ledger
}

func TestQuestionBriefsAtVersionPreservesLegacyWire(t *testing.T) {
	ledger := stateViewLedger(t)
	const want = `[{"key":"q-bound","statement":"The output has the stated property.","state":"refuted","pending_checks":["exclude"]},{"key":"q-label-only","statement":"A legacy label has no bound evidence.","state":"open","legacy_label_only":true,"label_only_checks":["attribute"]}]`
	for _, version := range []int{0, 1} {
		raw, err := json.Marshal(questionBriefsAtVersion(ledger, version))
		if err != nil || string(raw) != want {
			t.Fatalf("version %d changed historical question wire: %s, %v", version, raw, err)
		}
	}
	// The legacy wrapper remains the byte-for-byte source of the old format.
	oldRaw, err := json.Marshal(questionBriefs(ledger))
	if err != nil || string(oldRaw) != want {
		t.Fatalf("legacy wrapper changed: %s, %v", oldRaw, err)
	}
}

func TestQuestionBriefsAtVersion2MapsBoundCompletedChecksOnly(t *testing.T) {
	ledger := stateViewLedger(t)
	briefs := questionBriefsAtVersion(ledger, 2)
	if len(briefs) != 2 {
		t.Fatalf("got %d questions", len(briefs))
	}
	bound := briefs[0]
	if bound.RaisedSource == nil || bound.RaisedSource.Kind != "material" || bound.RaisedSource.ID != 77 || bound.RaisedSource.Version != 3 {
		t.Fatalf("raised source identity missing or changed: %+v", bound.RaisedSource)
	}
	if len(bound.CompletedChecks) != 1 || bound.CompletedChecks[0] != (CompletedQuestionCheck{
		Check: string(question.CheckReproduce), Outcome: string(question.Contradicts), Evidence: "obs:81",
	}) {
		t.Fatalf("completed check or refuted state was not mapped exactly: %+v", bound)
	}
	if len(bound.Pending) != 1 || bound.Pending[0] != string(question.CheckExclude) {
		t.Fatalf("refuted question lost pending checks: %+v", bound.Pending)
	}
	legacy := briefs[1]
	if legacy.RaisedSource != nil || len(legacy.CompletedChecks) != 0 || len(legacy.LabelOnlyChecks) != 1 {
		t.Fatalf("label-only history was promoted to verified evidence: %+v", legacy)
	}
	raw, err := json.Marshal(briefs)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"invocation_id", "snapshot_id", "citation_index", "source_index", "\"invocation\"", "\"snapshot\""} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("version 2 leaked a private or historical locator (%s): %s", forbidden, raw)
		}
	}
}

func TestValidateResearchStateVersion(t *testing.T) {
	for _, version := range []int{0, 1} {
		if err := (Plan{ResearchStateVersion: version}).validateResearchState(); err != nil {
			t.Fatalf("legacy version %d rejected: %v", version, err)
		}
	}
	valid := Plan{ResearchStateVersion: 2, ResultProfile: agentruntime.ResearchStep, QuestionSourcesContract: FixedSourceQuestionsContract}
	if err := valid.validateResearchState(); err != nil {
		t.Fatalf("valid v2 plan rejected: %v", err)
	}
	for _, invalid := range []Plan{
		{ResearchStateVersion: 2, ResultProfile: agentruntime.QuestionCheck, QuestionSourcesContract: FixedSourceQuestionsContract},
		{ResearchStateVersion: 2, ResultProfile: agentruntime.ResearchStep},
		{ResearchStateVersion: 3, ResultProfile: agentruntime.ResearchStep, QuestionSourcesContract: FixedSourceQuestionsContract},
	} {
		if err := invalid.validateResearchState(); err == nil || !errors.Is(err, platform.ErrInvalid) {
			t.Fatalf("invalid state contract accepted: %+v, %v", invalid, err)
		}
	}
}

func TestQuestionStateGuidanceOnlyForOptedInFindingRuns(t *testing.T) {
	legacy := run{}
	if got := questionStateGuidance(legacy); got != "" {
		t.Fatalf("legacy run got additional guidance: %q", got)
	}
	optedIn := run{plan: Plan{ResearchStateVersion: 2, FindingsContract: FindingAssessmentContractV2}}
	got := questionStateGuidance(optedIn)
	for _, required := range []string{"raised_source", "completed_checks[].evidence", "Pending checks are not evidence", "actual output or material", "do not save the finding"} {
		if !strings.Contains(got, required) {
			t.Fatalf("v2 guidance missing %q: %s", required, got)
		}
	}
}
