package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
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
		"Another sample remains unreviewed", "severity is **unassessed**",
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
	if !strings.Contains(got, "No concluding review draft is available") || strings.Contains(got, "Model judgment") {
		t.Fatalf("unexpected no-draft report: %s", got)
	}
}

func TestPartialReviewKeepsCheckpointEvidenceAndUnknownSeparate(t *testing.T) {
	digest := strings.Repeat("b", 64)
	actions := []Action{
		{Ordinal: 1, Control: "compare", State: "observed", ExecutionID: 42,
			Rationale: "private rationale", Observation: &research.ExecutionObservation{
				ObservationID: 7, ArtifactID: 18, ArtifactVersion: 2, SHA256: digest, Label: "private label"}},
		{Ordinal: 2, Control: "read\n# forged", State: "unknown", ExecutionID: 43},
		{Ordinal: 3, Control: "review", State: "admitted"},
	}
	brief := ReviewBrief{ContractVersion: 1, Run: RunSummary{ID: 9, State: "blocked", Revision: 4},
		RecordedActions: recordedActions(actions)}
	got, err := RenderReviewReport(brief)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Revision: 4", "execution #42; observation #7; artifact #18 v2; SHA-256 " + digest,
		"read \\# forged (unknown); execution #43; no observation recorded", "review (admitted); no observation recorded",
		"No concluding review draft is available"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	for _, unwanted := range []string{"private label", "private rationale", "execution #0", "observation #0", "Model judgment"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected %q in %s", unwanted, got)
		}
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

func TestRenderReviewReportShowsSavedAgentFindingWithoutConflatingFormalReview(t *testing.T) {
	brief := ReviewBrief{
		ContractVersion: 1,
		Run:             RunSummary{ID: 71, ContractVersion: 1, Revision: 9, State: "blocked", Reason: "model_finished"},
		ModelFindings: []ModelFinding{{
			Contract: FindingAssessmentContract,
			Assessment: FindingAssessment{
				QuestionKey: "Q-2", Title: "[Unfiltered export]", Severity: "high",
				SeverityBasis: "The observed output includes a synthetic staff note.",
				Impact:        "If real staff notes are exported for publication, confidential notes may be disclosed.",
				Conditions:    []string{"Only for inputs containing internal_note"},
				Reproduction:  []string{"Run the fixed utility on the recorded synthetic input", "Compare stdout with the public field list"},
				Remediation:   "Project only public_id and count before publication.",
			},
			Record: research.AgentFindingRecord{FindingID: 15, ConclusionID: 18, ConclusionVersion: 1,
				ArtifactID: 27, ArtifactVersion: 1, AssessmentSHA256: strings.Repeat("c", 64), EvidenceSetVersion: 1},
			Evidence: []FindingEvidence{{Kind: "observation", ID: 32, Version: 1, SHA256: strings.Repeat("a", 64),
				ExcerptSHA256: strings.Repeat("b", 64), Offset: 4, Length: 12}},
			InvocationID: 81, SnapshotID: 91,
		}},
	}

	got, err := RenderReviewReport(brief)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"## Agent-assessed candidate findings", "Candidate 1", "Q\\-2", "Severity: high",
		"Severity basis: The observed output includes a synthetic staff note\\.",
		"If real staff notes are exported for publication", "Only for inputs containing internal\\_note",
		"Run the fixed utility on the recorded synthetic input", "Project only public\\_id and count",
		"Agent Finding ID: 15", "Conclusion identity: ID 18, version 1", "Assessment Artifact identity: ID 27, version 1",
		"Assessment SHA-256: " + strings.Repeat("c", 64), "Evidence-set version: 1", "Source Invocation ID: 81", "Fixed snapshot ID: 91",
		"Kind observation, ID 32, version 1; byte range [4, 16)", strings.Repeat("a", 64), strings.Repeat("b", 64),
		"not a formal independent review decision", "Formal review is separate and does not gate continued research execution",
		"No concluding review draft is available", "\\[Unfiltered export\\]", "Q\\-2",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report missing %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "Severity: **unassessed**") {
		t.Errorf("recorded model severity was incorrectly presented as unassessed\n%s", got)
	}
}

