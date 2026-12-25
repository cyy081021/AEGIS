package exportcheck

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

const HTTPResponseInputContract = "http-response-input@1"
const httpResponseInputGuidanceVersion = 2
const httpResponseBodyContract = "http-response-body@1"
const resourcePlaceholder = "{resource_id}"

type httpBoundedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *httpBoundedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, responseInputError("artifact_too_large")
	}
	return b.Buffer.Write(p)
}

// HTTPResponseInput is a pinned, opt-in input derivation, not permission to
// choose a host, method, credential, or executable. All those remain artifacts.
type HTTPResponseInput struct {
	Contract string `json:"contract"`
}

type HTTPResponseInputBrief struct {
	Contract        string                   `json:"contract"`
	GuidanceVersion int                      `json:"guidance_version"`
	Arguments       map[string]string        `json:"arguments"`
	Citations       HTTPResponseCitationRule `json:"citations"`
}

// The generic research-step schema is shape-only. This conditional requirement
// belongs to the selected control, not to every research action or old reply.
type HTTPResponseCitationRule struct {
	Required bool   `json:"required"`
	MinItems int    `json:"min_items"`
	Source   string `json:"source"`
}

type HTTPInputProvenance struct {
	Contract            string                   `json:"contract"`
	SourceObservationID int64                    `json:"source_observation_id"`
	SourceExecutionID   int64                    `json:"source_execution_id"`
	SourceOutput        workflow.ArtifactBinding `json:"source_output"`
	Template            workflow.ArtifactBinding `json:"template"`
	JSONPointer         string                   `json:"json_pointer"`
	ResponseSHA256      string                   `json:"response_sha256"`
	RequestSHA256       string                   `json:"request_sha256"`
}

// A derived control can address more than one observed object. Each execution
// needs a distinct source role in the fixed snapshot; historical roles stay put.
func (a Action) contextRole(member string) string {
	if a.ResponseInput != nil || a.MaterialQuery != nil || a.HTTPExperiment != nil || a.BinaryReplay != nil {
		return a.Control + "-a" + strconv.Itoa(a.Ordinal) + "-" + member
	}
	return a.Control + "-" + member
}

type httpInputArguments struct {
	SourceObservation string `json:"source_observation"`
	JSONPointer       string `json:"json_pointer"`
}

func responseInputError(reason string) error {
	return platform.Reason(platform.ErrInvalid, "response_input_"+reason)
}

// Only these public, constant citation reasons refine the existing boundary.
// Authorization, ledger and integrity internals keep their previous projection.
func responseInputAdmissionReason(err error) string {
	var reason interface{ SafeReason() string }
	if errors.As(err, &reason) {
		switch code := reason.SafeReason(); code {
		case "response_input_missing_citations", "response_input_source_not_delivered", "response_input_source_mismatch":
			return code
		}
	}
	return "response_input_admission"
}

func (p Plan) responseInput(name string) *HTTPResponseInput {
	for _, tool := range p.Tools {
		if tool.Control == name {
			return tool.ResponseInput
		}
	}
	return nil
}

func (p Plan) responseInputBrief(name string) *HTTPResponseInputBrief {
	if p.responseInput(name) == nil {
		return nil
	}
	return &HTTPResponseInputBrief{Contract: HTTPResponseInputContract, GuidanceVersion: httpResponseInputGuidanceVersion, Arguments: map[string]string{
		"source_observation": "an existing observations[].id for a complete single HTTP response in this run",
		"json_pointer":       "RFC6901 pointer into that response JSON body; select a string or nonnegative integer resource ID (1..128 ASCII letters/digits/underscore/hyphen/dot, excluding . and ..)",
	}, Citations: HTTPResponseCitationRule{Required: true, MinItems: 1,
		Source: "top-level citations: current source index of the selected observation or its complete stdout; both must be delivered in this invocation"}}
}

func (p Plan) validateResponseInputs() error {
	for _, tool := range p.Tools {
		if tool.ResponseInput == nil {
			continue
		}
		if tool.ResponseInput.Contract != HTTPResponseInputContract ||
			p.resultProfile() != agentruntime.ResearchStep || p.ControlInputsContract != FixedControlInputsContract ||
			p.ContextEvidence != contextmanager.ExperimentEvidenceContract ||
			(tool.Tool != "http-probe" && tool.Tool != "authz-matrix") {
			return responseInputError("contract_unsupported")
		}
		found := false
		for _, input := range tool.Inputs {
			found = found || input.Role == "target"
		}
		if !found {
			return responseInputError("template_missing")
		}
	}
	return nil
}

