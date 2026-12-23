package agentruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/modelcapacity"
)

func solConfig() CloudDeployment {
	return CloudDeployment{"openai", "gpt-6.2-sol", "https://api.openai.com/v1/chat/completions", OpenAIProtocol, "high", 8192, 1024, 2}
}

func TestMaxReasoningExplicitResponseBounds(t *testing.T) {
	for _, d := range []CloudDeployment{
		{"deepseek", "deepseek-flash", "https://api.deepseek.com/chat/completions", DeepSeekProtocol, "max", 32768, 16384, 240},
		{"minimax", "MiniMax-M4", "https://api.minimax.cn/v1/chat/completions", MiniMaxProtocol, "max", 32768, 16384, 240},
	} {
		t.Run(d.Provider, func(t *testing.T) {
			if !d.valid() || newCloud(&cloudConnection{CloudDeployment: d}).client.Timeout != 240*time.Second {
				t.Fatal("explicit Max deployment not accepted")
			}
			pin, _, _ := ResultContract(ResearchStep)
			raw, err := d.payload(json.RawMessage(`[{"role":"user","content":"review"}]`), pin)
			var fields map[string]any
			if err != nil || json.Unmarshal(raw, &fields) != nil {
				t.Fatal("cannot prepare deployment")
			}
			field := "max_tokens"
			if d.Provider == "minimax" {
				field = "max_completion_tokens"
			}
			if fields[field] != float64(d.MaxOutput) || fields["reasoning_effort"] != "max" {
				t.Fatal("wrong limits on wire")
			}
			for _, v := range []struct {
				tokens, seconds int
				want            bool
			}{
				{8192, 100, true}, {8193, 100, true}, {8192, 101, true},
				{16385, 240, false}, {16384, 241, false}, {127, 100, false}, {8192, 0, false},
			} {
				b := d
				b.MaxOutput, b.TimeoutSeconds = v.tokens, v.seconds
				if b.valid() != v.want || b.Digest() == d.Digest() {
					t.Fatalf("bounds or pin %+v", v)
				}
			}
		})
	}
	for _, d := range []CloudDeployment{
		solConfig(),
		{"deepseek", "deepseek-flash", "https://api.deepseek.com/chat/completions", DeepSeekProtocol, "", 32768, 8192, 100},
	} {
		d.MaxOutput, d.TimeoutSeconds = 8192, 100
		if !d.valid() {
			t.Fatal("legacy deployment no longer accepted")
		}
		d.MaxOutput++
		if d.valid() {
			t.Fatal("legacy output ceiling changed")
		}
		d.MaxOutput, d.TimeoutSeconds = 8192, 101
		if d.valid() {
			t.Fatal("legacy timeout ceiling changed")
		}
	}
}

