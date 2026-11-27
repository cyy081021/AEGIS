package agentruntime

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDocumentSummaryUnicodeBoundary(t *testing.T) {
	model := localModel{model: "fixture"}
	for _, key := range []string{DocumentReview, DocumentFeedback} {
		pin, _, _ := ResultContract(key)
		wire, err := model.PrepareContract(json.RawMessage("[]"), pin, 384, 1, 2)
		if err != nil || !strings.Contains(string(wire), `"maxLength":500`) || !strings.Contains(string(wire), `"max_tokens":384`) {
			t.Fatalf("%s calculation units: %s, %v", key, wire, err)
		}
		for _, text := range []string{"a", "文", "🙂", "e\u0301"} {
			summary := strings.Repeat(text, DocumentSummaryLimit/len([]rune(text)))
			for _, extra := range []string{"", "a"} {
				body, _ := json.Marshal(map[string]any{
					"status": "conflicting_sources", "summary": summary + extra, "citations": []int{1, 2},
				})
				if key == DocumentFeedback {
					body, _ = json.Marshal(DocumentStep{Action: "finish", Result: body})
				}
				result, err := validateContractResult(pin, string(body), 2)
				if extra == "" && (err != nil || string(result) != string(body)) {
					t.Fatalf("%s %q at boundary: %v", key, text, err)
				}
				if extra != "" && err == nil {
					t.Fatalf("%s %q passed beyond boundary", key, text)
				}
			}
		}
	}
}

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