func responseInputGuidance(r run) string {
	for _, tool := range r.plan.Tools {
		if tool.ResponseInput != nil {
			return "HTTP response input guidance v2. Controls with response_input use a fixed request template: action.arguments contains only source_observation and json_pointer. The generic research-step schema permits omitted citations for other steps, but this action REQUIRES a nonempty top-level citations array. Both the selected observation and its complete stdout must be delivered in THIS invocation; cite the current source index of at least one of that matching pair. An obs:N identity or JSON Pointer is not a citation index; instructions, templates, other observations and previous-turn indexes do not substitute. If the matching pair is unavailable, do not derive an input. The source observation must record ONE raw HTTP response, the kind whose body carries a top-level status and response body; an observation that compares several identities at once has no such body and cannot be a derivation source. Example assumption only: current source 3 is obs:7 and source 4 is its complete stdout containing items[0].id; the act example below cites [4]. Replace example identities and indexes with actual delivered sources. Omitting citations is missing_citations; a missing pair is source_not_delivered; citing unrelated delivered sources is source_mismatch. Select the ID from the response body, not a guessed ID or instruction text. The platform binds the scalar into the single {resource_id} path segment; method, origin, identities and other inputs remain fixed. Other controls still take empty arguments. Different observed IDs may be tested with the same template; identical requests are not automatically repeated. HTTP status or equal bodies alone do not establish an authorization vulnerability: consider object ownership, intended public access, identity and response content. "
		}
	}
	return ""
}

func responseInputActExample(control string) string {
	raw, _ := json.Marshal(agentruntime.ResearchStepValue{SchemaVersion: 1, Kind: agentruntime.StepAct,
		Thought: "Use the ID in the delivered response with the fixed template.", Citations: []int{4},
		Action: &agentruntime.ResearchActionBlock{Tool: control, Arguments: map[string]json.RawMessage{
			"source_observation": json.RawMessage(`"obs:7"`), "json_pointer": json.RawMessage(`"/items/0/id"`),
		}}})
	return string(raw)
}

// Called only after the existing run, authorization, receipt and delivery
// fences. It neither invents citations nor changes the model's stored action.
func validateResponseInputCitations(delivered []contextmanager.ResearchCitation, o research.ExecutionObservation, citations []int) error {
	if len(citations) == 0 {
		return responseInputError("missing_citations")
	}
	seenObservation, seenBody, cited := false, false, false
	for _, item := range delivered {
		pin := item.Source
		isObservation := pin.Kind == "observation" && pin.ID == o.ObservationID && pin.Version == 1
		isBody := (pin.Kind == "execution_output" || pin.Kind == "artifact") && pin.ID == o.ArtifactID && pin.Version == o.ArtifactVersion &&
			pin.OriginalSHA256 == o.SHA256 && pin.Range != nil && pin.Range.Start == 0 && pin.Range.End == o.ByteLength &&
			int64(len(pin.Content)) == o.ByteLength && workflow.SHA256(pin.Content) == o.SHA256
		seenObservation = seenObservation || isObservation
		seenBody = seenBody || isBody
		for _, n := range citations {
			cited = cited || n == item.Index && (isObservation || isBody)
		}
	}
	if !seenObservation || !seenBody {
		return responseInputError("source_not_delivered")
	}
	if !cited {
		return responseInputError("source_mismatch")
	}
	return nil
}

func (s *Service) validateHTTPTemplates(ctx context.Context, tx *sql.Tx, project int64, p Plan) error {
	for _, tool := range p.Tools {
		if tool.ResponseInput == nil {
			continue
		}
		for _, input := range tool.Inputs {
			if input.Role != "target" {
				continue
			}
			data := httpBoundedBuffer{limit: 16384}
			meta, err := s.Conversation.Blobs.StreamToTx(ctx, tx, project, input.ID, input.Version, &data)
			if err != nil {
				return err
			}
			if meta.SHA256 != input.SHA256 {
				return responseInputError("template_changed")
			}
			if _, _, err := parseHTTPTemplate(data.Bytes()); err != nil {
				return err
			}
		}
	}
	return nil
}

