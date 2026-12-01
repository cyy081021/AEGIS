package agentruntime

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestNativeResearchProfilesPreparePinnedWire(t *testing.T) {
	profiles := []struct {
		key  string
		hash string
	}{
		{ResearchStep, "7787fc5f814ffa452c36392517b05275d0216e0563af742a2216dc565c6eac81"},
		{RedTeamAction, "bcd6d92dd3639fb6db4ecc01347767f44f4560c744ff5e1eddb93fccd8a81a9c"},
		{QuestionProposal, "5df0d5e298850961383389a7b46b42905fefa7764edd598d21dbda076043bd33"},
		{QuestionCheck, "a839a050eafbb3e54439f44f4c629bb1ee66469f989fab70723222750abf44c3"},
	}
	messages := json.RawMessage(`[{"role":"system","content":"pinned system"},{"role":"user","content":"pinned input"}]`)
	model := localModel{model: "pinned-model"}

	for _, profile := range profiles {
		t.Run(profile.key, func(t *testing.T) {
			pin, original, ok := ResultContract(profile.key)
			if !ok {
				t.Fatal("registered result profile disappeared")
			}
			if pin != (ContractPin{Key: profile.key, Version: 1, SHA256: profile.hash}) || hash(original) != profile.hash {
				t.Fatalf("contract pin/hash changed: pin=%+v hash=%s", pin, hash(original))
			}

			for _, count := range []int{1, 3} {
				const reserve = 73
				const invocation = 19
				wire, err := model.PrepareContract(messages, pin, reserve, invocation, count)
				if err != nil {
					t.Fatalf("PrepareContract count=%d: %v", count, err)
				}
				var req struct {
					Model          string          `json:"model"`
					Messages       json.RawMessage `json:"messages"`
					Stream         bool            `json:"stream"`
					Temperature    float64         `json:"temperature"`
					MaxTokens      int             `json:"max_tokens"`
					ResponseFormat struct {
						Type       string `json:"type"`
						JSONSchema struct {
							Name   string          `json:"name"`
							Strict bool            `json:"strict"`
							Schema json.RawMessage `json:"schema"`
						} `json:"json_schema"`
					} `json:"response_format"`
				}
				if err := json.Unmarshal(wire, &req); err != nil {
					t.Fatalf("decode wire request: %v", err)
				}
				if req.Model != model.model || !bytes.Equal(req.Messages, messages) || req.Stream || req.Temperature != 0 || req.MaxTokens != reserve {
					t.Fatalf("wire request changed pinned messages or generation controls: %s", wire)
				}
				if req.ResponseFormat.Type != "json_schema" || !req.ResponseFormat.JSONSchema.Strict ||
					req.ResponseFormat.JSONSchema.Name != strings.ReplaceAll(profile.key, "-", "_") {
					t.Fatalf("wrong structured output envelope: %s", wire)
				}

				var actual, source map[string]any
				if err := json.Unmarshal(req.ResponseFormat.JSONSchema.Schema, &actual); err != nil {
					t.Fatalf("decode wire schema: %v", err)
				}
				if err := json.Unmarshal(original, &source); err != nil {
					t.Fatalf("decode pinned schema: %v", err)
				}
				if profile.key == ResearchStep || profile.key == RedTeamAction {
					checkTopLevelCitationBounds(t, actual, count)
					checkPinnedSchemaExceptCitationBounds(t, actual, source)
				} else if !jsonEqual(actual, source) {
					t.Fatalf("question profile schema was modified: got %s want %s", req.ResponseFormat.JSONSchema.Schema, original)
				}
				if hash(original) != pin.SHA256 {
					t.Fatal("wire generation mutated the registered schema bytes")
				}
			}

			if _, err := model.PrepareContract(messages, pin, 73, 19, 0); !errors.Is(err, errOutput) {
				t.Fatalf("source count 0 must follow validSourceCount and reject, got %v", err)
			}
		})
	}
}

