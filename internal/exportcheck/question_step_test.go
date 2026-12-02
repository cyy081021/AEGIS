package exportcheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

func runWithObservations() run {
	const snapshot, invocation = 40, 53
	refs := make([]questionCitation, 0, 2)
	for i, id := range []int64{11, 22} {
		digest := strings.Repeat("a", 64)
		refs = append(refs, questionCitation{2*i + 2, question.EvidenceRef{Kind: "observation", ID: id, Version: 1,
			ProjectID: 1, RunID: 3, SnapshotID: snapshot, InvocationID: invocation, SHA256: digest, ExcerptSHA256: digest, Length: 10}})
	}
	return run{
		id:              3,
		questionSources: refs,
		project:         1,
		revision:        3,
		checkpoint: checkpoint{
			GoalLabel: "reduce uncertainty about the pinned target",
			Actions: []Action{
				{Control: "probe_root", State: "observed",
					Observation: &research.ExecutionObservation{ObservationID: 11, SHA256: strings.Repeat("a", 64)}},
				{Control: "compare_roles", State: "rejected"},
				{Control: "compare_roles", State: "observed",
					Observation: &research.ExecutionObservation{ObservationID: 22, SHA256: strings.Repeat("b", 64)}},
			},
		},
		plan: Plan{
			ResultProfile: agentruntime.QuestionProposal,
			MaxCalls:      2,
			MaxExecutions: 2,
		},
	}
}

// Only observations this run actually made can be cited, and each one carries the
// digest a later replay would check against.
func TestObservationRefsListOnlyMadeObservations(t *testing.T) {
	refs := observationRefs(runWithObservations())
	if len(refs) != 2 {
		t.Fatalf("expected two observations, got %d: %+v", len(refs), refs)
	}
	if refs[0].ID != "obs:11" || refs[1].ID != "obs:22" {
		t.Fatalf("identifiers are wrong: %+v", refs)
	}
	if refs[0].Control != "probe_root" || refs[0].Digest != strings.Repeat("a", 64) {
		t.Fatalf("the reference lost its provenance: %+v", refs[0])
	}
}

