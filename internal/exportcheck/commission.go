package exportcheck

// Commission is the product-level entry into the existing research run. It
// resolves and pins what an owner already provisioned (a research-step
// manifest, the canonical source-binding definition, the registered
// material-read tool and its fixed artifacts), creates only the per-run
// records (brief material, goal node, initial snapshot) and then hands a
// complete Plan to the same Start the raw route uses. It never grants a
// capability, never widens a role and never writes a second run store.
//
// Research inputs are explicit: a commission names the material and, for every
// input, either its body or one exact artifact version. Nothing is chosen by
// comparing versions across attachments, and a material without a stated input
// is rejected instead of silently reduced to one attachment.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/catalog"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

const (
	// CommissionGoalRunes is the plan's own purpose ceiling, so a commission
	// goal is accepted exactly when it can become the run purpose unchanged.
	CommissionGoalRunes = 240
	// CommissionScopeRunes keeps the authorization scope small enough to be
	// delivered as one fixed source inside the 32 KiB excerpt bound.
	CommissionScopeRunes = 2000
	// CommissionInputLimit bounds how many research inputs one commission may
	// authorise. The reader derives one control per input, and the first turn
	// carries every control with its bindings.
	CommissionInputLimit = 32
	// CommissionMaterialPageLimit bounds one page of the material selector.
	CommissionMaterialPageLimit = 100

	commissionReaderControl = "read_corpus"
	commissionToolVersion   = "r1@1"
	commissionBriefRole     = "brief"
	commissionBriefPrefix   = "research-commission:"
	commissionGoalPrefix    = "commission-"
	commissionGoalArtifact  = "commission-goal:"
	commissionGoalFilename  = "goal.txt"

	commissionDefaultCalls      = 4
	commissionDefaultExecutions = 2
	commissionDefaultWall       = 300
)

// Blocker codes are public contract identifiers. They say what the project or
// the database is missing, never which internal object id was expected.
const (
	blockManifestMissing   = "research_manifest_missing"
	blockDefinitionMissing = "research_definition_missing"
	blockToolUnregistered  = "research_tool_not_registered"
	blockToolNotGranted    = "research_tool_not_granted"
	blockToolArtifacts     = "research_tool_artifacts_missing"
	blockModelGrant        = "model_grant_missing"
	blockCapabilityGrant   = "capability_grant_missing"
	blockDatabaseCapacity  = "database_capacity_below_source"
	blockDatabaseUnverified = "database_capacity_unverified"
)

// CommissionInput is one research input the user selected: either the stored
// body of a material or one exact artifact version.
type CommissionInput struct {
	Kind       string `json:"kind"`
	ArtifactID int64  `json:"artifact_id,omitempty"`
	Version    int64  `json:"version,omitempty"`
}

// CommissionMaterial names a material and the inputs taken from it.
type CommissionMaterial struct {
	MaterialID int64             `json:"material_id"`
	Inputs     []CommissionInput `json:"inputs"`
}

// CommissionRequest is what a user submits: a goal, the authorised scope, the
// explicitly selected inputs, an optional resource envelope, an optional
// configured cost ceiling and an optional published manifest.
type CommissionRequest struct {
	RequestKey         string               `json:"request_key"`
	Goal               string               `json:"goal"`
	AuthorizationScope string               `json:"authorization_scope"`
	Materials          []CommissionMaterial `json:"materials"`
	ManifestID         int64                `json:"manifest_id,omitempty"`
	Budget             *BudgetLimits        `json:"budget,omitempty"`
	CostBudget         string               `json:"cost_budget,omitempty"`
}

// PinRef identifies one fixed record a commission pinned.
type PinRef struct {
	ID      int64  `json:"id,string"`
	Version int64  `json:"version"`
	Key     string `json:"key,omitempty"`
	Label   string `json:"label,omitempty"`
}

// ManifestPin is a published research-step manifest a commission may use.
type ManifestPin struct {
	ID            int64  `json:"id,string"`
	Version       int64  `json:"version"`
	Profile       string `json:"profile"`
	ResultProfile string `json:"result_profile"`
	Digest        string `json:"digest"`
	Provider      string `json:"provider,omitempty"`
	Model         string `json:"model,omitempty"`
	Capability    string `json:"capability,omitempty"`
}

// ToolPin is the registered reader tool with the fixed artifacts that match
// this deployment's binary and protocol document.
type ToolPin struct {
	Tool          string                   `json:"tool"`
	Version       string                   `json:"version"`
	Deployment    string                   `json:"deployment_sha256,omitempty"`
	Protocol      string                   `json:"protocol_sha256,omitempty"`
	Granted       bool                     `json:"granted"`
	Program       workflow.ArtifactBinding `json:"program"`
	ProtocolInput workflow.ArtifactBinding `json:"protocol_input"`
}

// Ceiling compares a source constant with what the database actually enforces.
// Recognized is false when no constraint definition in the expected canonical
// form was found, which is reported as unverified rather than as a lower limit.
type Ceiling struct {
	Expected   int64 `json:"expected"`
	Actual     int64 `json:"actual"`
	Recognized bool  `json:"recognized"`
	Enforced   bool  `json:"enforced"`
}

// DatabaseCeilings are the capacity limits the run path assumes. A ceiling the
// database enforces below the source constant, or one this code cannot read
// with certainty, blocks dispatch instead of failing mid-run.
type DatabaseCeilings struct {
	MessageRunes         Ceiling `json:"message_runes"`
	InvocationSources    Ceiling `json:"invocation_sources"`
	FixedSources         Ceiling `json:"fixed_sources"`
	ProviderRequestBytes Ceiling `json:"provider_request_bytes"`
}

// CommissionPins is everything the server resolved and fixed for one run.
type CommissionPins struct {
	Manifest      ManifestPin      `json:"manifest"`
	Definition    PinRef           `json:"definition"`
	Tool          ToolPin          `json:"tool"`
	Goal          PinRef           `json:"goal"`
	BriefMaterial int64            `json:"brief_material_id,string"`
	Snapshot      int64            `json:"initial_snapshot_id,string"`
	Corpus        []CorpusEntry    `json:"corpus"`
	Budget        BudgetLimits     `json:"budget"`
	CostBudget    string           `json:"cost_budget,omitempty"`
	Ceilings      DatabaseCeilings `json:"database_ceilings"`
}

