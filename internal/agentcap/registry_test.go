package agentcap

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestBuiltInCapabilitiesValidateAndRoundTrip(t *testing.T) {
	caps := defaults()
	want := map[string]bool{ModelInvokeKey: true, WordsKey: true, DigestKey: true, LinesKey: true}
	if SignedReferenceFixture {
		want[SkillReferenceModelUseKey] = true
	}
	for _, original := range caps {
		if !want[original.Key] {
			t.Fatalf("unexpected built-in key %q", original.Key)
		}
		delete(want, original.Key)
		if err := original.Validate(); err != nil {
			t.Errorf("%s failed validation: %v", original.Key, err)
		}
		encoded, err := json.Marshal(original)
		if err != nil {
			t.Fatalf("marshal %s: %v", original.Key, err)
		}
		var decoded Capability
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("unmarshal %s: %v", original.Key, err)
		}
		if err := decoded.Validate(); err != nil {
			t.Errorf("round-tripped %s failed validation: %v", original.Key, err)
		}
		if !sameDefinition(original, decoded) || original.Enabled != decoded.Enabled {
			t.Errorf("%s definition changed on JSON round trip", original.Key)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing built-in keys: %v", want)
	}
}

func TestSignedReferenceAuthorizationHasNoTool(t *testing.T) {
	if _, ok := toolForKey(SkillReferenceModelUseKey); ok {
		t.Fatal("authorization must not resolve to a tool")
	}
	if _, err := Run(context.Background(), SkillReferenceModelUseKey, "fixture reference"); err != ErrUnknown {
		t.Fatalf("authorization entered the tool runner: %v", err)
	}
}

func TestMCPHandshakeToolsAndDigestResource(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}` + "\n" +
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"aegis://skills/archive-digest@1"}}` + "\n" +
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"archive_digest","arguments":{"text":"hello"}}}` + "\n"
	var out bytes.Buffer
	if err := ServeMCP(bytes.NewBufferString(input), &out); err != nil {
		t.Fatal(err)
	}
	var messages []jsonRPCResponse
	decoder := json.NewDecoder(&out)
	for decoder.More() {
		var msg jsonRPCResponse
		if err := decoder.Decode(&msg); err != nil {
			t.Fatal(err)
		}
		messages = append(messages, msg)
	}
	if len(messages) != 4 {
		t.Fatalf("got %d responses, want 4", len(messages))
	}
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := decodeResult(messages[0], &init); err != nil || init.ProtocolVersion != ProtocolVersion {
		t.Fatalf("bad initialize response: %s", messages[0].Result)
	}
	var listed struct {
		Tools []map[string]json.RawMessage `json:"tools"`
	}
	if err := decodeResult(messages[1], &listed); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{WordsKey, DigestKey, LinesKey} {
		tool, _ := toolForKey(key)
		found := false
		for _, item := range listed.Tools {
			var name, cap string
			_ = json.Unmarshal(item["name"], &name)
			_ = json.Unmarshal(item["capability"], &cap)
			if name == tool && cap == key {
				found = true
			}
		}
		if !found {
			t.Errorf("tool for %s missing", key)
		}
	}
	var resource struct {
		Contents []struct {
			URI    string `json:"uri"`
			Text   string `json:"text"`
			SHA256 string `json:"sha256"`
		} `json:"contents"`
	}
	if err := decodeResult(messages[2], &resource); err != nil || len(resource.Contents) != 1 || resource.Contents[0].URI != DigestSkillURI || skillHash(resource.Contents[0].Text) != DigestSkillSHA256 || resource.Contents[0].SHA256 != DigestSkillSHA256 {
		t.Fatalf("invalid digest skill resource: %s", messages[2].Result)
	}
	var result struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := decodeResult(messages[3], &result); err != nil || result.IsError || len(result.Content) != 1 {
		t.Fatalf("invalid tool result: %s", messages[3].Result)
	}
	var digest map[string]json.RawMessage
	if err := json.Unmarshal([]byte(result.Content[0].Text), &digest); err != nil || len(digest) != 2 {
		t.Fatalf("invalid digest output: %s", result.Content[0].Text)
	}
	if _, err := compute(context.Background(), WordsKey, "one two"); err != nil {
		t.Fatal(err)
	}
}

func TestListedToolRequiresCompatibleFixedTextSchema(t *testing.T) {
	tool := func(schema string) []struct {
		Name        string          `json:"name"`
		InputSchema json.RawMessage `json:"inputSchema"`
		Capability  string          `json:"capability"`
		SkillSHA256 string          `json:"skill_sha256"`
	} {
		return []struct {
			Name        string          `json:"name"`
			InputSchema json.RawMessage `json:"inputSchema"`
			Capability  string          `json:"capability"`
			SkillSHA256 string          `json:"skill_sha256"`
		}{{Name: "archive_words", InputSchema: json.RawMessage(schema), Capability: WordsKey}}
	}
	compatible := `{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string","maxLength":32768}}}`
	for _, tc := range []struct {
		name, schema string
		want         bool
	}{
		{"fixed plain text", compatible, true},
		{"unconstrained object", `{}`, false},
		{"wrong input type", `{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"number","maxLength":32768}}}`, false},
		{"unbounded input", `{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string"}}}`, false},
		{"hidden input constraint", `{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string","maxLength":32768,"minLength":100}}}`, false},
		{"extra required argument", `{"type":"object","additionalProperties":false,"required":["text","path"],"properties":{"text":{"type":"string","maxLength":32768},"path":{"type":"string"}}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := listedTool(tool(tc.schema), "archive_words", WordsKey)
			if got != tc.want {
				t.Fatalf("listedTool accepted=%v want %v", got, tc.want)
			}
		})
	}
}

func decodeResult(message jsonRPCResponse, dst any) error {
	b, err := json.Marshal(message.Result)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func TestCapabilityDescriptorRejectsMutation(t *testing.T) {
	c := defaults()[0]
	c.Description += " changed"
	if err := c.Validate(); err == nil {
		t.Fatal("mutated descriptor passed integrity validation")
	}
}

func TestCompiledDeterministicExtensionIsAdditive(t *testing.T) {
	set := newCapabilitySet()
	key := "sample.upper@1"
	cap := Capability{
		Key: key, Version: 1, Description: "Uppercase supplied text in memory.",
		Source: "extension:sample-extension@1", Implementation: "sample.upper@1",
		Schema:       json.RawMessage(`{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string"}}}`),
		OutputSchema: json.RawMessage(`{"type":"string"}`),
		Dependencies: []string{}, HealthProbe: json.RawMessage(`{"kind":"in_process"}`),
		Resources: json.RawMessage(`{"max_input_bytes":32768}`), Permissions: []string{"project_member:editor_or_owner"}, Enabled: true,
	}
	cap.IntegritySHA256 = capabilityIntegrity(cap)
	if err := set.register(cap, func(_ context.Context, text string) (json.RawMessage, error) {
		return json.Marshal(strings.ToUpper(text))
	}); err != nil {
		t.Fatal(err)
	}
	got, err := set.run(context.Background(), key, "hello")
	if err != nil || string(got) != `"HELLO"` {
		t.Fatalf("extension result %s, error %v", got, err)
	}
	if _, ok := runtimeCapabilities.definitions[key]; ok {
		t.Fatal("test extension changed the service's core capability set")
	}
}