func TestNativeResearchTopLevelCitationBoundaries(t *testing.T) {
	for _, key := range []string{ResearchStep, RedTeamAction} {
		t.Run(key, func(t *testing.T) {
			pin, _, ok := ResultContract(key)
			if !ok {
				t.Fatal("profile not registered")
			}
			model := localModel{model: "pinned-model"}
			for _, count := range []int{1, 3} {
				wire, err := model.PrepareContract(
					json.RawMessage(`[]`), pin, 73, 19, count)
				if err != nil {
					t.Fatalf("PrepareContract count=%d: %v", count, err)
				}
				var req struct {
					ResponseFormat struct {
						JSONSchema struct {
							Schema json.RawMessage `json:"schema"`
						} `json:"json_schema"`
					} `json:"response_format"`
				}
				if err := json.Unmarshal(wire, &req); err != nil {
					t.Fatal(err)
				}
				var schema map[string]any
				if err := json.Unmarshal(req.ResponseFormat.JSONSchema.Schema, &schema); err != nil {
					t.Fatal(err)
				}
				checkTopLevelCitationBounds(t, schema, count)
			}

			for _, tc := range []struct {
				count int
				cites []int
				ok    bool
			}{
				{1, []int{}, true},
				{1, []int{1}, true},
				{1, []int{2}, false},
				{3, []int{1, 2, 3}, true},
				{3, []int{4}, false},
			} {
				raw := nativeCitationResult(t, key, tc.cites)
				_, err := validateContractResult(pin, string(raw), tc.count)
				if (err == nil) != tc.ok {
					t.Fatalf("count=%d citations=%v accepted=%t, want %t (err=%v)", tc.count, tc.cites, err == nil, tc.ok, err)
				}
			}
		})
	}
}

func nativeCitationResult(t *testing.T, key string, citations []int) json.RawMessage {
	t.Helper()
	if key == ResearchStep {
		raw, err := json.Marshal(map[string]any{
			"schema_version": 1, "kind": "finish", "thought": "bounded citation test",
			"citations": citations, "summary": "done",
		})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	raw, err := json.Marshal(map[string]any{
		"schema_version": 1, "thought": "bounded citation test", "finished": true,
		"summary": "done", "citations": citations,
		"action": map[string]any{"tool": RedTeamFinish, "arguments": map[string]any{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func checkTopLevelCitationBounds(t *testing.T, schema map[string]any, count int) {
	t.Helper()
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatal("schema has no top-level properties")
	}
	citations, ok := props["citations"].(map[string]any)
	if !ok {
		t.Fatal("citations must remain an optional top-level array")
	}
	if max, ok := citations["maxItems"].(float64); !ok || int(max) != count {
		t.Fatalf("maxItems=%v, want %d", citations["maxItems"], count)
	}
	items, ok := citations["items"].(map[string]any)
	if !ok {
		t.Fatal("citation item schema missing")
	}
	if max, ok := items["maximum"].(float64); !ok || int(max) != count {
		t.Fatalf("citation maximum=%v, want %d", items["maximum"], count)
	}
	if min, ok := citations["minItems"].(float64); ok && min != 0 {
		t.Fatalf("optional citations gained a nonzero minItems: %v", min)
	}
}

func checkPinnedSchemaExceptCitationBounds(t *testing.T, actual, source map[string]any) {
	t.Helper()
	actualProps := actual["properties"].(map[string]any)
	sourceProps := source["properties"].(map[string]any)
	actualCitation := actualProps["citations"].(map[string]any)
	sourceCitation := sourceProps["citations"].(map[string]any)
	items := actualCitation["items"].(map[string]any)
	sourceItems := sourceCitation["items"].(map[string]any)
	delete(actualCitation, "maxItems")
	delete(items, "maximum")
	delete(sourceCitation, "maxItems")
	delete(sourceItems, "maximum")
	if !jsonEqual(actual, source) {
		t.Fatalf("wire schema changed outside allowed citation bounds: got %#v want %#v", actual, source)
	}
}

func jsonEqual(a, b any) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}
