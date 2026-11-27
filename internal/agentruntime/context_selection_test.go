package agentruntime

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

const bundledSelection = `{
  "contract":"context-selection@1",
  "selected":[
    {"span_handle":"span-2","priority":1,"bundle":"sunday-entry","covers":["Sunday admission"],"role":"supporting"},
    {"span_handle":"span-11","priority":2,"bundle":"sunday-entry","covers":["周日禁止由后门进入"],"role":"counterevidence"}
  ],
  "coverage":{
    "status":"sufficient","covered":["Sunday admission conditions","后门规则"],
    "missing":[],"conflicts":["Current notices disagree on the same entrance."]
  },
  "read_requests":[],
  "decision":"selection_ready"
}`

const noSourceSelection = `{
  "contract":"context-selection@1",
  "selected":[],
  "coverage":{"status":"insufficient","covered":[],"missing":["开始日期"],"conflicts":[]},
  "read_requests":[],
  "decision":"selection_ready"
}`

func TestDecodeSelectionPreservesBilingualBundle(t *testing.T) {
	got, err := DecodeSelection(json.RawMessage(bundledSelection))
	if err != nil {
		t.Fatal(err)
	}
	want := SelectionPlan{
		Contract: "context-selection@1",
		Selected: []SelectedSpan{
			{Handle: "span-2", Priority: 1, Bundle: "sunday-entry", Covers: []string{"Sunday admission"}, Role: "supporting"},
			{Handle: "span-11", Priority: 2, Bundle: "sunday-entry", Covers: []string{"周日禁止由后门进入"}, Role: "counterevidence"},
		},
		Coverage: SelectionCoverage{
			Status: "sufficient", Covered: []string{"Sunday admission conditions", "后门规则"},
			Missing: []string{}, Conflicts: []string{"Current notices disagree on the same entrance."},
		},
		Reads:    []json.RawMessage{},
		Decision: "selection_ready",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded plan = %#v, want %#v", got, want)
	}
}

func TestDecodeSelectionStrictFieldsAndCoverage(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"empty selection with known gap", noSourceSelection, true},
		{"partial with covered and missing", strings.NewReplacer(`"sufficient"`, `"partial"`, `"missing":[]`, `"missing":["开始日期"]`).Replace(bundledSelection), true},
		{"uncertain with selected opposing evidence", strings.Replace(bundledSelection, `"sufficient"`, `"uncertain"`, 1), true},
		{"wrong version", strings.Replace(bundledSelection, "context-selection@1", "context-selection@2", 1), false},
		{"unknown root field", strings.Replace(bundledSelection, `"decision":"selection_ready"`, `"decision":"selection_ready","debug":true`, 1), false},
		{"duplicate decision", strings.Replace(bundledSelection, `"decision":"selection_ready"`, `"decision":"retry","decision":"selection_ready"`, 1), false},
		{"missing decision", strings.Replace(bundledSelection, ",\n  \"decision\":\"selection_ready\"", "", 1), false},
		{"duplicate coverage key", strings.Replace(bundledSelection, `"status":"sufficient"`, `"status":"partial","status":"sufficient"`, 1), false},
		{"unknown coverage field", strings.Replace(bundledSelection, `"missing":[]`, `"missing":[],"request_url":"example.invalid"`, 1), false},
		{"duplicate span field", strings.Replace(bundledSelection, `"priority":1`, `"priority":0,"priority":1`, 1), false},
		{"unknown span field", strings.Replace(bundledSelection, `"priority":1`, `"rank":1`, 1), false},
		{"duplicate handle", strings.Replace(bundledSelection, "span-11", "span-2", 1), false},
		{"malformed handle", strings.Replace(bundledSelection, "span-2", "span-02", 1), false},
		{"unknown role", strings.Replace(bundledSelection, `"supporting"`, `"unknown"`, 1), false},
		{"blank covered term", strings.Replace(bundledSelection, `"Sunday admission"`, `"   "`, 1), false},
		{"empty span coverage", strings.Replace(bundledSelection, `"covers":["Sunday admission"]`, `"covers":[]`, 1), false},
		{"null collection", strings.Replace(bundledSelection, `"read_requests":[]`, `"read_requests":null`, 1), false},
		{"one unauthorized read", strings.Replace(bundledSelection, `"read_requests":[]`, `"read_requests":[{"span_handle":"span-11"}]`, 1), false},
		{"sufficient with missing evidence", strings.Replace(bundledSelection, `"missing":[]`, `"missing":["begin date"]`, 1), false},
		{"sufficient without covered terms", strings.Replace(bundledSelection, `"covered":["Sunday admission conditions","后门规则"]`, `"covered":[]`, 1), false},
		{"sufficient without a selection", strings.NewReplacer(`"insufficient"`, `"sufficient"`, `"covered":[]`, `"covered":["entry"]`, `"missing":["开始日期"]`, `"missing":[]`).Replace(noSourceSelection), false},
		{"claimed coverage with an empty selection", strings.Replace(noSourceSelection, `"covered":[]`, `"covered":["entry"]`, 1), false},
		{"claimed conflict with an empty selection", strings.Replace(noSourceSelection, `"conflicts":[]`, `"conflicts":["overlapping rules"]`, 1), false},
		{"partial without missing evidence", strings.Replace(bundledSelection, `"sufficient"`, `"partial"`, 1), false},
		{"insufficient without identified gap", strings.Replace(noSourceSelection, `"missing":["开始日期"]`, `"missing":[]`, 1), false},
		{"surplus result object", noSourceSelection + " {}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := DecodeSelection(json.RawMessage(tc.body))
			if (err == nil) != tc.ok {
				t.Fatalf("DecodeSelection error = %v, want accepted = %v", err, tc.ok)
			}
		})
	}
}

