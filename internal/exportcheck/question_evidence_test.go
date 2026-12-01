package exportcheck

import (
	"encoding/json"
	"errors"
	"testing"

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
