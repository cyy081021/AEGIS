package agentruntime

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// These are the canonical UTF-8 JSON bytes used by R.1's schema registry.
// The final source-file newline is outside the contract document.
//
//go:embed archive_draft_v1.schema.json
var archiveSchema []byte

//go:embed experiment_draft_v1.schema.json
var experimentSchema []byte

//go:embed context_selection_v2.schema.json
var contextSelectionV2Schema []byte

const ProtocolV2 = "Numerical-loopback chat completions; exact UTF-8 messages; temperature=0; strict JSON Schema; bounded non-streaming response; one-based source indices."

type ContractPin struct {
	Key     string `json:"key"`
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

func ResultContract(key string) (ContractPin, json.RawMessage, bool) {
	var src []byte
	switch key {
	case "archive-draft":
		src = archiveSchema
	case "experiment-draft":
		src = experimentSchema
	case DocumentReview:
		src = documentReviewSchema
	case ExportFieldCheck:
		src = exportFieldCheckSchema
	case CounterComparison:
		src = counterComparisonSchema
	case DocumentFeedback:
		src, _ = json.Marshal(feedbackSchema(documentReviewSchema, 16, nil))
	case ContextSelection:
		src = contextSelectionSchema
	case ContextSelectionV2:
		src = contextSelectionV2Schema
	case RedTeamAction:
		src = redTeamActionSchema
	case QuestionProposal:
		src = questionProposalSchema
	case QuestionCheck:
		src = questionCheckSchema
	case ResearchStep:
		src = researchStepSchema
	default:
		return ContractPin{}, nil, false
	}
	src = bytes.TrimSpace(src)
	return ContractPin{key, 1, hash(src)}, json.RawMessage(src), true
}

// The wire parser is bounded independently of deployment output-token claims.
const MaxResponseBytes int64 = 4 << 20
const InlineResponseBytes = 64 << 10

type ContractReply struct {
	Receipt             string
	BytesSeen           int64
	ModelFinish         string
	Envelope            []byte
	Draft               json.RawMessage
	PromptTokens        *int
	SelectionValidation *SelectionProtocolValidation
	Cloud               *CloudReceipt
	SignedHTTP          *SignedHTTPReceipt
}

type SelectionProtocolValidation struct {
	Status                 string                   `json:"status"`
	HTTPStatus             int                      `json:"http_status,omitempty"`
	AssistantContentSHA256 string                   `json:"assistant_content_sha256,omitempty"`
	Change                 *SelectionProtocolChange `json:"change,omitempty"`
}

// ContractProvider reuses the existing local provider and its endpoint validation.
// The checkpoint stores the hash of exactly the serialized bytes passed to Exchange.
type ContractProvider interface {
	Provider
	PrepareArchive(json.RawMessage, int, int) ([]byte, error)
	PrepareContract(json.RawMessage, ContractPin, int, int64, int) ([]byte, error)
	Exchange(context.Context, int64, []byte, ContractPin, int, ...int64) (ContractReply, error)
	SelectionJSONObjectEnabled() bool
	PrepareSelectionJSONObject(json.RawMessage, ContractPin, int, int64, int) ([]byte, error)
	ExchangeSelectionJSONObject(context.Context, int64, []byte, ContractPin, int, ...int64) (ContractReply, error)
}

// CloudContractProvider prepares a wire payload using an effective,
// deployment-bounded CloudDeployment (such as a per-role narrowed reasoning effort).
type CloudContractProvider interface {
	PrepareCloudContract(json.RawMessage, ContractPin, int64, int, CloudDeployment) ([]byte, error)
}

func (p *localModel) PrepareCloudContract(messages json.RawMessage, pin ContractPin, invocation int64, count int, d CloudDeployment) ([]byte, error) {
	expected, _, ok := ResultContract(pin.Key)
	if p.cloud == nil || !ok || expected != pin || !json.Valid(messages) || invocation <= 0 || !validSourceCount(pin, count) {
		return nil, errOutput
	}
	if p.cloud.key == "" || bytes.Contains(messages, []byte(p.cloud.key)) || !d.valid() ||
		d.Provider != p.cloud.Provider || d.Model != p.cloud.Model || d.Endpoint != p.cloud.Endpoint ||
		d.Protocol != p.cloud.Protocol || d.MaxInputBytes > p.cloud.MaxInputBytes ||
		d.MaxOutput > p.cloud.MaxOutput || d.TimeoutSeconds > p.cloud.TimeoutSeconds {
		return nil, errProviderInputRejected
	}
	return d.payload(messages, pin)
}

func (p *localModel) PrepareContract(messages json.RawMessage, pin ContractPin, reserve int, invocation int64, count int) ([]byte, error) {
	expected, schema, ok := ResultContract(pin.Key)
	if !ok || expected != pin || (reserve <= 0 && p.cloud == nil) || !json.Valid(messages) || invocation <= 0 || !validSourceCount(pin, count) {
		return nil, errOutput
	}
	if p.cloud != nil {
		if p.cloud.key == "" || bytes.Contains(messages, []byte(p.cloud.key)) {
			return nil, errProviderInputRejected
		}
		return p.cloud.payload(messages, pin)
	}
	// Tighten the grammar for this turn. The pinned business schema remains immutable;
	// decoding and the independent post-receipt validator both enforce citation bounds.
	var wire map[string]any
	if err := json.Unmarshal(schema, &wire); err != nil {
		return nil, err
	}
	if pin.Key == DocumentFeedback {
		wire = feedbackSchema(documentReviewSchema, count, feedbackAllowed(messages))
	} else if pin.Key == DocumentReview {
		documentWireSchema(wire, count)
	} else if IsFixedResearchResult(pin.Key) {
		exportFieldWireSchema(wire, count)
	} else if pin.Key == "archive-draft" || pin.Key == "experiment-draft" {
		props := wire["properties"].(map[string]any)
		indices := map[string]any{"type": "array", "minItems": 1, "maxItems": count, "items": map[string]any{"type": "integer", "minimum": 1, "maximum": count}}
		if pin.Key == "archive-draft" {
			props["citations"] = indices
			props["summary"] = map[string]any{"type": "string", "minLength": 1, "maxLength": 360}
		} else {
			observation := props["observations"].(map[string]any)["items"].(map[string]any)
			observation["properties"].(map[string]any)["source_indices"] = indices
		}
	} else if pin.Key == ResearchStep || pin.Key == RedTeamAction {
		// These profiles cite sources at the top level and do not contain the
		// experiment-draft observations shape. Preserve optional/empty citations
		// while bounding any selected index to this invocation's delivered set.
		props := wire["properties"].(map[string]any)
		indices := props["citations"].(map[string]any)
		indices["maxItems"] = min(count, 16)
		if count > 0 {
			indices["items"].(map[string]any)["maximum"] = count
		}
	}
	return json.Marshal(map[string]any{"model": p.model, "messages": messages, "stream": false, "temperature": 0, "max_tokens": reserve,
		"response_format": map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": strings.ReplaceAll(pin.Key, "-", "_"), "strict": true, "schema": wire}}})
}
func (p *localModel) PrepareSelectionJSONObject(messages json.RawMessage, pin ContractPin, reserve int, invocation int64, count int) ([]byte, error) {
	expected, _, ok := ResultContract(pin.Key)
	if !p.selectorJSONObject || !IsContextSelection(pin.Key) || !ok || pin != expected || reserve <= 0 || !json.Valid(messages) || invocation <= 0 || !validSourceCount(pin, count) {
		return nil, errOutput
	}
	return json.Marshal(map[string]any{"model": p.model, "messages": messages, "stream": false,
		"temperature": 0, "max_tokens": reserve, "response_format": map[string]string{"type": "json_object"}})
}

func (p *localModel) Exchange(ctx context.Context, invocation int64, payload []byte, pin ContractPin, n int, configured ...int64) (ContractReply, error) {
	return p.exchange(ctx, invocation, payload, pin, n, false, false, configured...)
}

func (p *localModel) ExchangeSelectionJSONObject(ctx context.Context, invocation int64, payload []byte, pin ContractPin, n int, configured ...int64) (ContractReply, error) {
	var wire struct {
		Model          string
		Stream         bool
		ResponseFormat map[string]string `json:"response_format"`
	}
	expected, _, ok := ResultContract(pin.Key)
	if !p.selectorJSONObject || !IsContextSelection(pin.Key) || !ok || pin != expected || !validSourceCount(pin, n) || uniqueKeys(payload) != nil || json.Unmarshal(payload, &wire) != nil ||
		wire.Model != p.model || wire.Stream || len(wire.ResponseFormat) != 1 || wire.ResponseFormat["type"] != "json_object" {
		return ContractReply{}, errOutput
	}
	return p.exchange(ctx, invocation, payload, pin, n, true, false, configured...)
}

func (p *localModel) exchange(ctx context.Context, invocation int64, payload []byte, pin ContractPin, n int, jsonObject, signed bool, configured ...int64) (r ContractReply, err error) {
	if jsonObject {
		r.SelectionValidation = &SelectionProtocolValidation{Status: "not_checked"}
	}
	if signed {
		r.SignedHTTP = &SignedHTTPReceipt{BodyStatus: "no_response"}
		defer func() { r.SignedHTTP.ErrorClass = signedHTTPErrorClass(err) }()
	}
	var connection atomic.Bool
	if p.cloud != nil {
		r.Cloud = &CloudReceipt{Stage: "before_send", UsageState: "missing"}
		ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connection.Store(true) }})
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(payload))
	if err != nil {
		return r, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.cloud == nil {
		req.Header.Set("X-AEGIS-Invocation-ID", fmt.Sprint(invocation))
	} else {
		// A generation body is single-use, including HTTP/2 transport retries.
		req.GetBody = nil
		req.Header.Set("Authorization", "Bearer "+p.cloud.key)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		if r.Cloud != nil {
			if !connection.Load() {
				r.Receipt = "input_rejected"
				return r, errProviderInputRejected
			}
			r.Cloud.Stage, r.Receipt = "receipt_unknown", "transport_unknown"
			var timeout interface{ Timeout() bool }
			if !errors.Is(err, context.DeadlineExceeded) && (!errors.As(err, &timeout) || !timeout.Timeout()) {
				return r, errTransportUnknown
			}
		}
		return r, err
	}
	defer resp.Body.Close()
	if r.SignedHTTP != nil {
		r.SignedHTTP.StatusCode = resp.StatusCode
		r.SignedHTTP.BodyStatus = "not_read"
	}
	if r.Cloud != nil {
		r.Cloud.Stage, r.Cloud.HTTPStatus = "response_headers", resp.StatusCode
		for _, name := range []string{"x-request-id", "x-ds-trace-id"} {
			if value := resp.Header.Get(name); safeReceiptID.MatchString(value) && !strings.Contains(value, p.cloud.key) {
				r.Cloud.RequestID = value
				break
			}
		}
	}
	if outcome := providerOutcome(resp.StatusCode, resp.Header); r.Cloud == nil && outcome != "" {
		if r.SelectionValidation != nil {
			r.SelectionValidation.HTTPStatus = resp.StatusCode
		}
		r.Receipt = outcome
		if outcome == "transport_unknown" {
			return r, errTransportUnknown
		}
		return r, errProviderInputRejected
	}
	if r.SelectionValidation != nil {
		r.SelectionValidation.HTTPStatus = resp.StatusCode
	}
	limit := int64(InlineResponseBytes)
	if len(configured) > 0 {
		limit = min(MaxResponseBytes, max(limit, configured[0]))
	}
	if resp.StatusCode != http.StatusOK && !jsonObject && p.cloud == nil &&
		(r.SignedHTTP == nil || !readableSignedErrorBody(resp, limit)) {
		return r, fmt.Errorf("%w: provider HTTP status %d", errService, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if r.SignedHTTP != nil {
		r.SignedHTTP.capture(body, limit, err)
	}
	if r.Cloud != nil && err == nil && int64(len(body)) <= limit {
		// Preserve the provider body except for any credential reflected by the upstream.
		if bytes.Contains(body, []byte(p.cloud.key)) {
			r.Cloud.CredentialRedacted = true
			body = bytes.ReplaceAll(body, []byte(p.cloud.key), []byte("[redacted]"))
		}
		r.Cloud.Stage = "response_received"
	}
	r.BytesSeen = int64(len(body))
	if resp.StatusCode != http.StatusOK {
		switch {
		case err != nil:
			r.Receipt = "transport_incomplete"
		case r.BytesSeen > limit:
			r.Receipt = "receive_limit"
		default:
			r.Receipt, r.Envelope = "complete", body
		}
		return r, fmt.Errorf("%w: provider HTTP status %d", errService, resp.StatusCode)
	}
	if err != nil {
		r.Receipt = "transport_incomplete"
		if r.Cloud != nil {
			// The response headers have already arrived. An incomplete
			// body leaves the outcome unknown, not the fact of a response.
			var timeout interface{ Timeout() bool }
			if !errors.Is(err, context.DeadlineExceeded) && (!errors.As(err, &timeout) || !timeout.Timeout()) {
				return r, errTransportUnknown
			}
		}
		return r, err
	}
	if r.BytesSeen > limit {
		r.Receipt = "receive_limit"
		return r, errOutput
	}
	r.Receipt = "complete"
	r.Envelope = body
	return p.decodeContractReply(r, payload, pin, n, jsonObject)
}

func (p *localModel) decodeContractReply(r ContractReply, payload []byte, pin ContractPin, n int, jsonObject bool) (ContractReply, error) {
	body := r.Envelope
	if !utf8.Valid(body) || ((jsonObject || p.cloud != nil) && uniqueKeys(body) != nil) {
		return r, errOutput
	}
	var envelope struct {
		Model   string
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content   string
				Refusal   string
				ToolCalls []json.RawMessage `json:"tool_calls"`
			}
		}
		Usage json.RawMessage
	}
	if json.Unmarshal(body, &envelope) != nil {
		return r, errOutput
	}
	if r.Cloud != nil {
		if safeReceiptID.MatchString(envelope.Model) {
			r.Cloud.Model = envelope.Model
		}
		r.Cloud.measure(p.cloud.Provider, envelope.Usage)
	} else {
		if len(envelope.Choices) != 1 {
			return r, errOutput
		}
		var usage struct {
			PromptTokens *int `json:"prompt_tokens"`
		}
		if len(envelope.Usage) > 0 && json.Unmarshal(envelope.Usage, &usage) != nil {
			return r, errOutput
		}
		if usage.PromptTokens != nil && *usage.PromptTokens >= 0 {
			r.PromptTokens = usage.PromptTokens
		}
	}
	if len(envelope.Choices) != 1 {
		return r, errOutput
	}
	choice := envelope.Choices[0]
	if validation := r.SelectionValidation; validation != nil {
		validation.AssistantContentSHA256 = hash([]byte(choice.Message.Content))
	}
	switch choice.Finish {
	case "stop", "length", "content_filter":
		r.ModelFinish = choice.Finish
	default:
		r.ModelFinish = "other"
	}
	if choice.Message.Refusal != "" || choice.Finish == "content_filter" {
		return r, errRefused
	}
	matches := envelope.Model == p.model
	if p.cloud != nil {
		matches = p.cloud.responseModel(envelope.Model)
	}
	if !matches || choice.Finish != "stop" || len(choice.Message.ToolCalls) != 0 {
		return r, errOutput
	}
	var err error
	if validation := r.SelectionValidation; validation != nil {
		r.Draft, validation.Change, err = AdaptSelectionJSONObject(pin, SelectionChatJSONObjectV1, json.RawMessage(choice.Message.Content), n)
		validation.Status = "valid"
		if err != nil {
			validation.Status = "invalid_output"
		}
		return r, err
	}
	r.Draft, err = validateContractResult(pin, choice.Message.Content, n)
	if err == nil && pin.Key == DocumentFeedback {
		var sent struct {
			Messages json.RawMessage `json:"messages"`
		}
		step, _ := DecodeDocumentStep(r.Draft, n)
		if json.Unmarshal(payload, &sent) != nil || !feedbackAllowed(sent.Messages)[step.Action] {
			r.Draft = nil
			err = errOutput
		}
	}
	return r, err
}

func validateContractResult(pin ContractPin, raw string, count int) (json.RawMessage, error) {
	expected, _, ok := ResultContract(pin.Key)
	maxRaw := 20000
	if pin.Key == ResearchStep {
		maxRaw = stepPayloadBytes
	}
	if !ok || expected != pin || !validSourceCount(pin, count) || !utf8.ValidString(raw) || len(raw) > maxRaw {
		return nil, errOutput
	}
	if err := uniqueKeys([]byte(raw)); err != nil {
		return nil, errOutput
	}
	if pin.Key == ContextSelection || pin.Key == ContextSelectionV2 {
		var err error
		if pin.Key == ContextSelectionV2 {
			_, err = DecodeSelectionV2(json.RawMessage(raw))
		} else {
			_, err = DecodeSelection(json.RawMessage(raw))
		}
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	}
	if pin.Key == ResearchStep {
		// Shape only: whether the proposed question cites a real observation, or
		// whether the chosen tool is on the menu, belongs to the run.
		step, err := ValidateResearchStepRaw(json.RawMessage(raw))
		if err != nil || step.FirstExcessCitation(count) != 0 {
			return nil, errOutput
		}
		return json.RawMessage(raw), nil
	}
	if pin.Key == QuestionCheck {
		if _, err := ValidateQuestionCheckRaw(json.RawMessage(raw)); err != nil {
			return nil, errOutput
		}
		return json.RawMessage(raw), nil
	}
	if pin.Key == QuestionProposal {
		// Shape only. Whether the cited observation exists belongs to the run,
		// which holds the observation list; this layer never invents it.
		if _, err := ValidateQuestionProposalRaw(json.RawMessage(raw)); err != nil {
			return nil, errOutput
		}
		return json.RawMessage(raw), nil
	}
	if pin.Key == RedTeamAction {
		// Shape only. Whether the named tool is allowed belongs to the run's own
		// catalogue, which the model-connection layer does not hold.
		if _, err := DecodeRedTeamStep(json.RawMessage(raw), count); err != nil {
			return nil, errOutput
		}
		return json.RawMessage(raw), nil
	}
	if pin.Key == DocumentFeedback {
		if _, err := DecodeDocumentStep(json.RawMessage(raw), count); err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	}
	if pin.Key == DocumentReview {
		if !validDocument(raw, count) {
			return nil, errOutput
		}
		return json.RawMessage(raw), nil
	}
	if IsFixedResearchResult(pin.Key) {
		if !validFixedResearchDraft(json.RawMessage(raw), count, pin.Key) {
			return nil, errOutput
		}
		return json.RawMessage(raw), nil
	}
	if pin.Key == "archive-draft" {
		var v map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &v) != nil || len(v) != 2 || v["summary"] == nil || v["citations"] == nil {
			return nil, errOutput
		}
		draft, err := decodeDraft(raw, count)
		if err != nil {
			return nil, err
		}
		return json.Marshal(draft)
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &obj) != nil || len(obj) != 3 || string(obj["schema_version"]) != "1" {
		return nil, errOutput
	}
	var observations []map[string]json.RawMessage
	var limitations []json.RawMessage
	if json.Unmarshal(obj["observations"], &observations) != nil || observations == nil || len(observations) > 32 ||
		json.Unmarshal(obj["limitations"], &limitations) != nil || limitations == nil || len(limitations) > 16 {
		return nil, errOutput
	}
	for _, o := range observations {
		var text *string
		var refs []int
		if len(o) != 2 || json.Unmarshal(o["text"], &text) != nil || text == nil || strings.TrimSpace(*text) == "" || utf8.RuneCountInString(*text) > 600 ||
			json.Unmarshal(o["source_indices"], &refs) != nil || len(refs) == 0 || len(refs) > count {
			return nil, errOutput
		}
		seen := map[int]bool{}
		for _, i := range refs {
			if i < 1 || i > count || seen[i] {
				return nil, errOutput
			}
			seen[i] = true
		}
	}
	for _, v := range limitations {
		var s *string
		if json.Unmarshal(v, &s) != nil || s == nil || utf8.RuneCountInString(*s) > 600 {
			return nil, errOutput
		}
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(raw)); err != nil {
		return nil, errOutput
	}
	return compact.Bytes(), nil
}

// Reject ambiguous object members before Go's last-key-wins decoding.
func uniqueKeys(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	var walk func() error
	walk = func() error {
		t, err := d.Token()
		if err != nil {
			return err
		}
		if t != json.Delim('{') && t != json.Delim('[') {
			return nil
		}
		seen := map[string]bool{}
		for d.More() {
			if t == json.Delim('{') {
				k, err := d.Token()
				if err != nil {
					return err
				}
				key, ok := k.(string)
				if !ok || seen[key] {
					return errors.New("duplicate object member")
				}
				seen[key] = true
			}
			if err := walk(); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	if err := walk(); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errOutput
	}
	return nil
}

// ValidateUniqueJSON rejects malformed JSON and duplicate object members.
// It exposes the strict envelope rule to receipt consumers without duplicating
// a second JSON parser.
func ValidateUniqueJSON(raw []byte) error { return uniqueKeys(raw) }