func proposalStep(t *testing.T, raisedBy string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"schema_version": 1,
		"statement":      "the second identity reads the first identity's document",
		"lenses":         []string{"coverage"},
		"raised_by":      raisedBy,
		"checks":         []string{"reproduce", "exclude"},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func TestAdmitQuestionAcceptsACitedObservation(t *testing.T) {
	admitted, ledger, err := admitQuestion(runWithObservations(), proposalStep(t, "obs:11"))
	if err != nil {
		t.Fatalf("a proposal citing a real observation must be admitted: %v", err)
	}
	if admitted.RaisedBy != "obs:11" || len(admitted.Checks) != 2 {
		t.Fatalf("the question lost its provenance or checks: %+v", admitted)
	}
	if string(admitted.Checks[0].Kind) != "reproduce" || string(admitted.Checks[1].Kind) != "exclude" {
		t.Fatalf("check kinds were not mapped: %+v", admitted.Checks)
	}
	if ledger == nil || len(ledger.Events()) != 1 {
		t.Fatalf("the admitted question must be recorded in an event log")
	}
}

func TestAdmitQuestionRejectsAnUnmadeObservation(t *testing.T) {
	if _, _, err := admitQuestion(runWithObservations(), proposalStep(t, "obs:999")); err == nil {
		t.Fatalf("an observation the run never made must be refused")
	}
}

func TestSpecialistQuestionsShareEvidenceWithoutSharingIdentity(t *testing.T) {
	r := runWithObservations()
	r.plan.DelegationContract = SpecialistDelegationContract
	first, ledger, err := admitQuestion(r, proposalStep(t, "obs:11"))
	if err != nil {
		t.Fatal(err)
	}
	r.ledger = ledger
	raw := strings.Replace(string(proposalStep(t, "obs:11")),
		"the second identity reads the first identity's document", "the response contains an internal identifier", 1)
	second, ledger, err := admitQuestion(r, json.RawMessage(raw))
	if err != nil || first.Key == second.Key || first.RaisedBy != second.RaisedBy || len(ledger.All()) != 2 {
		t.Fatalf("distinct questions from one observation were lost: first=%+v second=%+v error=%v", first, second, err)
	}
	if first.RaisedRef == nil || second.RaisedRef == nil || *first.RaisedRef != *second.RaisedRef {
		t.Fatal("separating question identity changed the evidence identity")
	}
	if _, _, err := admitQuestion(r, proposalStep(t, "obs:11")); err == nil {
		t.Fatal("repeated statement created a duplicate question")
	}
	if _, err := question.Restore(ledger.All(), ledger.Events()); err != nil {
		t.Fatalf("multiple questions sharing evidence did not restore: %v", err)
	}
	legacy, _, err := admitQuestion(runWithObservations(), proposalStep(t, "obs:11"))
	if err != nil || legacy.Key != "obs:11" {
		t.Fatalf("legacy question identity changed: %+v %v", legacy, err)
	}
}

func TestAdmitQuestionRejectsAMalformedProposal(t *testing.T) {
	if _, _, err := admitQuestion(runWithObservations(), json.RawMessage(`{"schema_version":1}`)); err == nil {
		t.Fatalf("a malformed proposal must be refused")
	}
}

// The model cannot answer a question it has not been told how to cite.
func TestProposalRoundMessageCarriesObservations(t *testing.T) {
	message, err := roundMessage(runWithObservations())
	if err != nil {
		t.Fatalf("round message: %v", err)
	}
	for _, want := range []string{`"observations"`, "obs:11", "obs:22", "raised_by", "propose no question"} {
		if !strings.Contains(message, want) {
			t.Fatalf("the message is missing %q: %s", want, message)
		}
	}
	if strings.Contains(message, "available_controls") {
		t.Fatalf("a proposal run must not describe an action space it cannot use")
	}
}

// A round that already carries questions must show them, with the checks they
// still owe, so the next proposal builds on the record instead of restarting.
func TestProposalRoundMessageShowsOpenQuestions(t *testing.T) {
	r := runWithObservations()
	r.ledger = question.NewLedger()
	if _, err := r.ledger.Raise(question.Question{
		Key:       "q-1",
		Statement: "the second identity reads the first document",
		Origin:    question.OriginAgent,
		RaisedBy:  "obs:11",
		RaisedRef: &r.questionSources[0].ref,
		Checks: []question.Check{
			{Kind: question.CheckReproduce},
			{Kind: question.CheckExclude},
		},
	}); err != nil {
		t.Fatalf("raise: %v", err)
	}
	// A question is admitted with every check pending; evidence is recorded
	// afterwards, through the protocol.
	if _, err := r.ledger.Record("q-1", question.Check{
		Kind: question.CheckReproduce, Evidence: "obs:11", Outcome: question.Supports, Basis: "two runs agree",
		Ref: &r.questionSources[0].ref,
	}, r.questionSources[0].ref); err != nil {
		t.Fatalf("record: %v", err)
	}
	message, err := roundMessage(r)
	if err != nil {
		t.Fatalf("round message: %v", err)
	}
	for _, want := range []string{`"questions"`, "q-1", "exclude"} {
		if !strings.Contains(message, want) {
			t.Fatalf("the message is missing %q: %s", want, message)
		}
	}
	if strings.Contains(message, `"reproduce"`) {
		t.Fatalf("a completed check must not be offered as pending: %s", message)
	}
}

// A real run proposed a falsifiable question, the invocation succeeded, and yet
// no question reached the ledger and nothing was logged. This drives that exact
// draft through the same two steps the run uses.
func TestFrozenProposalAdmissionOutcome(t *testing.T) {
	path := filepath.Join("..", "..", "work", "shared-reports-live-007", "rounds", "round-01.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("frozen turn not available: %v", err)
	}
	var receipt struct {
		Invocation struct {
			Raw string `json:"raw_result"`
		} `json:"invocation_receipt"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(receipt.Invocation.Raw), &envelope); err != nil || len(envelope.Choices) != 1 {
		t.Fatalf("decode envelope: %v", err)
	}
	step, err := agentruntime.ValidateResearchStepRaw([]byte(envelope.Choices[0].Message.Content))
	if err != nil {
		t.Fatalf("the frozen draft does not validate as a research step: %v", err)
	}
	if step.Kind != agentruntime.StepPropose || step.Proposal == nil {
		t.Fatalf("the frozen draft is %s, not a proposal", step.Kind)
	}
	rawProposal, err := proposalBlockJSON(step.Proposal)
	if err != nil {
		t.Fatalf("re-encoding the proposal block failed: %v", err)
	}
	r := run{id: 3, project: 2, revision: 12, actor: "owner"}
	r.plan.QuestionSourcesContract = FixedSourceQuestionsContract
	r.plan.ResultProfile = "research-step"
	admitted, _, err := admitQuestion(r, rawProposal)
	if err != nil {
		t.Logf("admission returned an error, which the run would have logged: %v", err)
		return
	}
	t.Logf("admitted key=%q statement=%q", admitted.Key, admitted.Statement)
	if admitted.Key == "" {
		t.Fatalf("admission returned no question and no error, which is the silent drop")
	}
}
