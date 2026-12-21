package coreb

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"
)

func TestRejectedDSMLIsOnlyAFormatSignature(t *testing.T) {
	for _, tc := range []struct {
		content string
		want    bool
	}{
		{`[2,10]</｜｜DSML｜｜ parameter><｜｜DSML｜｜ parameter name="action">ambiguous`, true},
		{`<｜｜DSML｜｜ invoke name="unregistered">never execute`, true},
		{`{"summary":"<｜｜DSML｜｜ invoke> quoted data"}`, false},
		{`{"kind":"act","action":`, false},
		{"   ", false},
		{strings.Repeat("x", 64000) + "<｜｜DSML｜｜", false},
	} {
		if got := rejectedDSML([]byte(tc.content)); got != tc.want {
			t.Fatalf("format signature got %v, want %v", got, tc.want)
		}
	}
}

func TestDSMLReceiptKeepsEnvelopeAndDraftGates(t *testing.T) {
	for _, tc := range []struct {
		finish, model         string
		tool, badDigest, want bool
	}{
		{"stop", "model-a", false, false, true},
		{"length", "model-a", false, false, false},
		{"stop", "model-b", false, false, false},
		{"stop", "model-a", true, false, false},
		{"stop", "model-a", false, true, false},
	} {
		msg := map[string]any{"content": "[2,10]</｜｜DSML｜｜ parameter><｜｜DSML｜｜ invoke>"}
		if tc.tool {
			msg["tool_calls"] = []any{map[string]any{"id": "no"}}
		}
		raw, _ := json.Marshal(map[string]any{"model": tc.model, "choices": []any{map[string]any{"finish_reason": tc.finish, "message": msg}}})
		sum := sha256.Sum256(raw)
		if tc.badDigest {
			sum = sha256.Sum256([]byte("changed"))
		}
		content, complete, err := verifiedRejectedContent(raw, "", "model-a", nil, false, int64(len(raw)), sum[:])
		if err != nil || (complete && rejectedDSML(content)) != tc.want {
			t.Fatalf("receipt gate: complete=%v err=%v want=%v", complete, err, tc.want)
		}
		if _, accepted, _ := verifiedRejectedDraft(raw, "", "model-a", nil, false, int64(len(raw)), sum[:]); accepted {
			t.Fatal("DSML became a JSON draft")
		}
	}
}

