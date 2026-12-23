package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
)

func TestClaimIdentifiersKeepGeneratedIdsAndDropOrdinaryWords(t *testing.T) {
	ids := claimIdentifiers(
		"目标文档 ziuWn92ku3hz9I8T 属于 reviewer 组",
		"以 X-Lab-Identity: carol 发送 GET /requests/x641jXI84KGi3tja",
		"响应体含 internal_note 与 tenant_details，字段 response_body_utf8 完整",
		"服务位于 northwind-lab，字段 archived 为 true，摘要 body_sha256 一致",
	)
	got := strings.Join(ids, ",")
	for _, want := range []string{"ziuWn92ku3hz9I8T", "x641jXI84KGi3tja"} {
		if !strings.Contains(got, want) {
			t.Fatalf("generated identifier %q was not recognised: %v", want, ids)
		}
	}
	for _, unwanted := range []string{"internal_note", "tenant_details", "northwind-lab",
		"X-Lab-Identity", "archived", "response_body_utf8", "body_sha256"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("%q must not be treated as a resource identifier: %v", unwanted, ids)
		}
	}
}

func TestClaimIdentifiersDropMacrosStandardsAndArithmeticExpressions(t *testing.T) {
	ids := claimIdentifiers(
		"When nbytes == MAX_DRC_NAME_LEN-1 without a newline, strchr reads past drc_name (BufferSize-16).",
		"Matches CVE-2021-38199 and CWE-125_OOB_READ over HTTP-200-RESPONSE.",
		"Actual generated tokens: ziuWn92ku3hz9I8T, aB3_x9K-mN2pQ4rS, and A1B2C3D4E5F67890.",
	)
	got := strings.Join(ids, ",")
	for _, want := range []string{"ziuWn92ku3hz9I8T", "aB3_x9K-mN2pQ4rS", "A1B2C3D4E5F67890"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected generated ID %q to be retained, got %v", want, ids)
		}
	}
	for _, drop := range []string{"MAX_DRC_NAME_LEN-1", "BufferSize-16", "CVE-2021-38199", "CWE-125_OOB_READ", "HTTP-200-RESPONSE"} {
		if strings.Contains(got, drop) {
			t.Fatalf("expected macro/standard/arithmetic expression %q to be dropped, got %v", drop, ids)
		}
	}
}

func TestClaimIdentifiersAreDeduplicatedAndOrdered(t *testing.T) {
	ids := claimIdentifiers("first abcDEF123456789 then abcDEF123456789")
	if len(ids) != 1 || ids[0] != "abcDEF123456789" {
		t.Fatalf("identifiers were not deduplicated: %v", ids)
	}
}

// docs-rules-003 claimed a reviewer document leaked while its saved evidence was
// an editor document's observation, where the isolation held. The observation
// that showed the leak had been cited by the model but was dropped, because the
// evidence set used to be built only from the question's own sources.
func TestCitedObservationBeyondTheQuestionEntersTheEvidenceSet(t *testing.T) {
	digest := strings.Repeat("a", 64)
	raised := question.EvidenceRef{Kind: "material", ID: 2, Version: 1, ProjectID: 1, RunID: 1,
		SnapshotID: 1, InvocationID: 2, Offset: 0, Length: 10, SHA256: digest, ExcerptSHA256: digest}
	checked := question.EvidenceRef{Kind: "observation", ID: 3, Version: 1, ProjectID: 1, RunID: 1,
		SnapshotID: 2, InvocationID: 4, Offset: 0, Length: 10, SHA256: digest, ExcerptSHA256: digest}
	leak := question.EvidenceRef{Kind: "observation", ID: 5, Version: 1, ProjectID: 1, RunID: 1,
		SnapshotID: 3, InvocationID: 6, Offset: 0, Length: 10, SHA256: digest, ExcerptSHA256: digest}

	ledger, err := question.Restore([]question.Question{{
		Key: "q", Statement: "The editor document withholds the note.", Origin: question.OriginAgent,
		RaisedBy: "material:2", RaisedRef: &raised, State: question.Refuted,
		Checks: []question.Check{{Kind: question.CheckReproduce, Evidence: "obs:3", Ref: &checked,
			Outcome: question.Contradicts, Basis: "an outsider received the note."}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := ledger.Get("q")
	sources := []questionCitation{
		{index: 1, ref: raised},
		{index: 2, ref: checked},
		{index: 3, ref: leak},
	}
	// The model cites the question's own sources and the observation that
	// actually shows its claim.
	evidence, err := findingEvidenceForOutcome(q, sources, []int{1, 2, 3}, string(question.Contradicts))
	if err != nil {
		t.Fatal(err)
	}
	var sawLeak bool
	for _, e := range evidence {
		if e.Kind == "observation" && e.ID == 5 {
			sawLeak = true
		}
	}
	if !sawLeak {
		t.Fatalf("the cited observation beyond the question was dropped: %+v", evidence)
	}
}

// An observation the model did not cite must not be pulled in, and the
// question's own sources must still all be required.
func TestUncitedObservationStaysOutOfTheEvidenceSet(t *testing.T) {
	digest := strings.Repeat("b", 64)
	raised := question.EvidenceRef{Kind: "material", ID: 2, Version: 1, ProjectID: 1, RunID: 1,
		SnapshotID: 1, InvocationID: 2, Offset: 0, Length: 10, SHA256: digest, ExcerptSHA256: digest}
	checked := question.EvidenceRef{Kind: "observation", ID: 3, Version: 1, ProjectID: 1, RunID: 1,
		SnapshotID: 2, InvocationID: 4, Offset: 0, Length: 10, SHA256: digest, ExcerptSHA256: digest}
	other := question.EvidenceRef{Kind: "observation", ID: 7, Version: 1, ProjectID: 1, RunID: 1,
		SnapshotID: 3, InvocationID: 6, Offset: 0, Length: 10, SHA256: digest, ExcerptSHA256: digest}

	ledger, err := question.Restore([]question.Question{{
		Key: "q", Statement: "The editor document withholds the note.", Origin: question.OriginAgent,
		RaisedBy: "material:2", RaisedRef: &raised, State: question.Refuted,
		Checks: []question.Check{{Kind: question.CheckReproduce, Evidence: "obs:3", Ref: &checked,
			Outcome: question.Contradicts, Basis: "an outsider received the note."}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := ledger.Get("q")
	sources := []questionCitation{{index: 1, ref: raised}, {index: 2, ref: checked}, {index: 3, ref: other}}
	evidence, err := findingEvidenceForOutcome(q, sources, []int{1, 2}, string(question.Contradicts))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evidence {
		if e.Kind == "observation" && e.ID == 7 {
			t.Fatalf("an uncited observation entered the evidence set: %+v", evidence)
		}
	}
}