// CommissionResult is the accepted run plus the pins that produced it.
type CommissionResult struct {
	Run    View           `json:"run"`
	Pinned CommissionPins `json:"pinned"`
}

// CommissionLimits are the input bounds the entry enforces.
type CommissionLimits struct {
	GoalRunes     int `json:"goal_runes"`
	ScopeRunes    int `json:"scope_runes"`
	Inputs        int `json:"inputs"`
	MaxCalls      int `json:"max_model_calls"`
	MaxExecutions int `json:"max_executions"`
	WallSeconds   int `json:"wall_seconds"`
}

// CommissionPresets tells a client what this project can currently accept. It
// is read-only and never creates anything, so an unprovisioned project can be
// shown as unavailable instead of failing after submission.
type CommissionPresets struct {
	ContractVersion int              `json:"contract_version"`
	Ready           bool             `json:"ready"`
	Blockers        []string         `json:"blockers,omitempty"`
	Manifests       []ManifestPin    `json:"manifests"`
	Definition      *PinRef          `json:"definition,omitempty"`
	Tool            *ToolPin         `json:"tool,omitempty"`
	Ceilings        DatabaseCeilings `json:"database_ceilings"`
	Limits          CommissionLimits `json:"limits"`
}

// CommissionAttachmentVersion is one immutable version of an attachment.
type CommissionAttachmentVersion struct {
	Version    int64  `json:"version"`
	SHA256     string `json:"sha256"`
	ByteLength int64  `json:"byte_length"`
}

// CommissionAttachment is one artifact attached to a material. Versions are
// listed so a client can pin an exact one instead of relying on a server
// choice.
type CommissionAttachment struct {
	ArtifactID int64                         `json:"artifact_id,string"`
	Name       string                        `json:"name"`
	Filename   string                        `json:"filename"`
	Latest     int64                         `json:"latest_version"`
	Versions   []CommissionAttachmentVersion `json:"versions"`
}

// CommissionMaterialView is one selectable material with its body identity and
// its attachments.
type CommissionMaterialView struct {
	MaterialID  int64                  `json:"material_id,string"`
	Name        string                 `json:"name"`
	BodyBytes   int64                  `json:"body_bytes"`
	BodySHA256  string                 `json:"body_sha256"`
	Attachments []CommissionAttachment `json:"attachments"`
}

// CommissionMaterialPage is one page of the material selector.
type CommissionMaterialPage struct {
	ContractVersion int                      `json:"contract_version"`
	Items           []CommissionMaterialView `json:"items"`
	NextAfter       *int64                   `json:"next_after"`
}

func commissionLimits() CommissionLimits {
	return CommissionLimits{
		GoalRunes:     CommissionGoalRunes,
		ScopeRunes:    CommissionScopeRunes,
		Inputs:        CommissionInputLimit,
		MaxCalls:      MaxDeclarableCalls,
		MaxExecutions: MaxDeclarableExecutions,
		WallSeconds:   MaxDeclarableWall,
	}
}

var (
	notPattern = regexp.MustCompile(`(?i)\bNOT\b`)
	orPattern  = regexp.MustCompile(`(?i)\bOR\b`)
	andPattern = regexp.MustCompile(`(?i)\bAND\b`)
	// expressionPatterns finds every occurrence of one bounded expression.
	expressionPatterns = map[string]*regexp.Regexp{
		"length(content)":            regexp.MustCompile(`length\(content\)`),
		"source_count":               regexp.MustCompile(`source_count`),
		"jsonb_array_length(sources)": regexp.MustCompile(`jsonb_array_length\(sources\)`),
		"octet_length(request_body)": regexp.MustCompile(`octet_length\(request_body\)`),
	}
	// Per-expression patterns: a whole-clause comparison, a lower-bound
	// occurrence inside an OR group, an upper bound anywhere, and an occurrence
	// that would make a bound conditional or non-numeric.
	clauseBoundPatterns = map[string]*regexp.Regexp{}
	lowerBoundPatterns  = map[string]*regexp.Regexp{}
	upperBoundPatterns  = map[string]*regexp.Regexp{}
	unsafeBoundPatterns = map[string]*regexp.Regexp{}
)

func init() {
	for expression := range expressionPatterns {
		quoted := regexp.QuoteMeta(expression)
		cast := `(\s*::[a-z0-9_ ]+)?`
		clauseBoundPatterns[expression] = regexp.MustCompile(`^` + quoted + cast + `\s*(<=|>=|>)\s*(\d+)$`)
		lowerBoundPatterns[expression] = regexp.MustCompile(quoted + cast + `\s*(>=|>)\s*\d+`)
		upperBoundPatterns[expression] = regexp.MustCompile(quoted + cast + `\s*<=\s*\d+`)
		unsafeBoundPatterns[expression] = regexp.MustCompile(quoted + cast + `\s*(=|<)\s*\d+`)
	}
}

// stripOuterParens removes matching outer parentheses, one layer at a time.
func stripOuterParens(value string) string {
	value = strings.TrimSpace(value)
	for len(value) >= 2 && value[0] == '(' && value[len(value)-1] == ')' {
		depth := 0
		closedAtEnd := true
		for i := 0; i < len(value); i++ {
			switch value[i] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 && i != len(value)-1 {
					closedAtEnd = false
				}
			}
			if !closedAtEnd {
				break
			}
		}
		if !closedAtEnd || depth != 0 {
			return value
		}
		value = strings.TrimSpace(value[1 : len(value)-1])
	}
	return value
}

