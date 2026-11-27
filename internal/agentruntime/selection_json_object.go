package agentruntime

import (
	"encoding/json"
	"unicode/utf8"
)

// SelectionChatJSONObjectV1 identifies the explicitly selected DeepSeek
// Chat Completions JSON Object bridge protocol. Never infer it from a reply.
const SelectionChatJSONObjectV1 = "deepseek-chat-completions-json-object@1"

const selectionJSONObjectRule = "context-selection-json-object-type@1"

type SelectionProtocolChange struct {
	Rule         string `json:"rule"`
	RemovedPath  string `json:"removed_path"`
	RemovedValue string `json:"removed_value"`
	BeforeSHA256 string `json:"before_sha256"`
	AfterSHA256  string `json:"after_sha256"`
}

// AdaptSelectionJSONObject is the explicit compatibility boundary for the
// named bridge. Leave the input intact for the original response receipt.
// The returned change describes an attempted conversion even when ordinary
// result validation rejects the converted body. Publication must still check
// candidate membership, mandatory sources, authorization and final capacity.
func AdaptSelectionJSONObject(pin ContractPin, protocol string, raw json.RawMessage, count int) (json.RawMessage, *SelectionProtocolChange, error) {
	if !IsContextSelection(pin.Key) {
		return nil, nil, errOutput
	}
	expected, _, _ := ResultContract(pin.Key)
	contract := "context-selection@1"
	if pin.Key == ContextSelectionV2 {
		contract = "context-selection@2"
	}
	if protocol != SelectionChatJSONObjectV1 || pin != expected || !validSourceCount(pin, count) ||
		len(raw) > 20000 || !utf8.Valid(raw) || uniqueKeys(raw) != nil {
		return nil, nil, errOutput
	}

	if !exactFields(raw, "type", "contract", "selected", "coverage", "read_requests", "decision") {
		draft, err := validateContractResult(pin, string(raw), count)
		return draft, nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, nil, errOutput
	}
	if string(fields["type"]) != `"json_object"` || string(fields["contract"]) != `"`+contract+`"` {
		return nil, nil, errOutput
	}
	delete(fields, "type")
	normalized, err := json.Marshal(fields)
	if err != nil {
		return nil, nil, errOutput
	}
	change := &SelectionProtocolChange{
		Rule:         selectionJSONObjectRule,
		RemovedPath:  "/type",
		RemovedValue: "json_object",
		BeforeSHA256: hash(raw),
		AfterSHA256:  hash(normalized),
	}
	draft, err := validateContractResult(pin, string(normalized), count)
	return draft, change, err
}
