package exportcheck

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func TestOfflineCheckOnlyOffersExactSelectedSamples(t *testing.T) {
	for _, s := range []string{"red", "blue\nred\n", "blue\r\nred\r\n"} {
		if !counterSample(s) {
			t.Fatalf("compatible text rejected: %q", s)
		}
	}
	for _, s := range []string{"", "\n", "red\n\n", " red", "red \n", "blue\n\ngreen", "RED", "red\nnote", "red\x00"} {
		if counterSample(s) {
			t.Fatalf("unexpected sample: %q", s)
		}
	}
	req, goal, manifest, def, reader, docs := commissionFixture()
	p := commissionPlan(req, goal, manifest, def, reader, 21, docs, 4, 2, 120)
	if p.hasCommissionCheck() {
		t.Fatal("reader acquired a measurement")
	}
	t1 := sampleControl(reader, docs[1])
	t2 := sampleControl(reader, docs[2])
	p.Tools = append(p.Tools, t1, t2)
	if err := validatePlan(p); err != nil {
		t.Fatal(err)
	}
	r := run{plan: p}
	msg, err := documentRoundMessage(r, []string{t1.Control}, 2, 1)
	if err != nil || !strings.Contains(msg, `"control":"`+t2.Control+`"`) ||
		strings.Contains(msg, `"control":"`+t1.Control+`"`) || strings.Contains(msg, "measure_"+docs[0].Name) ||
		strings.Contains(msg, RecordFindingControl) {
		t.Fatalf("wrong controls %v %s", err, msg)
	}
	for _, remaining := range [][2]int{{0, 1}, {1, 0}} {
		msg, err = documentRoundMessage(r, nil, remaining[0], remaining[1])
		if err != nil || !strings.Contains(msg, `"available_controls":[]`) || strings.Contains(msg, `"kind":"act"`) {
			t.Fatalf("budget: %v %s", err, msg)
		}
	}
	for _, edit := range []func(*ToolPlan){
		func(t *ToolPlan) { t.Tool = MaterialReadTool }, func(t *ToolPlan) { t.Control = t1.Control },
		func(t *ToolPlan) { t.Inputs[0].Version++ }, func(t *ToolPlan) { t.Inputs[2].ID++ },
		func(t *ToolPlan) { t.Inputs[2].Version++ }, func(t *ToolPlan) { t.Inputs[2].SHA256 = digestFor("0") },
		func(t *ToolPlan) { t.Inputs[2].Role = "target" }, func(t *ToolPlan) { t.ResponseInput = &HTTPResponseInput{} },
	} {
		q := p
		q.Tools = slices.Clone(p.Tools)
		q.Tools[2].Inputs = slices.Clone(t2.Inputs)
		edit(&q.Tools[2])
		if q.isMaterialCommission() {
			t.Fatalf("unrelated plan relabelled as ordinary commission: %+v", q.Tools)
		}
	}
}

