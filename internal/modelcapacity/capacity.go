// Package modelcapacity measures the input of a local text-only llama.cpp chat deployment.
// The GGUF digest pins the weights and the embedded tokenizer vocabulary, merges and flags.
package modelcapacity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const ContractVersion = "llama.cpp-text-chat@1"
const maxMessagesBytes = 2 << 20

var (
	ErrBudgetExceeded = errors.New("model token budget exceeded")
	ErrInputTooLarge  = errors.New("model input exceeds counter envelope limit")
	ErrDeployment     = errors.New("unavailable or changed model deployment")
)

type Contract struct {
	Version        string `json:"version"`
	Model          string `json:"model"`
	ModelSHA256    string `json:"model_sha256"`
	TemplateSHA256 string `json:"template_sha256"`
	BuildInfo      string `json:"build_info"`
	ContextWindow  int    `json:"context_window"`
	OutputReserve  int    `json:"output_reserve"`
	SafetyMargin   int    `json:"safety_margin"`
}

type deployment struct {
	Contract
	ModelPath string `json:"model_path"`
}

type Counter struct {
	pin    Contract
	path   string
	file   os.FileInfo
	origin string
	client *http.Client
	digest string
}

type Segment struct {
	Index         int    `json:"index"`
	Role          string `json:"role"`
	Bytes         int    `json:"bytes"`
	ContentTokens int    `json:"standalone_content_tokens"`
}

// Report counts the rendered generation prompt exactly. Independent content-token counts
// describe each message. Cross-boundary merges and role markers are in TemplateBoundaryTokens.
type Report struct {
	CountMode              string    `json:"count_mode"`
	InputBytes             int       `json:"input_bytes,omitempty"`
	MaxInputBytes          int       `json:"max_input_bytes,omitempty"`
	Model                  string    `json:"model"`
	ModelSHA256            string    `json:"model_sha256"`
	TokenizerRef           string    `json:"tokenizer_ref"`
	TemplateSHA256         string    `json:"template_sha256"`
	BuildInfo              string    `json:"build_info"`
	ContractSHA256         string    `json:"contract_sha256"`
	MessagesSHA256         string    `json:"messages_sha256"`
	RenderedSHA256         string    `json:"rendered_sha256"`
	TokenIDsSHA256         string    `json:"token_ids_sha256"`
	ContextWindow          int       `json:"context_window"`
	OutputReserve          int       `json:"output_reserve"`
	SafetyMargin           int       `json:"safety_margin"`
	AvailableInputTokens   int       `json:"available_input_tokens"`
	InputTokens            int       `json:"input_tokens"`
	RemainingTokens        int       `json:"remaining_tokens"`
	TemplateBoundaryTokens int       `json:"template_boundary_tokens"`
	Segments               []Segment `json:"segments"`
}

// MarshalJSON leaves native reports untouched and emits no fabricated token
// counts for deployments with a serialized-message byte admission policy.
func (r Report) MarshalJSON() ([]byte, error) {
	type native Report
	if r.CountMode != "cloud_message_bytes@1" {
		return json.Marshal(native(r))
	}
	return json.Marshal(struct {
		CountMode      string `json:"count_mode"`
		Model          string `json:"model"`
		ContractSHA256 string `json:"contract_sha256"`
		MessagesSHA256 string `json:"messages_sha256"`
		InputBytes     int    `json:"input_bytes"`
		MaxInputBytes  int    `json:"max_input_bytes"`
	}{r.CountMode, r.Model, r.ContractSHA256, r.MessagesSHA256, r.InputBytes, r.MaxInputBytes})
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func validDigest(s string) bool {
	raw, err := hex.DecodeString(s)
	return err == nil && len(raw) == sha256.Size && strings.ToLower(s) == s
}

func decodeStrict(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("capacity resource limit exceeded")
	}
	return data, nil
}

