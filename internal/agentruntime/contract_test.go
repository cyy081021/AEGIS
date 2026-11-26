package agentruntime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/modelcapacity"
)

func TestRegisteredResultsAreDisjoint(t *testing.T) {
	arch, _, _ := ResultContract("archive-draft")
	experiment, _, _ := ResultContract("experiment-draft")
	goodArchive := `{"summary":"Two entries.","citations":[2]}`
	goodExp := `{"schema_version":1,"observations":[{"text":"Measured two entries.","source_indices":[2]}],"limitations":[]}`
	for _, tc := range []struct {
		pin  ContractPin
		body string
		ok   bool
	}{
		{arch, goodArchive, true}, {experiment, goodExp, true}, {arch, goodExp, false}, {experiment, goodArchive, false},
		{experiment, strings.Replace(goodExp, "[2]", "[3]", 1), false}, {experiment, strings.Replace(goodExp, "[2]", "[1,1]", 1), false},
		{experiment, strings.Replace(goodExp, `"schema_version":1`, `"schema_version":0,"schema_version":1`, 1), false},
		{experiment, strings.Replace(goodExp, `"limitations":[]`, `"limitations":[null]`, 1), false},
		{arch, `{"Summary":"Wrong case","citations":[1]}`, false},
		{ContractPin{arch.Key, arch.Version, experiment.SHA256}, goodArchive, false},
	} {
		_, err := validateContractResult(tc.pin, tc.body, 2)
		if (err == nil) != tc.ok {
			t.Fatalf("contract %s body %s: %v", tc.pin.Key, tc.body, err)
		}
	}
}
func TestWireGrammarPinnedToCurrentSourceCount(t *testing.T) {
	p := localModel{model: "manual"}
	ids := json.RawMessage(`[{"role":"user","content":"Review source 1."}]`)
	for _, key := range []string{"archive-draft", "experiment-draft"} {
		pin, schema, _ := ResultContract(key)
		wire, err := p.PrepareContract(ids, pin, 31, 9, 1)
		if err != nil {
			t.Fatal(err)
		}
		var req struct {
			Messages json.RawMessage
			Reserve  int `json:"max_tokens"`
			Format   struct {
				JSON struct{ Schema json.RawMessage } `json:"json_schema"`
			} `json:"response_format"`
		}
		if err = json.Unmarshal(wire, &req); err != nil {
			t.Fatal(err)
		}
		if req.Reserve != 31 || string(req.Messages) != string(ids) || !strings.Contains(string(req.Format.JSON.Schema), `"maximum":1`) {
			t.Fatalf("wire %s", wire)
		}
		if hash(schema) != pin.SHA256 {
			t.Fatal("registered business schema was mutated")
		}
	}
}

// The standalone legacy archive route shares the same provider. A real-shaped
// native counting endpoint can decline the request before any chat exchange.
func TestCapacityEnabledArchiveRefusesOversizedInputBeforeChat(t *testing.T) {
	dir := t.TempDir()
	model := filepath.Join(dir, "fixture.gguf")
	if err := os.WriteFile(model, []byte("local fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	chatCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/props":
			json.NewEncoder(w).Encode(map[string]any{"model_alias": "test", "model_path": model, "build_info": "fixture-build", "chat_template": "fixture template", "default_generation_settings": map[string]int{"n_ctx": 8}})
		case "/apply-template":
			fmt.Fprint(w, `{"prompt":"rendered"}`)
		case "/tokenize":
			fmt.Fprint(w, `{"tokens":[1,2,3,4,5,6,7,8,9]}`)
		case "/v1/chat/completions":
			chatCalls++
			http.Error(w, "unexpected chat", 500)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	endpoint := srv.URL + "/v1/chat/completions"
	pins := map[string]any{"version": modelcapacity.ContractVersion, "model": "test", "model_path": model,
		"model_sha256": fmt.Sprintf("%x", sha256.Sum256([]byte("local fixture"))), "template_sha256": hash([]byte("fixture template")),
		"build_info": "fixture-build", "context_window": 8, "output_reserve": 2, "safety_margin": 1}
	encoded, _ := json.Marshal(pins)
	config := filepath.Join(dir, "capacity.json")
	if err := os.WriteFile(config, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	counter, err := modelcapacity.Load(config, endpoint, "test")
	if err != nil {
		t.Fatal(err)
	}
	providers, err := NewProviders(endpoint, "test", false)
	if err != nil {
		t.Fatal(err)
	}
	WithLocalCapacity(providers, counter)
	_, err = providers["local"].Invoke(context.Background(), []Message{{"user", "document"}}, 1)
	if !errors.Is(err, modelcapacity.ErrBudgetExceeded) || chatCalls != 0 {
		t.Fatalf("got %v, chat calls %d", err, chatCalls)
	}
}
