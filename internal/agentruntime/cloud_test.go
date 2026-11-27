package agentruntime

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
