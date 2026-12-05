package exportcheck

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func httpTemplateForTest() []byte {
	return []byte(`{"url":"http://127.0.0.1:8080/records/{resource_id}","method":"GET","allow":["127.0.0.1:8080"],"response_body_contract":"http-response-body@1","identities":[{"name":"alice","headers":{"X-Identity":"alice"}},{"name":"bob","headers":{"X-Identity":"bob"}}]}`)
}

func httpOutputForTest(body string) []byte {
	out, _ := json.Marshal(map[string]any{"response_body_contract": httpResponseBodyContract,
		"response_body_base64": base64.StdEncoding.EncodeToString([]byte(body)), "response_body_utf8": body,
		"body_sha256": workflow.SHA256(body), "body_bytes": len(body), "body_complete": true, "body_truncated": false, "status": 200})
	return out
}

func TestHTTPResponseInputDerivesOnlyPinnedPath(t *testing.T) {
	body := `{"items":[{"id":"random_72-a"}],"other":"not-an-instruction"}`
	raw, digest, err := deriveHTTPRequest(httpTemplateForTest(), httpOutputForTest(body), "/items/0/id")
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]any
	_ = json.Unmarshal(httpTemplateForTest(), &before)
	_ = json.Unmarshal(raw, &after)
	if after["url"] != "http://127.0.0.1:8080/records/random_72-a" || digest != workflow.SHA256(body) {
		t.Fatalf("wrong derived value: %s", raw)
	}
	delete(before, "url")
	delete(after, "url")
	a, _ := json.Marshal(before)
	b, _ := json.Marshal(after)
	if string(a) != string(b) {
		t.Fatal("derivation changed method, identities or scope")
	}
}

func TestHTTPResponseInputRejectsAmbiguousOrUnsafeValues(t *testing.T) {
	for _, tc := range []struct{ name, body, pointer string }{
		{"missing", `{"items":[]}`, "/items/0/id"},
		{"object", `{"id":{}}`, "/id"}, {"array", `{"id":[]}`, "/id"},
		{"null", `{"id":null}`, "/id"}, {"bool", `{"id":true}`, "/id"},
		{"slash", `{"id":"x/y"}`, "/id"}, {"percent", `{"id":"%2f"}`, "/id"},
		{"dot", `{"id":".."}`, "/id"}, {"query", `{"id":"x?other=1"}`, "/id"},
		{"newline", `{"id":"x\ny"}`, "/id"}, {"duplicate", `{"id":"one","id":"two"}`, "/id"},
		{"float", `{"id":1.2}`, "/id"}, {"exponent", `{"id":1e2}`, "/id"},
		{"negative", `{"id":-1}`, "/id"}, {"index", `["ok"]`, "/00"},
		{"escape", `{"id":"ok"}`, "/~9"}, {"trailing", `{"id":"ok"} {}`, "/id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := deriveHTTPRequest(httpTemplateForTest(), httpOutputForTest(tc.body), tc.pointer); err == nil {
				t.Fatal("accepted invalid response binding")
			}
		})
	}
	for _, tc := range []struct{ body, pointer, want string }{
		{`{"a/b":{"~id":"valid-1"}}`, "/a~1b/~0id", "valid-1"},
		{`{"id":9876543210123456789012345}`, "/id", "9876543210123456789012345"},
	} {
		got, err := pointerScalar([]byte(tc.body), tc.pointer)
		if err != nil || got != tc.want {
			t.Fatalf("pointer lost identity: %q %v", got, err)
		}
	}
}

func TestHTTPResponseInputRefusesIncompleteAndTamperedOutput(t *testing.T) {
	for _, edit := range []func(map[string]any){
		func(m map[string]any) { m["body_complete"] = false }, func(m map[string]any) { m["body_truncated"] = true },
		func(m map[string]any) { m["error"] = "interrupted" }, func(m map[string]any) { m["body_sha256"] = strings.Repeat("0", 64) },
		func(m map[string]any) { m["body_bytes"] = 1234 }, func(m map[string]any) { m["response_body_utf8"] = "different" },
		func(m map[string]any) { delete(m, "response_body_contract") }, func(m map[string]any) { delete(m, "response_body_utf8") },
	} {
		var m map[string]any
		_ = json.Unmarshal(httpOutputForTest(`{"id":"ok"}`), &m)
		edit(m)
		raw, _ := json.Marshal(m)
		if _, _, err := deriveHTTPRequest(httpTemplateForTest(), raw, "/id"); err == nil {
			t.Fatal("incomplete/tampered response accepted")
		}
	}
}