// splitConjunction splits a body on AND at parenthesis depth zero. It reports
// false when the parentheses are unbalanced or an OR appears at depth zero,
// because an OR at that level can make any bound conditional.
func splitConjunction(body string) ([]string, bool) {
	upper := strings.ToUpper(body)
	var clauses []string
	depth, start := 0, 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '(':
			depth++
			continue
		case ')':
			depth--
			if depth < 0 {
				return nil, false
			}
			continue
		}
		if depth != 0 {
			continue
		}
		switch {
		case strings.HasPrefix(upper[i:], " AND "):
			clauses = append(clauses, body[start:i])
			start = i + len(" AND ")
			i += len(" AND ") - 1
		case strings.HasPrefix(upper[i:], " OR "):
			return nil, false
		}
	}
	if depth != 0 {
		return nil, false
	}
	return append(clauses, body[start:]), true
}

// orGroupIsSafe accepts an OR group only when every occurrence of the bounded
// expression inside it is a lower bound. An upper bound inside an OR branch
// does not hold for every row.
func orGroupIsSafe(group, expression string) bool {
	group = strings.ReplaceAll(group, "("+expression+")", expression)
	occurrences := len(expressionPatterns[expression].FindAllString(group, -1))
	if occurrences == 0 {
		return true
	}
	if upperBoundPatterns[expression].MatchString(group) || unsafeBoundPatterns[expression].MatchString(group) {
		return false
	}
	return len(lowerBoundPatterns[expression].FindAllString(group, -1)) == occurrences
}

// collectUpperBounds walks one constraint body and collects the unconditional
// upper bounds on the expression. It returns false when the definition cannot
// be read with certainty.
func collectUpperBounds(body, expression string, uppers *[]int64) bool {
	body = stripOuterParens(body)
	if notPattern.MatchString(body) {
		return false
	}
	clauses, ok := splitConjunction(body)
	if !ok {
		return false
	}
	for _, clause := range clauses {
		clause = stripOuterParens(clause)
		if clause == "" {
			continue
		}
		if orPattern.MatchString(clause) {
			if !orGroupIsSafe(clause, expression) {
				return false
			}
			continue
		}
		if andPattern.MatchString(clause) {
			if !collectUpperBounds(clause, expression, uppers) {
				return false
			}
			continue
		}
		if !expressionPatterns[expression].MatchString(clause) {
			continue
		}
		match := clauseBoundPatterns[expression].FindStringSubmatch(strings.ReplaceAll(clause, "("+expression+")", expression))
		if match == nil {
			return false
		}
		if match[2] == "<=" {
			value, err := strconv.ParseInt(match[3], 10, 64)
			if err != nil {
				return false
			}
			*uppers = append(*uppers, value)
		}
	}
	return true
}

// effectiveCeiling reads the unconditional upper bound the constraint
// definitions place on one expression. A definition it cannot read with
// certainty — a NOT, an OR that carries an upper bound, an equality or strict
// comparison, an occurrence outside a numeric comparison — makes the whole
// reading unverified rather than guessed.
func effectiveCeiling(definitions []string, expression string) (int64, bool) {
	pattern, known := expressionPatterns[expression]
	if !known {
		return 0, false
	}
	var effective int64
	found := false
	for _, definition := range definitions {
		if !pattern.MatchString(definition) {
			continue
		}
		body := strings.TrimSpace(definition)
		if len(body) >= 5 && strings.EqualFold(body[:5], "CHECK") {
			body = strings.TrimSpace(body[5:])
		}
		var uppers []int64
		if !collectUpperBounds(body, expression, &uppers) || len(uppers) == 0 {
			return 0, false
		}
		upper := uppers[0]
		for _, value := range uppers[1:] {
			if value < upper {
				upper = value
			}
		}
		if !found || upper < effective {
			effective, found = upper, true
		}
	}
	return effective, found
}

// inputControlName names the control for one explicit input. The material and
// the artifact identity are both part of the name, so two inputs never collide
// and the name never depends on which version happens to be newest.
func inputControlName(material int64, input CommissionInput) string {
	if input.Kind == "body" {
		return fmt.Sprintf("m%d_body", material)
	}
	return fmt.Sprintf("m%d_a%d", material, input.ArtifactID)
}

// commissionBrief is the fixed text delivered as the run's only initial
// source. It carries the goal and the authorised scope as data, so the model
// reads the boundary instead of receiving it as an instruction.
func commissionBrief(goal, scope string) string {
	return "研究目标：\n" + goal + "\n\n授权范围：\n" + scope + "\n"
}

// commissionEnvelope resolves the declared resource envelope. An omitted
// envelope keeps the historic one; a declared one is used as given, because
// silently raising a small request to the historic floor would spend more than
// the user asked. These are engineering guards, not the product budget.
func commissionEnvelope(b *BudgetLimits) (calls, executions, wall int, err error) {
	calls, executions, wall = commissionDefaultCalls, commissionDefaultExecutions, commissionDefaultWall
	if b == nil {
		return calls, executions, wall, nil
	}
	if err := (Plan{Budget: b}).validateBudget(); err != nil {
		return 0, 0, 0, err
	}
	if b.MaxCalls > 0 {
		calls = b.MaxCalls
	}
	if b.MaxExecutions > 0 {
		executions = b.MaxExecutions
	}
	if b.WallSeconds > 0 {
		wall = b.WallSeconds
	}
	if calls < 1 || executions < 1 || wall < 20 {
		return 0, 0, 0, platform.ErrInvalid
	}
	return calls, executions, wall, nil
}

