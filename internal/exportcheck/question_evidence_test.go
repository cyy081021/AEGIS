package exportcheck

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func TestQuestionLedgerKeepsOriginalWhenCitationIsReassigned(t *testing.T) {
	rows := runWithObservations().questionSources
	first, batch, err := resolveQuestionCitation([]questionCitation{{3, rows[0].ref}}, "3")
	if err != nil {
		t.Fatal(err)
	}
	ledger := question.NewLedger()
	event, err := question.Admit(ledger, question.Proposal{
		Statement: "Which source supplied the measured byte count?",
		RaisedBy:  observationLabel(first.ID), RaisedRef: first, Checks: []question.CheckKind{question.CheckReproduce},
	}, batch)
	if err != nil {
		t.Fatal(err)
	}
	next := rows[1].ref
	next.SnapshotID++
	next.InvocationID++
	other, _, err := resolveQuestionCitation([]questionCitation{{3, next}}, "3")
	if err != nil || other.ID == first.ID {
		t.Fatalf("expected a different object at citation 3: %+v, %v", other, err)
	}
	restored, err := question.Restore(ledger.All(), ledger.Events())
	if err != nil {
		t.Fatal(err)
	}
	q, ok := restored.Get(event.QuestionKey)
	if !ok || q.RaisedRef == nil || *q.RaisedRef != *first {
		t.Fatalf("the historical question now points at a different source: %+v", q)
	}
}

func TestBriefMarksLegacyEvidenceWithoutChangingItsRecordedDecision(t *testing.T) {
	archived := question.Question{
		Key: "sample", Statement: "What was the recorded byte count?", State: question.Answered, RaisedBy: "obs:3",
		Checks: []question.Check{{Kind: question.CheckReproduce, Evidence: "obs:3", Outcome: question.Supports}},
	}
	ledger, err := question.Restore([]question.Question{archived}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := questionBriefs(ledger)
	if len(rows) != 1 || rows[0].State != string(question.Answered) || !rows[0].LegacyLabelOnly ||
		len(rows[0].Pending) != 0 || len(rows[0].LabelOnlyChecks) != 1 || rows[0].LabelOnlyChecks[0] != string(question.CheckReproduce) {
		t.Fatalf("the old decision or provenance class changed: %+v", rows)
	}
	fixed := runWithObservations().questionSources[0].ref
	bound := archived
	bound.RaisedBy = observationLabel(fixed.ID)
	bound.RaisedRef = &fixed
	bound.Checks = []question.Check{{Kind: question.CheckReproduce, Evidence: "obs:11", Ref: &fixed, Outcome: question.Supports}}
	boundLedger, err := question.Restore([]question.Question{bound}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(questionBriefs(boundLedger))
	if err != nil || string(raw) != `[{"key":"sample","statement":"What was the recorded byte count?","state":"answered"}]` {
		t.Fatalf("ordinary bound record's wire format changed: %s, %v", raw, err)
	}
}

func TestStoredCheckRequiresNewAuditEvidenceToChange(t *testing.T) {
	r := runWithObservations()
	oldRef := r.questionSources[0].ref
	nextRef := oldRef
	nextRef.InvocationID++
	old := question.Check{Kind: question.CheckReproduce, Ref: &oldRef, Evidence: "obs:11", Outcome: question.Supports, Basis: "observed"}
	next := old
	next.Ref, next.Outcome, next.Basis = &nextRef, question.Inconclusive, "premise not established"
	stored, _ := question.EncodeChecks([]question.Check{old})
	incoming, _ := question.EncodeChecks([]question.Check{next})
	if _, err := mergeChecks(stored, incoming); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("unlogged edit accepted: %v", err)
	}
	event := question.Event{Kind: question.EventChecked, Check: next.Kind, CausedBy: next.Evidence, Outcome: next.Outcome, Reason: next.Basis, EvidenceRef: next.Ref}
	merged, err := mergeChecks(stored, incoming, event)
	if err != nil || string(merged) != string(incoming) {
		t.Fatalf("new audited check: %s %v", merged, err)
	}
	if _, err := mergeChecks(stored, []byte("[]")); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("recorded check disappeared: %v", err)
	}
}

