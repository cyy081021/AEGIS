package exportcheck

import (
	"context"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func TestFixedReviewRetainsOnlyDeclaredSampleInputs(t *testing.T) {
	// No next invocation. Preserve the binding without claiming any delivery.
	for _, role := range []string{"test-input", "fixture-input", "program", "protocol"} {
		in := bind(role, 12)
		r := run{}
		r.Actions = []Action{{Ordinal: 1, State: "admitted", Inputs: []workflow.ArtifactBinding{bind("program", 1), in}}}
		records := recordedActions(r.Actions)
		if err := (&Service{}).linkReviewFollowups(context.Background(), nil, r, records); err != nil {
			t.Fatal(err)
		}
		got := records[0].Input
		want := role == "test-input" || role == "fixture-input"
		if (got != nil) != want || (got != nil && *got != in) || records[0].Followup != nil {
			t.Errorf("role %q, input %+v, followup %+v", role, got, records[0].Followup)
		}
	}
}

func TestReviewStopsWithOnlyTheAcceptedEvidenceRequest(t *testing.T) {
	r := run{state: "needs_evidence"}
	r.id, r.ConversationID, r.Reason = 9, 55, "model_requested_evidence"
	last := Round{ID: 81, ConversationID: 55, Snapshot: 16, State: "succeeded",
		Action: "request_evidence", Rationale: "Need a count.\n# heading", Unresolved: []string{"<missing>"}}
	r.Invocations = []Round{last}
	req := r.evidenceRequest()
	if req == nil || req.InvocationID != 81 || req.Rationale != last.Rationale {
		t.Fatalf("missing accepted request: %+v", req)
	}
	text, err := RenderReviewReport(ReviewBrief{Run: r.summary(), ContractVersion: 1, EvidenceRequest: req})
	if err != nil || !strings.Contains(text, "本次没有已登记的操作") || !strings.Contains(text, "Need a count") ||
		!strings.Contains(text, "&lt;missing&gt;") || strings.Contains(text, "\n# heading") {
		t.Fatalf("wrong stop report %v %s", err, text)
	}
	for _, alter := range []func(*run, *Round){
		func(r *run, _ *Round) { r.state = "finished" },
		func(r *run, _ *Round) { r.Reason = "draft_finished_with_open_conditions" },
		func(_ *run, n *Round) { n.State = "invalid_output" },
		func(_ *run, n *Round) { n.Action = "finish" },
		func(_ *run, n *Round) { n.Delegation = 1 },
		func(_ *run, n *Round) { n.ConversationID++ },
	} {
		copyRun, newer := r, last
		alter(&copyRun, &newer)
		copyRun.Invocations = []Round{last, newer}
		if copyRun.evidenceRequest() != nil {
			t.Fatal("an earlier or unaccepted request escaped")
		}
	}
}

func TestReviewFollowupRequiresTheExecutedOutput(t *testing.T) {
	data, stdout := "two inputs\n", "private output\n"
	in := contextmanager.ArtifactBinding{Kind: "artifact", ID: 8, Version: 3, SHA256: workflow.SHA256(data), Role: "fixture-input"}
	action := Action{Ordinal: 1, InvocationID: 1001, ExecutionID: 40, State: "observed", Control: "sample",
		Observation: &research.ExecutionObservation{ObservationID: 2, ArtifactID: 11, ArtifactVersion: 2,
			ByteLength: int64(len(stdout)), SHA256: workflow.SHA256(stdout)}}
	current := Round{ID: 1001, Action: "sample", State: "succeeded"}
	next := Round{ID: 1709, State: "succeeded", Snapshot: 60, Judgment: "pending", Action: "request_evidence", References: []int{2}}
	sample := func() []contextmanager.ResearchCitation {
		return []contextmanager.ResearchCitation{
			{Index: 1, Source: contextmanager.ResolvedFixedSource{
				FixedSourceV2: sourcePin("execution_output", 11, 2, "sample-stdout", int64(len(stdout)), workflow.SHA256(stdout)),
				Output:        &contextmanager.FixedOutputRef{ExecutionID: 40, Role: "stdout"},
				ByteLength:    int64(len(stdout)), Content: stdout}},
			{Index: 2, Source: contextmanager.ResolvedFixedSource{
				FixedSourceV2: sourcePin("artifact", 8, 3, "sample-input", int64(len(data)), workflow.SHA256(data)),
				ByteLength:    int64(len(data)), Content: data}},
		}
	}
	r := run{checkpoint: checkpoint{ConversationID: 12, Invocations: []Round{current, next}}}
	candidate, ok := r.nextReviewDecision(action)
	if !ok || candidate.ID != 1709 {
		t.Fatal("checkpoint order, not arithmetic on IDs, identifies the next decision")
	}
	link := measuredFollowup(action, &in, candidate, sample())
	if link == nil || link.OutputIndex != 1 || link.InputIndex != 2 || link.OutputReferenced || !link.InputReferenced {
		t.Fatalf("receipt mistaken for a citation: %+v", link)
	}
	for name, alter := range map[string]func(*contextmanager.ResolvedFixedSource){
		"different execution": func(s *contextmanager.ResolvedFixedSource) { s.Output.ExecutionID++ },
		"version":             func(s *contextmanager.ResolvedFixedSource) { s.Version++ },
		"wrong bytes":         func(s *contextmanager.ResolvedFixedSource) { s.Content = "X" + s.Content[1:] },
		"partial":             func(s *contextmanager.ResolvedFixedSource) { s.Range.End-- },
		"stderr":              func(s *contextmanager.ResolvedFixedSource) { s.Output.Role = "stderr" },
		"unbound":             func(s *contextmanager.ResolvedFixedSource) { s.Output = nil },
	} {
		refs := sample()
		alter(&refs[0].Source)
		if measuredFollowup(action, &in, next, refs) != nil {
			t.Error(name)
		}
	}
	refs := sample()
	refs[1].Source.Version++
	if got := measuredFollowup(action, &in, next, refs); got == nil || got.InputIndex != 0 || got.InputReferenced {
		t.Fatal("different input edition credited")
	}
	if measuredFollowup(action, &in, next, append(refs, refs[0])) != nil {
		t.Fatal("ambiguous output credited")
	}
	for _, alter := range []func(*Round){
		func(v *Round) { v.State = "invalid_output" },
		func(v *Round) { v.Snapshot = 0 },
		func(v *Round) { v.ConversationID = 22 },
		func(v *Round) { v.Delegation = 1 },
		func(v *Round) { v.Action = "" },
	} {
		r.Invocations[1] = next
		alter(&r.Invocations[1])
		if _, ok := r.nextReviewDecision(action); ok {
			t.Fatal("unrelated turn attributed")
		}
	}
	record := recordedActions([]Action{action})
	record[0].Input = &in
	record[0].Followup = link
	for _, finished := range []bool{true, false} {
		brief := ReviewBrief{ContractVersion: 1, Run: RunSummary{ID: 3, State: "needs_evidence"}, RecordedActions: record}
		if finished {
			brief.Run.State = "finished"
			brief.Draft = &ReviewDraft{InvocationID: 2001, SnapshotID: 90, Summary: "limited answer"}
		}
		report, err := RenderReviewReport(brief)
		if err != nil || !strings.Contains(report, "execution #40; observation #2") || !strings.Contains(report, in.SHA256) ||
			!strings.Contains(report, "输出 #1（本轮建议未引用）") || !strings.Contains(report, "固定输入 #2（本轮建议引用）") ||
			strings.Contains(report, "private output") || strings.Contains(report, "two inputs") {
			t.Fatalf("%v: %s", err, report)
		}
	}
}
