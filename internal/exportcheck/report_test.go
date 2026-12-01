package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/question"
)

func TestRenderReviewReportTracesQuestionEvidence(t *testing.T) {
	brief := ReviewBrief{
		ContractVersion: 1,
		Run:             RunSummary{ID: 44, ContractVersion: 1, Revision: 7, State: "finished", GoalID: 3, GoalVersion: 2},
		Draft: &ReviewDraft{
			InvocationID: 81, SnapshotID: 92,
			ResultSchema: agentruntime.ContractPin{Key: agentruntime.ResearchStep, Version: 1},
			Judgment:     "observed_nonconformance", Hypothesis: "A model hypothesis", Summary: "A closing summary",
			Statements: []agentruntime.ResearchStatement{{Text: "Model claim", Refs: []int{1}}},
			Sources: []ReviewSource{{Citation: 1, Kind: "material", ID: 12, Version: 4, Role: "primary", Representation: "text",
				Range: &contextmanager.ByteRange{Start: 20, End: 40}, ExcerptSHA256: strings.Repeat("a", 64)}},
			Questions: []ReviewQuestion{{
				Key: "Q-1", Statement: "Does the sample match?", State: "answered",
				Checks: []ReviewCheckItem{
					{Kind: "match", Outcome: "refuted", Basis: "The bytes differ", Evidence: &question.EvidenceRef{
						Kind: "material", ID: 12, Version: 4, Offset: 20, Length: 20,
						SHA256: strings.Repeat("b", 64), ExcerptSHA256: strings.Repeat("a", 64),
					}},
					{Kind: "boundary", Outcome: "", Basis: "awaiting source"},
				},
				PendingChecks: []string{"boundary"}, LabelOnlyChecks: []string{"legacy-format"},
			}},
			Conditions: []string{"Only under the recorded condition"}, Unresolved: []string{"Another sample remains unreviewed"},
		},
	}

	got, err := RenderReviewReport(brief)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Run ID: 44", "State: finished", "Final run invocation ID: 81", "Fixed snapshot ID: 92",
		"Model summary (context only; not evidence)", "Severity: **unassessed**", "Question Q\\-1",
		"outcome refuted", "Fixed evidence: kind material, ID 12, version 4; byte range [20, 40)",
		strings.Repeat("b", 64), "Pending check: boundary", "Unbound label-only check",
		"Another sample remains unreviewed", "not confirmed vulnerabilities",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report missing %q\n%s", want, got)
		}
	}
}

func TestRenderReviewReportWithoutDraftDoesNotInventConclusion(t *testing.T) {
	got, err := RenderReviewReport(ReviewBrief{ContractVersion: 1, Run: RunSummary{ID: 5, State: "running"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "No review draft is available") || strings.Contains(got, "Model judgment") {
		t.Fatalf("unexpected no-draft report: %s", got)
	}
}

func TestRenderReviewReportPreservesUnknownAndEscapesUntrustedText(t *testing.T) {
	brief := ReviewBrief{
		ContractVersion: 1,
		Run:             RunSummary{ID: 9, ContractVersion: 1, State: "unknown", Reason: "transport pending"},
		Draft: &ReviewDraft{Judgment: "pending", Summary: "# Injected heading\n<script>alert(1)</script> [link](https://evil)",
			Questions: []ReviewQuestion{{Key: "x\n## forged", Statement: "| table |\n- forged list", State: "unresolved",
				Checks:        []ReviewCheckItem{{Kind: "check\n# injected", Outcome: "unknown\n<script>", Basis: "<img src=x>"}},
				PendingChecks: []string{"still pending"}}},
			Unresolved: []string{"unknown remains"}},
	}
	got, err := RenderReviewReport(brief)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"State: unknown", "Recorded reason: transport pending", "The recorded run state is unknown", "still pending", "unknown remains", "&lt;script&gt;", "\\[link\\]\\(https\\://evil\\)"} {
		if !strings.Contains(got, want) {
			t.Errorf("report missing escaped/status text %q\n%s", want, got)
		}
	}
	for _, bad := range []string{"\n# Injected heading", "\n## forged", "<script>", "\n- forged list", "| table |", "[link](https://evil)"} {
		if strings.Contains(got, bad) {
			t.Errorf("untrusted content escaped into Markdown structure as %q\n%s", bad, got)
		}
	}
}

func TestRenderReviewReportSeparatesSpecialistSummaryFromPinnedEvidence(t *testing.T) {
	brief := ReviewBrief{
		ContractVersion: 1,
		Run:             RunSummary{ID: 10, ContractVersion: 1, State: "finished"},
		Draft: &ReviewDraft{
			InvocationID: 90, SnapshotID: 91, Judgment: "finished", Summary: "Parent conclusion",
			Delegations: []Delegation{{
				Ordinal: 1, Specialist: "binary-review", QuestionKey: "Q-2", Purpose: "Check fixed metadata",
				SourceInvocationID: 80, InputSnapshotID: 81, State: "returned", ResultInvocationID: 82, ResultSnapshotID: 83,
				Pin:     SpecialistPin{ManifestID: 17, ManifestVersion: 3, ManifestSHA256: strings.Repeat("c", 64), Capability: "research-read", CapabilityEpoch: 4},
				Summary: "Worker says this appears odd; [untrusted](https://example.invalid)",
				Evidence: []DelegationEvidence{{Citation: 1, InvocationID: 82, SnapshotID: 83, Source: contextmanager.FixedSourceV2{
					Kind: "artifact", ID: 22, Version: 5, Origin: "catalog", Role: "reference", Representation: "normalized-text",
					OriginalSHA256: strings.Repeat("a", 64), Range: &contextmanager.ByteRange{Start: 12, End: 36}, ExcerptSHA256: strings.Repeat("b", 64),
				}}},
			}},
		},
	}

	got, err := RenderReviewReport(brief)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Final run invocation ID: 90", "## Specialist assignments", "Originating run invocation: 80",
		"Final worker invocation: 82", "Specialist manifest: ID 17, version 3", strings.Repeat("c", 64),
		"Worker summary (context only; not raw evidence)", "Fixed result sources", "kind artifact, ID 22, version 5",
		"byte range [12, 36)", strings.Repeat("a", 64), strings.Repeat("b", 64),
		"\\[untrusted\\]\\(https\\://example\\.invalid\\)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report missing %q\n%s", want, got)
		}
	}
}

func TestRenderReviewReportRejectsMissingIdentity(t *testing.T) {
	if _, err := RenderReviewReport(ReviewBrief{ContractVersion: 1}); err == nil {
		t.Fatal("expected invalid identity error")
	}
}