func TestRenderReviewReportShowsFindingRevisionHistoryAndWithdrawal(t *testing.T) {
	previous := research.AgentFindingRecord{FindingID: 25, ConclusionID: 250, ConclusionVersion: 1, ArtifactID: 270, ArtifactVersion: 1}
	brief := ReviewBrief{
		ContractVersion: 1,
		Run:             RunSummary{ID: 77, ContractVersion: 1, State: "blocked"},
		ModelFindings: []ModelFinding{
			{
				Contract:   FindingAssessmentContractV2,
				Assessment: FindingAssessment{QuestionKey: "q-25", Title: "Old assessment", Severity: "critical", Impact: "Old claim"},
				Record:     previous, Evidence: []FindingEvidence{{Kind: "observation", ID: 31, Version: 2, SHA256: "old-sha", Offset: 0, Length: 9}},
			},
			{
				Contract:   FindingAssessmentContractV2,
				Assessment: FindingAssessment{QuestionKey: "q-25", Title: "Narrowed assessment", Severity: "medium", SeverityBasis: "New fixed output", Impact: "Narrowed impact", Remediation: "Filter field"},
				Record:     research.AgentFindingRecord{FindingID: 25, ConclusionID: 251, ConclusionVersion: 2, ArtifactID: 271, ArtifactVersion: 1},
				Evidence:   []FindingEvidence{{Kind: "observation", ID: 32, Version: 1, SHA256: "new-sha", Offset: 4, Length: 12}},
				Revision:   &FindingRevisionBasis{Contract: FindingRevisionContract, Disposition: "revised", Reason: "A new fixed observation narrowed the affected condition.", Previous: previous},
			},
			{
				Contract:   FindingAssessmentContractV2,
				Assessment: FindingAssessment{QuestionKey: "q-35", Title: "Withdrawn assessment", Severity: "critical", Impact: "Historic claim"},
				Record:     research.AgentFindingRecord{FindingID: 35, ConclusionID: 350, ConclusionVersion: 1, ArtifactID: 370, ArtifactVersion: 1},
			},
			{
				Contract:   FindingAssessmentContractV2,
				Assessment: FindingAssessment{QuestionKey: "q-35", Title: "Withdrawn assessment", Severity: "critical", Impact: "Historic claim"},
				Record:     research.AgentFindingRecord{FindingID: 35, ConclusionID: 351, ConclusionVersion: 2, ArtifactID: 371, ArtifactVersion: 1},
				Revision:   &FindingRevisionBasis{Contract: FindingRevisionContract, Disposition: "withdrawn", Reason: "The earlier result used a malformed fixture.", Previous: research.AgentFindingRecord{FindingID: 35, ConclusionID: 350, ConclusionVersion: 1}},
			},
		},
	}
	got, err := RenderReviewReport(brief)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Old assessment", "superseded by a later assessment", "latest conclusion version 2",
		"Narrowed assessment", "Status: current Agent assessment", "conclusion version 1 → 2",
		"A new fixed observation narrowed the affected condition", "new\\-sha", "byte range [4, 16)",
		"Withdrawn assessment", "Status: withdrawn; this assessment is not a current active finding",
		"The earlier result used a malformed fixture", "new\\-sha",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report missing %q\n%s", want, got)
		}
	}
	withdrawn := strings.Split(got, "### Assessment 4:")[1]
	if strings.Contains(withdrawn, "Severity: critical") || strings.Contains(withdrawn, "Historic claim") {
		t.Fatalf("withdrawn assessment was presented as current: %s", withdrawn)
	}
}

func TestRenderReviewReportDoesNotPromoteAnsweredQuestionWithoutAssessment(t *testing.T) {
	brief := ReviewBrief{ContractVersion: 1, Run: RunSummary{ID: 72, ContractVersion: 1, State: "finished"}, Draft: &ReviewDraft{
		InvocationID: 82, SnapshotID: 92, Judgment: "finished",
		Questions: []ReviewQuestion{{Key: "Q-3", Statement: "Question answered from test evidence", State: "answered"}},
	}}
	got, err := RenderReviewReport(brief)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "severity is **unassessed**") || strings.Contains(got, "## Agent-assessed candidate findings") ||
		!strings.Contains(got, "State: answered") || !strings.Contains(got, "do not alone establish a vulnerability") {
		t.Fatalf("answered question was treated as a finding or severity: %s", got)
	}
}
