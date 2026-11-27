// Package agentruntime orchestrates explicit, project-scoped archive requests.
package agentruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/cyy081021/AEGIS/internal/modelcapacity"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type Draft struct {
	Summary   string `json:"summary"`
	Citations []int  `json:"citations"` // One-based positions in the pinned source list.
}
type Provider interface {
	Identity() string
	Invoke(context.Context, []Message, int) (Draft, error)
}
type Providers map[string]Provider

var errRefused = errors.New("provider refused the invocation")
var errService = errors.New("provider service error")
var errOutput = errors.New("invalid structured draft")
var ErrBusy = errors.New("archive session capacity exhausted")

// IsRefused and IsInvalidOutput expose safe terminal classifications to the
// Core-B fixed-conversation adapter without exposing provider error details.
func IsServiceError(err error) bool  { return errors.Is(err, errService) }
func IsRefused(err error) bool       { return errors.Is(err, errRefused) }
func IsInvalidOutput(err error) bool { return errors.Is(err, errOutput) }

func hash(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }

type mockProvider string

func (p mockProvider) Identity() string { return string(p) }
func (p mockProvider) Invoke(ctx context.Context, messages []Message, count int) (Draft, error) {
	if err := ctx.Err(); err != nil {
		return Draft{}, err
	}
	switch p {
	case "mock-refuse":
		return Draft{}, errRefused
	case "mock-error":
		return Draft{}, fmt.Errorf("%w: mock service unavailable", errService)
	case "mock-invalid":
		return Draft{}, errOutput
	case "mock-wait":
		<-ctx.Done()
		return Draft{}, ctx.Err()
	}
	payload, _ := json.Marshal(messages)
	refs := make([]int, count)
	for i := range refs {
		refs[i] = i + 1
	}
	return Draft{Summary: fmt.Sprintf("%s archive draft for %d sources, input SHA-256 %s", p, count, hash(payload)), Citations: refs}, nil
}

// NewProviders accepts an optional deployment-owned numeric loopback address. Project data cannot
// choose a URL, redirect the client, or grant additional model or tool permissions.
func NewProviders(endpoint, model string, fixtures bool) (Providers, error) {
	ps := Providers{"mock-v1": mockProvider("mock-v1"), "mock-v2": mockProvider("mock-v2")}
	if fixtures {
		for _, key := range []string{"mock-refuse", "mock-error", "mock-invalid", "mock-wait"} {
			ps[key] = mockProvider(key)
		}
	}
	if endpoint == "" && model == "" {
		return ps, nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.Path != "/v1/chat/completions" || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" || strings.TrimSpace(model) == "" || len(model) > 200 {
		return nil, errors.New("local provider requires an explicit loopback chat-completions endpoint and model identity")
	}
	ps["local"] = &localModel{
		endpoint: endpoint, model: model,
		client: &http.Client{Transport: &http.Transport{DisableKeepAlives: true, ResponseHeaderTimeout: 110 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	return ps, nil
}

type localModel struct {
	endpoint, model    string
	client             *http.Client
	capacity           *modelcapacity.Counter
	cloud              *cloudConnection
	selectorJSONObject bool
}

// WithSelectionJSONObject enables only the explicitly bound Selector protocol
// on a deployment-owned local endpoint. Default structured routes remain strict.
func WithSelectionJSONObject(providers Providers, protocol string) error {
	if protocol == "" {
		return nil
	}
	if provider, ok := providers["local"].(*localModel); ok && protocol == SelectionChatJSONObjectV1 {
		provider.selectorJSONObject = true
		return nil
	}
	return errors.New("AEGIS_SELECTOR_PROVIDER_PROTOCOL requires the named Selector protocol and a configured local provider")
}

func (p *localModel) SelectionJSONObjectEnabled() bool { return p.selectorJSONObject }

func (p *localModel) Identity() string { return p.model }

// WithLocalCapacity installs the deployment gate on every ordinary local-model route.
func WithLocalCapacity(providers Providers, c *modelcapacity.Counter) {
	if provider, ok := providers["local"].(*localModel); ok {
		provider.capacity = c
	}
}
func (p *localModel) PrepareArchive(messages json.RawMessage, count, reserve int) ([]byte, error) {
	schema := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"summary", "citations"},
		"properties": map[string]any{"summary": map[string]any{"type": "string", "minLength": 1, "maxLength": 360},
			"citations": map[string]any{"type": "array", "minItems": 1, "maxItems": count, "items": map[string]any{"type": "integer", "minimum": 1, "maximum": count}}}}
	return json.Marshal(map[string]any{"model": p.model, "messages": messages, "stream": false, "temperature": 0, "max_tokens": min(reserve, 768),
		"response_format": map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "archive_draft", "strict": true, "schema": schema}}})
}
func (p *localModel) Invoke(ctx context.Context, messages []Message, count int) (Draft, error) {
	if p.cloud != nil {
		return Draft{}, errProviderInputRejected
	}
	raw, err := json.Marshal(messages)
	if err != nil {
		return Draft{}, err
	}
	reserve := 768
	if p.capacity != nil {
		report, err := p.capacity.Check(ctx, raw)
		if err != nil {
			return Draft{}, fmt.Errorf("%w: %w", errService, err)
		}
		reserve = report.OutputReserve
	}
	payload, err := p.PrepareArchive(raw, count, reserve)
	if err != nil {
		return Draft{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(payload))
	if err != nil {
		return Draft{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return Draft{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Draft{}, fmt.Errorf("%w: provider HTTP status %d", errService, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil {
		return Draft{}, err
	}
	if len(data) > 65536 {
		return Draft{}, errOutput
	}
	var envelope struct {
		Model   string `json:"model"`
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content   string
				Refusal   string
				ToolCalls []json.RawMessage `json:"tool_calls"`
			}
		}
	}
	if json.Unmarshal(data, &envelope) != nil || len(envelope.Choices) != 1 {
		return Draft{}, errOutput
	}
	result := envelope.Choices[0]
	if result.Message.Refusal != "" || result.Finish == "content_filter" {
		return Draft{}, errRefused
	}
	if envelope.Model != "" && envelope.Model != p.model {
		return Draft{}, errOutput
	}
	if result.Finish != "stop" || len(result.Message.ToolCalls) != 0 {
		return Draft{}, errOutput
	}
	return decodeDraft(result.Message.Content, count)
}
func decodeDraft(s string, count int) (Draft, error) {
	var d Draft
	dec := json.NewDecoder(strings.NewReader(s))
	dec.DisallowUnknownFields()
	if dec.Decode(&d) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(d.Summary) == "" || len([]rune(d.Summary)) > 2000 || len(d.Citations) == 0 || len(d.Citations) > count {
		return Draft{}, errOutput
	}
	seen := map[int]bool{}
	for _, n := range d.Citations {
		if n < 1 || n > count || seen[n] {
			return Draft{}, errOutput
		}
		seen[n] = true
	}
	return d, nil
}
