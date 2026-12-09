package agentruntime

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestAdaptSelectionJSONObjectPreservesBusinessFields(t *testing.T) {
	pin, _, _ := ResultContract(ContextSelection)
	marker := json.RawMessage(strings.Replace(bundledSelection, "{", `{"type":"json_object",`, 1))
	before := bytes.Clone(marker)
	if _, err := validateContractResult(pin, string(marker), 2); err == nil {
		t.Fatal("strict production path accepted a bridge marker")
	}
	draft, change, err := AdaptSelectionJSONObject(pin, SelectionChatJSONObjectV1, marker, 2)
	if err != nil || change == nil {
		t.Fatalf("adapted response: %v, change=%v", err, change)
	}
	var actual, want map[string]any
	if err := json.Unmarshal(draft, &actual); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(bundledSelection), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, want) || !bytes.Equal(marker, before) {
		t.Fatalf("adapter changed business fields or the original bytes")
	}
	if *change != (SelectionProtocolChange{
		Rule: "context-selection-json-object-type@1", RemovedPath: "/type", RemovedValue: "json_object",
		BeforeSHA256: hash(before), AfterSHA256: hash(draft),
	}) {
		t.Fatalf("incomplete conversion evidence: %#v", change)
	}

	draft, change, err = AdaptSelectionJSONObject(pin, SelectionChatJSONObjectV1, draft, 2)
	if err != nil || change != nil || hash(draft) == hash(before) {
		t.Fatalf("already canonical response must be accepted without a second conversion")
	}
}

func TestAdaptSelectionJSONObjectFailsClosed(t *testing.T) {
	pin, _, _ := ResultContract(ContextSelection)
	other, _, _ := ResultContract(DocumentReview)
	legacy := strings.Replace(bundledSelection, "{", `{"type":"json_object",`, 1)
	for _, tc := range []struct {
		name, raw string
		change    bool
	}{
		{"ambiguous alias", strings.Replace(bundledSelection, `"contract":`, `"type":`, 1), false},
		{"ambiguous marker with a contract", strings.Replace(legacy, `"json_object"`, `"context-selection@1"`, 1), false},
		{"bad contract", strings.Replace(legacy, "context-selection@1", "context-selection@2", 1), false},
		{"unknown marker", strings.Replace(legacy, `"json_object"`, `"other"`, 1), false},
		{"null marker", strings.Replace(legacy, `"json_object"`, "null", 1), false},
		{"unobserved encoded marker", strings.Replace(legacy, `"json_object"`, `"json_\u006fbject"`, 1), false},
		{"marker with surplus root field", strings.Replace(legacy, "{", `{"extra":true,`, 1), false},
		{"duplicate root marker", strings.Replace(legacy, "{", `{"type":"json_object",`, 1), false},
		{"duplicate nested field", strings.Replace(legacy, `"priority":1`, `"priority":1,"priority":2`, 1), false},
		{"nested unknown field", strings.Replace(legacy, `"priority":1`, `"priority":1,"type":"json_object"`, 1), true},
		{"overlong conflict", strings.Replace(legacy, "Current notices disagree on the same entrance.", strings.Repeat("文", 161), 1), true},
		{"invalid handle syntax", strings.Replace(legacy, "span-11", "span-011", 1), true},
		{"unauthorized read request", strings.Replace(legacy, `"read_requests":[]`, `"read_requests":[{}]`, 1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft, change, err := AdaptSelectionJSONObject(pin, SelectionChatJSONObjectV1, json.RawMessage(tc.raw), 2)
			if err == nil || draft != nil || (change != nil) != tc.change {
				t.Fatalf("unexpected result: draft=%s, change=%v, err=%v", draft, change, err)
			}
		})
	}
	for _, scope := range []struct {
		pin      ContractPin
		protocol string
		count    int
	}{
		{pin, "local-chat-json@2", 2}, {other, SelectionChatJSONObjectV1, 2}, {pin, SelectionChatJSONObjectV1, MaxSourceCount + 1},
	} {
		draft, change, err := AdaptSelectionJSONObject(scope.pin, scope.protocol, json.RawMessage(legacy), scope.count)
		if err == nil || draft != nil || change != nil {
			t.Fatalf("accepted wrong compatibility scope: %#v", scope)
		}
	}
}
