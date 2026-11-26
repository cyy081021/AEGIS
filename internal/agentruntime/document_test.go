package agentruntime

import (
	"encoding/json"
	"testing"
)

func TestDocumentReviewWireAndResultAgreement(t *testing.T) {
	doc, _, _ := ResultContract(DocumentReview)
	archive, _, _ := ResultContract("archive-draft")
	model := localModel{model: "fixture"}
	for _, n := range []int{0, 1, 16} {
		payload, err := model.PrepareContract(json.RawMessage("[]"), doc, 384, 1, n)
		if err != nil || !json.Valid(payload) {
			t.Fatalf("sources=%d: %s, %v", n, payload, err)
		}
	}
	for _, c := range []struct {
		raw   string
		count int
		ok    bool
	}{
		{`{"status":"insufficient_sources","summary":"现有资料不足以回答。","citations":[]}`, 0, true},
		{`{"status":"insufficient_sources","summary":"It is dated 2004.","citations":[]}`, 0, false},
		{`{"status":"complete","summary":"Paint dries in 3 minutes.","citations":[]}`, 0, false},
		{`{"status":"partial","summary":"Only one printed value is available.","citations":[1]}`, 1, true},
		{`{"status":"conflicting_sources","summary":"Records conflict.","citations":[1,2]}`, 2, true},
		{`{"status":"complete","summary":"Fixed text.","citations":[2]}`, 1, false},
		{`{"status":"complete","summary":"Fixed text.","citations":[1,1]}`, 2, false},
		{`{"status":"complete","summary":"Fixed text.","citations":[1],"extra":true}`, 1, false},
		{`{"status":"complete","status":"partial","summary":"Fixed text.","citations":[1]}`, 1, false},
	} {
		_, err := validateContractResult(doc, c.raw, c.count)
		if (err == nil) != c.ok {
			t.Fatalf("%s: %v", c.raw, err)
		}
	}
	if _, err := validateContractResult(archive, `{"summary":"No evidence.","citations":[]}`, 0); err == nil {
		t.Fatal("legacy archive accepted an empty result")
	}
}
