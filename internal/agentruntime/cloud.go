package agentruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/modelcapacity"
)

const OpenAIProtocol = "openai-chat-completions-json-object@1"
const DeepSeekProtocol = "deepseek-direct-json-object@1"
const MiniMaxProtocol = "minimax-chat-completions@1"

// maxCloudDeploymentInputBytes is the largest serialized-message byte budget
// this service accepts in a cloud deployment configuration. It is a local
// deployment safeguard, not a provider token or model context-window limit.
//
// It was 160 KiB. A measured source-reading round grows by roughly 5-8 KiB each
// time an execution or a check is recorded, so 160 KiB stopped a run at its
// seventeenth round: the sixteenth sent 157,720 bytes and the next would have
// sent 163,949, over the ceiling by 109 bytes, with model calls still left in
// the budget. 1 MiB leaves room for a full multi-file reading pass and stays far
// below the provider window (deepseek-flash reports a 1M-token context).
const maxCloudDeploymentInputBytes = 1 << 20

// MaxCloudRequestBytes bounds the stored wire request, including the provider
// envelope around the already-bounded messages. Keep the dispatch ledger in
// sync with this limit; a larger admitted message must not fail at persistence.
const MaxCloudRequestBytes = maxCloudDeploymentInputBytes + 1024

// Explicitly configured Max deployments may need more than one ordinary
// response window. Existing deployments keep their exact pinned limits.
const StandardCloudTimeoutSeconds = 100

type CloudDeployment struct {
	Provider       string `json:"provider"`
	Model          string `json:"model"`
	Endpoint       string `json:"endpoint"`
	Protocol       string `json:"protocol"`
	Reasoning      string `json:"reasoning_effort,omitempty"`
	MaxInputBytes  int    `json:"max_input_bytes"`
	MaxOutput      int    `json:"provider_max_generation_tokens"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

type cloudConnection struct {
	CloudDeployment
	key string
}

func IsCloudProvider(key string) bool {
	return key == "openai" || key == "deepseek" || key == "minimax"
}

func CloudProtocol(key string) bool {
	return key == OpenAIProtocol || key == DeepSeekProtocol || key == MiniMaxProtocol
}

func CloudResult(key string) bool {
	switch key {
	case DocumentReview, ExportFieldCheck, CounterComparison, RedTeamAction, QuestionProposal, QuestionCheck, ResearchStep, "archive-draft", "experiment-draft":
		return true
	}
	return false
}

var safeReceiptID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,160}$`)
var safeCredential = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,512}$`)

func ConfigureCloud(ps Providers, configPath string, env func(string) string) error {
	if configPath == "" {
		return nil
	}
	f, err := os.Open(configPath)
	if err != nil {
		return errors.New("cloud provider configuration unavailable")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8193))
	var config struct {
		Version   int               `json:"version"`
		Providers []CloudDeployment `json:"providers"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err != nil || len(data) > 8192 || uniqueKeys(data) != nil || dec.Decode(&config) != nil ||
		dec.Decode(new(any)) != io.EOF || config.Version != 1 || len(config.Providers) < 1 || len(config.Providers) > 3 {
		return errors.New("invalid cloud provider configuration v1")
	}
	for _, d := range config.Providers {
		if !d.valid() || ps[d.Provider] != nil {
			return errors.New("invalid or duplicate cloud provider deployment")
		}
		name := "OPENAI_API_KEY"
		if d.Provider == "deepseek" {
			name = "DEEPSEEK_API_KEY"
		} else if d.Provider == "minimax" {
			name = "MINIMAX_API_KEY"
		}
		c := &cloudConnection{CloudDeployment: d, key: env(name)}
		if !safeCredential.MatchString(c.key) {
			c.key = ""
		}
		ps[d.Provider] = newCloud(c)
	}
	return nil
}

func (d CloudDeployment) valid() bool {
	maxOutput, maxSeconds := 8192, StandardCloudTimeoutSeconds
	if d.Reasoning == "max" || (d.Provider == "deepseek" && d.Reasoning == "high") {
		maxOutput, maxSeconds = 16384, 240
	}
	if d.MaxInputBytes < 1024 || d.MaxInputBytes > maxCloudDeploymentInputBytes || d.MaxOutput < 128 || d.MaxOutput > maxOutput ||
		d.TimeoutSeconds < 1 || d.TimeoutSeconds > maxSeconds {
		return false
	}
	switch d.Provider {
	case "openai":
		return d.Model == "gpt-6.2-sol" && d.Endpoint == "https://api.openai.com/v1/chat/completions" &&
			d.Protocol == OpenAIProtocol && (d.Reasoning == "low" || d.Reasoning == "medium" || d.Reasoning == "high")
	case "deepseek":
		return d.Model == "deepseek-flash" && d.Endpoint == "https://api.deepseek.com/chat/completions" &&
			d.Protocol == DeepSeekProtocol && (d.Reasoning == "" || d.Reasoning == "low" || d.Reasoning == "medium" || d.Reasoning == "high" || d.Reasoning == "max")
	case "minimax":
		return d.Model == "MiniMax-M4" && d.Endpoint == "https://api.minimax.cn/v1/chat/completions" &&
			d.Protocol == MiniMaxProtocol && (d.Reasoning == "low" || d.Reasoning == "medium" || d.Reasoning == "high" || d.Reasoning == "max")
	}
	return false
}

