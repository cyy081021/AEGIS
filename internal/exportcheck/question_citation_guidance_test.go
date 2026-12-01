package exportcheck

import (
	"strconv"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func guidanceFixture() (run, []contextmanager.ResearchCitation) {
	const label, stdout = "catalog completed", "private object 17"
	o := &research.ExecutionObservation{ObservationID: 41, ArtifactID: 19, ArtifactVersion: 2,
		SHA256: workflow.SHA256(stdout), Label: label}
	r := run{id: 9, project: 7, checkpoint: checkpoint{Actions: []Action{{State: "observed", ExecutionID: 22, Observation: o}}}}
	r.plan.QuestionSourcesContract = FixedSourceQuestionsContract
	obs := contextmanager.ResolvedFixedSource{FixedSourceV2: sourcePin("observation", 41, 1, "catalog-observation", int64(len(label)), workflow.SHA256(label)),
		Content: label, Lineage: []contextmanager.FixedSourceParent{{Kind: "artifact", ID: 19, Version: 2, SHA256: o.SHA256}}}
	out := contextmanager.ResolvedFixedSource{FixedSourceV2: sourcePin("execution_output", 19, 2, "catalog-stdout", int64(len(stdout)), o.SHA256),
		Content: stdout, Output: &contextmanager.FixedOutputRef{ExecutionID: 22}}
	sources := []contextmanager.ResearchCitation{{Index: 1, Source: out}, {Index: 2, Source: obs}, originalFixedSource("material", 71, 3, "only owners may read private objects")}
	return r, sources
}

func TestQuestionCitationGuidanceMatchesActualAdmissionAfterRenumbering(t *testing.T) {
	r, sources := guidanceFixture()
	for _, index := range []int{3, 7} {
		sources[2].Index = index
		guidance, err := questionCitationGuidance(r, sources)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(guidance, `1 (execution_output): cannot raise a question; use "obs:41" (citation 2)`) ||
			!strings.Contains(guidance, `2 (observation): raised_by="obs:41"`) {
			t.Fatalf("missing usable observation mapping: %s", guidance)
		}
		items, err := questionEvidenceForDecision(r, Round{ID: 51, Snapshot: 33}, sources, agentruntime.QuestionProposal)
		if err != nil {
			t.Fatal(err)
		}
		r.questionSources = items
		for _, locator := range []string{"obs:41", "2", strconv.Itoa(index)} {
			if _, _, err := admitQuestion(r, proposalStep(t, locator)); err != nil {
				t.Fatalf("advertised source %s was rejected: %v", locator, err)
			}
		}
		if _, _, err := admitQuestion(r, proposalStep(t, "1")); err == nil {
			t.Fatal("stdout became an admissible question source")
		}
		if index == 7 {
			if strings.Contains(guidance, `raised_by="3"`) {
				t.Fatal("guidance retained the old material number")
			}
			if _, _, err := admitQuestion(r, proposalStep(t, "3")); err == nil {
				t.Fatal("old material number still admitted")
			}
		}
	}
}

func TestQuestionCitationGuidanceHonorsContractAndSourceValidation(t *testing.T) {
	r, sources := guidanceFixture()
	r.plan.QuestionSourcesContract = ""
	guide, err := questionCitationGuidance(r, sources)
	if err != nil || !strings.Contains(guide, "3 (material): cannot raise a question") {
		t.Fatalf("material opt-in was ignored: %s, %v", guide, err)
	}
	r.plan.QuestionSourcesContract = FixedSourceQuestionsContract
	sources[2].Source.SignedReference = &contextmanager.SignedReference{}
	guide, err = questionCitationGuidance(r, sources)
	if err != nil || !strings.Contains(guide, "3 (material): cannot raise a question") {
		t.Fatalf("signed reference was advertised as an ordinary source: %s, %v", guide, err)
	}
	sources[2].Source.SignedReference = nil
	sources[2].Source.ExcerptSHA256 = strings.Repeat("b", 64)
	if _, err := questionCitationGuidance(r, sources); err == nil {
		t.Fatal("corrupt material produced affirmative guidance")
	}
	if _, err := questionEvidenceForDecision(r, Round{ID: 51, Snapshot: 33}, sources, agentruntime.QuestionProposal); err == nil {
		t.Fatal("corrupt material passed admission")
	}
	r, sources = guidanceFixture()
	r.Actions[0].State = "pending"
	if _, err := questionCitationGuidance(r, sources); err == nil {
		t.Fatal("uncommitted observation produced guidance")
	}
	r, sources = guidanceFixture()
	if _, err := questionCitationGuidance(r, sources[2:]); err == nil {
		t.Fatal("missing observation was silently advertised")
	}
	if _, err := questionEvidenceForDecision(r, Round{ID: 0, Snapshot: 33}, sources, agentruntime.QuestionProposal); err == nil {
		t.Fatal("source-only validation weakened invocation binding")
	}
}