func TestDocumentActionCorrectionOnlyForAnUnexecutedFixedChoice(t *testing.T) {
	req, goal, manifest, def, reader, docs := commissionFixture()
	p := commissionPlan(req, goal, manifest, def, reader, 21, docs, 3, 1, 120)
	check := sampleControl(reader, docs[0])
	p.Tools = append(p.Tools, check)
	r := run{plan: p}
	r.Invocations = []Round{{ID: 4, State: "invalid_output"}}
	if r.canReaskDocumentAction(check.Control) {
		t.Fatal("old plan acquired correction")
	}
	r.plan.CorrectionContract = CorrectionContract
	if !r.readingDocuments() || !r.canReaskDocumentAction(check.Control) || !r.canReaskDocumentAction("read_"+docs[0].Name) {
		t.Fatal("eligible fixed choice lost its ordinary document round")
	}
	for _, name := range []string{"record_finding", "delegate", "unknown", "measure_unselected", check.Control + " "} {
		if r.canReaskDocumentAction(name) {
			t.Fatalf("unexpected feedback for %s", name)
		}
	}
	raw := `{"schema_version":1,"kind":"act","thought":"Count","tool":"` + check.Control + `","arguments":{}}`
	if _, err := agentruntime.ValidateResearchStepRaw([]byte(raw)); err == nil {
		t.Fatal("original reply admitted")
	}
	if name, ok := agentruntime.MisplacedActionControl([]byte(raw)); !ok || name != check.Control {
		t.Fatal("exact nesting mistake missed")
	}
	for _, bad := range []string{
		strings.Replace(raw, `"arguments":{}`, `"arguments":null`, 1),
		strings.Replace(raw, `"arguments":{}`, `"arguments":{"extra":true}`, 1),
		strings.Replace(raw, `"tool":`, `"tool":"second","tool":`, 1),
		strings.Replace(raw, `"tool":`, `"Tool":`, 1),
		strings.Replace(raw, `"act"`, `"finish"`, 1),
		strings.Replace(raw, `"Count"`, `""`, 1),
		raw[:len(raw)-1] + `,"action":{}}`, raw[:len(raw)-1] + `,"citations":[1]}`, raw + `{}`,
	} {
		if _, ok := agentruntime.MisplacedActionControl([]byte(bad)); ok {
			t.Fatalf("ambiguous reply: %s", bad)
		}
	}
	r.plan.MaxCalls = 2
	if r.canReaskDocumentAction(check.Control) {
		t.Fatal("no follow-up call remaining")
	}
	r.plan.MaxCalls = 4
	r.Actions = []Action{{Control: check.Control, State: "observed"}}
	if r.canReaskDocumentAction("read_" + docs[0].Name) {
		t.Fatal("no executions remaining")
	}
	r.plan.MaxExecutions = 2
	if r.canReaskDocumentAction(check.Control) {
		t.Fatal("already executed")
	}
}

func TestOnlyTheExactCounterSelectorCanEarnANewChoice(t *testing.T) {
	req, goal, manifest, def, reader, docs := commissionFixture()
	p := commissionPlan(req, goal, manifest, def, reader, 21, docs, 4, 2, 120)
	tc := sampleControl(reader, docs[0])
	p.Tools = append(p.Tools, tc)
	p.CorrectionContract = CorrectionContract
	r := run{plan: p}
	r.Invocations = []Round{{ID: 1}, {ID: 2}}
	msg, err := roundMessage(r)
	if err != nil || strings.Contains(msg, `"tool":"b-counter"`) || !strings.Contains(msg, `"control":"`+tc.Control+`"`) {
		t.Fatalf("ambiguous fixed menu: %s %v", msg, err)
	}
	raw := `{"schema_version":1,"kind":"act","thought":"count","action":{"tool":"b-counter","arguments":{"control":"` + tc.Control + `"}}}`
	eligible := func(v string) bool {
		step, e := agentruntime.ValidateResearchStepRaw([]byte(v))
		return e == nil && r.misaddressedSample(step, []byte(v))
	}
	if !eligible(raw) {
		t.Fatal("missed a sample still available with room for a new decision and a final answer")
	}
	for _, v := range []string{
		strings.Replace(raw, tc.Control, "unavailable", 1),
		strings.Replace(raw, tc.Control, "read_"+docs[0].Name, 1),
		strings.Replace(raw, "b-counter", "other", 1),
		strings.Replace(raw, `"control":`, `"control":"other","control":`, 1),
		strings.Replace(raw, `"control":`, `"extra":1,"control":`, 1),
		strings.Replace(raw, `"action":`, `"citations":[1],"action":`, 1),
		strings.Replace(raw, `"tool":`, `"Tool":`, 1),
		strings.Replace(raw, `"control":`, `"Control":`, 1),
		raw + `{}`,
	} {
		if eligible(v) {
			t.Fatalf("unsafe retry for %s", v)
		}
	}
	r.Correction = &CorrectionRecord{}
	if eligible(raw) {
		t.Fatal("second chance granted twice")
	}
	r.Correction = nil
	r.plan.MaxCalls = 3
	if eligible(raw) {
		t.Fatal("not enough calls to act then answer")
	}
	r.plan.MaxCalls = 4
	r.Actions = []Action{{Control: tc.Control, State: "observed"}}
	if eligible(raw) {
		t.Fatal("completed measurement offered again")
	}
	r.Actions = nil
	r.plan.CorrectionContract = ""
	if eligible(raw) {
		t.Fatal("correction was not enabled")
	}
}

