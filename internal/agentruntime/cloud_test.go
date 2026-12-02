package agentruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/modelcapacity"
)

func solConfig() CloudDeployment {
	return CloudDeployment{"openai", "gpt-6.2-sol", "https://api.openai.com/v1/chat/completions", OpenAIProtocol, "high", 8192, 1024, 2}
}

func TestCloudPreparationAndUsage(t *testing.T) {
	d := solConfig()
	if !d.valid() {
		t.Fatal("invalid example deployment")
	}
	for _, malicious := range []string{"http://api.openai.com/v1/chat/completions", "https://api.openai.com.evil.example/v1/chat/completions",
		"https://api.openai.com/v1/chat/completions?token=credential", "https://another.example/v1/chat/completions"} {
		bad := d
		bad.Endpoint = malicious
		if bad.valid() {
			t.Fatalf("allowed unexpected endpoint %s", malicious)
		}
	}
	pin, _, _ := ResultContract(DocumentReview)
	p := newCloud(&cloudConnection{CloudDeployment: d, key: "synthetic-auth-token"})
	wire, err := p.PrepareContract(json.RawMessage(`[{"role":"user","content":"Output JSON."}]`), pin, 0, 1, 1)
	if err != nil || strings.Contains(string(wire), "synthetic-auth-token") {
		t.Fatalf("unexpected request result: %v", err)
	}
	var args map[string]any
	if err := json.Unmarshal(wire, &args); err != nil || len(args) != 7 || args["store"] != false ||
		args["max_completion_tokens"] != float64(1024) || args["reasoning_effort"] != "high" || args["model"] != d.Model {
		t.Fatalf("wrong OpenAI options: %s", wire)
	}
	if _, err := p.PrepareContract(json.RawMessage(`["synthetic-auth-token"]`), pin, 0, 1, 1); !IsProviderInputRejected(err) {
		t.Fatalf("reflected deployment credential could be dispatched: %v", err)
	}
	r := CloudReceipt{UsageState: "missing"}
	r.measure("openai", json.RawMessage(`{"prompt_tokens":100,"completion_tokens":40,"prompt_tokens_details":{"cached_tokens":10,"cache_write_tokens":30},"completion_tokens_details":{"reasoning_tokens":12}}`))
	if r.UsageState != "reported" || *r.Usage.Uncached != 60 || *r.Usage.Reasoning != 12 {
		t.Fatalf("incorrect usage: %#v", r)
	}
	r = CloudReceipt{UsageState: "missing"}
	r.measure("deepseek", json.RawMessage(`{"prompt_tokens":70,"completion_tokens":6,"prompt_cache_hit_tokens":50,"prompt_cache_miss_tokens":20}`))
	if r.UsageState != "reported" || *r.Usage.Uncached != 20 || r.Usage.CacheWrite != nil || r.Usage.Reasoning != nil {
		t.Fatalf("incorrect DeepSeek usage: %#v", r)
	}
	r = CloudReceipt{UsageState: "missing"}
	r.measure("openai", json.RawMessage(`{"prompt_tokens":100,"completion_tokens":6,"completion_tokens_details":{"reasoning_tokens":12}}`))
	if r.UsageState != "invalid" || r.Usage != nil {
		t.Fatalf("usage became plausible: %#v", r)
	}
}