func decodeHTTPArguments(args map[string]json.RawMessage) (httpInputArguments, error) {
	var out httpInputArguments
	var source, pointer any
	if len(args) != 2 || json.Unmarshal(args["source_observation"], &source) != nil || json.Unmarshal(args["json_pointer"], &pointer) != nil {
		return out, responseInputError("arguments_invalid")
	}
	var sourceOK, pointerOK bool
	out.SourceObservation, sourceOK = source.(string)
	out.JSONPointer, pointerOK = pointer.(string)
	if !sourceOK || !pointerOK || len(out.JSONPointer) > 512 ||
		!strings.HasPrefix(out.SourceObservation, "obs:") {
		return out, responseInputError("arguments_invalid")
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(out.SourceObservation, "obs:"), 10, 64)
	if err != nil || id <= 0 || out.SourceObservation != observationLabel(id) {
		return out, responseInputError("arguments_invalid")
	}
	return out, nil
}

// Decode untrusted JSON without ambiguous duplicate keys or unbounded depth.
func uniqueJSON(raw []byte) (any, error) {
	if !utf8.Valid(raw) {
		return nil, responseInputError("json_invalid_utf8")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var read func(int) (any, error)
	read = func(depth int) (any, error) {
		if depth > 32 {
			return nil, responseInputError("json_depth")
		}
		tok, err := d.Token()
		if err != nil {
			return nil, responseInputError("json_invalid")
		}
		switch tok {
		case json.Delim('{'):
			m := map[string]any{}
			for d.More() {
				key, err := d.Token()
				name, ok := key.(string)
				if err != nil || !ok {
					return nil, responseInputError("json_invalid")
				}
				if _, exists := m[name]; exists {
					return nil, responseInputError("json_duplicate_key")
				}
				m[name], err = read(depth + 1)
				if err != nil {
					return nil, err
				}
			}
			end, err := d.Token()
			if err != nil || end != json.Delim('}') {
				return nil, responseInputError("json_invalid")
			}
			return m, nil
		case json.Delim('['):
			a := []any{}
			for d.More() {
				v, err := read(depth + 1)
				if err != nil {
					return nil, err
				}
				a = append(a, v)
			}
			end, err := d.Token()
			if err != nil || end != json.Delim(']') {
				return nil, responseInputError("json_invalid")
			}
			return a, nil
		default:
			if _, bad := tok.(json.Delim); bad {
				return nil, responseInputError("json_invalid")
			}
			return tok, nil
		}
	}
	v, err := read(0)
	if err != nil {
		return nil, err
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, responseInputError("json_trailing")
	}
	return v, nil
}

func pointerScalar(body []byte, pointer string) (string, error) {
	v, err := uniqueJSON(body)
	if err != nil {
		return "", err
	}
	if pointer != "" {
		if !strings.HasPrefix(pointer, "/") || len(pointer) > 512 {
			return "", responseInputError("pointer_invalid")
		}
		for _, part := range strings.Split(pointer[1:], "/") {
			for i := 0; i < len(part); i++ {
				if part[i] == '~' {
					if i+1 >= len(part) || (part[i+1] != '0' && part[i+1] != '1') {
						return "", responseInputError("pointer_invalid")
					}
					i++
				}
			}
			part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
			switch node := v.(type) {
			case map[string]any:
				var exists bool
				v, exists = node[part]
				if !exists {
					return "", responseInputError("pointer_missing")
				}
			case []any:
				i, err := strconv.Atoi(part)
				if err != nil || i < 0 || i >= len(node) || strconv.Itoa(i) != part {
					return "", responseInputError("pointer_missing")
				}
				v = node[i]
			default:
				return "", responseInputError("pointer_missing")
			}
		}
	}
	var value string
	switch scalar := v.(type) {
	case string:
		value = scalar
	case json.Number:
		value = scalar.String()
		for _, c := range value {
			if c < '0' || c > '9' {
				return "", responseInputError("scalar_invalid")
			}
		}
	default:
		return "", responseInputError("scalar_invalid")
	}
	if len(value) == 0 || len(value) > 128 || value == "." || value == ".." {
		return "", responseInputError("scalar_invalid")
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return "", responseInputError("scalar_invalid")
		}
	}
	return value, nil
}