func TestQuestionEvidenceUsesDeliveredObservationBytes(t *testing.T) {
	const label = "样本 A: stdout 35 bytes"
	const stdout = "{\"count\":7}"
	const excerpt = "stdout 35"
	start := int64(len("样本 A: "))
	parent := contextmanager.FixedSourceParent{Kind: "artifact", ID: 19, Version: 2, SHA256: workflow.SHA256(stdout)}
	source := contextmanager.ResolvedFixedSource{FixedSourceV2: sourcePin("observation", 41, 1, "label", int64(len(label)), workflow.SHA256(label)),
		Content: excerpt, Lineage: []contextmanager.FixedSourceParent{parent}}
	source.Range = &contextmanager.ByteRange{Start: start, End: start + int64(len(excerpt))}
	source.ExcerptSHA256 = workflow.SHA256(excerpt)
	r := run{id: 9, project: 7, checkpoint: checkpoint{Actions: []Action{{State: "observed", Observation: &research.ExecutionObservation{
		ObservationID: 41, ArtifactID: 19, ArtifactVersion: 2, SHA256: workflow.SHA256(stdout), Label: label}}}}}
	turn := Round{ID: 51, Snapshot: 33}
	entries := []contextmanager.ResearchCitation{{Index: 3, Source: source}}
	citations, err := observationEvidence(r, turn, entries)
	if err != nil {
		t.Fatal(err)
	}
	ref, _, err := resolveQuestionCitation(citations, "3")
	if err != nil || ref.Offset != start || ref.Length != int64(len(excerpt)) || ref.SHA256 != workflow.SHA256(label) ||
		ref.ExcerptSHA256 != workflow.SHA256(excerpt) || ref.ID != 41 || ref.Version != 1 || ref.InvocationID != turn.ID {
		t.Fatalf("wrong receipt: %+v %v", ref, err)
	}
	before := *ref
	entries[0].Index = 1
	again, err := observationEvidence(r, Round{ID: 58, Snapshot: 47}, entries)
	if err != nil {
		t.Fatal(err)
	}
	fresh, _, err := resolveQuestionCitation(again, "1")
	if err != nil || fresh.ID != before.ID || fresh.SnapshotID != 47 || fresh.InvocationID != 58 || *ref != before {
		t.Fatalf("round-local mapping: old=%+v new=%+v err=%v", ref, fresh, err)
	}
	if _, _, err := resolveQuestionCitation(again, "3"); err == nil {
		t.Fatal("stale ordinal accepted")
	}
	// The application's actual binding changes delivery IDs and citation numbers,
	// not the observation bytes. Re-delivery must not overwrite a completed check.
	ledger := question.NewLedger()
	if _, err := ledger.Raise(question.Question{Key: "redelivery", Statement: "claim", Origin: question.OriginAgent,
		RaisedBy: "obs:41", RaisedRef: ref, Checks: []question.Check{{Kind: question.CheckAttribute}, {Kind: question.CheckExclude}}}); err != nil {
		t.Fatal(err)
	}
	check := question.Check{Kind: question.CheckAttribute, Evidence: "obs:41", Ref: ref, Outcome: question.Supports, Basis: "observed"}
	if _, err := ledger.Record("redelivery", check, *ref); err != nil {
		t.Fatal(err)
	}
	check.Ref = fresh
	if _, err := ledger.Record("redelivery", check, *fresh); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("application-bound re-delivery repeated a completed check: %v", err)
	}
	stored, _ := ledger.Get("redelivery")
	if len(ledger.Events()) != 2 || *stored.Checks[0].Ref != before {
		t.Fatal("re-delivery rewrote the first receipt or added an event")
	}
	if _, _, err := resolveQuestionCitation(append(citations, citations...), "obs:41"); err == nil {
		t.Fatal("ambiguous locator accepted")
	}
	if _, err := observationEvidence(r, turn, nil); !errors.Is(err, platform.ErrConflict) {
		t.Fatal("missing delivery", err)
	}
	for _, change := range []func(*contextmanager.ResolvedFixedSource){
		func(s *contextmanager.ResolvedFixedSource) { s.OriginalSHA256 = parent.SHA256 },
		func(s *contextmanager.ResolvedFixedSource) { s.Content = "other" },
		func(s *contextmanager.ResolvedFixedSource) { s.Version++ },
		func(s *contextmanager.ResolvedFixedSource) { s.Range = nil },
		func(s *contextmanager.ResolvedFixedSource) { s.Representation = "metadata" },
		func(s *contextmanager.ResolvedFixedSource) { s.Lineage = nil },
		func(s *contextmanager.ResolvedFixedSource) {
			s.Lineage = []contextmanager.FixedSourceParent{{Kind: "artifact", ID: 19, Version: 3, SHA256: parent.SHA256}}
		},
	} {
		changed := source
		change(&changed)
		if _, err := observationEvidence(r, turn, []contextmanager.ResearchCitation{{Index: 3, Source: changed}}); !errors.Is(err, platform.ErrConflict) {
			t.Fatalf("accepted invalid receipt: %+v / %v", changed, err)
		}
	}
}

