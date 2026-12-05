package exportcheck

import (
	"strings"
	"testing"
)

// docs-live-v6-001 examined the object that leaked, cited it in an exclude
// check that supported, and was refused because two earlier checks were
// inconclusive. The state showed both outcomes and that the question was open,
// but nothing delivered said what keeps a question from being settled, so the
// corrective turn went to an undeclared check kind instead. The other three
// refusals of this boundary in the corpus failed for two further reasons: a
// question with no completed check at all, and a refuted question filed with
// question_outcome supports.
func TestFindingRefusalFeedbackStatesWhatKeepsAQuestionOpen(t *testing.T) {
	got := refusalFeedback("finding_admission: finding_question_not_supported")
	for _, want := range []string{
		"no completed check is not settled",
		"every declared check has outcome supports",
		"inconclusive keeps it open",
		"completed check kind cannot be recorded again",
		"contradicting check is refuted",
		"question_outcome contradicts",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("the feedback does not state %q: %s", want, got)
		}
	}
	// it must still carry the correction routes that were already there
	for _, want := range []string{"reopen_question", "correct_question_check"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the feedback lost %q: %s", want, got)
		}
	}
}

// docs-live-v7-001 filed a finding on a question raised from the catalogue
// observation and cited the material, the check's observation and an unrelated
// one. The raising observation sat at a different current index and was not
// cited, so the finding was refused twice. The generic preamble names the
// boundary but not what has to be cited.
func TestEvidenceRefusalFeedbackNamesTheRaisingSource(t *testing.T) {
	got := refusalFeedback("finding_admission: finding_evidence_not_delivered_or_cited")
	for _, want := range []string{
		"the question was raised from",
		"must cite that observation, not only the material",
		"Source indices are per turn",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("the feedback does not state %q: %s", want, got)
		}
	}
}

func TestRefusalFeedbackForAnUnrelatedBoundaryIsUnchanged(t *testing.T) {
	got := refusalFeedback("specialist_admission")
	if strings.Contains(got, "every declared check has outcome supports") {
		t.Fatalf("an unrelated boundary gained the finding rule: %s", got)
	}
	if !strings.Contains(got, "one corrective turn") {
		t.Fatalf("the shared preamble was lost: %s", got)
	}
}