func validateCommissionRequest(req CommissionRequest) error {
	if !workflow.IsRequestKey(req.RequestKey) {
		return platform.ErrInvalid
	}
	goal := strings.TrimSpace(req.Goal)
	scope := strings.TrimSpace(req.AuthorizationScope)
	if goal == "" || !utf8.ValidString(goal) || utf8.RuneCountInString(goal) > CommissionGoalRunes ||
		scope == "" || !utf8.ValidString(scope) || utf8.RuneCountInString(scope) > CommissionScopeRunes ||
		strings.ContainsRune(goal, 0) || strings.ContainsRune(scope, 0) {
		return platform.ErrInvalid
	}
	if len(req.Materials) < 1 || len(req.Materials) > CommissionInputLimit {
		return platform.ErrInvalid
	}
	total, seen := 0, map[int64]bool{}
	for _, material := range req.Materials {
		if material.MaterialID <= 0 || seen[material.MaterialID] {
			return platform.ErrInvalid
		}
		seen[material.MaterialID] = true
		if len(material.Inputs) < 1 {
			return platform.Reason(platform.ErrInvalid, "material_selection_required")
		}
		total += len(material.Inputs)
		if total > CommissionInputLimit {
			return platform.ErrInvalid
		}
		inputs := map[string]bool{}
		artifacts := map[int64]bool{}
		for _, input := range material.Inputs {
			switch input.Kind {
			case "body":
				if input.ArtifactID != 0 || input.Version != 0 || inputs["body"] {
					return platform.ErrInvalid
				}
				inputs["body"] = true
			case "artifact":
				if input.ArtifactID <= 0 || input.Version <= 0 || artifacts[input.ArtifactID] {
					return platform.ErrInvalid
				}
				artifacts[input.ArtifactID] = true
			default:
				return platform.ErrInvalid
			}
		}
	}
	if req.ManifestID < 0 || !validCostBudget(req.CostBudget) {
		return platform.ErrInvalid
	}
	_, _, _, err := commissionEnvelope(req.Budget)
	return err
}

// commissionPlan assembles the run plan from already pinned records. It is
// pure so the shape can be validated without a database.
func commissionPlan(req CommissionRequest, goal PinRef, manifest ManifestPin, definition PinRef, tool ToolPin,
	snapshot int64, corpus []CorpusEntry, calls, executions, wall int) Plan {
	return Plan{
		RequestKey:        req.RequestKey,
		Purpose:           strings.TrimSpace(req.Goal),
		GoalID:            goal.ID,
		GoalVersion:       goal.Version,
		ManifestID:        manifest.ID,
		ManifestVersion:   manifest.Version,
		DefinitionID:      definition.ID,
		DefinitionVersion: definition.Version,
		InitialSnapshotID: snapshot,
		Tools: []ToolPlan{{
			Control: commissionReaderControl,
			Tool:    MaterialReadTool,
			Version: commissionToolVersion,
			Inputs:  []workflow.ArtifactBinding{tool.Program, tool.ProtocolInput},
		}},
		Corpus:           corpus,
		ResultProfile:    agentruntime.ResearchStep,
		FindingsContract: FindingAssessmentContractV2,
		Budget:           req.Budget,
		CostBudget:       req.CostBudget,
		MaxCalls:         calls,
		MaxExecutions:    executions,
		WallSeconds:      wall,
	}
}

func (c DatabaseCeilings) blockers() []string {
	var out []string
	below, unverified := false, false
	for _, ceiling := range []Ceiling{c.MessageRunes, c.InvocationSources, c.FixedSources, c.ProviderRequestBytes} {
		switch {
		case !ceiling.Recognized:
			unverified = true
		case !ceiling.Enforced:
			below = true
		}
	}
	if below {
		out = append(out, blockDatabaseCapacity)
	}
	if unverified {
		out = append(out, blockDatabaseUnverified)
	}
	return out
}