func TestHTTPResponseInputTemplateCannotExpandScope(t *testing.T) {
	base := string(httpTemplateForTest())
	for _, raw := range []string{
		strings.Replace(base, "/records/{resource_id}", "/records/x{resource_id}", 1),
		strings.Replace(base, "/records/{resource_id}", "/records/{resource_id}/{resource_id}", 1),
		strings.Replace(base, "/records/{resource_id}", "/records?x={resource_id}", 1),
		strings.Replace(base, `"method":"GET"`, `"method":"POST"`, 1),
		strings.Replace(base, `"allow":["127.0.0.1:8080"]`, `"allow":["127.0.0.1"]`, 1),
		strings.Replace(base, "http://127.0.0.1", "http://user@127.0.0.1", 1),
		strings.Replace(base, "http-response-body@1", "http-response-body@99", 1),
	} {
		if _, _, err := parseHTTPTemplate([]byte(raw)); err == nil {
			t.Fatalf("invalid template accepted: %s", raw)
		}
	}
}

func TestHTTPResponseInputIsExplicitAndVisible(t *testing.T) {
	p := Plan{ResultProfile: agentruntime.ResearchStep, ContextEvidence: contextmanager.ExperimentEvidenceContract,
		ControlInputsContract: FixedControlInputsContract, DelegationContract: SpecialistDelegationContract,
		Tools: []ToolPlan{{Control: "compare", Tool: "authz-matrix", ResponseInput: &HTTPResponseInput{HTTPResponseInputContract}, Inputs: []workflow.ArtifactBinding{
			{Kind: "artifact", Role: "target", ID: 1, Version: 1, SHA256: strings.Repeat("1", 64)},
		}}}}
	if err := p.validateResponseInputs(); err != nil {
		t.Fatal(err)
	}
	brief := p.controlBriefs()[0]
	if brief.ResponseInput == nil || len(brief.ResponseInput.Arguments) != 2 {
		t.Fatal("argument contract not delivered")
	}
	guide := responseInputGuidance(run{plan: p})
	if !strings.Contains(guide, "json_pointer") || !strings.Contains(guide, "authorization vulnerability") {
		t.Fatal("missing binding or interpretation guidance")
	}
	message, err := roundMessage(run{plan: p})
	if err != nil || strings.Contains(message, "Do not repeat a completed control.") ||
		!strings.Contains(message, coreb.ResearchStepControlReuseGuidanceV5) {
		t.Fatal("HTTP argument guidance contradicted by the generic no-repeat rule", err)
	}
	old := p
	old.Tools = append([]ToolPlan(nil), p.Tools...)
	old.Tools[0].ResponseInput = nil
	if old.controlBriefs()[0].ResponseInput != nil || responseInputGuidance(run{plan: old}) != "" {
		t.Fatal("legacy plan widened")
	}
	message, err = roundMessage(run{plan: old})
	if err != nil || !strings.Contains(message, "Do not repeat a completed control.") {
		t.Fatal("legacy no-repeat instruction changed", err)
	}
	p.ResultProfile = agentruntime.RedTeamAction
	if p.validateResponseInputs() == nil {
		t.Fatal("unsupported profile accepted")
	}
	if _, err := decodeHTTPArguments(map[string]json.RawMessage{"source_observation": json.RawMessage(`"obs:1"`), "json_pointer": json.RawMessage(`"/id"`), "url": json.RawMessage(`"http://other"`)}); err == nil {
		t.Fatal("free url argument accepted")
	}
}

func TestHTTPResponseArgumentsDoNotTreatNullAsRootPointer(t *testing.T) {
	for _, pointer := range []string{`null`, `false`, `1`, `{}`, `[]`} {
		if _, err := decodeHTTPArguments(map[string]json.RawMessage{
			"source_observation": json.RawMessage(`"obs:1"`), "json_pointer": json.RawMessage(pointer),
		}); err == nil {
			t.Fatalf("non-string pointer accepted: %s", pointer)
		}
	}
	got, err := decodeHTTPArguments(map[string]json.RawMessage{
		"source_observation": json.RawMessage(`"obs:1"`), "json_pointer": json.RawMessage(`""`),
	})
	if err != nil || got.JSONPointer != "" {
		t.Fatal("explicit empty JSON Pointer must still select the root scalar", err)
	}
}

func TestRepeatedHTTPControlKeepsSeparateEvidenceRoles(t *testing.T) {
	a := Action{Control: "compare", Ordinal: 2, ResponseInput: &HTTPInputProvenance{}}
	b := a
	b.Ordinal = 3
	for _, member := range []string{"input", "stdout", "stderr", "observation"} {
		if a.contextRole(member) == b.contextRole(member) {
			t.Fatal("successive derived requests alias the same Context role")
		}
	}
	a.ResponseInput = nil
	if a.contextRole("stdout") != "compare-stdout" {
		t.Fatal("historical role changed")
	}
}