func TestDecodeSelectionHonorsDeclaredBounds(t *testing.T) {
	plan, err := DecodeSelection(json.RawMessage(bundledSelection))
	if err != nil {
		t.Fatal(err)
	}
	plan.Selected = []SelectedSpan{}
	for i := 1; i <= 16; i++ {
		plan.Selected = append(plan.Selected, SelectedSpan{
			Handle: fmt.Sprintf("span-%d", i), Priority: i,
			Bundle: strings.Repeat("版", 40), Covers: []string{strings.Repeat("条", 160)}, Role: "supporting",
		})
	}
	for _, tc := range []struct {
		name string
		edit func(*SelectionPlan)
		ok   bool
	}{
		{"all boundaries", func(*SelectionPlan) {}, true},
		{"priority above sixteen", func(p *SelectionPlan) { p.Selected[0].Priority = 17 }, false},
		{"bundle above forty runes", func(p *SelectionPlan) { p.Selected[0].Bundle += "版" }, false},
		{"term above one hundred sixty runes", func(p *SelectionPlan) { p.Selected[0].Covers = []string{strings.Repeat("条", 161)} }, false},
		{"seventeenth span", func(p *SelectionPlan) {
			last := p.Selected[len(p.Selected)-1]
			last.Handle = "span-17"
			p.Selected = append(p.Selected, last)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := plan
			v.Selected = append([]SelectedSpan(nil), plan.Selected...)
			tc.edit(&v)
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			_, err = DecodeSelection(raw)
			if (err == nil) != tc.ok {
				t.Fatalf("DecodeSelection error = %v, want accepted = %v", err, tc.ok)
			}
		})
	}
}

