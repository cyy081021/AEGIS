package coreb

import (
	"crypto/sha256"
	"testing"
)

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
