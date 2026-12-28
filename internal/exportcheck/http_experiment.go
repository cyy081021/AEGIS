package exportcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

const HTTPExperimentContractName = "http-experiment@1"

const (
	httpExperimentPoolLimit = 64 << 10
	httpExperimentBodyLimit = 4096
)

// HTTPExperimentContract authorizes bounded parameterized HTTP requests strictly
// within the pinned BaseURL + Allow scope and optional sealed IdentityPool.
// The model chooses relative path, query, method, safe headers, body, and named
// identities, while host scope and raw session credentials stay server-sealed.
type HTTPExperimentContract struct {
	Contract       string                    `json:"contract"`
	BaseURL        string                    `json:"base_url"`
	Allow          []string                  `json:"allow"`
	AllowedMethods []string                  `json:"allowed_methods,omitempty"`
	IdentityPool   *workflow.ArtifactBinding `json:"identity_pool,omitempty"`
	IdentityNames  []string                  `json:"identity_names,omitempty"`
	TimeoutMS      int                       `json:"timeout_ms,omitempty"`
}

// HTTPExperimentProvenance records the canonical model-selected request shape
// (never raw identity cookies) and the SHA-256 of the derived probe target.
type HTTPExperimentProvenance struct {
	Contract     string          `json:"contract"`
	Request      json.RawMessage `json:"request"`
	TargetSHA256 string          `json:"target_sha256"`
}