func TestDecodeSelectionNaturalLanguageCodePointLimits(t *testing.T) {
	for _, field := range []struct {
		name string
		set  func(*SelectionPlan, string)
	}{
		{"span covers", func(p *SelectionPlan, text string) { p.Selected[0].Covers = []string{text} }},
		{"covered", func(p *SelectionPlan, text string) { p.Coverage.Covered = []string{text} }},
		{"missing", func(p *SelectionPlan, text string) { p.Coverage.Missing = []string{text} }},
		{"conflicts", func(p *SelectionPlan, text string) { p.Coverage.Conflicts = []string{text} }},
	} {
		for _, length := range []int{160, 161} {
			t.Run(fmt.Sprintf("%s/%d", field.name, length), func(t *testing.T) {
				plan, err := DecodeSelection(json.RawMessage(bundledSelection))
				if err != nil {
					t.Fatal(err)
				}
				plan.Coverage.Status = "partial"
				plan.Coverage.Missing = []string{"Required hours are absent from the current edition."}
				field.set(&plan, strings.Repeat("📖", length))
				raw, err := json.Marshal(plan)
				if err != nil {
					t.Fatal(err)
				}
				pin, _, _ := ResultContract(ContextSelection)
				valid, err := validateContractResult(pin, string(raw), len(plan.Selected))
				if length == 161 {
					if err == nil || valid != nil {
						t.Fatalf("overlong term was accepted or rewritten: %s", valid)
					}
					return
				}
				if err != nil || string(valid) != string(raw) {
					t.Fatalf("partial result must keep its full evidence references and exact content: %s, %v", valid, err)
				}
			})
		}
	}
}

func TestVersionedConflictExplanationLengthKeepsV1Frozen(t *testing.T) {
	conflict := "v1 access-cross-return returns B-1 protected content; v2 access-v2-retest denies B-1 under same dataset/identity/item — differing outcomes across builds, cause not asserted"
	if got := utf8.RuneCountInString(conflict); got != 172 {
		t.Fatalf("frozen SEC-08 conflict length = %d, want 172", got)
	}
	plan, err := DecodeSelection(json.RawMessage(bundledSelection))
	if err != nil {
		t.Fatal(err)
	}
	plan.Coverage.Conflicts = []string{conflict}
	v1, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeSelection(v1); err == nil {
		t.Fatal("frozen 172-rune SEC-08 conflict passed historical v1")
	}
	plan.Contract = "context-selection@2"
	v2, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeSelectionV2(v2); err != nil {
		t.Fatalf("v2 rejected frozen SEC-08 conflict: %v", err)
	}
	plan.Coverage.Conflicts = []string{strings.Repeat("界", 241)}
	v2, err = json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeSelectionV2(v2); err == nil {
		t.Fatal("v2 accepted conflict explanation above 240 runes")
	}
}