// Load reads a deployment-owned contract. Path and port are local routing details, so
// the immutable contract digest survives a restore to a different directory or port.
func Load(path, chatEndpoint, model string) (*Counter, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%w: contract file", ErrDeployment)
	}
	defer f.Close()
	raw, err := readBounded(f, 8192)
	var d deployment
	if err != nil || decodeStrict(raw, &d) != nil || d.Version != ContractVersion || d.Model != model || model == "" ||
		!validDigest(d.ModelSHA256) || !validDigest(d.TemplateSHA256) || strings.TrimSpace(d.BuildInfo) == "" ||
		d.ContextWindow < 2 || d.ContextWindow > 1<<20 || d.OutputReserve < 1 || d.OutputReserve >= d.ContextWindow ||
		d.SafetyMargin < 0 || d.SafetyMargin >= d.ContextWindow-d.OutputReserve || !filepath.IsAbs(d.ModelPath) {
		return nil, fmt.Errorf("%w: invalid pinned contract", ErrDeployment)
	}
	u, err := url.Parse(chatEndpoint)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.EscapedPath() != "/v1/chat/completions" || !net.ParseIP(u.Hostname()).IsLoopback() {
		return nil, fmt.Errorf("%w: numeric loopback chat endpoint required", ErrDeployment)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("%w: invalid chat port", ErrDeployment)
	}
	native, err := os.Open(d.ModelPath)
	if err != nil {
		return nil, fmt.Errorf("%w: model file unavailable", ErrDeployment)
	}
	defer native.Close()
	before, err := native.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: expected regular model file", ErrDeployment)
	}
	h := sha256.New()
	if _, err = io.Copy(h, native); err != nil || hex.EncodeToString(h.Sum(nil)) != d.ModelSHA256 {
		return nil, fmt.Errorf("%w: GGUF fingerprint mismatch", ErrDeployment)
	}
	canonical, _ := json.Marshal(d.Contract)
	c := &Counter{pin: d.Contract, path: filepath.Clean(d.ModelPath), file: before, origin: "http://" + u.Host, digest: hash(canonical),
		client: &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 8, IdleConnTimeout: 30 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if !c.sameFile() {
		return nil, fmt.Errorf("%w: model changed during verification", ErrDeployment)
	}
	return c, nil
}

func (c *Counter) Digest() string { return c.digest }

func (c *Counter) sameFile() bool {
	now, err := os.Stat(c.path)
	return err == nil && os.SameFile(c.file, now) && c.file.Size() == now.Size() && c.file.ModTime().Equal(now.ModTime())
}

func (c *Counter) native(ctx context.Context, path string, body any, target any) error {
	method := http.MethodGet
	var data []byte
	if body != nil {
		method = http.MethodPost
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: native %s unavailable", ErrDeployment, path)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: native %s returned %d", ErrDeployment, path, res.StatusCode)
	}
	raw, err := readBounded(res.Body, 16<<20)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || json.Unmarshal(raw, target) != nil {
		return fmt.Errorf("%w: invalid native %s response", ErrDeployment, path)
	}
	return nil
}

func (c *Counter) verify(ctx context.Context) error {
	var props struct {
		Alias    string `json:"model_alias"`
		Path     string `json:"model_path"`
		Build    string `json:"build_info"`
		Template string `json:"chat_template"`
		Defaults struct {
			Window int `json:"n_ctx"`
		} `json:"default_generation_settings"`
	}
	if err := c.native(ctx, "/props", nil, &props); err != nil {
		return err
	}
	if props.Alias != c.pin.Model || props.Build != c.pin.BuildInfo || props.Defaults.Window != c.pin.ContextWindow ||
		props.Template == "" || hash([]byte(props.Template)) != c.pin.TemplateSHA256 || filepath.Clean(props.Path) != c.path || !c.sameFile() {
		return fmt.Errorf("%w: model, template, tokenizer runtime or slot window changed", ErrDeployment)
	}
	return nil
}

func (c *Counter) tokenize(ctx context.Context, content string, addSpecial bool) ([]uint32, error) {
	var reply struct {
		Tokens []uint32 `json:"tokens"`
	}
	err := c.native(ctx, "/tokenize", map[string]any{"content": content, "add_special": addSpecial, "parse_special": true}, &reply)
	if err != nil {
		return nil, err
	}
	if reply.Tokens == nil || (content != "" && len(reply.Tokens) == 0) {
		return nil, fmt.Errorf("%w: tokenizer returned no token IDs", ErrDeployment)
	}
	return reply.Tokens, nil
}