type httpExperimentArgs struct {
	Method     string            `json:"method,omitempty"`
	Path       string            `json:"path"`
	Query      string            `json:"query,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       string            `json:"body,omitempty"`
	Identity   string            `json:"identity,omitempty"`
	Identities []string          `json:"identities,omitempty"`
}

type sealedIdentityPool struct {
	Identities map[string]map[string]string `json:"identities"`
}

func httpExperimentError(code string) error {
	return platform.Reason(platform.ErrInvalid, "http_experiment_"+code)
}

func (p Plan) httpExperiment(name string) *HTTPExperimentContract {
	for _, t := range p.Tools {
		if t.Control == name {
			return t.HTTPExperiment
		}
	}
	return nil
}

func (p Plan) httpExperimentTool(name string) (ToolPlan, bool) {
	for _, t := range p.Tools {
		if t.Control == name && t.HTTPExperiment != nil {
			return t, true
		}
	}
	return ToolPlan{}, false
}

func (c HTTPExperimentContract) effectiveMethods() []string {
	if len(c.AllowedMethods) == 0 {
		return []string{http.MethodGet, http.MethodHead, http.MethodPost}
	}
	out := make([]string, 0, len(c.AllowedMethods))
	for _, m := range c.AllowedMethods {
		out = append(out, strings.ToUpper(strings.TrimSpace(m)))
	}
	return out
}

func (c HTTPExperimentContract) effectiveTimeoutMS() int {
	if c.TimeoutMS >= 100 && c.TimeoutMS <= 5000 {
		return c.TimeoutMS
	}
	return 5000
}

func validExperimentMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func experimentMethodAllowsBody(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func normalizedOriginHostPort(raw string) (*url.URL, string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" || parsed.User != nil || parsed.Opaque != "" ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return nil, "", false
	}
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return parsed, net.JoinHostPort(host, port), true
}

func (p Plan) validateHTTPExperiments() error {
	for _, t := range p.Tools {
		c := t.HTTPExperiment
		if c == nil {
			continue
		}
		if c.Contract != HTTPExperimentContractName ||
			(t.Tool != "http-probe" && t.Tool != "authz-matrix") ||
			t.MaterialQuery != nil || t.ResponseInput != nil ||
			p.resultProfile() != agentruntime.ResearchStep ||
			p.ControlInputsContract != FixedControlInputsContract {
			return httpExperimentError("contract")
		}
		_, hostPort, ok := normalizedOriginHostPort(c.BaseURL)
		if !ok || len(c.Allow) == 0 || len(c.Allow) > 8 {
			return httpExperimentError("scope")
		}
		inAllow := false
		for _, entry := range c.Allow {
			if strings.ToLower(strings.TrimSpace(entry)) == hostPort {
				inAllow = true
			}
		}
		if !inAllow {
			return httpExperimentError("scope")
		}
		for _, m := range c.effectiveMethods() {
			if !validExperimentMethod(m) {
				return httpExperimentError("methods")
			}
		}
		if c.TimeoutMS != 0 && (c.TimeoutMS < 100 || c.TimeoutMS > 5000) {
			return httpExperimentError("timeout")
		}
		if c.IdentityPool != nil {
			if c.IdentityPool.Role != "identity_pool" {
				return httpExperimentError("identity_pool")
			}
			if err := contextmanager.ValidateArtifactBindings([]workflow.ArtifactBinding{*c.IdentityPool}); err != nil {
				return err
			}
			if len(c.IdentityNames) == 0 || len(c.IdentityNames) > 16 {
				return httpExperimentError("identity_names")
			}
			seen := map[string]bool{}
			for _, name := range c.IdentityNames {
				if name == "" || len(name) > 32 || seen[name] {
					return httpExperimentError("identity_names")
				}
				seen[name] = true
			}
		} else if t.Tool == "authz-matrix" || len(c.IdentityNames) > 0 {
			return httpExperimentError("identity_pool")
		}
		target := 0
		for _, in := range t.Inputs {
			if in.Role == "target" {
				target++
			}
		}
		if target != 1 {
			return httpExperimentError("target")
		}
	}
	return nil
}

func (p Plan) httpExperimentBrief(name string) string {
	t, ok := p.httpExperimentTool(name)
	if !ok {
		return ""
	}
	c := t.HTTPExperiment
	methods := strings.Join(c.effectiveMethods(), "/")
	idList := strings.Join(c.IdentityNames, ", ")
	if t.Tool == "authz-matrix" {
		return `Authorized in-scope multi-identity HTTP experiment against ` + c.BaseURL + ` (methods: ` + methods + `; identities: [` + idList + `]). action.arguments: {"method":"GET","path":"/relative/path","query":"","headers":{},"body":"","identities":["anon","subscriber","admin"]}. Pick 2 to 4 distinct identities from the authorized pool; server injects sealed session credentials automatically. Path must start with "/" without traversal; redirects are not followed. Each distinct request may reuse this control.`
	}
	idHint := ""
	if len(c.IdentityNames) > 0 {
		idHint = `; optional "identity" from [` + idList + `]`
	}
	return `Authorized in-scope HTTP experiment against ` + c.BaseURL + ` (methods: ` + methods + idHint + `). action.arguments: {"method":"GET","path":"/relative/path","query":"","headers":{},"body":"","identity":"subscriber"}. Server injects sealed session credentials for the named identity; you may pass non-credential headers such as Content-Type or X-WP-Nonce. Path must start with "/" without traversal; redirects are not followed. Each distinct request may reuse this control.`
}

func httpExperimentGuidance(p Plan) string {
	var out string
	for _, t := range p.Tools {
		if t.HTTPExperiment != nil {
			out += " For control " + t.Control + ": " + p.httpExperimentBrief(t.Control) + " This explicitly declared http-experiment@1 contract derives the target request within the fixed authorization scope, and overrides fixed-empty-arguments and single-use guidance for this control only. "
		}
	}
	return out
}

func validExperimentHeaderName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	if strings.EqualFold(name, "host") || strings.EqualFold(name, "content-length") ||
		strings.EqualFold(name, "transfer-encoding") || strings.EqualFold(name, "cookie") ||
		strings.EqualFold(name, "authorization") {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		switch c {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		default:
			return false
		}
	}
	return true
}

func validExperimentHeaderValue(value string) bool {
	if len(value) > 1024 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == '\t' || c >= 0x20 && c != 0x7f {
			continue
		}
		return false
	}
	return true
}

func validExperimentPath(p string) bool {
	if len(p) == 0 || len(p) > 512 || p[0] != '/' {
		return false
	}
	if strings.Contains(p, "://") || strings.ContainsAny(p, "\r\n\x00?#\\") || !utf8.ValidString(p) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

func decodeHTTPExperiment(tool string, contract HTTPExperimentContract, args map[string]json.RawMessage) (httpExperimentArgs, json.RawMessage, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return httpExperimentArgs{}, nil, err
	}
	var req httpExperimentArgs
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if len(raw) > 8192 || dec.Decode(&req) != nil {
		return req, nil, httpExperimentError("arguments")
	}
	req.Method = strings.ToUpper(strings.TrimSpace(req.Method))
	if req.Method == "" {
		req.Method = http.MethodGet
	}
	if !slices.Contains(contract.effectiveMethods(), req.Method) {
		return req, nil, httpExperimentError("method")
	}
	// Normalize natural model input: split an inline query from path when query
	// is empty, and strip a single leading "?" from query.
	if req.Query == "" {
		if idx := strings.IndexByte(req.Path, '?'); idx >= 0 {
			req.Query = req.Path[idx+1:]
			req.Path = req.Path[:idx]
		}
	}
	req.Query = strings.TrimPrefix(req.Query, "?")
	if !validExperimentPath(req.Path) {
		return req, nil, httpExperimentError("path")
	}
	if len(req.Query) > 512 || strings.ContainsAny(req.Query, "\r\n\x00#") || strings.HasPrefix(req.Query, "?") || !utf8.ValidString(req.Query) {
		return req, nil, httpExperimentError("query")
	}
	if req.Body != "" && (!experimentMethodAllowsBody(req.Method) || len(req.Body) > httpExperimentBodyLimit || !utf8.ValidString(req.Body)) {
		return req, nil, httpExperimentError("body")
	}
	if len(req.Headers) > 6 {
		return req, nil, httpExperimentError("headers")
	}
	for k, v := range req.Headers {
		if !validExperimentHeaderName(k) || !validExperimentHeaderValue(v) {
			return req, nil, httpExperimentError("headers")
		}
	}
	if tool == "authz-matrix" {
		if req.Identity != "" || len(req.Identities) < 2 || len(req.Identities) > 4 {
			return req, nil, httpExperimentError("identities")
		}
		seen := map[string]bool{}
		for _, id := range req.Identities {
			if seen[id] || !slices.Contains(contract.IdentityNames, id) {
				return req, nil, httpExperimentError("identities")
			}
			seen[id] = true
		}
	} else {
		if len(req.Identities) > 0 {
			return req, nil, httpExperimentError("identities")
		}
		if req.Identity != "" && !slices.Contains(contract.IdentityNames, req.Identity) {
			return req, nil, httpExperimentError("identity")
		}
	}
	canonical, _ := json.Marshal(req)
	return req, canonical, nil
}

func buildHTTPExperimentTarget(tool string, contract HTTPExperimentContract, req httpExperimentArgs, pool sealedIdentityPool) ([]byte, error) {
	base, hostPort, ok := normalizedOriginHostPort(contract.BaseURL)
	if !ok {
		return nil, httpExperimentError("scope")
	}
	fullURL := base.Scheme + "://" + base.Host + req.Path
	if req.Query != "" {
		fullURL += "?" + req.Query
	}
	if len(fullURL) > 1024 {
		return nil, httpExperimentError("url_bound")
	}
	parsedFull, err := url.Parse(fullURL)
	if err != nil || parsedFull.Host != base.Host || parsedFull.Scheme != base.Scheme {
		return nil, httpExperimentError("scope")
	}
	_ = hostPort
	mergeHeaders := func(idName string) (map[string]string, error) {
		merged := map[string]string{}
		if idName != "" {
			idHeaders, exists := pool.Identities[idName]
			if !exists {
				return nil, httpExperimentError("identity_missing")
			}
			for k, v := range idHeaders {
				merged[k] = v
			}
		}
		for k, v := range req.Headers {
			// Replace case-insensitively for safe model headers (e.g. X-WP-Nonce, Content-Type).
			for existing := range merged {
				if strings.EqualFold(existing, k) {
					delete(merged, existing)
				}
			}
			merged[k] = v
		}
		if len(merged) > 8 {
			return nil, httpExperimentError("headers")
		}
		return merged, nil
	}

	if tool == "authz-matrix" {
		type matrixIdentity struct {
			Name    string            `json:"name"`
			Headers map[string]string `json:"headers"`
		}
		idents := make([]matrixIdentity, 0, len(req.Identities))
		for _, idName := range req.Identities {
			h, err := mergeHeaders(idName)
			if err != nil {
				return nil, err
			}
			idents = append(idents, matrixIdentity{Name: idName, Headers: h})
		}
		payload := map[string]any{
			"url":                    fullURL,
			"method":                 req.Method,
			"timeout_ms":             contract.effectiveTimeoutMS(),
			"allow":                  contract.Allow,
			"identities":             idents,
			"response_body_contract": httpResponseBodyContract,
		}
		if req.Body != "" {
			payload["body"] = req.Body
		}
		out, err := json.Marshal(payload)
		if err != nil || len(out) > 64<<10 {
			return nil, httpExperimentError("target_bound")
		}
		return out, nil
	}

	headers, err := mergeHeaders(req.Identity)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"url":                    fullURL,
		"method":                 req.Method,
		"timeout_ms":             contract.effectiveTimeoutMS(),
		"allow":                  contract.Allow,
		"response_body_contract": httpResponseBodyContract,
	}
	if len(headers) > 0 {
		payload["headers"] = headers
	}
	if req.Body != "" {
		payload["body"] = req.Body
	}
	out, err := json.Marshal(payload)
	if err != nil || len(out) > 64<<10 {
		return nil, httpExperimentError("target_bound")
	}
	return out, nil
}

func (s *Service) admitHTTPExperiment(ctx context.Context, r *run, action Action, args map[string]json.RawMessage) error {
	toolPlan, ok := r.plan.httpExperimentTool(action.Control)
	if !ok {
		return httpExperimentError("undeclared")
	}
	contract := *toolPlan.HTTPExperiment
	req, canonical, err := decodeHTTPExperiment(toolPlan.Tool, contract, args)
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
	if current.revision != r.revision || current.state != "awaiting_model" || len(current.Invocations) == 0 || len(current.Invocations) != len(r.Invocations) {
		return platform.ErrConflict
	}
	if err = s.fenceTx(ctx, tx, current); err != nil {
		return err
	}
	turn := current.Invocations[len(current.Invocations)-1]
	conversation := turn.conversation(current.ConversationID)
	if turn.ID != action.InvocationID || turn.Snapshot != current.CurrentSnapshot {
		return platform.ErrConflict
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT m.content FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id) JOIN coreb_messages m ON (m.project_id,m.conversation_id,m.seq,m.role)=(i.project_id,i.conversation_id,i.user_seq+1,'assistant') WHERE i.project_id=$1 AND i.id=$2 AND i.conversation_id=$3 AND i.state='succeeded' AND c.actor=$4 AND c.actor_generation=$5 AND i.actor_generation=$5 AND c.state='open' AND c.revision=$6 AND c.next_seq=i.user_seq+2 AND clock_timestamp()<$7 FOR SHARE OF c,i`, current.project, turn.ID, conversation, current.actor, current.epoch, r.ConversationRevision, current.deadline).Scan(&raw)
	if err != nil {
		return err
	}
	step, err := agentruntime.ValidateResearchStepRaw(raw)
	if err != nil || step.Kind != agentruntime.StepAct || step.Action == nil || step.Action.Tool != action.Control {
		return httpExperimentError("receipt")
	}
	_, actual, err := decodeHTTPExperiment(toolPlan.Tool, contract, step.Action.Arguments)
	if err != nil || !bytes.Equal(actual, canonical) {
		return httpExperimentError("receipt")
	}
	for _, previous := range current.Actions {
		if previous.Control == action.Control && previous.HTTPExperiment != nil && bytes.Equal(previous.HTTPExperiment.Request, canonical) {
			return httpExperimentError("duplicate_request")
		}
	}
	bindings := append([]workflow.ArtifactBinding{}, action.Inputs...)
	if contract.IdentityPool != nil {
		bindings = append(bindings, *contract.IdentityPool)
	}
	if err = contextmanager.VerifyArtifactBindings(ctx, tx, current.project, bindings); err != nil {
		return err
	}
	var pool sealedIdentityPool
	var ownerMaterialID int64
	if contract.IdentityPool != nil {
		buf := httpBoundedBuffer{limit: httpExperimentPoolLimit}
		meta, err := s.Conversation.Blobs.StreamToTx(ctx, tx, current.project, contract.IdentityPool.ID, contract.IdentityPool.Version, &buf)
		if err != nil {
			return err
		}
		if meta.SHA256 != contract.IdentityPool.SHA256 || workflow.SHA256(buf.String()) != contract.IdentityPool.SHA256 {
			return httpExperimentError("identity_pool_changed")
		}
		if json.Unmarshal(buf.Bytes(), &pool) != nil || pool.Identities == nil {
			return httpExperimentError("identity_pool_invalid")
		}
		ownerMaterialID = meta.MaterialID
	} else {
		for _, in := range action.Inputs {
			if in.Role == "target" {
				if err := tx.QueryRowContext(ctx, `SELECT material_id FROM artifacts WHERE project_id=$1 AND id=$2`, current.project, in.ID).Scan(&ownerMaterialID); err != nil {
					return err
				}
				break
			}
		}
	}
	targetBytes, err := buildHTTPExperimentTarget(toolPlan.Tool, contract, req, pool)
	if err != nil {
		return err
	}
	derived, err := artifact.RecordOutputTx(ctx, tx, current.project, ownerMaterialID, "http-experiment-target", targetBytes)
	if err != nil {
		return err
	}
	if err = platform.Audit(ctx, tx, current.project, "artifact.derive_http_experiment", derived.ID); err != nil {
		return err
	}
	action.Inputs = append([]workflow.ArtifactBinding(nil), action.Inputs...)
	for i := range action.Inputs {
		if action.Inputs[i].Role == "target" {
			action.Inputs[i] = workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: derived.ID, Version: derived.Version, SHA256: derived.SHA256}
		}
	}
	action.HTTPExperiment = &HTTPExperimentProvenance{
		Contract:     HTTPExperimentContractName,
		Request:      canonical,
		TargetSHA256: derived.SHA256,
	}
	updated := *r
	updated.Actions = append(append([]Action(nil), r.Actions...), action)
	if err = s.save(ctx, tx, &updated, "pending_work", ""); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	*r = updated
	return nil
}

