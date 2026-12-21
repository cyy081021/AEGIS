package exportcheck

import (
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestDSMLReaskStaysInOptedInArchivePlan(t *testing.T) {
	p := Plan{ResultProfile: agentruntime.ResearchStep, CorrectionContract: CorrectionContract,
		Tools: []ToolPlan{{Control: "material-read", Tool: MaterialReadTool, MaterialQuery: &MaterialQueryContract{Contract: materialQueryContract}}}}
	if !p.dsmlReaskEligible() {
		t.Fatal("archive format recovery unavailable")
	}
	p.CorrectionContract = ""
	if p.dsmlReaskEligible() {
		t.Fatal("opt-out admitted")
	}
	p.CorrectionContract = CorrectionContract
	p.Tools = append(p.Tools, ToolPlan{Control: "other", Tool: "other"})
	if p.dsmlReaskEligible() {
		t.Fatal("mixed tool plan admitted")
	}
	p.Tools = p.Tools[1:]
	if p.dsmlReaskEligible() {
		t.Fatal("unrelated plan admitted")
	}
	if correctableIssue(&agentruntime.OutputIssue{Code: providerDSMLOutput, Field: "public_content"}) {
		t.Fatal("DSML entered semantic correction whitelist")
	}
}

func TestDSMLReplacementCannotRearmViaRefusal(t *testing.T) {
	r := run{}
	if r.dsmlCorrectiveTurn() {
		t.Fatal("ordinary turn changed")
	}
	r.Correction = &CorrectionRecord{Reason: providerDSMLOutput, NewInvocation: 6}
	r.Invocations = []Round{{ID: 6}}
	if !r.dsmlCorrectiveTurn() {
		t.Fatal("replacement not fenced")
	}
	r.Invocations = append(r.Invocations, Round{ID: 7})
	if r.dsmlCorrectiveTurn() {
		t.Fatal("later ordinary turn changed")
	}
	r.Correction.Reason = actionFieldsAtRoot
	r.Correction.NewInvocation = 7
	if r.dsmlCorrectiveTurn() || r.formatCorrectiveTurn() {
		t.Fatal("legacy correction changed")
	}
	for _, reason := range []string{providerDSMLOutput, providerOutputTruncated, providerBlankOutput, providerInvalidJSON} {
		r.Correction.Reason = reason
		r.Correction.NewInvocation = 7
		if !r.formatCorrectiveTurn() {
			t.Fatalf("%s replacement not fenced from refusal retry", reason)
		}
		if correctableIssue(&agentruntime.OutputIssue{Code: reason, Field: "public_content"}) {
			t.Fatalf("%s entered semantic correction whitelist", reason)
		}
	}
}