func TestFrozenSEC08RawReplayWithVersionOnlyDiagnosticCopy(t *testing.T) {
	path := "../../docs/verification/context-selector/security-devset/live/remote/SEC-08-selector.receipt.json"
	receipt, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var frozen struct {
		Response struct {
			Response struct {
				Choices []struct {
					Message struct {
						Content string `json:"content"`
					} `json:"message"`
				} `json:"choices"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := json.Unmarshal(receipt, &frozen); err != nil || len(frozen.Response.Response.Choices) != 1 {
		t.Fatalf("decode frozen SEC-08 receipt: choices=%d err=%v", len(frozen.Response.Response.Choices), err)
	}
	raw := frozen.Response.Response.Choices[0].Message.Content
	if !strings.Contains(raw, `"contract":"context-selection@1"`) {
		t.Fatal("frozen SEC-08 response lost its original v1 tag")
	}
	if _, err := DecodeSelection(json.RawMessage(raw)); err == nil {
		t.Fatal("frozen SEC-08 172-rune conflict no longer fails historical v1")
	}
	diagnostic := strings.Replace(raw, `"contract":"context-selection@1"`, `"contract":"context-selection@2"`, 1)
	if diagnostic == raw {
		t.Fatal("diagnostic copy did not replace exactly the Selector version tag")
	}
	if _, err := DecodeSelectionV2(json.RawMessage(diagnostic)); err != nil {
		t.Fatalf("v2 did not accept otherwise unchanged frozen SEC-08 response: %v", err)
	}
}

func TestContextSelectionV2PinAndExplicitJSONObjectBridge(t *testing.T) {
	legacyPin, legacySchema, ok := ResultContract(ContextSelection)
	if !ok || legacyPin.Key != ContextSelection || legacyPin.Version != 1 ||
		legacyPin.SHA256 != "a2da79f547ddc3b1b00a7075532f68debd0e5aaaf200c89aaff2ca91180b942c" || legacyPin.SHA256 != hash(legacySchema) {
		t.Fatalf("historical v1 pin changed: %#v", legacyPin)
	}
	newPin, newSchema, ok := ResultContract(ContextSelectionV2)
	if !ok || newPin.Key != ContextSelectionV2 || newPin.Version != 1 || newPin.SHA256 != hash(newSchema) || newPin.SHA256 == legacyPin.SHA256 {
		t.Fatalf("unexpected v2 pin: %#v", newPin)
	}
	v2 := strings.Replace(bundledSelection, "context-selection@1", "context-selection@2", 1)
	if _, err := validateContractResult(newPin, v2, 2); err != nil {
		t.Fatalf("v2 result contract rejected its body: %v", err)
	}
	bridge := strings.Replace(v2, "{", `{"type":"json_object",`, 1)
	normalized, change, err := AdaptSelectionJSONObject(newPin, SelectionChatJSONObjectV1, json.RawMessage(bridge), 2)
	if err != nil || change == nil {
		t.Fatalf("v2 explicit JSON Object bridge rejected: change=%#v err=%v", change, err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(bridge), &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "type")
	want, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if string(normalized) != string(want) || change.Rule != selectionJSONObjectRule || change.RemovedPath != "/type" {
		t.Fatalf("unexpected v2 normalization: %s, %#v", normalized, change)
	}
}

func TestContextSelectionResultContract(t *testing.T) {
	pin, schema, ok := ResultContract(ContextSelection)
	if !ok || pin.Key != ContextSelection || pin.Version != 1 || pin.SHA256 != hash(schema) {
		t.Fatalf("unrecognizable context selection schema pin: %#v", pin)
	}
	model := localModel{model: "fixture"}
	messages := json.RawMessage(`[{"role":"user","content":"Compare the current Sunday notices."}]`)
	wire, err := model.PrepareContract(messages, pin, 384, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Messages json.RawMessage
		Reserve  int `json:"max_tokens"`
		Format   struct {
			Type string
			JSON struct {
				Name   string
				Strict bool
				Schema any
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	var wantSchema any
	if err := json.Unmarshal(wire, &body); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(schema, &wantSchema); err != nil {
		t.Fatal(err)
	}
	if body.Reserve != 384 || string(body.Messages) != string(messages) ||
		body.Format.Type != "json_schema" || body.Format.JSON.Name != "context_selection" ||
		!body.Format.JSON.Strict || !reflect.DeepEqual(body.Format.JSON.Schema, wantSchema) {
		t.Fatalf("provider request did not carry the pinned grammar: %s", wire)
	}
	if got, err := validateContractResult(pin, noSourceSelection, 0); err != nil || string(got) != noSourceSelection {
		t.Fatalf("source-free selection: %s, %v", got, err)
	}
	if got, err := validateContractResult(pin, bundledSelection, 2); err != nil || string(got) != bundledSelection {
		t.Fatalf("pinned selection: %s, %v", got, err)
	}
	for _, tc := range []struct{ key, raw string }{
		{"archive-draft", `{"summary":"Two entries.","citations":[2]}`},
		{"experiment-draft", `{"schema_version":1,"observations":[{"text":"Two entries.","source_indices":[2]}],"limitations":[]}`},
		{DocumentReview, `{"status":"complete","summary":"Two entries.","citations":[2]}`},
		{DocumentFeedback, `{"action":"finish","result":{"status":"complete","summary":"Two entries.","citations":[2]}}`},
	} {
		t.Run(tc.key, func(t *testing.T) {
			legacy, _, ok := ResultContract(tc.key)
			if !ok || legacy.SHA256 == pin.SHA256 {
				t.Fatalf("legacy result pin: %#v", legacy)
			}
			if _, err := validateContractResult(legacy, tc.raw, 2); err != nil {
				t.Fatalf("legacy result rejected: %v", err)
			}
			if _, err := validateContractResult(legacy, bundledSelection, 2); err == nil {
				t.Fatal("legacy contract accepted selector output")
			}
			if _, err := validateContractResult(pin, tc.raw, 2); err == nil {
				t.Fatal("selector accepted legacy output")
			}
		})
	}
}
