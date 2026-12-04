package agentruntime

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestCloudWireRequestFitsLedgerBoundAtMaximumMessageSize(t *testing.T) {
	const maxMessages = 80 << 10
	pin, _, ok := ResultContract(ResearchStep)
	if !ok {
		t.Fatal("research-step result contract unavailable")
	}
	// Keep the raw message JSON canonical. encoding/json compacts a RawMessage
	// before embedding it in the wire envelope, so insignificant whitespace
	// outside strings would make the payload shorter than the configured limit.
	prefix := []byte(`[{"role":"user","content":"`)
	suffix := []byte(`"}]`)
	if len(prefix)+len(suffix) > maxMessages {
		t.Fatal("maximum message size too small for fixture")
	}
	messages := make([]byte, 0, maxMessages)
	messages = append(messages, prefix...)
	messages = append(messages, bytes.Repeat([]byte("x"), maxMessages-len(prefix)-len(suffix))...)
	messages = append(messages, suffix...)
	if len(messages) != maxMessages || !json.Valid(messages) {
		t.Fatalf("fixture is not valid %d-byte messages JSON", maxMessages)
	}

	deployments := []CloudDeployment{
		{Provider: "openai", Model: "gpt-6.2-sol", Endpoint: "https://api.openai.com/v1/chat/completions",
			Protocol: OpenAIProtocol, Reasoning: "high", MaxInputBytes: maxMessages, MaxOutput: 8192, TimeoutSeconds: 100},
		{Provider: "deepseek", Model: "deepseek-flash", Endpoint: "https://api.deepseek.com/chat/completions",
			Protocol: DeepSeekProtocol, MaxInputBytes: maxMessages, MaxOutput: 8192, TimeoutSeconds: 100},
	}
	for _, deployment := range deployments {
		t.Run(deployment.Provider, func(t *testing.T) {
			if !deployment.valid() {
				t.Fatal("maximum-input fixture deployment is invalid")
			}
			wire, err := deployment.payload(json.RawMessage(messages), pin)
			if err != nil {
				t.Fatalf("prepare maximum input: %v", err)
			}
			if len(wire) > MaxCloudRequestBytes {
				t.Fatalf("wire request is %d bytes; ledger bound is %d", len(wire), MaxCloudRequestBytes)
			}
			var decoded struct {
				Messages json.RawMessage `json:"messages"`
			}
			if err = json.Unmarshal(wire, &decoded); err != nil || !bytes.Equal(decoded.Messages, messages) {
				t.Fatalf("wire changed max-size messages: unmarshal=%v got=%d want=%d", err, len(decoded.Messages), len(messages))
			}
		})
	}
}