func TestCloudExplicitMaxDeployments(t *testing.T) {
	ds := CloudDeployment{"deepseek", "deepseek-flash", "https://api.deepseek.com/chat/completions", DeepSeekProtocol, "max", 65536, 4096, 100}
	mm := CloudDeployment{"minimax", "MiniMax-M4", "https://api.minimax.cn/v1/chat/completions", MiniMaxProtocol, "max", 65536, 4096, 100}
	file := filepath.Join(t.TempDir(), "providers.json")
	data, err := json.Marshal(map[string]any{"version": 1, "providers": []CloudDeployment{ds, mm, solConfig()}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	ps := Providers{}
	err = ConfigureCloud(ps, file, func(k string) string {
		switch k {
		case "DEEPSEEK_API_KEY":
			return "synthetic-deepseek"
		case "MINIMAX_API_KEY":
			return "synthetic-minimax"
		}
		return ""
	})
	if err != nil || len(CloudStatuses(ps)) != 3 || CloudReady(ps["openai"]) {
		t.Fatalf("configuration: %v", err)
	}
	pin, _, _ := ResultContract(DocumentReview)
	messages := json.RawMessage(`[{"role":"user","content":"Output JSON."}]`)
	for _, d := range []CloudDeployment{ds, mm} {
		if !d.valid() || !CloudProtocol(d.Protocol) || !IsCloudProvider(d.Provider) || !CloudReady(ps[d.Provider]) {
			t.Fatal(d.Provider)
		}
		p := ps[d.Provider].(*localModel)
		if p.cloud.key != "synthetic-"+d.Provider {
			t.Fatal("wrong credential selected")
		}
		wire, err := p.PrepareContract(messages, pin, 0, 1, 1)
		var args map[string]any
		if err != nil || json.Unmarshal(wire, &args) != nil || bytes.Contains(wire, []byte("synthetic-")) ||
			args["model"] != d.Model || args["reasoning_effort"] != "max" || args["stream"] != false || args["temperature"] != nil {
			t.Fatalf("%s max payload: %v", d.Provider, err)
		}
		if d.Provider == "minimax" {
			if len(args) != 6 || args["reasoning_split"] != true || args["max_completion_tokens"] != float64(4096) || args["response_format"] != nil || args["thinking"] != nil {
				t.Fatal("wrong M4 options")
			}
		} else if len(args) != 7 || args["max_tokens"] != float64(4096) || args["response_format"] == nil || !bytes.Contains(wire, []byte(`"thinking":{"type":"enabled"}`)) {
			t.Fatal("wrong Flash options")
		}
		for _, change := range []func(*CloudDeployment){
			func(b *CloudDeployment) { b.Endpoint += "?redirect=1" },
			func(b *CloudDeployment) { b.Reasoning = "other" },
			func(b *CloudDeployment) { b.Model = "unapproved" },
			func(b *CloudDeployment) { b.Protocol = OpenAIProtocol },
		} {
			b := d
			change(&b)
			if b.valid() {
				t.Fatalf("allowed unpinned deployment %s", b.Provider)
			}
		}
		if _, err := p.PrepareContract(json.RawMessage(`["synthetic-`+d.Provider+`"]`), pin, 0, 1, 1); !IsProviderInputRejected(err) {
			t.Fatal("reflected credential")
		}
		// Reasoning is never a substitute for valid final JSON.
		raw := []byte(`{"model":"` + d.Model + `","choices":[{"finish_reason":"stop","message":{"content":"invalid","reasoning_content":"{}"}}]}`)
		if reply, err := p.decodeContractReply(ContractReply{Envelope: raw, Cloud: &CloudReceipt{}}, wire, pin, 1, false); err == nil || len(reply.Draft) > 0 {
			t.Fatal("accepted malformed final content")
		}
	}
	old := ds
	old.Reasoning = ""
	wire, err := old.payload(messages, pin)
	if err != nil || !old.valid() || old.Digest() == ds.Digest() || !bytes.Contains(wire, []byte(`"thinking":{"type":"disabled"}`)) || bytes.Contains(wire, []byte("reasoning_effort")) {
		t.Fatal("changed previously frozen Flash deployment")
	}
	mm.Reasoning = ""
	if mm.valid() {
		t.Fatal("implicit M4 configuration accepted")
	}
}

func TestCloudReasoningEffortNarrowing(t *testing.T) {
	dsMax := CloudDeployment{"deepseek", "deepseek-flash", "https://api.deepseek.com/chat/completions", DeepSeekProtocol, "max", 65536, 16384, 240}
	mmMax := CloudDeployment{"minimax", "MiniMax-M4", "https://api.minimax.cn/v1/chat/completions", MiniMaxProtocol, "max", 65536, 16384, 240}
	oaHigh := solConfig()

	for _, tc := range []struct {
		name     string
		base     CloudDeployment
		override string
		wantOK   bool
		wantMode string
		wantOut  int
		wantSec  int
	}{
		{"deepseek empty keeps base", dsMax, "", true, "max", 16384, 240},
		{"deepseek max to medium clamps bounds", dsMax, "medium", true, "medium", 8192, 100},
		{"deepseek max to disabled", dsMax, "disabled", true, "disabled", 8192, 100},
		{"deepseek low rejects high widening", CloudDeployment{"deepseek", "deepseek-flash", "https://api.deepseek.com/chat/completions", DeepSeekProtocol, "low", 32768, 4096, 60}, "high", false, "", 0, 0},
		{"deepseek disabled rejects low widening", CloudDeployment{"deepseek", "deepseek-flash", "https://api.deepseek.com/chat/completions", DeepSeekProtocol, "", 32768, 4096, 60}, "low", false, "", 0, 0},
		{"minimax max to low clamps bounds", mmMax, "low", true, "low", 8192, 100},
		{"minimax rejects disabled", mmMax, "disabled", false, "", 0, 0},
		{"openai high to low keeps smaller bounds", oaHigh, "low", true, "low", 1024, 2},
		{"openai high rejects max widening", oaHigh, "max", false, "", 0, 0},
		{"openai rejects disabled", oaHigh, "disabled", false, "", 0, 0},
		{"unknown mode rejected", dsMax, "ultra", false, "", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eff, ok := tc.base.WithReasoningEffort(tc.override)
			if ok != tc.wantOK {
				t.Fatalf("WithReasoningEffort(%q) ok=%v, want %v", tc.override, ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if eff.ReasoningMode() != tc.wantMode || eff.MaxOutput != tc.wantOut || eff.TimeoutSeconds != tc.wantSec {
				t.Fatalf("got mode=%q out=%d sec=%d, want mode=%q out=%d sec=%d",
					eff.ReasoningMode(), eff.MaxOutput, eff.TimeoutSeconds, tc.wantMode, tc.wantOut, tc.wantSec)
			}
		})
	}

	pin, _, _ := ResultContract(ResearchStep)
	messages := json.RawMessage(`[{"role":"user","content":"inspect"}]`)
	p := newCloud(&cloudConnection{CloudDeployment: dsMax, key: "synthetic-ds-key"})
	med, ok := dsMax.WithReasoningEffort("medium")
	if !ok {
		t.Fatal("expected medium override")
	}
	wire, err := p.PrepareCloudContract(messages, pin, 1, 1, med)
	if err != nil {
		t.Fatalf("PrepareCloudContract(medium): %v", err)
	}
	var body map[string]any
	if json.Unmarshal(wire, &body) != nil || body["reasoning_effort"] != "medium" || body["max_tokens"] != float64(8192) || body["temperature"] != nil {
		t.Fatalf("unexpected medium wire: %s", wire)
	}
	disabled, ok := dsMax.WithReasoningEffort("disabled")
	if !ok {
		t.Fatal("expected disabled override")
	}
	wireDis, err := p.PrepareCloudContract(messages, pin, 1, 1, disabled)
	if err != nil {
		t.Fatalf("PrepareCloudContract(disabled): %v", err)
	}
	if !bytes.Contains(wireDis, []byte(`"thinking":{"type":"disabled"}`)) || bytes.Contains(wireDis, []byte("reasoning_effort")) {
		t.Fatalf("unexpected disabled wire: %s", wireDis)
	}
	widened := dsMax
	widened.MaxInputBytes++
	if _, err := p.PrepareCloudContract(messages, pin, 1, 1, widened); !IsProviderInputRejected(err) {
		t.Fatalf("widened deployment accepted: %v", err)
	}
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
	r.measure("minimax", json.RawMessage(`{"prompt_tokens":5856,"completion_tokens":224,"prompt_tokens_details":{"cached_tokens":180},"completion_tokens_details":{"reasoning_tokens":150}}`))
	if r.UsageState != "reported" || r.Usage == nil || r.Usage.Uncached == nil || *r.Usage.Uncached != 5676 ||
		r.Usage.CacheHit == nil || *r.Usage.CacheHit != 180 || r.Usage.CacheWrite != nil ||
		r.Usage.Reasoning == nil || *r.Usage.Reasoning != 150 {
		t.Fatalf("incorrect MiniMax usage: %#v", r)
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

func TestCloudInterruptedBodyKeepsConfirmedHeaders(t *testing.T) {
	var calls atomic.Int32
	src := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Length", "128")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "partial")
	}))
	defer src.Close()
	pin, _, _ := ResultContract(DocumentReview)
	p := newCloud(&cloudConnection{CloudDeployment: solConfig(), key: "synthetic-auth-token"})
	p.endpoint = src.URL
	p.client.Transport = src.Client().Transport
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reply, err := p.Exchange(ctx, 1, []byte("{}"), pin, 1)
	if !IsTransportUnknown(err) || reply.Receipt != "transport_incomplete" || reply.BytesSeen != 7 ||
		len(reply.Envelope) != 0 || reply.Cloud == nil || reply.Cloud.Stage != "response_headers" ||
		reply.Cloud.HTTPStatus != http.StatusOK || reply.Cloud.UsageState != "missing" || calls.Load() != 1 {
		t.Fatalf("response headers are known, the result is not: %#v %+v %v", reply, reply.Cloud, err)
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