func TestMeasurementOriginalInCurrentDelivery(t *testing.T) {
	req, goal, manifest, def, reader, docs := commissionFixture()
	const input, stdout, label = "red\n", "1\n", "counted"
	docs[0].Artifact.SHA256 = workflow.SHA256(input)
	p := commissionPlan(req, goal, manifest, def, reader, 21, docs, 4, 2, 120)
	tc := sampleControl(reader, docs[0])
	p.Tools = append(p.Tools, tc)
	r := run{plan: p}
	r.InputTitles = map[string]string{docs[0].Name: "投票"}
	o := &research.ExecutionObservation{ObservationID: 12, Label: label, ArtifactID: 96, ArtifactVersion: 1, ByteLength: 2, SHA256: workflow.SHA256(stdout)}
	r.Actions = []Action{{Ordinal: 1, State: "observed", ExecutionID: 9, Control: tc.Control,
		Capability: tc.Tool, Version: tc.Version, Inputs: tc.Inputs, Observation: o}}
	src := func(index int, kind, role string, id, version int64, text string) contextmanager.ResearchCitation {
		n := int64(len(text))
		return contextmanager.ResearchCitation{Index: index, Source: contextmanager.ResolvedFixedSource{
			FixedSourceV2: sourcePin(kind, id, version, role, n, workflow.SHA256(text)), Content: text, ByteLength: n}}
	}
	obs := src(2, "observation", tc.Control+"-observation", 12, 1, label)
	obs.Source.Lineage = []contextmanager.FixedSourceParent{{Kind: "artifact", ID: 96, Version: 1, SHA256: o.SHA256}}
	out := src(1, "execution_output", tc.Control+"-stdout", 96, 1, stdout)
	out.Source.Output = &contextmanager.FixedOutputRef{ExecutionID: 9, Role: "stdout"}
	sample := src(4, "artifact", tc.Control+"-input", docs[0].Artifact.ID, docs[0].Artifact.Version, input)
	if !r.matchesDocumentPin(docs[0], sample.Source.FixedSourceV2, sample.Source.ByteLength) {
		t.Fatal("a measured original cannot be located")
	}
	for _, change := range []func(*run){
		func(v *run) { v.Actions = nil },
		func(v *run) { v.Actions[0].ExecutionID = 0 },
		func(v *run) { v.Actions[0].State = "pending" },
		func(v *run) { v.Actions[0].Control = "measure_other" },
		func(v *run) { v.plan.IncludeOriginals = true },
	} {
		v := r
		v.Actions = slices.Clone(r.Actions)
		change(&v)
		if v.matchesDocumentPin(docs[0], sample.Source.FixedSourceV2, sample.Source.ByteLength) {
			t.Fatal("measurement role without the exact observed action")
		}
	}
	for _, index := range []int{4, 7} {
		sample.Index = index
		msg, err := documentCitationGuidance(r, []contextmanager.ResearchCitation{out, obs, sample})
		if err != nil || strings.Contains(msg, "未送达完整材料原文") ||
			!strings.Contains(msg, fmt.Sprintf("#%d \"投票\"", index)) || !strings.Contains(msg, fmt.Sprintf("实测输出 #1，样本 #%d", index)) {
			t.Fatalf("contradictory or stale delivery %q %v", msg, err)
		}
	}
	sample.Source.Version++
	if r.matchesDocumentPin(docs[0], sample.Source.FixedSourceV2, sample.Source.ByteLength) {
		t.Fatal("incorrect version credited in the report")
	}
	msg, err := documentCitationGuidance(r, []contextmanager.ResearchCitation{out, obs, sample})
	if err != nil || strings.Contains(msg, "投票") || strings.Contains(msg, "样本 #") || !strings.Contains(msg, "实测输出 #1") {
		t.Fatalf("different input version credited %q %v", msg, err)
	}
}

