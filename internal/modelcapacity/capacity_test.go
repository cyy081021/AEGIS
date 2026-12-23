package modelcapacity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func save(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.WriteFile(p, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPinsAndBudget(t *testing.T) {
	modelFile := filepath.Join(t.TempDir(), "fixture.gguf")
	save(t, modelFile, []byte("pinned unit fixture only"))
	dep := deployment{Contract: Contract{Version: ContractVersion, Model: "fixture", ModelSHA256: hash([]byte("pinned unit fixture only")),
		TemplateSHA256: hash([]byte("role-template")), BuildInfo: "test-build", ContextWindow: 12, OutputReserve: 2, SafetyMargin: 1}, ModelPath: modelFile}
	failProps := false
	calls := map[string]int{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls[r.URL.Path]++
		switch r.URL.Path {
		case "/props":
			build := "test-build"
			if failProps {
				build = "unapproved-build"
			}
			json.NewEncoder(w).Encode(map[string]any{"build_info": build, "model_alias": "fixture", "model_path": modelFile, "chat_template": "role-template", "default_generation_settings": map[string]int{"n_ctx": 12}})
		case "/apply-template":
			var in struct{ Messages []struct{ Content string } }
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				w.WriteHeader(400)
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"prompt": "[" + in.Messages[0].Content + "]"})
		case "/tokenize":
			var in struct {
				Content string
				Parse   bool `json:"parse_special"`
				Add     bool `json:"add_special"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || !in.Parse {
				w.WriteHeader(400)
				return
			}
			ids := []rune(in.Content)
			json.NewEncoder(w).Encode(map[string]any{"tokens": ids})
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer ts.Close()
	config := filepath.Join(t.TempDir(), "contract.json")
	raw, _ := json.Marshal(dep)
	save(t, config, raw)
	c, err := Load(config, ts.URL+"/v1/chat/completions", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		content string
		over    bool
	}{{"ab中🙂文cd", false}, {"ab中🙂文cde", true}} {
		messages, _ := json.Marshal([]map[string]string{{"role": "user", "content": tc.content}})
		report, err := c.Check(context.Background(), messages)
		if errors.Is(err, ErrBudgetExceeded) != tc.over || (err != nil && !tc.over) {
			t.Fatal(report, err)
		}
		if report.RemainingTokens != -len([]rune(tc.content))+7 || report.TemplateBoundaryTokens != 2 || report.MessagesSHA256 != hash(messages) || report.ContractSHA256 != c.Digest() {
			t.Fatal(report)
		}
	}
	before := calls["/apply-template"]
	failProps = true
	if _, err = c.Check(context.Background(), []byte(`[{"role":"user","content":"x"}]`)); !errors.Is(err, ErrDeployment) {
		t.Fatal(err)
	}
	if calls["/apply-template"] != before {
		t.Fatal("template received messages after deployment changed")
	}
	failProps = false
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = c.Check(ctx, []byte(`[{"role":"user","content":"x"}]`)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	save(t, modelFile, []byte("replaced artifact"))
	if _, err = c.Check(context.Background(), []byte(`[{"role":"user","content":"x"}]`)); !errors.Is(err, ErrDeployment) {
		t.Fatal(err)
	}
	if _, err = Load(config, ts.URL+"/v1/chat/completions", "fixture"); !errors.Is(err, ErrDeployment) {
		t.Fatal(err)
	}
}

func TestMalformedMessagesFailBeforeNativeIO(t *testing.T) {
	c := &Counter{}
	for _, raw := range []string{"null", "[]", `[{"role":"user","content":null}]`, `[{"role":"tool","content":"x"}]`, `[{"role":"user","content":"x","tools":[]}]`, `[{"role":"user","content":"x"}] null`} {
		if _, err := c.Check(context.Background(), []byte(raw)); !errors.Is(err, ErrDeployment) {
			t.Fatalf("invalid messages: %v", err)
		}
	}
	// P0-6: Oversized envelope must classify as ErrInputTooLarge, NOT ErrDeployment (counter_unavailable).
	if rep, err := c.Check(context.Background(), []byte(strings.Repeat("x", maxMessagesBytes+1))); !errors.Is(err, ErrInputTooLarge) || rep.InputBytes != maxMessagesBytes+1 || rep.MaxInputBytes != maxMessagesBytes {
		t.Fatalf("oversized bytes misclassified: rep=%+v err=%v", rep, err)
	}
	many := make([]map[string]string, 257)
	for i := range many {
		many[i] = map[string]string{"role": "user", "content": "hi"}
	}
	manyRaw, _ := json.Marshal(many)
	if _, err := c.Check(context.Background(), manyRaw); !errors.Is(err, ErrInputTooLarge) {
		t.Fatalf("oversized message count misclassified: %v", err)
	}
}

// integration/core_c1_tokenizer.py supplies cases from a real, independently queried
// llama.cpp server. Unit-only runs require no model or deployment.
func TestLocalNativeCounter(t *testing.T) {
	planPath := os.Getenv("AEGIS_C1_LIVE_CASES")
	if planPath == "" {
		t.Skip("live fixture not requested")
	}
	var plan struct {
		Endpoint, Model, Config, ReportPath, BenchPath string
		Cases                                          []struct {
			Name          string
			Messages      json.RawMessage
			Count         int
			Rendered, IDs string
			Over          bool
		}
	}
	planRaw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(planRaw, &plan); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	counter, err := Load(plan.Config, plan.Endpoint, plan.Model)
	if err != nil {
		t.Fatal(err)
	}
	loadTime := time.Since(started).Microseconds()
	reports := map[string]Report{}
	for _, sample := range plan.Cases {
		report, err := counter.Check(context.Background(), sample.Messages)
		if errors.Is(err, ErrBudgetExceeded) != sample.Over || err != nil && !sample.Over || report.InputTokens != sample.Count ||
			report.RenderedSHA256 != sample.Rendered || report.TokenIDsSHA256 != sample.IDs {
			t.Fatalf("%s: %v, got %d, expected %d", sample.Name, err, report.InputTokens, sample.Count)
		}
		reports[sample.Name] = report
	}
	if plan.BenchPath != "" {
		var sample json.RawMessage
		for _, item := range plan.Cases {
			if item.Name == "history" {
				sample = item.Messages
				break
			}
		}
		if len(sample) == 0 {
			t.Fatal("missing benchmark history")
		}
		rt := &timedTransport{base: counter.client.Transport}
		counter.client.Transport = rt
		var trials []map[string]any
		for round := 1; round <= 3; round++ {
			for n := 1; n <= 20; n++ {
				rt.us = map[string]int64{}
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				start := time.Now()
				result, err := counter.Check(context.Background(), sample)
				elapsed := time.Since(start).Microseconds()
				runtime.ReadMemStats(&after)
				if err != nil || result.InputTokens != reports["history"].InputTokens {
					t.Fatal(result, err)
				}
				trials = append(trials, map[string]any{"round": round, "request": n, "total_us": elapsed,
					"props_us": rt.us["/props"], "apply_template_us": rt.us["/apply-template"],
					"tokenize_us": rt.us["/tokenize"], "heap_allocated_bytes": after.TotalAlloc - before.TotalAlloc,
					"heap_live_bytes_at_return": after.HeapAlloc})
			}
		}
		bench, _ := json.Marshal(map[string]any{"load_with_gguf_hash_us": loadTime, "trials": trials})
		save(t, plan.BenchPath, bench)
	}
	data, err := json.MarshalIndent(reports, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	save(t, plan.ReportPath, data)
	fmt.Printf("native cases verified: %d\n", len(reports))
}

// Round-trip timing ends at response headers; total_us additionally includes reading,
// decoding token IDs, validating all segments and calculating the input fingerprint.
type timedTransport struct {
	base http.RoundTripper
	us   map[string]int64
}

func (t *timedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	started := time.Now()
	resp, err := t.base.RoundTrip(r)
	t.us[r.URL.Path] += time.Since(started).Microseconds()
	return resp, err
}