func originalFixedSource(kind string, id int64, index int, body string) contextmanager.ResearchCitation {
	source := contextmanager.ResolvedFixedSource{
		FixedSourceV2: contextmanager.FixedSourceV2{
			Kind: kind, ID: id, Version: 2, Origin: "explicit", Role: "manual",
			Representation: "original_excerpt", OriginalSHA256: workflow.SHA256("whole source"),
			Range:         &contextmanager.ByteRange{Start: 4, End: 4 + int64(len(body))},
			ExcerptSHA256: workflow.SHA256(body),
		},
		ByteLength: 100, Content: body,
	}
	return contextmanager.ResearchCitation{Index: index, Source: source}
}

func TestFixedMaterialQuestionSourcesAreOptInAndByteBound(t *testing.T) {
	const excerpt = "reported value 17"
	r := run{id: 9, project: 7}
	r.plan.QuestionSourcesContract = FixedSourceQuestionsContract
	turn := Round{ID: 51, Snapshot: 33}
	delivered := []contextmanager.ResearchCitation{
		originalFixedSource("material", 41, 2, excerpt),
		originalFixedSource("artifact", 42, 4, excerpt),
		originalFixedSource("material", 43, 5, excerpt),
	}
	delivered[2].Source.Representation = "metadata"
	delivered = append(delivered, originalFixedSource("material", 44, 6, excerpt))
	delivered[3].Source.Representation = "converted_text"
	delivered = append(delivered, originalFixedSource("artifact", 45, 7, excerpt))
	delivered[4].Source.SignedReference = &contextmanager.SignedReference{}

	got, err := questionEvidenceForDecision(r, turn, delivered, agentruntime.QuestionProposal)
	if err != nil || len(got) != 2 {
		t.Fatalf("opted proposal should accept only two original byte sources: %+v, %v", got, err)
	}
	for i, want := range []struct {
		kind string
		id   int64
		idx  int
	}{{"material", 41, 2}, {"artifact", 42, 4}} {
		ref := got[i].ref
		if got[i].index != want.idx || ref.Kind != want.kind || ref.ID != want.id || ref.Version != 2 ||
			ref.Offset != 4 || ref.Length != int64(len(excerpt)) || ref.ProjectID != r.project || ref.RunID != r.id ||
			ref.SnapshotID != turn.Snapshot || ref.InvocationID != turn.ID ||
			ref.SHA256 != workflow.SHA256("whole source") || ref.ExcerptSHA256 != workflow.SHA256(excerpt) {
			t.Fatalf("wrong exact source binding: %+v", got[i])
		}
	}

	legacy, err := questionEvidenceForDecision(run{id: 9, project: 7}, turn, delivered, agentruntime.QuestionProposal)
	if err != nil || len(legacy) != 0 {
		t.Fatalf("unopted proposal path gained material sources: %+v, %v", legacy, err)
	}
	checked, err := questionEvidenceForDecision(r, turn, delivered, agentruntime.QuestionCheck)
	if err != nil || len(checked) != 0 {
		t.Fatalf("check path gained material sources: %+v, %v", checked, err)
	}
}