func TestVerifiedRejectedDraft(t *testing.T) {
	valid := `{"model":"model-a","choices":[{"finish_reason":"stop","message":{"content":"{\"draft\":true}"}}]}`
	tests := []struct {
		name, raw, provider, deployment, model string
		lengthDelta                            int64
		badDigest                              bool
		want                                   bool
	}{
		{name: "complete inline reply", raw: valid, model: "model-a", want: true},
		{name: "length mismatch", raw: valid, model: "model-a", lengthDelta: 1},
		{name: "digest mismatch", raw: valid, model: "model-a", badDigest: true},
		{name: "finish length", raw: `{"model":"model-a","choices":[{"finish_reason":"length","message":{"content":"x"}}]}`, model: "model-a"},
		{name: "tool calls", raw: `{"model":"model-a","choices":[{"finish_reason":"stop","message":{"content":"x","tool_calls":[{}]}}]}`, model: "model-a"},
		{name: "refusal", raw: `{"model":"model-a","choices":[{"finish_reason":"stop","message":{"content":"x","refusal":"no"}}]}`, model: "model-a"},
		{name: "wrong model", raw: valid, model: "model-b"},
		{name: "empty response model", raw: `{"model":"","choices":[{"finish_reason":"stop","message":{"content":"x"}}]}`, model: "model-a"},
		{name: "empty invocation model", raw: valid, model: ""},
		{name: "duplicate envelope key", raw: `{"model":"model-a","model":"model-b","choices":[{"finish_reason":"stop","message":{"content":"x"}}]}`, model: "model-a"},
		{name: "duplicate draft key", raw: `{"model":"model-a","choices":[{"finish_reason":"stop","message":{"content":"{\"x\":1,\"x\":2}"}}]}`, model: "model-a"},
		{name: "multiple choices", raw: `{"model":"model-a","choices":[{"finish_reason":"stop","message":{"content":"x"}},{"finish_reason":"stop","message":{"content":"y"}}]}`, model: "model-a"},
		{name: "DeepSeek exact model", raw: `{"model":"deepseek-chat","choices":[{"finish_reason":"stop","message":{"content":"{\"draft\":true}"}}]}`, provider: "deepseek", deployment: `{"provider":"deepseek","model":"deepseek-chat"}`, model: "deepseek-chat", want: true},
		{name: "DeepSeek alias rejected", raw: `{"model":"deepseek-chat-v2","choices":[{"finish_reason":"stop","message":{"content":"x"}}]}`, provider: "deepseek", deployment: `{"provider":"deepseek","model":"deepseek-chat"}`, model: "deepseek-chat"},
		{name: "OpenAI deployment alias accepted", raw: `{"model":"gpt-4o-2024-08-06","choices":[{"finish_reason":"stop","message":{"content":"{\"draft\":true}"}}]}`, provider: "openai", deployment: `{"provider":"openai","model":"gpt-4o"}`, model: "gpt-4o", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := []byte(tt.raw)
			sum := sha256.Sum256(raw)
			digest := sum[:]
			if tt.badDigest {
				digest = make([]byte, sha256.Size)
			}
			deployment := []byte(tt.deployment)
			got, complete, err := verifiedRejectedDraft(raw, tt.provider, tt.model, deployment, tt.deployment != "", int64(len(raw))+tt.lengthDelta, digest)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if complete != tt.want {
				t.Fatalf("complete=%v, want %v", complete, tt.want)
			}
			if tt.want && string(got) != `{"draft":true}` {
				t.Fatalf("draft=%s", got)
			}
		})
	}
}

func TestRejectedReceiptRequirements(t *testing.T) {
	tests := []struct {
		name, state, receipt, storage, finish string
		signed, raw, want                     bool
	}{
		{"valid", "invalid_output", "complete", "inline", "stop", false, true, true},
		{"not invalid_output", "refused", "complete", "inline", "stop", false, true, false},
		{"incomplete", "invalid_output", "transport_incomplete", "unavailable", "stop", false, true, false},
		{"file stored", "invalid_output", "complete", "file_sha256", "stop", false, true, false},
		{"signed path", "invalid_output", "complete", "inline", "stop", true, true, false},
		{"missing raw", "invalid_output", "complete", "inline", "stop", false, false, false},
		{"null finish", "invalid_output", "complete", "inline", "", false, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := completeRejectedReceipt(tt.state, tt.receipt, tt.storage, tt.finish, tt.signed, tt.raw); got != tt.want {
				t.Fatalf("completeRejectedReceipt=%v, want %v", got, tt.want)
			}
		})
	}
}