func newCloud(c *cloudConnection) *localModel {
	d := c.CloudDeployment
	return &localModel{endpoint: d.Endpoint, model: d.Model, cloud: c,
		client: &http.Client{Timeout: time.Duration(d.TimeoutSeconds) * time.Second,
			Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true,
				DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext, TLSHandshakeTimeout: 12 * time.Second,
				ForceAttemptHTTP2: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// CloudInfo exposes only deployment-owned public parameters. Keys and proxy
// settings never enter a manifest, request evidence payload or health response.
func CloudInfo(p Provider) (CloudDeployment, bool) {
	m, ok := p.(*localModel)
	if !ok || m.cloud == nil {
		return CloudDeployment{}, false
	}
	return m.cloud.CloudDeployment, true
}

func CloudReady(p Provider) bool {
	m, ok := p.(*localModel)
	return ok && m.cloud != nil && m.cloud.key != ""
}

type ProviderStatus struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Protocol string `json:"protocol"`
	Status   string `json:"status"`
}

func CloudStatuses(providers Providers) []ProviderStatus {
	out := []ProviderStatus{}
	for _, key := range []string{"openai", "deepseek", "minimax"} {
		if d, ok := CloudInfo(providers[key]); ok {
			status := "configured"
			if !CloudReady(providers[key]) {
				status = "credential_unavailable"
			}
			out = append(out, ProviderStatus{d.Provider, d.Model, d.Protocol, status})
		}
	}
	return out
}

func (d CloudDeployment) Digest() string {
	raw, _ := json.Marshal(d)
	return hash(raw)
}

func reasoningRank(mode string) (int, bool) {
	switch mode {
	case "disabled":
		return 0, true
	case "low":
		return 1, true
	case "medium":
		return 2, true
	case "high":
		return 3, true
	case "max":
		return 4, true
	default:
		return 0, false
	}
}

// WithReasoningEffort returns an effective deployment narrowed to a manifest's
// declared reasoning effort. A manifest may match or lower the deployment's
// reasoning ceiling, never widen reasoning, output tokens or timeout bounds.
func (d CloudDeployment) WithReasoningEffort(override string) (CloudDeployment, bool) {
	if !d.valid() {
		return CloudDeployment{}, false
	}
	if override == "" {
		return d, true
	}
	baseRank, ok := reasoningRank(d.ReasoningMode())
	if !ok {
		return CloudDeployment{}, false
	}
	wantRank, ok := reasoningRank(override)
	if !ok || wantRank > baseRank {
		return CloudDeployment{}, false
	}
	eff := d
	if override == "disabled" {
		eff.Reasoning = ""
	} else {
		eff.Reasoning = override
	}
	if eff.Reasoning != "max" && !(eff.Provider == "deepseek" && eff.Reasoning == "high") {
		eff.MaxOutput = min(eff.MaxOutput, 8192)
		eff.TimeoutSeconds = min(eff.TimeoutSeconds, StandardCloudTimeoutSeconds)
	}
	if !eff.valid() {
		return CloudDeployment{}, false
	}
	return eff, true
}

// ReasoningMode describes the request configuration, never the amount of
// reasoning performed by the provider. Keep old non-thinking requests distinct.
func (d CloudDeployment) ReasoningMode() string {
	if !d.valid() {
		return ""
	}
	if d.Provider == "deepseek" && d.Reasoning == "" {
		return "disabled"
	}
	return d.Reasoning
}

// Check implements the existing admission shape using a hard byte budget. The
// cloud chat template and vocabulary are unobservable on this path.
func (d CloudDeployment) Check(ctx context.Context, messages []byte) (modelcapacity.Report, error) {
	r := modelcapacity.Report{CountMode: "cloud_message_bytes@1", Model: d.Model, ContractSHA256: d.Digest(),
		MessagesSHA256: hash(messages), InputBytes: len(messages), MaxInputBytes: d.MaxInputBytes}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if !json.Valid(messages) {
		return r, modelcapacity.ErrDeployment
	}
	if len(messages) > d.MaxInputBytes {
		return r, modelcapacity.ErrBudgetExceeded
	}
	return r, nil
}

func (d CloudDeployment) payload(messages json.RawMessage, pin ContractPin) ([]byte, error) {
	if !CloudResult(pin.Key) || len(messages) > d.MaxInputBytes {
		return nil, errProviderInputRejected
	}
	wire := map[string]any{"model": d.Model, "messages": messages, "stream": false, "response_format": map[string]string{"type": "json_object"}}
	switch d.Provider {
	case "openai":
		wire["reasoning_effort"] = d.Reasoning
		wire["max_completion_tokens"] = d.MaxOutput
		wire["store"] = false
	case "deepseek":
		wire["max_tokens"] = d.MaxOutput
		if d.Reasoning == "" {
			// Preserve the original wire contract for frozen non-thinking deployments.
			wire["thinking"] = map[string]string{"type": "disabled"}
			wire["temperature"] = 0
		} else {
			wire["thinking"] = map[string]string{"type": "enabled"}
			wire["reasoning_effort"] = d.Reasoning
		}
	case "minimax":
		// M4 separates reasoning from the final content. The existing strict
		// result decoder validates that content even without a wire JSON mode.
		delete(wire, "response_format")
		wire["reasoning_effort"] = d.Reasoning
		wire["reasoning_split"] = true
		wire["max_completion_tokens"] = d.MaxOutput
	default:
		return nil, errProviderInputRejected
	}
	payload, err := json.Marshal(wire)
	if err == nil && len(payload) > MaxCloudRequestBytes {
		return nil, errProviderInputRejected
	}
	return payload, err
}

func (d CloudDeployment) responseModel(model string) bool {
	return model == d.Model || (d.Provider == "openai" && strings.HasPrefix(model, d.Model+"-"))
}

// ResponseModelMatches reports whether a response model is accepted by this
// frozen deployment's existing response-model rule.
func (d CloudDeployment) ResponseModelMatches(model string) bool { return d.responseModel(model) }