func parseHTTPTemplate(raw []byte) (map[string]any, string, error) {
	if len(raw) > 16384 {
		return nil, "", responseInputError("template_too_large")
	}
	v, err := uniqueJSON(raw)
	if err != nil {
		return nil, "", err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, "", responseInputError("template_invalid")
	}
	for key := range m {
		switch key {
		case "url", "method", "allow", "timeout_ms", "identities", "response_body_contract":
		default:
			return nil, "", responseInputError("template_field_unsupported")
		}
	}
	rawURL, _ := m["url"].(string)
	if len(rawURL) > 1024 {
		return nil, "", responseInputError("template_invalid")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.Fragment != "" || strings.Count(rawURL, resourcePlaceholder) != 1 {
		return nil, "", responseInputError("template_invalid")
	}
	found := false
	for _, segment := range strings.Split(u.EscapedPath(), "/") {
		// url.Parse escapes literal braces in EscapedPath, but encoded braces in
		// the supplied URL are not a declaration of a template parameter.
		found = found || segment == "%7Bresource_id%7D" || segment == resourcePlaceholder
	}
	if !found || strings.Contains(u.RawQuery, resourcePlaceholder) || strings.Contains(u.Host, resourcePlaceholder) {
		return nil, "", responseInputError("template_invalid")
	}
	method, _ := m["method"].(string)
	if method != "GET" && method != "HEAD" {
		return nil, "", responseInputError("method_invalid")
	}
	if m["response_body_contract"] != httpResponseBodyContract {
		return nil, "", responseInputError("body_contract_missing")
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	host := net.JoinHostPort(strings.ToLower(u.Hostname()), port)
	allow, ok := m["allow"].([]any)
	if !ok || len(allow) != 1 || allow[0] != host {
		return nil, "", responseInputError("exact_scope_required")
	}
	return m, rawURL, nil
}

func deriveHTTPRequest(template, output []byte, pointer string) ([]byte, string, error) {
	m, rawURL, err := parseHTTPTemplate(template)
	if err != nil {
		return nil, "", err
	}
	if _, err := uniqueJSON(output); err != nil {
		return nil, "", err
	}
	var observed struct {
		Contract  string  `json:"response_body_contract"`
		Body      string  `json:"response_body_base64"`
		Text      *string `json:"response_body_utf8"`
		SHA       string  `json:"body_sha256"`
		Bytes     int     `json:"body_bytes"`
		Complete  bool    `json:"body_complete"`
		Truncated bool    `json:"body_truncated"`
		Error     string  `json:"error"`
		Status    int     `json:"status"`
	}
	if json.Unmarshal(output, &observed) != nil || observed.Contract != httpResponseBodyContract || !observed.Complete ||
		observed.Truncated || observed.Error != "" || observed.Status < 200 || observed.Status > 299 {
		return nil, "", responseInputError("response_incomplete")
	}
	body, err := base64.StdEncoding.Strict().DecodeString(observed.Body)
	if err != nil || len(body) > 4096 || len(body) != observed.Bytes || workflow.SHA256(string(body)) != observed.SHA ||
		!utf8.Valid(body) || observed.Text == nil || *observed.Text != string(body) {
		return nil, "", responseInputError("response_integrity")
	}
	value, err := pointerScalar(body, pointer)
	if err != nil {
		return nil, "", err
	}
	m["url"] = strings.Replace(rawURL, resourcePlaceholder, value, 1)
	request, err := json.Marshal(m)
	return request, observed.SHA, err
}

// This transaction admits bytes; it does not execute a tool. Artifact creation,
// provenance and checkpoint commit together under existing run/grant fences.
func (s *Service) admitResponseInput(ctx context.Context, r *run, action Action, args map[string]json.RawMessage) error {
	arg, err := decodeHTTPArguments(args)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := loadResearchRun(ctx, tx, r.project, r.id)
	if err != nil {
		return err
	}
	if current.revision != r.revision || current.state != "awaiting_model" || len(current.Invocations) == 0 || len(r.Invocations) != len(current.Invocations) {
		return platform.ErrConflict
	}
	if err := s.fenceTx(ctx, tx, current); err != nil {
		return err
	}
	turn := current.Invocations[len(current.Invocations)-1]
	conversation := turn.conversation(current.ConversationID)
	if turn.ID != action.InvocationID || turn.Snapshot != current.CurrentSnapshot {
		return platform.ErrConflict
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT m.content FROM coreb_invocations i JOIN coreb_conversations c
		ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		JOIN coreb_messages m ON (m.project_id,m.conversation_id,m.seq,m.role)=(i.project_id,i.conversation_id,i.user_seq+1,'assistant')
		WHERE i.project_id=$1 AND i.id=$2 AND i.conversation_id=$3 AND i.state='succeeded'
		AND c.actor=$4 AND c.actor_generation=$5 AND i.actor_generation=$5 AND c.state='open'
		AND c.revision=$6 AND c.next_seq=i.user_seq+2 AND clock_timestamp()<$7 FOR SHARE OF c,i`,
		current.project, turn.ID, conversation, current.actor, current.epoch, r.ConversationRevision, current.deadline).Scan(&raw)
	if err != nil {
		return err
	}
	step, err := agentruntime.ValidateResearchStepRaw(raw)
	if err != nil || step.Kind != agentruntime.StepAct || step.Action == nil || step.Action.Tool != action.Control {
		return responseInputError("receipt_mismatch")
	}
	actual, err := decodeHTTPArguments(step.Action.Arguments)
	if err != nil || actual != arg {
		return responseInputError("receipt_mismatch")
	}
	var source *Action
	for i := range current.Actions {
		a := &current.Actions[i]
		if a.State == "observed" && a.Observation != nil && observationLabel(a.Observation.ObservationID) == arg.SourceObservation {
			source = a
			break
		}
	}
	if source == nil || source.Capability != "http-probe" {
		return responseInputError("observation_unavailable")
	}
	o := source.Observation
	// Recheck the recorded execution and Observation binding rather than trusting
	// an artifact ID supplied by the model or only the checkpoint JSON.
	verified, err := research.RecordFixedExecutionObservationTx(ctx, tx, current.project, source.ExecutionID, source.Capability)
	if err != nil {
		return err
	}
	if verified != *o {
		return responseInputError("observation_changed")
	}
	delivered, err := s.Conversation.DeliveredFixedCitations(ctx, tx, current.project, conversation, turn.ID, turn.Snapshot)
	if err != nil {
		return err
	}
	if err := validateResponseInputCitations(delivered, *o, step.Citations); err != nil {
		return err
	}
	output := httpBoundedBuffer{limit: 32768}
	meta, err := s.Conversation.Blobs.StreamToTx(ctx, tx, current.project, o.ArtifactID, o.ArtifactVersion, &output)
	if err != nil {
		return err
	}
	if meta.SHA256 != o.SHA256 || int64(meta.ByteLength) != o.ByteLength {
		return responseInputError("output_changed")
	}
	var template workflow.ArtifactBinding
	for _, input := range action.Inputs {
		if input.Role == "target" {
			template = input
		}
	}
	if err := contextmanager.VerifyArtifactBindings(ctx, tx, current.project, action.Inputs); err != nil {
		return err
	}
	templateBody := httpBoundedBuffer{limit: 16384}
	templateMeta, err := s.Conversation.Blobs.StreamToTx(ctx, tx, current.project, template.ID, template.Version, &templateBody)
	if err != nil {
		return err
	}
	if templateMeta.SHA256 != template.SHA256 {
		return responseInputError("template_changed")
	}
	request, responseSHA, err := deriveHTTPRequest(templateBody.Bytes(), output.Bytes(), arg.JSONPointer)
	if err != nil {
		return err
	}
	requestSHA := workflow.SHA256(string(request))
	for _, previous := range current.Actions {
		if previous.Control == action.Control && previous.ResponseInput != nil && previous.ResponseInput.RequestSHA256 == requestSHA {
			return responseInputError("duplicate_request")
		}
	}
	derived, err := artifact.RecordOutputTx(ctx, tx, current.project, templateMeta.MaterialID, "http-derived-request", request)
	if err != nil {
		return err
	}
	if err := platform.Audit(ctx, tx, current.project, "artifact.derive_http_request", derived.ID); err != nil {
		return err
	}
	action.Inputs = append([]workflow.ArtifactBinding(nil), action.Inputs...)
	for i := range action.Inputs {
		if action.Inputs[i].Role == "target" {
			action.Inputs[i] = workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: derived.ID, Version: derived.Version, SHA256: derived.SHA256}
		}
	}
	action.ResponseInput = &HTTPInputProvenance{HTTPResponseInputContract, o.ObservationID, source.ExecutionID,
		workflow.ArtifactBinding{Kind: "artifact", Role: "stdout", ID: o.ArtifactID, Version: o.ArtifactVersion, SHA256: o.SHA256},
		template, arg.JSONPointer, responseSHA, requestSHA}
	updated := *r
	updated.Actions = append(append([]Action(nil), r.Actions...), action)
	if err := s.save(ctx, tx, &updated, "pending_work", ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	*r = updated
	return nil
}