// prepareHTTPExperimentForSlot validates and materializes a sealed
// http-experiment@1 target artifact for an active concurrent delegation slot.
func (s *Service) prepareHTTPExperimentForSlot(ctx context.Context, r *run, slot *Delegation, turn Round, action Action, args map[string]json.RawMessage) (Action, error) {
	toolPlan, ok := r.plan.httpExperimentTool(action.Control)
	if !ok {
		return Action{}, httpExperimentError("undeclared")
	}
	contract := *toolPlan.HTTPExperiment
	req, canonical, err := decodeHTTPExperiment(toolPlan.Tool, contract, args)
	if err != nil {
		return Action{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Action{}, err
	}
	defer tx.Rollback()
	current, err := loadResearchRun(ctx, tx, r.project, r.id)
	if err != nil {
		return Action{}, err
	}
	if err = s.fenceTx(ctx, tx, current); err != nil {
		return Action{}, err
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT m.content FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id) JOIN coreb_messages m ON (m.project_id,m.conversation_id,m.seq,m.role)=(i.project_id,i.conversation_id,i.user_seq+1,'assistant') WHERE i.project_id=$1 AND i.id=$2 AND i.conversation_id=$3 AND i.state='succeeded' AND c.actor=$4 AND c.actor_generation=$5 AND i.actor_generation=$5 AND c.state='open' AND c.revision=$6 AND c.next_seq=i.user_seq+2 AND clock_timestamp()<$7 FOR SHARE OF c,i`,
		current.project, turn.ID, slot.ConversationID, current.actor, current.epoch, slot.SlotConversationRevision, current.deadline).Scan(&raw)
	if err != nil {
		return Action{}, err
	}
	step, err := agentruntime.ValidateResearchStepRaw(raw)
	if err != nil || step.Kind != agentruntime.StepAct || step.Action == nil || step.Action.Tool != action.Control {
		return Action{}, httpExperimentError("receipt")
	}
	_, actual, err := decodeHTTPExperiment(toolPlan.Tool, contract, step.Action.Arguments)
	if err != nil || !bytes.Equal(actual, canonical) {
		return Action{}, httpExperimentError("receipt")
	}
	for _, previous := range r.Actions {
		if previous.Control == action.Control && previous.HTTPExperiment != nil && bytes.Equal(previous.HTTPExperiment.Request, canonical) {
			return Action{}, httpExperimentError("duplicate_request")
		}
	}
	bindings := append([]workflow.ArtifactBinding{}, action.Inputs...)
	if contract.IdentityPool != nil {
		bindings = append(bindings, *contract.IdentityPool)
	}
	if err = contextmanager.VerifyArtifactBindings(ctx, tx, current.project, bindings); err != nil {
		return Action{}, err
	}
	var pool sealedIdentityPool
	var ownerMaterialID int64
	if contract.IdentityPool != nil {
		buf := httpBoundedBuffer{limit: httpExperimentPoolLimit}
		meta, err := s.Conversation.Blobs.StreamToTx(ctx, tx, current.project, contract.IdentityPool.ID, contract.IdentityPool.Version, &buf)
		if err != nil {
			return Action{}, err
		}
		if meta.SHA256 != contract.IdentityPool.SHA256 || workflow.SHA256(buf.String()) != contract.IdentityPool.SHA256 {
			return Action{}, httpExperimentError("identity_pool_changed")
		}
		if json.Unmarshal(buf.Bytes(), &pool) != nil || pool.Identities == nil {
			return Action{}, httpExperimentError("identity_pool_invalid")
		}
		ownerMaterialID = meta.MaterialID
	} else {
		for _, in := range action.Inputs {
			if in.Role == "target" {
				if err := tx.QueryRowContext(ctx, `SELECT material_id FROM artifacts WHERE project_id=$1 AND id=$2`, current.project, in.ID).Scan(&ownerMaterialID); err != nil {
					return Action{}, err
				}
				break
			}
		}
	}
	targetBytes, err := buildHTTPExperimentTarget(toolPlan.Tool, contract, req, pool)
	if err != nil {
		return Action{}, err
	}
	derived, err := artifact.RecordOutputTx(ctx, tx, current.project, ownerMaterialID, "http-experiment-target", targetBytes)
	if err != nil {
		return Action{}, err
	}
	if err = platform.Audit(ctx, tx, current.project, "artifact.derive_http_experiment", derived.ID); err != nil {
		return Action{}, err
	}
	if err = tx.Commit(); err != nil {
		return Action{}, err
	}
	action.Inputs = append([]workflow.ArtifactBinding(nil), action.Inputs...)
	for i := range action.Inputs {
		if action.Inputs[i].Role == "target" {
			action.Inputs[i] = workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: derived.ID, Version: derived.Version, SHA256: derived.SHA256}
		}
	}
	action.HTTPExperiment = &HTTPExperimentProvenance{
		Contract:     HTTPExperimentContractName,
		Request:      canonical,
		TargetSHA256: derived.SHA256,
	}
	return action, nil
}