func TestCommissionMeasurementIsNotAReadOrAClaim(t *testing.T) {
	req, goal, manifest, def, reader, docs := commissionFixture()
	plan := commissionPlan(req, goal, manifest, def, reader, 21, docs, 4, 2, 120)
	tc := sampleControl(reader, docs[0])
	plan.Tools = append(plan.Tools, tc)
	plan.IncludeOriginals = true
	a := Action{Ordinal: 1, State: "observed", ExecutionID: 9, Control: tc.Control, Capability: tc.Tool, Version: tc.Version, Inputs: tc.Inputs,
		Observation: &research.ExecutionObservation{ObservationID: 12, ArtifactID: 96, ArtifactVersion: 1, ByteLength: 2, SHA256: workflow.SHA256("{}")}}
	if role := plan.evidenceInputRole(a); role != "read_"+docs[0].Name+"-input" {
		t.Fatal(role)
	}
	for _, attached := range []bool{false, true} {
		plan.IncludeOriginals = attached
		role := a.Control + "-input"
		if attached {
			role = "read_" + docs[0].Name + "-input"
		}
		other := a
		other.Inputs = slices.Clone(a.Inputs)
		other.Inputs[2].Version++
		if plan.evidenceInputRole(a) != role || plan.evidenceInputRole(other) != other.Control+"-input" {
			t.Fatal("seed role mismatch")
		}
		run := run{plan: plan, state: "finished"}
		run.Actions = []Action{a}
		d := &ReviewDraft{StopSourceIndices: []int{7}, Sources: []ReviewSource{
			{Citation: 5, Kind: "artifact", Role: role, ID: docs[0].Artifact.ID, Version: docs[0].Artifact.Version, Representation: "original_excerpt",
				Range: &contextmanager.ByteRange{End: 4}, ExcerptSHA256: docs[0].Artifact.SHA256},
			{Citation: 7, Kind: "execution_output", Role: a.Control + "-stdout", ID: 96, Version: 1, Representation: "original_excerpt",
				Output: &contextmanager.FixedOutputRef{ExecutionID: 9, Role: "stdout"}, Range: &contextmanager.ByteRange{End: 2}, ExcerptSHA256: a.Observation.SHA256},
		}}
		records := recordedActions(run.Actions)
		run.linkMeasurements(records, d)
		m := records[0].Measurement
		if m == nil || m.InputIndex != 5 || m.InputReferenced || m.OutputIndex != 7 || !m.OutputReferenced || records[0].Followup != nil ||
			describeCommission(run, d).ReadCount != 0 {
			t.Fatalf("measurement attribution: %+v", records)
		}
		summary := run.commissionCheckSummary()
		if summary.Samples != 1 || len(summary.WithoutResult) != 0 {
			t.Fatal(summary)
		}
		run.Actions = []Action{other}
		if missing := run.commissionCheckSummary().WithoutResult; len(missing) != 1 || missing[0] != run.inputTitle(docs[0]) {
			t.Fatal(missing)
		}
		run.Actions = []Action{a}
		d.StopSourceIndices = []int{5}
		run.linkMeasurements(records, d)
		var b strings.Builder
		writeCommissionMeasurements(&b, summary, records, []string{"#7"})
		if !strings.Contains(b.String(), "末轮实测输出 #7（未引用）") || !strings.Contains(b.String(), "未补入正式引用") ||
			!slices.Equal(d.StopSourceIndices, []int{5}) {
			t.Fatal(b.String())
		}
		d.StopSourceIndices = []int{7}
		d.Sources[1].Output.ExecutionID++ // Identical bytes in a different execution.
		d.Sources[0].Version++            // Identical bytes in a different edition.
		run.linkMeasurements(records, d)
		m = records[0].Measurement
		if m.OutputIndex != 0 || m.InputIndex != 0 || m.OutputReferenced {
			t.Fatalf("wrong execution or edition: %+v", m)
		}
		run.state = "cancelled"
		run.linkMeasurements(records, nil)
		if records[0].Measurement.HasClosingList || records[0].Input == nil || records[0].ExecutionID != 9 {
			t.Fatal("incorrect partial readback")
		}
	}
}