func TestVerifiedIncompleteEnvelope(t *testing.T) {
	tests := []struct {
		name, raw, provider, deployment, model, recordedFinish string
		badDigest                                              bool
		wantKind                                               string
		wantOK                                                 bool
	}{
		{
			name:           "truncated worker length reply",
			raw:            `{"model":"MiniMax-M4","choices":[{"finish_reason":"length","message":{"content":"{\"schema_version\":1,\"kind\":\"finish\",\"summary\":\"part","reasoning_content":"long thought"}}]}`,
			provider:       "minimax",
			deployment:     `{"provider":"minimax","model":"MiniMax-M4"}`,
			model:          "MiniMax-M4",
			recordedFinish: "length",
			wantKind:       "truncated",
			wantOK:         true,
		},
		{
			name:           "blank stop reply with reasoning",
			raw:            `{"model":"deepseek-flash","choices":[{"finish_reason":"stop","message":{"content":"  \n\t ","reasoning_content":"some reasoning"}}]}`,
			provider:       "deepseek",
			deployment:     `{"provider":"deepseek","model":"deepseek-flash"}`,
			model:          "deepseek-flash",
			recordedFinish: "stop",
			wantKind:       "blank",
			wantOK:         true,
		},
		{
			name:           "malformed non-json stop reply",
			raw:            `{"model":"deepseek-flash","choices":[{"finish_reason":"stop","message":{"content":"{\"summary\":\"unescaped \"quote\"\"}"}}]}`,
			provider:       "deepseek",
			deployment:     `{"provider":"deepseek","model":"deepseek-flash"}`,
			model:          "deepseek-flash",
			recordedFinish: "stop",
			wantKind:       "invalid_json",
			wantOK:         true,
		},
		{
			name:           "valid json stop reply not incomplete",
			raw:            `{"model":"deepseek-flash","choices":[{"finish_reason":"stop","message":{"content":"{\"kind\":\"finish\"}"}}]}`,
			provider:       "deepseek",
			deployment:     `{"provider":"deepseek","model":"deepseek-flash"}`,
			model:          "deepseek-flash",
			recordedFinish: "stop",
		},
		{
			name:           "dsml reply stays on dsml path",
			raw:            `{"model":"deepseek-flash","choices":[{"finish_reason":"stop","message":{"content":"<｜｜DSML｜｜ invoke>"}}]}`,
			provider:       "deepseek",
			deployment:     `{"provider":"deepseek","model":"deepseek-flash"}`,
			model:          "deepseek-flash",
			recordedFinish: "stop",
		},
		{
			name:           "finish mismatch rejected",
			raw:            `{"model":"MiniMax-M4","choices":[{"finish_reason":"length","message":{"content":""}}]}`,
			provider:       "minimax",
			deployment:     `{"provider":"minimax","model":"MiniMax-M4"}`,
			model:          "MiniMax-M4",
			recordedFinish: "stop",
		},
		{
			name:           "tool calls rejected",
			raw:            `{"model":"MiniMax-M4","choices":[{"finish_reason":"length","message":{"content":"","tool_calls":[{}]}}]}`,
			provider:       "minimax",
			deployment:     `{"provider":"minimax","model":"MiniMax-M4"}`,
			model:          "MiniMax-M4",
			recordedFinish: "length",
		},
		{
			name:           "refusal rejected",
			raw:            `{"model":"deepseek-flash","choices":[{"finish_reason":"stop","message":{"content":"","refusal":"blocked"}}]}`,
			provider:       "deepseek",
			deployment:     `{"provider":"deepseek","model":"deepseek-flash"}`,
			model:          "deepseek-flash",
			recordedFinish: "stop",
		},
		{
			name:           "digest mismatch rejected",
			raw:            `{"model":"deepseek-flash","choices":[{"finish_reason":"stop","message":{"content":""}}]}`,
			provider:       "deepseek",
			deployment:     `{"provider":"deepseek","model":"deepseek-flash"}`,
			model:          "deepseek-flash",
			recordedFinish: "stop",
			badDigest:      true,
		},
		{
			name:           "wrong response model rejected",
			raw:            `{"model":"other-model","choices":[{"finish_reason":"length","message":{"content":""}}]}`,
			provider:       "deepseek",
			deployment:     `{"provider":"deepseek","model":"deepseek-flash"}`,
			model:          "deepseek-flash",
			recordedFinish: "length",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := []byte(tt.raw)
			sum := sha256.Sum256(raw)
			digest := sum[:]
			if tt.badDigest {
				digest = make([]byte, sha256.Size)
			}
			kind, ok := verifiedIncompleteEnvelope(raw, tt.provider, tt.model, []byte(tt.deployment), tt.deployment != "", int64(len(raw)), digest, tt.recordedFinish)
			if ok != tt.wantOK || kind != tt.wantKind {
				t.Fatalf("got (%q, %v), want (%q, %v)", kind, ok, tt.wantKind, tt.wantOK)
			}
		})
	}
}