func TestFixedMaterialQuestionSourceRejectsMalformedOriginalExcerpt(t *testing.T) {
	r := run{id: 9, project: 7}
	turn := Round{ID: 51, Snapshot: 33}
	for name, mutate := range map[string]func(*contextmanager.ResolvedFixedSource){
		"missing range":         func(s *contextmanager.ResolvedFixedSource) { s.Range = nil },
		"reversed range":        func(s *contextmanager.ResolvedFixedSource) { s.Range = &contextmanager.ByteRange{Start: 8, End: 4} },
		"range past source":     func(s *contextmanager.ResolvedFixedSource) { s.Range = &contextmanager.ByteRange{Start: 4, End: 101} },
		"wrong range length":    func(s *contextmanager.ResolvedFixedSource) { s.Range = &contextmanager.ByteRange{Start: 4, End: 5} },
		"wrong excerpt digest":  func(s *contextmanager.ResolvedFixedSource) { s.ExcerptSHA256 = strings.Repeat("b", 64) },
		"wrong original digest": func(s *contextmanager.ResolvedFixedSource) { s.OriginalSHA256 = "bad" },
	} {
		t.Run(name, func(t *testing.T) {
			entry := originalFixedSource("material", 41, 2, "reported value 17")
			mutate(&entry.Source)
			if _, err := fixedMaterialEvidence(r, turn, []contextmanager.ResearchCitation{entry}); !errors.Is(err, platform.ErrConflict) && !errors.Is(err, platform.ErrInvalid) {
				t.Fatalf("malformed source was not rejected: %v", err)
			}
		})
	}
}

func TestQuestionCitationLabelsDoNotAliasMaterialIDsAsObservations(t *testing.T) {
	material := questionCitation{2, question.EvidenceRef{Kind: "material", ID: 41}}
	observation := questionCitation{3, question.EvidenceRef{Kind: "observation", ID: 41}}
	ref, _, err := resolveQuestionCitation([]questionCitation{material, observation}, "obs:41")
	if err != nil || ref.Kind != "observation" {
		t.Fatalf("observation locator aliased a material ID: %+v, %v", ref, err)
	}
	ref, _, err = resolveQuestionCitation([]questionCitation{material, observation}, "material:41")
	if err != nil || ref.Kind != "material" {
		t.Fatalf("typed material locator did not resolve: %+v, %v", ref, err)
	}
	if _, _, err = resolveQuestionCitation([]questionCitation{{2, question.EvidenceRef{Kind: "material", ID: 41}}}, "obs:41"); err == nil {
		t.Fatal("obs locator was accepted for a material with the same numeric ID")
	}
}

func TestMaterialBasedQuestionAdmissionPersistsExactDeliveredReference(t *testing.T) {
	r := run{id: 9, project: 7}
	r.plan.QuestionSourcesContract = FixedSourceQuestionsContract
	turn := Round{ID: 51, Snapshot: 33}
	items, err := questionEvidenceForDecision(r, turn,
		[]contextmanager.ResearchCitation{originalFixedSource("material", 41, 2, "reported value 17")},
		agentruntime.QuestionProposal)
	if err != nil || len(items) != 1 {
		t.Fatalf("material proposal source unavailable: %+v, %v", items, err)
	}
	r.questionSources = items
	proposal := proposalStep(t, "2")
	admitted, ledger, err := admitQuestion(r, proposal)
	if err != nil {
		t.Fatalf("material-grounded question rejected: %v", err)
	}
	if admitted.RaisedBy != "material:41" || admitted.RaisedRef == nil || admitted.RaisedRef.Kind != "material" ||
		admitted.RaisedRef.InvocationID != turn.ID || admitted.RaisedRef.SnapshotID != turn.Snapshot {
		t.Fatalf("material source provenance was not retained: %+v", admitted)
	}
	restored, err := question.Restore(ledger.All(), ledger.Events())
	if err != nil {
		t.Fatalf("material question did not restore: %v", err)
	}
	stored, ok := restored.Get(admitted.Key)
	if !ok || stored.RaisedRef == nil || *stored.RaisedRef != *admitted.RaisedRef {
		t.Fatalf("restored question lost original source binding: %+v", stored)
	}
}

// A number the model was shown, but which this action cannot use, must not be
// reported as a source that was never delivered: the first sends the reader to
// fix delivery, the second tells them to pick another citation.
func TestCitationRejectionNamesTheRealProblem(t *testing.T) {
	r := run{deliveredKinds: map[int]string{1: "execution_output", 3: "material"}}
	if got := contractReason(r.citationRejection("1")); got != "ledger_citation_not_usable_for_action" {
		t.Fatalf("a delivered but unusable source was reported as %s", got)
	}
	if got := contractReason(r.citationRejection("9")); got != "ledger_citation_not_delivered" {
		t.Fatalf("an undelivered index was reported as %s", got)
	}
	if got := contractReason(r.citationRejection("material:3")); got != "ledger_citation_not_delivered" {
		t.Fatalf("a label that did not resolve was reported as %s", got)
	}
}