func TestCloudInputByteBudgetConfigurationAndPreparedMessages(t *testing.T) {
	const thirtyTwoKiB = 32 << 10
	const thirtyEightKiB = 38 << 10
	const fortyEightKiB = 48 << 10
	const sixtyFourKiB = 64 << 10

	base := solConfig()
	pin, _, ok := ResultContract(DocumentReview)
	if !ok {
		t.Fatal("document-review contract unavailable")
	}
	makeMessages := func(size int) []byte {
		prefix := []byte(`[{"role":"user","content":"`)
		suffix := []byte(`"}]`)
		if size < len(prefix)+len(suffix) {
			t.Fatalf("test message size %d is too small", size)
		}
		message := make([]byte, 0, size)
		message = append(message, prefix...)
		message = append(message, bytes.Repeat([]byte("x"), size-len(prefix)-len(suffix))...)
		message = append(message, suffix...)
		if len(message) != size || !json.Valid(message) {
			t.Fatalf("failed to construct %d-byte JSON message", size)
		}
		return message
	}
	checkAndPrepare := func(t *testing.T, d CloudDeployment, messages []byte, wantErr error) {
		t.Helper()
		report, err := d.Check(context.Background(), messages)
		if wantErr != nil {
			if !errors.Is(err, wantErr) || report.InputBytes != len(messages) || report.MaxInputBytes != d.MaxInputBytes {
				t.Fatalf("Check(%d bytes, max %d) = report %#v, err %v; want %v", len(messages), d.MaxInputBytes, report, err, wantErr)
			}
			p := newCloud(&cloudConnection{CloudDeployment: d, key: "synthetic-auth-token"})
			if _, prepareErr := p.PrepareContract(json.RawMessage(messages), pin, 0, 1, 1); !IsProviderInputRejected(prepareErr) {
				t.Fatalf("PrepareContract(%d bytes, max %d) error = %v, want provider input rejection", len(messages), d.MaxInputBytes, prepareErr)
			}
			return
		}
		if err != nil || report.InputBytes != len(messages) || report.MaxInputBytes != d.MaxInputBytes ||
			report.MessagesSHA256 != hash(messages) || report.ContractSHA256 != d.Digest() {
			t.Fatalf("Check(%d bytes, max %d) = report %#v, err %v", len(messages), d.MaxInputBytes, report, err)
		}
		p := newCloud(&cloudConnection{CloudDeployment: d, key: "synthetic-auth-token"})
		wire, err := p.PrepareContract(json.RawMessage(messages), pin, 0, 1, 1)
		if err != nil {
			t.Fatalf("PrepareContract(%d bytes, max %d): %v", len(messages), d.MaxInputBytes, err)
		}
		var prepared struct {
			Messages json.RawMessage `json:"messages"`
		}
		if err := json.Unmarshal(wire, &prepared); err != nil {
			t.Fatalf("decode prepared request: %v", err)
		}
		if !bytes.Equal(prepared.Messages, messages) {
			t.Fatalf("PrepareContract changed or truncated source message: got %d bytes, want %d", len(prepared.Messages), len(messages))
		}
	}

	old := base
	old.MaxInputBytes = thirtyTwoKiB
	if !old.valid() {
		t.Fatal("existing 32 KiB deployment is no longer valid")
	}
	checkAndPrepare(t, old, makeMessages(thirtyTwoKiB), nil)
	checkAndPrepare(t, old, makeMessages(thirtyTwoKiB+1), modelcapacity.ErrBudgetExceeded)
	checkAndPrepare(t, old, makeMessages(thirtyEightKiB), modelcapacity.ErrBudgetExceeded)

	fortyEight := base
	fortyEight.MaxInputBytes = fortyEightKiB
	if !fortyEight.valid() {
		t.Fatal("explicit 48 KiB deployment should be valid")
	}
	checkAndPrepare(t, fortyEight, makeMessages(thirtyEightKiB), nil)

	sixtyFour := base
	sixtyFour.MaxInputBytes = sixtyFourKiB
	if !sixtyFour.valid() {
		t.Fatal("explicit 64 KiB deployment should be valid")
	}
	checkAndPrepare(t, sixtyFour, makeMessages(thirtyEightKiB), nil)
	checkAndPrepare(t, sixtyFour, makeMessages(sixtyFourKiB), nil)
	checkAndPrepare(t, sixtyFour, makeMessages(sixtyFourKiB+1), modelcapacity.ErrBudgetExceeded)

	tooLarge := base
	tooLarge.MaxInputBytes = maxCloudDeploymentInputBytes + 1
	if tooLarge.valid() {
		t.Fatal("deployment above the hard ceiling was accepted")
	}
	if old.Digest() == fortyEight.Digest() || fortyEight.Digest() == sixtyFour.Digest() || old.Digest() == sixtyFour.Digest() {
		t.Fatal("MaxInputBytes change did not alter deployment digest")
	}
}

func TestCloudDoesNotFollowRedirectsOrArchiveKeys(t *testing.T) {
	key := "synthetic-auth-token"
	var redirects atomic.Int32
	dst := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirects.Add(1) }))
	defer dst.Close()
	src := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("missing synthetic authorization")
		}
		w.Header().Set("Location", dst.URL)
		w.WriteHeader(http.StatusFound)
		_, _ = io.WriteString(w, `{"error":{"message":"synthetic-auth-token"}}`)
	}))
	defer src.Close()
	pin, _, _ := ResultContract(DocumentReview)
	p := newCloud(&cloudConnection{CloudDeployment: solConfig(), key: key})
	p.endpoint = src.URL
	p.client.Transport = inspectCloudRequest{src.Client().Transport, t}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	reply, err := p.Exchange(ctx, 1, []byte("{}"), pin, 1)
	if !IsServiceError(err) || reply.Cloud.HTTPStatus != http.StatusFound || !reply.Cloud.CredentialRedacted ||
		strings.Contains(string(reply.Envelope), key) || !strings.Contains(string(reply.Envelope), "[redacted]") || redirects.Load() != 0 {
		t.Fatalf("unexpected cloud redirect evidence: %#v %v", reply, err)
	}
}

type inspectCloudRequest struct {
	http.RoundTripper
	t *testing.T
}

func (i inspectCloudRequest) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.GetBody != nil || r.ContentLength != 2 {
		i.t.Error("cloud request must have one fixed-length, non-rewindable body")
	}
	return i.RoundTripper.RoundTrip(r)
}