// readDatabaseCeilings reports what the connected database enforces. The table
// list is a literal, so no driver array binding is involved.
func readDatabaseCeilings(ctx context.Context, db *sql.DB) (DatabaseCeilings, error) {
	out := DatabaseCeilings{
		MessageRunes:         Ceiling{Expected: int64(coreb.MaxMessageRunes)},
		InvocationSources:    Ceiling{Expected: int64(agentruntime.MaxSourceCount)},
		FixedSources:         Ceiling{Expected: int64(agentruntime.MaxSourceCount)},
		ProviderRequestBytes: Ceiling{Expected: int64(agentruntime.MaxCloudRequestBytes)},
	}
	specs := []struct {
		table, expression string
		ceiling           *Ceiling
	}{
		{"coreb_messages", "length(content)", &out.MessageRunes},
		{"coreb_invocations", "source_count", &out.InvocationSources},
		{"fixed_context_snapshots", "jsonb_array_length(sources)", &out.FixedSources},
		{"coreb_provider_dispatches", "octet_length(request_body)", &out.ProviderRequestBytes},
	}
	rows, err := db.QueryContext(ctx, `SELECT c.relname, pg_get_constraintdef(con.oid)
		FROM pg_constraint con JOIN pg_class c ON c.oid = con.conrelid
		WHERE c.relnamespace = current_schema()::regnamespace AND con.contype = 'c' AND con.convalidated
		  AND c.relname IN ('coreb_messages','coreb_invocations','fixed_context_snapshots','coreb_provider_dispatches')`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	definitions := map[string][]string{}
	for rows.Next() {
		var table, definition string
		if err = rows.Scan(&table, &definition); err != nil {
			return out, err
		}
		definitions[table] = append(definitions[table], definition)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if err = rows.Close(); err != nil {
		return out, err
	}
	for _, spec := range specs {
		effective, recognized := effectiveCeiling(definitions[spec.table], spec.expression)
		if !recognized {
			continue
		}
		spec.ceiling.Actual = effective
		spec.ceiling.Recognized = true
		spec.ceiling.Enforced = effective >= spec.ceiling.Expected
	}
	return out, nil
}

const manifestPinColumns = `id, profile_version, profile, result_profile, digest,
	coalesce(snapshot->>'provider',''), coalesce(snapshot->>'model',''), coalesce(snapshot->>'capability','')`

func scanManifestPin(row rowScanner) (ManifestPin, error) {
	var pin ManifestPin
	err := row.Scan(&pin.ID, &pin.Version, &pin.Profile, &pin.ResultProfile, &pin.Digest, &pin.Provider, &pin.Model, &pin.Capability)
	return pin, err
}

func readManifestPins(ctx context.Context, tx *sql.Tx, project int64) ([]ManifestPin, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+manifestPinColumns+` FROM coreb_manifests
		WHERE project_id=$1 AND contract_version=2 AND result_profile=$2 ORDER BY id DESC LIMIT 50`, project, agentruntime.ResearchStep)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pins := []ManifestPin{}
	for rows.Next() {
		pin, scanErr := scanManifestPin(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		pins = append(pins, pin)
	}
	return pins, rows.Err()
}

func readManifestPin(ctx context.Context, tx *sql.Tx, project, id int64) (ManifestPin, error) {
	pin, err := scanManifestPin(tx.QueryRowContext(ctx, `SELECT `+manifestPinColumns+` FROM coreb_manifests
		WHERE project_id=$1 AND id=$2 AND contract_version=2 AND result_profile=$3`, project, id, agentruntime.ResearchStep))
	if errors.Is(err, sql.ErrNoRows) {
		return ManifestPin{}, platform.Reason(platform.ErrConflict, blockManifestMissing)
	}
	return pin, err
}

type definitionStep struct {
	Key     string            `json:"key"`
	Kind    string            `json:"kind"`
	Needs   []json.RawMessage `json:"needs"`
	Outputs []string          `json:"outputs"`
}

// readDefinitionPin selects the canonical research definition: an active
// contract-version-2 definition whose only step binds the fixed sources. A
// project with several such definitions resolves the newest one and reports it,
// instead of letting a caller guess an id.
func readDefinitionPin(ctx context.Context, tx *sql.Tx, project int64) (PinRef, error) {
	rows, err := tx.QueryContext(ctx, `SELECT d.id, d.key, v.version, v.steps
		FROM workflow_definitions d JOIN workflow_definition_versions v ON (v.project_id,v.definition_id)=(d.project_id,d.id)
		WHERE d.project_id=$1 AND d.active AND v.contract_version=2 ORDER BY d.id DESC, v.version DESC`, project)
	if err != nil {
		return PinRef{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var pin PinRef
		var raw []byte
		if err = rows.Scan(&pin.ID, &pin.Key, &pin.Version, &raw); err != nil {
			return PinRef{}, err
		}
		var steps []definitionStep
		if json.Unmarshal(raw, &steps) != nil || len(steps) != 1 {
			continue
		}
		step := steps[0]
		if step.Kind != "source.bind@2" || len(step.Needs) != 0 || len(step.Outputs) != 1 || step.Outputs[0] != "fixed_sources" {
			continue
		}
		return pin, rows.Err()
	}
	if err = rows.Err(); err != nil {
		return PinRef{}, err
	}
	return PinRef{}, platform.Reason(platform.ErrConflict, blockDefinitionMissing)
}

func findArtifactBySHA(ctx context.Context, tx *sql.Tx, project int64, sha string) (workflow.ArtifactBinding, error) {
	binding := workflow.ArtifactBinding{Kind: "artifact"}
	err := tx.QueryRowContext(ctx, `SELECT artifact_id, version, encode(sha256,'hex') FROM artifact_versions
		WHERE project_id=$1 AND sha256=decode($2,'hex') ORDER BY artifact_id, version LIMIT 1`, project, sha).
		Scan(&binding.ID, &binding.Version, &binding.SHA256)
	if errors.Is(err, sql.ErrNoRows) {
		return workflow.ArtifactBinding{}, platform.Reason(platform.ErrConflict, blockToolArtifacts)
	}
	return binding, err
}

// readToolPin resolves the registered reader tool, its grant and the two fixed
// artifacts that must match this deployment. A missing piece is reported as a
// blocker code rather than an opaque failure.
func (s *Service) readToolPin(ctx context.Context, tx *sql.Tx, project int64) (ToolPin, string, error) {
	pin := ToolPin{Tool: MaterialReadTool, Version: commissionToolVersion}
	fence, err := s.Execution.FixedResearchFence(ctx, tx, project, MaterialReadTool)
	switch {
	case errors.Is(err, execution.ErrUnavailable):
		return pin, blockToolUnregistered, nil
	case errors.Is(err, platform.ErrForbidden):
		return pin, blockToolNotGranted, nil
	case err != nil:
		return pin, "", err
	}
	pin.Deployment, pin.Granted = fence.Deployment, true
	protocolSHA, err := s.Execution.FixtureProtocolSHA256(MaterialReadTool)
	if err != nil {
		return pin, "", err
	}
	pin.Protocol = protocolSHA
	program, err := findArtifactBySHA(ctx, tx, project, fence.Deployment)
	if err != nil {
		if reason, ok := err.(interface{ SafeReason() string }); ok && reason.SafeReason() == blockToolArtifacts {
			return pin, blockToolArtifacts, nil
		}
		return pin, "", err
	}
	program.Role = "program"
	protocol, err := findArtifactBySHA(ctx, tx, project, protocolSHA)
	if err != nil {
		if reason, ok := err.(interface{ SafeReason() string }); ok && reason.SafeReason() == blockToolArtifacts {
			return pin, blockToolArtifacts, nil
		}
		return pin, "", err
	}
	protocol.Role = "protocol"
	pin.Program, pin.ProtocolInput = program, protocol
	return pin, "", nil
}

func bodyArtifactName(material int64) string    { return fmt.Sprintf("material-%d-body", material) }
func bodyArtifactFilename(material int64) string { return fmt.Sprintf("material-%d-body.txt", material) }

// CommissionMaterials lists the selectable materials of a project with their
// body identity and every attachment version. It reads Material and Artifact
// only; it creates nothing and chooses nothing.
func (s *Service) CommissionMaterials(ctx context.Context, project, after int64, limit int, query string) (CommissionMaterialPage, error) {
	out := CommissionMaterialPage{ContractVersion: 1, Items: []CommissionMaterialView{}}
	if project <= 0 || after < 0 || limit < 1 || limit > CommissionMaterialPageLimit || len(query) > 200 {
		return out, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return out, err
	}
	args := []any{project, after}
	where := "WHERE project_id=$1 AND id>$2"
	if strings.TrimSpace(query) != "" {
		args = append(args, "%"+strings.TrimSpace(query)+"%")
		where += " AND name ILIKE $" + strconv.Itoa(len(args))
	}
	args = append(args, limit+1)
	rows, err := tx.QueryContext(ctx, "SELECT id,name,body FROM materials "+where+" ORDER BY id LIMIT $"+strconv.Itoa(len(args)), args...)
	if err != nil {
		return out, err
	}
	type materialRow struct {
		id   int64
		name string
		body string
	}
	var materials []materialRow
	for rows.Next() {
		var item materialRow
		if err = rows.Scan(&item.id, &item.name, &item.body); err != nil {
			rows.Close()
			return out, err
		}
		materials = append(materials, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	if err = rows.Close(); err != nil {
		return out, err
	}
	more := false
	if len(materials) > limit {
		more, materials = true, materials[:limit]
	}
	for _, item := range materials {
		sum := sha256.Sum256([]byte(item.body))
		view := CommissionMaterialView{MaterialID: item.id, Name: item.name, BodyBytes: int64(len(item.body)),
			BodySHA256: hex.EncodeToString(sum[:]), Attachments: []CommissionAttachment{}}
		attachments, err := tx.QueryContext(ctx, `SELECT a.id, a.name, v.filename, a.latest_version, v.version,
			encode(v.sha256,'hex'), coalesce(b.byte_length, octet_length(v.content))
			FROM artifacts a JOIN artifact_versions v ON (v.project_id,v.artifact_id)=(a.project_id,a.id)
			LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)
			WHERE a.project_id=$1 AND a.material_id=$2 ORDER BY a.id, v.version`, project, item.id)
		if err != nil {
			return out, err
		}
		byID := map[int64]*CommissionAttachment{}
		order := []int64{}
		for attachments.Next() {
			var id, latest, version, byteLength int64
			var name, filename, sha string
			if err = attachments.Scan(&id, &name, &filename, &latest, &version, &sha, &byteLength); err != nil {
				attachments.Close()
				return out, err
			}
			attachment, seen := byID[id]
			if !seen {
				attachment = &CommissionAttachment{ArtifactID: id, Name: name, Filename: filename, Latest: latest, Versions: []CommissionAttachmentVersion{}}
				byID[id] = attachment
				order = append(order, id)
			}
			attachment.Versions = append(attachment.Versions, CommissionAttachmentVersion{Version: version, SHA256: sha, ByteLength: byteLength})
		}
		if err = attachments.Err(); err != nil {
			attachments.Close()
			return out, err
		}
		if err = attachments.Close(); err != nil {
			return out, err
		}
		for _, id := range order {
			view.Attachments = append(view.Attachments, *byID[id])
		}
		out.Items = append(out.Items, view)
	}
	if more && len(out.Items) > 0 {
		cursor := out.Items[len(out.Items)-1].MaterialID
		out.NextAfter = &cursor
	}
	return out, tx.Commit()
}

// resolveCommissionInputs turns the explicit selections into fixed artifact
// bindings. A body input is frozen from the stored body; an artifact input must
// name a version that belongs to the stated material. Nothing is inferred.
func (s *Service) resolveCommissionInputs(ctx context.Context, tx *sql.Tx, project int64, materials []CommissionMaterial) ([]CorpusEntry, []CommissionInput, error) {
	corpus := make([]CorpusEntry, 0, len(materials))
	frozen := make([]CommissionInput, 0, len(materials))
	for _, material := range materials {
		var name, body string
		if err := tx.QueryRowContext(ctx, `SELECT name, body FROM materials WHERE project_id=$1 AND id=$2`, project, material.MaterialID).
			Scan(&name, &body); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil, platform.Reason(platform.ErrInvalid, "material_not_found")
			}
			return nil, nil, err
		}
		for _, input := range material.Inputs {
			control := inputControlName(material.MaterialID, input)
			if input.Kind == "body" {
				if body == "" {
					return nil, nil, platform.Reason(platform.ErrInvalid, "material_body_empty")
				}
				frozen = append(frozen, input)
				continue
			}
			var owner int64
			var sha string
			err := tx.QueryRowContext(ctx, `SELECT a.material_id, encode(v.sha256,'hex')
				FROM artifacts a JOIN artifact_versions v ON (v.project_id,v.artifact_id)=(a.project_id,a.id)
				WHERE a.project_id=$1 AND a.id=$2 AND v.version=$3`, project, input.ArtifactID, input.Version).Scan(&owner, &sha)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, nil, platform.Reason(platform.ErrInvalid, "material_input_not_found")
			}
			if err != nil {
				return nil, nil, err
			}
			if owner != material.MaterialID {
				return nil, nil, platform.Reason(platform.ErrInvalid, "material_input_mismatch")
			}
			corpus = append(corpus, CorpusEntry{Name: control, Artifact: workflow.ArtifactBinding{
				Kind: "artifact", Role: "target", ID: input.ArtifactID, Version: input.Version, SHA256: sha,
			}})
		}
	}
	return corpus, frozen, nil
}

// freezeMaterialBodies gives every selected body a fixed artifact version. An
// identical body already frozen for that material is reused, so a retried
// submission does not create a second copy of the same bytes.
func (s *Service) freezeMaterialBodies(ctx context.Context, project int64, materials []CommissionMaterial, bodies map[int64]string) (map[int64]workflow.ArtifactBinding, error) {
	out := map[int64]workflow.ArtifactBinding{}
	for _, material := range materials {
		body, selected := bodies[material.MaterialID]
		if !selected {
			continue
		}
		sum := sha256.Sum256([]byte(body))
		sha := hex.EncodeToString(sum[:])
		var id, version int64
		var storedSHA string
		err := s.DB.QueryRowContext(ctx, `SELECT a.id, v.version, encode(v.sha256,'hex') FROM artifacts a
			JOIN artifact_versions v ON (v.project_id,v.artifact_id)=(a.project_id,a.id) AND v.version=a.latest_version
			WHERE a.project_id=$1 AND a.material_id=$2 AND a.name=$3`, project, material.MaterialID, bodyArtifactName(material.MaterialID)).
			Scan(&id, &version, &storedSHA)
		switch {
		case err == nil && storedSHA == sha:
		case err == nil:
			// The stored body of this material changed after an earlier freeze.
			return nil, platform.Reason(platform.ErrConflict, "material_body_changed")
		case errors.Is(err, sql.ErrNoRows):
			meta, createErr := s.Conversation.Blobs.Create(ctx, project, material.MaterialID,
				bodyArtifactName(material.MaterialID), bodyArtifactFilename(material.MaterialID), []byte(body))
			if createErr != nil {
				return nil, createErr
			}
			id, version, sha = meta.ID, meta.Version, meta.SHA256
		default:
			return nil, err
		}
		out[material.MaterialID] = workflow.ArtifactBinding{Kind: "artifact", Role: "target", ID: id, Version: version, SHA256: sha}
	}
	return out, nil
}

// ensureCommissionBrief keeps one brief material per request key, so a retried
// submission reuses the same fixed text instead of creating a second copy.
func (s *Service) ensureCommissionBrief(ctx context.Context, project int64, requestKey, body string) (int64, error) {
	name := commissionBriefPrefix + requestKey
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return 0, err
	}
	var id int64
	var stored string
	err = tx.QueryRowContext(ctx, `SELECT id, body FROM materials WHERE project_id=$1 AND name=$2 ORDER BY id LIMIT 1`, project, name).Scan(&id, &stored)
	if err == nil {
		if stored != body {
			return 0, platform.Reason(platform.ErrConflict, "commission_brief_changed")
		}
		return id, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return catalog.Store{DB: s.DB}.AddMaterial(ctx, project, name, body)
}

// ensureCommissionGoal keeps one goal node per request key. The goal statement
// is stored as a fixed artifact because a graph version requires one.
func (s *Service) ensureCommissionGoal(ctx context.Context, project int64, requestKey, label string, material int64) (PinRef, error) {
	key := commissionGoalPrefix + requestKey
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return PinRef{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return PinRef{}, err
	}
	var pin PinRef
	var stored string
	err = tx.QueryRowContext(ctx, `SELECT n.id, v.version, v.label
		FROM graph_nodes n JOIN graph_node_versions v ON (v.project_id,v.node_id)=(n.project_id,n.id)
		WHERE n.project_id=$1 AND n.graph='exploration' AND n.kind='goal' AND n.node_key=$2
		ORDER BY v.version DESC LIMIT 1`, project, key).Scan(&pin.ID, &pin.Version, &stored)
	if err == nil {
		if stored != label {
			return PinRef{}, platform.Reason(platform.ErrConflict, "commission_goal_changed")
		}
		pin.Key, pin.Label = key, label
		return pin, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return PinRef{}, err
	}
	if err = tx.Commit(); err != nil {
		return PinRef{}, err
	}
	meta, err := s.Conversation.Blobs.Create(ctx, project, material, commissionGoalArtifact+requestKey, commissionGoalFilename, []byte(label))
	if err != nil {
		return PinRef{}, err
	}
	tx, err = s.DB.BeginTx(ctx, nil)
	if err != nil {
		return PinRef{}, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return PinRef{}, err
	}
	if err = tx.QueryRowContext(ctx, `INSERT INTO graph_nodes(project_id,graph,kind,node_key) VALUES($1,'exploration','goal',$2) RETURNING id`,
		project, key).Scan(&pin.ID); err != nil {
		return PinRef{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version)
		VALUES($1,$2,1,'exploration',$3,$4,$5)`, project, pin.ID, label, meta.ID, meta.Version); err != nil {
		return PinRef{}, err
	}
	if err = platform.Audit(ctx, tx, project, "graph.node.create", pin.ID); err != nil {
		return PinRef{}, err
	}
	pin.Version, pin.Key, pin.Label = 1, key, label
	return pin, tx.Commit()
}

// freezeCommissionBrief pins the brief as the run's single initial source. The
// initial snapshot admits only explicit material excerpts, so the goal and the
// authorised scope arrive as data with a citation index.
func (s *Service) freezeCommissionBrief(ctx context.Context, project, material int64, body string) (int64, error) {
	sum := sha256.Sum256([]byte(body))
	digest := hex.EncodeToString(sum[:])
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	snapshot, err := contextmanager.FreezeV2(ctx, tx, project, contextmanager.PinRequestV2{
		ContractVersion: 2,
		Sources: []contextmanager.FixedSourceV2{{
			Kind: "material", ID: material, Version: 1, Origin: "explicit", Role: commissionBriefRole,
			Representation: "original_excerpt", OriginalSHA256: digest, ExcerptSHA256: digest,
			Range: &contextmanager.ByteRange{Start: 0, End: int64(len(body))},
		}},
	}, s.Conversation.Blobs)
	if err != nil {
		return 0, err
	}
	return snapshot.ID, tx.Commit()
}

func blockerError(code string) error { return platform.Reason(platform.ErrConflict, code) }

// CommissionPresets reports what this project can accept right now. It reads
// only, and it authorises before touching the database state it reports, so an
// unauthorised caller is refused instead of learning anything about it.
func (s *Service) CommissionPresets(ctx context.Context, project int64) (CommissionPresets, error) {
	out := CommissionPresets{ContractVersion: 1, Manifests: []ManifestPin{}, Limits: commissionLimits()}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return out, err
	}
	ceilings, err := readDatabaseCeilings(ctx, s.DB)
	if err != nil {
		return out, err
	}
	out.Ceilings = ceilings
	out.Blockers = append(out.Blockers, ceilings.blockers()...)
	manifests, err := readManifestPins(ctx, tx, project)
	if err != nil {
		return out, err
	}
	out.Manifests = manifests
	if len(manifests) == 0 {
		out.Blockers = append(out.Blockers, blockManifestMissing)
	}
	if definition, defErr := readDefinitionPin(ctx, tx, project); defErr == nil {
		out.Definition = &definition
	} else if reason, ok := defErr.(interface{ SafeReason() string }); ok && reason.SafeReason() == blockDefinitionMissing {
		out.Blockers = append(out.Blockers, blockDefinitionMissing)
	} else {
		return out, defErr
	}
	tool, blocker, err := s.readToolPin(ctx, tx, project)
	if err != nil {
		return out, err
	}
	out.Tool = &tool
	if blocker != "" {
		out.Blockers = append(out.Blockers, blocker)
	}
	if _, err = agentcap.GrantEpoch(ctx, tx, project, agentcap.ModelInvokeKey); err != nil {
		if errors.Is(err, platform.ErrForbidden) {
			out.Blockers = append(out.Blockers, blockModelGrant)
		} else {
			return out, err
		}
	}
	if len(manifests) > 0 && manifests[0].Capability != "" {
		if _, err = agentcap.GrantEpoch(ctx, tx, project, manifests[0].Capability); err != nil {
			if errors.Is(err, platform.ErrForbidden) {
				out.Blockers = append(out.Blockers, blockCapabilityGrant)
			} else {
				return out, err
			}
		}
	}
	out.Ready = len(out.Blockers) == 0
	return out, tx.Commit()
}

// StartCommission resolves, pins and starts one research run. Every failure
// before Start is a classified rejection that names what is missing; nothing is
// written to the run store until the same Start the raw route uses accepts it.
func (s *Service) StartCommission(ctx context.Context, project int64, req CommissionRequest) (CommissionResult, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return CommissionResult{}, err
	}
	// Authorisation precedes every other decision, so an unauthorised caller is
	// refused without learning whether the request body or the project state
	// would have been acceptable.
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		tx.Rollback()
		return CommissionResult{}, err
	}
	if err = validateCommissionRequest(req); err != nil {
		tx.Rollback()
		return CommissionResult{}, err
	}
	calls, executions, wall, err := commissionEnvelope(req.Budget)
	if err != nil {
		tx.Rollback()
		return CommissionResult{}, err
	}
	goal := strings.TrimSpace(req.Goal)
	scope := strings.TrimSpace(req.AuthorizationScope)
	ceilings, err := readDatabaseCeilings(ctx, s.DB)
	if err != nil {
		tx.Rollback()
		return CommissionResult{}, err
	}
	if blockers := ceilings.blockers(); len(blockers) > 0 {
		tx.Rollback()
		return CommissionResult{}, blockerError(blockers[0])
	}
	var manifest ManifestPin
	if req.ManifestID > 0 {
		manifest, err = readManifestPin(ctx, tx, project, req.ManifestID)
	} else {
		var pins []ManifestPin
		pins, err = readManifestPins(ctx, tx, project)
		if err == nil && len(pins) == 0 {
			err = blockerError(blockManifestMissing)
		}
		if err == nil {
			manifest = pins[0]
		}
	}
	if err != nil {
		tx.Rollback()
		return CommissionResult{}, err
	}
	definition, err := readDefinitionPin(ctx, tx, project)
	if err != nil {
		tx.Rollback()
		return CommissionResult{}, err
	}
	tool, blocker, err := s.readToolPin(ctx, tx, project)
	if err != nil {
		tx.Rollback()
		return CommissionResult{}, err
	}
	if blocker != "" {
		tx.Rollback()
		return CommissionResult{}, blockerError(blocker)
	}
	if _, err = agentcap.GrantEpoch(ctx, tx, project, agentcap.ModelInvokeKey); err != nil {
		tx.Rollback()
		if errors.Is(err, platform.ErrForbidden) {
			return CommissionResult{}, blockerError(blockModelGrant)
		}
		return CommissionResult{}, err
	}
	if manifest.Capability != "" {
		if _, err = agentcap.GrantEpoch(ctx, tx, project, manifest.Capability); err != nil {
			tx.Rollback()
			if errors.Is(err, platform.ErrForbidden) {
				return CommissionResult{}, blockerError(blockCapabilityGrant)
			}
			return CommissionResult{}, err
		}
	}
	corpus, frozen, err := s.resolveCommissionInputs(ctx, tx, project, req.Materials)
	if err != nil {
		tx.Rollback()
		return CommissionResult{}, err
	}
	bodies := map[int64]string{}
	if len(frozen) > 0 {
		for _, material := range req.Materials {
			for _, input := range material.Inputs {
				if input.Kind != "body" {
					continue
				}
				var body string
				if err = tx.QueryRowContext(ctx, `SELECT body FROM materials WHERE project_id=$1 AND id=$2`, project, material.MaterialID).Scan(&body); err != nil {
					tx.Rollback()
					return CommissionResult{}, err
				}
				bodies[material.MaterialID] = body
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return CommissionResult{}, err
	}
	bodyBindings, err := s.freezeMaterialBodies(ctx, project, req.Materials, bodies)
	if err != nil {
		return CommissionResult{}, err
	}
	for _, material := range req.Materials {
		binding, ok := bodyBindings[material.MaterialID]
		if !ok {
			continue
		}
		corpus = append(corpus, CorpusEntry{Name: inputControlName(material.MaterialID, CommissionInput{Kind: "body"}), Artifact: binding})
	}
	body := commissionBrief(goal, scope)
	brief, err := s.ensureCommissionBrief(ctx, project, req.RequestKey, body)
	if err != nil {
		return CommissionResult{}, err
	}
	goalPin, err := s.ensureCommissionGoal(ctx, project, req.RequestKey, goal, brief)
	if err != nil {
		return CommissionResult{}, err
	}
	snapshot, err := s.freezeCommissionBrief(ctx, project, brief, body)
	if err != nil {
		return CommissionResult{}, err
	}
	plan := commissionPlan(req, goalPin, manifest, definition, tool, snapshot, corpus, calls, executions, wall)
	if err = validatePlan(plan); err != nil {
		return CommissionResult{}, err
	}
	view, err := s.Start(ctx, project, plan)
	if err != nil {
		return CommissionResult{}, err
	}
	return CommissionResult{Run: view, Pinned: CommissionPins{
		Manifest: manifest, Definition: definition, Tool: tool, Goal: goalPin,
		BriefMaterial: brief, Snapshot: snapshot, Corpus: corpus,
		Budget:     BudgetLimits{MaxCalls: calls, MaxExecutions: executions, WallSeconds: wall},
		CostBudget: req.CostBudget,
		Ceilings:   ceilings,
	}}, nil
}