// Check takes the final serialized messages that will be sent on the chat endpoint.
// It never omits a source or edits a message. An over-budget result retains its exact counts.
func (c *Counter) Check(ctx context.Context, messagesUTF8 []byte) (Report, error) {
	var messages []struct {
		Role    string  `json:"role"`
		Content *string `json:"content"`
	}
	if len(messagesUTF8) > maxMessagesBytes {
		return Report{
			CountMode:      "exact",
			Model:          c.pin.Model,
			ContractSHA256: c.digest,
			MessagesSHA256: hash(messagesUTF8),
			InputBytes:     len(messagesUTF8),
			MaxInputBytes:  maxMessagesBytes,
		}, fmt.Errorf("%w: input size %d exceeds %d bytes", ErrInputTooLarge, len(messagesUTF8), maxMessagesBytes)
	}
	if !utf8.Valid(messagesUTF8) || decodeStrict(messagesUTF8, &messages) != nil || len(messages) == 0 {
		return Report{}, fmt.Errorf("%w: unsupported text-message envelope", ErrDeployment)
	}
	if len(messages) > 256 {
		return Report{
			CountMode:      "exact",
			Model:          c.pin.Model,
			ContractSHA256: c.digest,
			MessagesSHA256: hash(messagesUTF8),
			InputBytes:     len(messagesUTF8),
			MaxInputBytes:  maxMessagesBytes,
		}, fmt.Errorf("%w: message count %d exceeds 256", ErrInputTooLarge, len(messages))
	}
	for _, m := range messages {
		if m.Content == nil || (m.Role != "system" && m.Role != "user" && m.Role != "assistant") {
			return Report{}, fmt.Errorf("%w: unsupported message", ErrDeployment)
		}
	}
	if err := c.verify(ctx); err != nil {
		return Report{}, err
	}
	var applied struct {
		Prompt string `json:"prompt"`
	}
	if err := c.native(ctx, "/apply-template", map[string]any{"messages": json.RawMessage(messagesUTF8)}, &applied); err != nil {
		return Report{}, err
	}
	if applied.Prompt == "" {
		return Report{}, fmt.Errorf("%w: missing rendered generation prompt", ErrDeployment)
	}
	ids, err := c.tokenize(ctx, applied.Prompt, true)
	if err != nil {
		return Report{}, err
	}
	idDigest := sha256.New()
	for _, id := range ids {
		var block [4]byte
		binary.BigEndian.PutUint32(block[:], id)
		_, _ = idDigest.Write(block[:])
	}
	p := c.pin
	report := Report{CountMode: "exact", Model: p.Model, ModelSHA256: p.ModelSHA256, TokenizerRef: "gguf-embedded@sha256:" + p.ModelSHA256,
		TemplateSHA256: p.TemplateSHA256, BuildInfo: p.BuildInfo, ContractSHA256: c.digest, MessagesSHA256: hash(messagesUTF8),
		RenderedSHA256: hash([]byte(applied.Prompt)), TokenIDsSHA256: hex.EncodeToString(idDigest.Sum(nil)), ContextWindow: p.ContextWindow,
		OutputReserve: p.OutputReserve, SafetyMargin: p.SafetyMargin, AvailableInputTokens: p.ContextWindow - p.OutputReserve - p.SafetyMargin,
		InputTokens: len(ids), TemplateBoundaryTokens: len(ids)}
	report.RemainingTokens = report.AvailableInputTokens - report.InputTokens
	for i, m := range messages {
		tokens, err := c.tokenize(ctx, *m.Content, false)
		if err != nil {
			return Report{}, err
		}
		report.Segments = append(report.Segments, Segment{Index: i + 1, Role: m.Role, Bytes: len(*m.Content), ContentTokens: len(tokens)})
		report.TemplateBoundaryTokens -= len(tokens)
	}
	if report.RemainingTokens < 0 {
		return report, ErrBudgetExceeded
	}
	return report, nil
}
