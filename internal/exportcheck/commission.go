package exportcheck

// Commission is the product-level entry into the existing research run. It
// resolves and pins what an owner already provisioned (a research-step
// manifest, the canonical source-binding definition, the registered
// material-read tool and its fixed artifacts), creates only the per-run
// records (brief material, goal node, initial snapshot) and then hands a
// complete Plan to the same admission transaction the raw route uses. It never grants a
// capability, never widens a role and never writes a second run store.
//
// Research inputs are explicit: a commission names the material and, for every
// input, either its body or one exact artifact version. Nothing is chosen by
// comparing versions across attachments, and a material without a stated input
// is rejected instead of silently reduced to one attachment.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/catalog"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
	"github.com/lib/pq"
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
	blockManifestMissing    = "research_manifest_missing"
	blockDefinitionMissing  = "research_definition_missing"
	blockToolUnregistered   = "research_tool_not_registered"
	blockToolNotGranted     = "research_tool_not_granted"
	blockToolArtifacts      = "research_tool_artifacts_missing"
	blockModelGrant         = "model_grant_missing"
	blockCapabilityGrant    = "capability_grant_missing"
	blockCloudDeployment    = "commission_cloud_unavailable"
	blockDatabaseCapacity   = "database_capacity_below_source"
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
	RequestKey           string                   `json:"request_key"`
	Goal                 string                   `json:"goal"`
	AuthorizationScope   string                   `json:"authorization_scope"`
	Materials            []CommissionMaterial     `json:"materials"`
	SourceArchive        *CommissionSourceArchive `json:"source_archive,omitempty"`
	SpecialistManifestID int64                    `json:"specialist_manifest_id,omitempty"`
	TeamMode             bool                     `json:"team_mode,omitempty"`
	ParallelMode         bool                     `json:"parallel_mode,omitempty"`
	MaxConcurrent        int                      `json:"max_concurrent,omitempty"`
	Mission              *MissionProfile          `json:"mission,omitempty"`
	ProbeURL             string                   `json:"probe_url,omitempty"`
	TeamWorkers          *CommissionTeamWorkers   `json:"team_workers,omitempty"`
	IncludeOriginals     bool                     `json:"include_originals,omitempty"`
	LocalCheckRef        string                   `json:"local_check_ref,omitempty"`
	ManifestID           int64                    `json:"manifest_id,omitempty"`
	Budget               *BudgetLimits            `json:"budget,omitempty"`
	CostBudget           string                   `json:"cost_budget,omitempty"`
}

// CommissionTeamWorkers optionally assigns a separate research-step manifest
// to each team role. A zero field uses SpecialistManifestID as its fallback.
type CommissionTeamWorkers struct {
	DocsLogic    int64 `json:"docs_logic,omitempty"`
	SourceStatic int64 `json:"source_static,omitempty"`
	DynamicHTTP  int64 `json:"dynamic_http,omitempty"`
	Verifier     int64 `json:"verifier,omitempty"`
	StaticMicro  int64 `json:"static_micro,omitempty"`
	DynamicMicro int64 `json:"dynamic_micro,omitempty"`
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
	Provider             string `json:"provider,omitempty"`
	Model                string `json:"model,omitempty"`
	Capability           string `json:"capability,omitempty"`
	PromptProfileVersion int    `json:"prompt_profile_version,omitempty"`
	// Present only when we can verify this manifest against its deployment.
	ReasoningMode   string `json:"reasoning_mode,omitempty"`
	capacitySHA     string
	configReasoning string
	// Only the advisory presets view carries this caller-specific result.
	// Submission resolves the selected pin and checks its grant again.
	Blocker string `json:"blocker,omitempty"`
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
	Manifest      ManifestPin       `json:"manifest"`
	Definition    PinRef            `json:"definition"`
	Tool          ToolPin           `json:"tool"`
	LocalCheck    *LocalCheckOption `json:"local_check,omitempty"`
	Goal          PinRef            `json:"goal"`
	BriefMaterial int64             `json:"brief_material_id,string"`
	Snapshot      int64             `json:"initial_snapshot_id,string"`
	Corpus        []CorpusEntry     `json:"corpus"`
	Budget        BudgetLimits      `json:"budget"`
	CostBudget    string            `json:"cost_budget,omitempty"`
	Ceilings      DatabaseCeilings  `json:"database_ceilings"`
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
	InputBytes    int `json:"input_bytes"`
	MaxCalls      int `json:"max_model_calls"`
	MaxExecutions int `json:"max_executions"`
	WallSeconds   int `json:"wall_seconds"`
}

// CommissionPresets tells a client what this project can currently accept. It
// is read-only and never creates anything, so an unprovisioned project can be
// shown as unavailable instead of failing after submission.
type CommissionPresets struct {
	ContractVersion     int               `json:"contract_version"`
	CanIncludeOriginals bool              `json:"can_include_originals"`
	Ready               bool              `json:"ready"`
	Blockers            []string          `json:"blockers,omitempty"`
	Manifests           []ManifestPin     `json:"manifests"`
	Definition          *PinRef           `json:"definition,omitempty"`
	Tool                *ToolPin          `json:"tool,omitempty"`
	LocalCheck          *LocalCheckOption `json:"local_check,omitempty"`
	Ceilings            DatabaseCeilings  `json:"database_ceilings"`
	Limits              CommissionLimits  `json:"limits"`
}

// CommissionAttachmentVersion is one immutable version of an attachment.
type CommissionAttachmentVersion struct {
	Version    int64  `json:"version"`
	Filename   string `json:"filename,omitempty"`
	SHA256     string `json:"sha256"`
	ByteLength int64  `json:"byte_length"`
}

// CommissionAttachment is one artifact attached to a material. Versions are
// listed so a client can pin an exact one instead of relying on a server
// choice.
type CommissionAttachment struct {
	// Only a single-version attachment identical to the current body can be
	// represented by its body selector. All attachment records remain visible.
	SameAsBody bool                          `json:"same_as_body,omitempty"`
	ArtifactID int64                         `json:"artifact_id,string"`
	Name       string                        `json:"name"`
	Filename   string                        `json:"filename"`
	Latest     int64                         `json:"latest_version"`
	Versions   []CommissionAttachmentVersion `json:"versions"`
}

// CommissionMaterialView is one selectable material with its body identity and
// its attachments.
type CommissionMaterialView struct {
	// A goal linked to this material matches the stored commissioning brief.
	// This is a display hint only. It does not confer any authority.
	ContainsCommissionBrief bool                   `json:"contains_commission_brief,omitempty"`
	MaterialID              int64                  `json:"material_id,string"`
	Name                    string                 `json:"name"`
	BodyBytes               int64                  `json:"body_bytes"`
	BodySHA256              string                 `json:"body_sha256"`
	Attachments             []CommissionAttachment `json:"attachments"`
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
		InputBytes:    contextmanager.MaxItemBytes,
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
		"length(content)":             regexp.MustCompile(`length\(content\)`),
		"source_count":                regexp.MustCompile(`source_count`),
		"jsonb_array_length(sources)": regexp.MustCompile(`jsonb_array_length\(sources\)`),
		"octet_length(request_body)":  regexp.MustCompile(`octet_length\(request_body\)`),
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

// commissionBrief is the first fixed source of a commission. It carries
// the goal and the authorised scope as data, so the model
// reads the boundary instead of receiving it as an instruction.
func commissionBrief(goal, scope string) string {
	return commissionHeading(goal) + scope + "\n"
}

func commissionHeading(goal string) string {
	return "研究目标：\n" + goal + "\n\n授权范围：\n"
}

func scopeFromBrief(body, goal string) string {
	scope, ok := strings.CutPrefix(body, commissionHeading(goal))
	scope = strings.TrimSpace(scope)
	if !ok || scope == "" || body != commissionBrief(goal, scope) {
		return ""
	}
	return scope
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
	if req.TeamMode && req.SourceArchive == nil {
		return platform.Reason(platform.ErrInvalid, "source_team_requires_source_archive")
	}
	if !req.TeamMode && req.ProbeURL != "" {
		return platform.Reason(platform.ErrInvalid, "source_team_probe_url_invalid")
	}
	if !req.TeamMode && req.TeamWorkers != nil {
		return platform.Reason(platform.ErrInvalid, "source_team_workers_invalid")
	}
	if req.TeamWorkers != nil &&
		(req.TeamWorkers.DocsLogic < 0 || req.TeamWorkers.SourceStatic < 0 || req.TeamWorkers.DynamicHTTP < 0) {
		return platform.Reason(platform.ErrInvalid, "source_team_workers_invalid")
	}
	if req.SourceArchive != nil {
		if len(req.Materials) != 0 {
			return platform.Reason(platform.ErrInvalid, "source_archive_mixed_inputs")
		}
		if req.SourceArchive.MaterialID <= 0 || req.SourceArchive.ArtifactID <= 0 || req.SourceArchive.Version <= 0 {
			return platform.ErrInvalid
		}
		if req.SpecialistManifestID <= 0 {
			return platform.Reason(platform.ErrInvalid, "source_worker_manifest_required")
		}
		if req.IncludeOriginals || req.LocalCheckRef != "" {
			return platform.Reason(platform.ErrInvalid, "source_archive_options_invalid")
		}
		if req.TeamMode {
			if _, err := sourceTeamProbeTargetBytes(req.ProbeURL); err != nil {
				return err
			}
		}
	} else {
		if req.SpecialistManifestID != 0 {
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
		IncludeOriginals: req.IncludeOriginals,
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
func readDatabaseCeilings(ctx context.Context, tx *sql.Tx) (DatabaseCeilings, error) {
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
	rows, err := tx.QueryContext(ctx, `SELECT c.relname, pg_get_constraintdef(con.oid)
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
	coalesce(snapshot->>'provider',''), coalesce(snapshot->>'model',''), coalesce(snapshot->>'capability',''),
	coalesce(capacity_sha256,''), coalesce((contracts->'profile_ref'->>'version')::int, 0),
	coalesce(snapshot->'config'->>'reasoning_effort','')`

func scanManifestPin(row rowScanner) (ManifestPin, error) {
	var pin ManifestPin
	err := row.Scan(&pin.ID, &pin.Version, &pin.Profile, &pin.ResultProfile, &pin.Digest, &pin.Provider, &pin.Model, &pin.Capability, &pin.capacitySHA, &pin.PromptProfileVersion, &pin.configReasoning)
	return pin, err
}

// A model alias alone cannot distinguish deployments. Never project today's
// settings onto an old manifest. Runtime admission still owns dispatch.
func (s *Service) commissionCloudMode(pin ManifestPin) (mode, blocker string) {
	if !agentruntime.IsCloudProvider(pin.Provider) {
		return "", ""
	}
	provider := s.Conversation.Providers[pin.Provider]
	deployment, ok := agentruntime.CloudInfo(provider)
	if !ok || !agentruntime.CloudReady(provider) {
		return "", blockCloudDeployment
	}
	if deployment.Provider != pin.Provider || deployment.Model != pin.Model || deployment.Digest() != pin.capacitySHA {
		return "", "deployment_changed"
	}
	effective, ok := deployment.WithReasoningEffort(pin.configReasoning)
	if !ok {
		return "", "deployment_changed"
	}
	return effective.ReasoningMode(), ""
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

// readToolPin resolves a server-selected tool, its grant and the two fixed
// artifacts that must match this deployment. A missing piece is reported as a
// blocker code rather than an opaque failure.
func (s *Service) readToolPin(ctx context.Context, tx *sql.Tx, project int64, tool string) (ToolPin, execution.FixtureFence, string, error) {
	pin := ToolPin{Tool: tool, Version: commissionToolVersion}
	fence, err := s.Execution.FixedResearchFence(ctx, tx, project, tool)
	switch {
	case errors.Is(err, execution.ErrUnavailable):
		return pin, fence, blockToolUnregistered, nil
	case errors.Is(err, platform.ErrForbidden):
		return pin, fence, blockToolNotGranted, nil
	case err != nil:
		return pin, fence, "", err
	}
	pin.Deployment, pin.Granted = fence.Deployment, true
	protocolSHA, err := s.Execution.FixtureProtocolSHA256(tool)
	if err != nil {
		return pin, fence, "", err
	}
	pin.Protocol = protocolSHA
	program, err := findArtifactBySHA(ctx, tx, project, fence.Deployment)
	if err != nil {
		if reason, ok := err.(interface{ SafeReason() string }); ok && reason.SafeReason() == blockToolArtifacts {
			return pin, fence, blockToolArtifacts, nil
		}
		return pin, fence, "", err
	}
	program.Role = "program"
	protocol, err := findArtifactBySHA(ctx, tx, project, protocolSHA)
	if err != nil {
		if reason, ok := err.(interface{ SafeReason() string }); ok && reason.SafeReason() == blockToolArtifacts {
			return pin, fence, blockToolArtifacts, nil
		}
		return pin, fence, "", err
	}
	protocol.Role = "protocol"
	pin.Program, pin.ProtocolInput = program, protocol
	return pin, fence, "", nil
}

func sameFrozenBody(m CommissionMaterialView, a CommissionAttachment) bool {
	if m.BodyBytes <= 0 || m.BodySHA256 == "" || a.Name != bodyArtifactName(m.MaterialID) ||
		a.Filename != bodyArtifactFilename(m.MaterialID) || len(a.Versions) != 1 {
		return false
	}
	v := a.Versions[0]
	return v.Version == a.Latest && v.SHA256 == m.BodySHA256 && v.ByteLength == m.BodyBytes
}

func bodyArtifactName(material int64) string { return fmt.Sprintf("material-%d-body", material) }
func bodyArtifactFilename(material int64) string {
	return fmt.Sprintf("material-%d-body.txt", material)
}

// CommissionMaterials lists selectable project materials and their versions.
// Search matches names, including old filenames, without reading attachment
// bytes or changing which edition the commissioner selected.
func (s *Service) CommissionMaterials(ctx context.Context, project, after int64, limit int, query string) (CommissionMaterialPage, error) {
	out := CommissionMaterialPage{ContractVersion: 1, Items: []CommissionMaterialView{}}
	if project <= 0 || after < 0 || limit < 1 || limit > CommissionMaterialPageLimit || len(query) > 200 {
		return out, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "viewer"); err != nil {
		return out, err
	}
	args := []any{project, after}
	where := "WHERE m.project_id=$1 AND m.id>$2"
	if term := strings.TrimSpace(query); term != "" {
		// Match literal text (not LIKE patterns) before applying the material
		// cursor. Multiple matching versions must never multiply a page row.
		args = append(args, term)
		where += ` AND (strpos(lower(m.name),lower($3))>0 OR EXISTS (
			SELECT 1 FROM artifacts a JOIN artifact_versions v
				ON (v.project_id,v.artifact_id)=(a.project_id,a.id)
			WHERE (a.project_id,a.material_id)=(m.project_id,m.id)
				AND (strpos(lower(a.name),lower($3))>0 OR strpos(lower(v.filename),lower($3))>0)
		))`
	}
	args = append(args, limit+1)
	rows, err := tx.QueryContext(ctx, "SELECT m.id,m.name,m.body FROM materials m "+where+" ORDER BY m.id LIMIT $"+strconv.Itoa(len(args)), args...)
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
	if len(materials) == 0 {
		return out, tx.Commit()
	}
	ids := make([]int64, len(materials))
	index := make(map[int64]int, len(materials))
	for i, item := range materials {
		ids[i], index[item.id] = item.id, i
		out.Items = append(out.Items, CommissionMaterialView{
			MaterialID: item.id, Name: item.name, BodyBytes: int64(len(item.body)),
			BodySHA256: workflow.SHA256(item.body), Attachments: []CommissionAttachment{},
		})
	}
	// Fetch one page of versions in the same snapshot as its materials. The
	// graph joins are unique for a node key and version. No private run or
	// conversation data is consulted when a viewer browses project materials.
	attachments, err := tx.QueryContext(ctx, `SELECT a.material_id, a.id, a.name, v.filename,
		a.latest_version, v.version, encode(v.sha256,'hex'),
		coalesce(b.byte_length, octet_length(v.content)), coalesce(g.label,'')
		FROM artifacts a JOIN artifact_versions v ON (v.project_id,v.artifact_id)=(a.project_id,a.id)
		LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)
		LEFT JOIN graph_nodes n ON n.project_id=a.project_id AND n.graph='exploration' AND n.kind='goal'
			AND starts_with(a.name, $3) AND n.node_key=$4 || substr(a.name, char_length($3)+1)
		LEFT JOIN graph_node_versions g ON (g.project_id,g.node_id,g.version)=(n.project_id,n.id,1)
			AND (g.artifact_id,g.artifact_version)=(a.id,v.version)
		WHERE a.project_id=$1 AND a.material_id=ANY($2) ORDER BY a.material_id, a.id, v.version`,
		project, pq.Array(ids), commissionGoalArtifact, commissionGoalPrefix)
	if err != nil {
		return out, err
	}
	defer attachments.Close()
	for attachments.Next() {
		var material, id, latest int64
		var name, goal string
		var v CommissionAttachmentVersion
		if err = attachments.Scan(&material, &id, &name, &v.Filename, &latest, &v.Version, &v.SHA256, &v.ByteLength, &goal); err != nil {
			return out, err
		}
		i := index[material]
		view := &out.Items[i]
		if linkedCommissionBrief(view.Name, materials[i].body, name, v, goal) {
			view.ContainsCommissionBrief = true
		}
		last := len(view.Attachments) - 1
		if last < 0 || view.Attachments[last].ArtifactID != id {
			view.Attachments = append(view.Attachments, CommissionAttachment{ArtifactID: id, Name: name, Latest: latest})
			last++
		}
		attachment := &view.Attachments[last]
		if v.Version == latest {
			attachment.Filename = v.Filename
		}
		attachment.Versions = append(attachment.Versions, v)
	}
	if err = attachments.Err(); err != nil {
		return out, err
	}
	for i := range out.Items {
		view := &out.Items[i]
		for j := range view.Attachments {
			a := &view.Attachments[j]
			a.SameAsBody = sameFrozenBody(*view, *a)
		}
	}
	if more {
		out.NextAfter = &ids[len(ids)-1]
	}
	return out, tx.Commit()
}

// A name alone is not evidence of origin. Keep the selection available
// even if this goal and its exact linked version were reused later.
func linkedCommissionBrief(name, body, artifact string, v CommissionAttachmentVersion, linkedGoal string) bool {
	key, ok := strings.CutPrefix(artifact, commissionGoalArtifact)
	return ok && key != "" && linkedGoal != "" && name == commissionBriefPrefix+key &&
		v.Version == 1 && v.Filename == commissionGoalFilename && v.SHA256 == workflow.SHA256(linkedGoal) &&
		scopeFromBrief(body, linkedGoal) != ""
}

// Keep the established plan ordering (attachments, then bodies). Titles are
// captured with the selected data, never read back from the current catalogue.
type commissionSelection struct {
	samples map[string]bool
	corpus  []CorpusEntry
	bodies  map[int64]string
	titles  map[string]string
	sizes   map[string]int64
	archive *workflow.ArtifactBinding
}

// This reader pins each selected text as one complete source. Check its
// actual constraint before spending a model turn, never truncate a document.
func commissionTextIssue(text string) string {
	switch {
	case len(text) == 0:
		return "commission_input_empty"
	case len(text) > contextmanager.MaxItemBytes:
		return "commission_input_too_large"
	case !utf8.ValidString(text) || strings.ContainsRune(text, 0):
		return "commission_input_not_text"
	}
	return ""
}

// Check just the version the user selected. Listing a page must not load the
// contents of all attachments. Submission verifies the same bytes again.
type CommissionAttachmentCheck struct {
	CommissionAttachmentVersion
	MaterialID int64  `json:"material_id,string"`
	ArtifactID int64  `json:"artifact_id,string"`
	Issue      string `json:"issue"`
	name       string
	sample     bool
}

func (s *Service) CheckCommissionAttachment(ctx context.Context, project, material, id, version int64) (CommissionAttachmentCheck, error) {
	var out CommissionAttachmentCheck
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return out, err
	}
	if material <= 0 || id <= 0 || version <= 0 {
		return out, platform.ErrInvalid
	}
	out, err = s.checkCommissionAttachment(ctx, tx, project, material, id, version, false)
	if err != nil {
		return CommissionAttachmentCheck{}, err
	}
	return out, tx.Commit()
}

func (s *Service) checkCommissionAttachment(ctx context.Context, tx *sql.Tx, project, material, id, version int64, classifySample bool) (CommissionAttachmentCheck, error) {
	var item CommissionAttachmentCheck
	err := tx.QueryRowContext(ctx, `SELECT a.material_id, a.id, v.version, encode(v.sha256,'hex'), a.name,
		v.filename, coalesce(b.byte_length,octet_length(v.content))
		FROM artifacts a JOIN artifact_versions v ON (v.project_id,v.artifact_id)=(a.project_id,a.id)
		LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)
		WHERE a.project_id=$1 AND a.id=$2 AND v.version=$3`, project, id, version).
		Scan(&item.MaterialID, &item.ArtifactID, &item.Version, &item.SHA256, &item.name, &item.Filename, &item.ByteLength)
	if errors.Is(err, sql.ErrNoRows) {
		return item, platform.Reason(platform.ErrInvalid, "material_input_not_found")
	}
	if err != nil {
		return item, err
	}
	if item.MaterialID != material {
		return item, platform.Reason(platform.ErrInvalid, "material_input_mismatch")
	}
	if item.ByteLength > contextmanager.MaxItemBytes {
		item.Issue = "commission_input_too_large"
		return item, nil
	}
	var text strings.Builder
	meta, err := s.Conversation.Blobs.StreamToTx(ctx, tx, project, id, version, &text)
	if err != nil {
		return item, err
	}
	if meta.SHA256 != item.SHA256 || int64(text.Len()) != item.ByteLength {
		return item, platform.ErrConflict
	}
	item.Issue = commissionTextIssue(text.String())
	item.sample = commissionCounterFixture && classifySample && item.Issue == "" && counterSample(text.String())
	return item, nil
}

func (s *Service) resolveCommissionInputs(ctx context.Context, tx *sql.Tx, project int64, req CommissionRequest) (commissionSelection, error) {
	selected := commissionSelection{bodies: map[int64]string{}, titles: map[string]string{}, sizes: map[string]int64{}}
	if commissionCounterFixture && req.LocalCheckRef != "" {
		selected.samples = make(map[string]bool)
	}
	var issue string
	materials := req.Materials
	if req.SourceArchive != nil {
		archive, archiveErr := s.loadCommissionSourceArchive(ctx, tx, project, *req.SourceArchive)
		if archiveErr != nil {
			return commissionSelection{}, archiveErr
		}
		selected.archive = &archive
		materials = nil
	}
	for _, material := range materials {
		var name, body string
		if err := tx.QueryRowContext(ctx, `SELECT name, body FROM materials WHERE project_id=$1 AND id=$2`, project, material.MaterialID).
			Scan(&name, &body); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return commissionSelection{}, platform.Reason(platform.ErrInvalid, "material_not_found")
			}
			return commissionSelection{}, err
		}
		for _, input := range material.Inputs {
			control := inputControlName(material.MaterialID, input)
			if input.Kind == "body" {
				if body == "" {
					return commissionSelection{}, platform.Reason(platform.ErrInvalid, "material_body_empty")
				}
				if issue == "" {
					issue = commissionTextIssue(body)
				}
				selected.bodies[material.MaterialID] = body
				selected.sizes[control] = int64(len(body))
				selected.titles[control] = name + " · 正文"
				if commissionCounterFixture && selected.samples != nil && counterSample(body) {
					selected.samples[control] = true
				}
				continue
			}
			item, err := s.checkCommissionAttachment(ctx, tx, project, material.MaterialID, input.ArtifactID, input.Version, selected.samples != nil)
			if err != nil {
				return commissionSelection{}, err
			}
			if issue == "" {
				issue = item.Issue
			}
			attachment := item.name
			if item.Filename != "" && item.Filename != attachment {
				attachment += "（" + item.Filename + "）"
			}
			selected.titles[control] = name + " · " + attachment
			selected.sizes[control] = item.ByteLength
			if selected.samples != nil && item.sample {
				selected.samples[control] = true
			}
			selected.corpus = append(selected.corpus, CorpusEntry{Name: control, Artifact: workflow.ArtifactBinding{
				Kind: "artifact", Role: "target", ID: item.ArtifactID, Version: item.Version, SHA256: item.SHA256,
			}})
		}
	}
	// A conflicting resubmission must not freeze another body or a new set
	// of originals. This early check never grants admission. startTx still
	// verifies the current fences and equality of the complete stored plan.
	var raw []byte
	var current bool
	err := tx.QueryRowContext(ctx, `SELECT r.plan, e.present AND e.generation=r.member_generation
		FROM export_check_runs r JOIN project_member_epochs e
			ON (e.project_id,e.actor)=(r.project_id,r.actor)
		WHERE r.project_id=$1 AND r.actor=$2 AND r.request_key=$3 FOR KEY SHARE OF r`,
		project, platform.Actor(ctx), req.RequestKey).Scan(&raw, &current)
	if errors.Is(err, sql.ErrNoRows) {
		if !commissionCounterFixture && req.LocalCheckRef != "" {
			return commissionSelection{}, blockerError("local_check_unavailable")
		}
		if issue != "" {
			return commissionSelection{}, platform.Reason(platform.ErrInvalid, issue)
		}
		return selected, nil
	}
	if err != nil {
		return commissionSelection{}, err
	}
	if !current {
		return commissionSelection{}, sql.ErrNoRows
	}
	var prior Plan
	if err := json.Unmarshal(raw, &prior); err != nil {
		return commissionSelection{}, err
	}
	if !selected.sameInputs(req, prior) {
		return commissionSelection{}, platform.Reason(platform.ErrConflict, "idempotency_conflict")
	}
	if !commissionCounterFixture && req.LocalCheckRef != "" {
		// sameInputs confirmed the exact stored measurement plan. Rebuild
		// only its choices, never classify a new input. The normal pin,
		// grant and full-plan equality checks below still govern replay.
		selected.samples = make(map[string]bool)
		for _, tool := range prior.Tools[1:] {
			selected.samples[strings.TrimPrefix(tool.Control, sampleControlPrefix)] = true
		}
	}
	// A historical request can predate the text limits. It is replayable
	// only with its original inputs and delivery choice.
	return selected, nil
}

func (s commissionSelection) sameInputs(req CommissionRequest, prior Plan) bool {
	if req.SourceArchive != nil {
		query := prior.sourceQuery()
		if query == nil || len(s.corpus) != 0 || len(s.bodies) != 0 || s.archive == nil ||
			req.TeamMode != prior.isSourceTeamCommission() || !prior.isSourceCommission() {
			return false
		}
		if req.TeamMode {
			docs, static, dynamic := req.teamWorkerIDs()
			expected := map[string]int64{
				commissionSourceTeamDocs:    docs,
				commissionSourceTeamStatic:  static,
				commissionSourceTeamDynamic: dynamic,
			}
			if len(prior.Specialists) != 3 {
				return false
			}
			for _, specialist := range prior.Specialists {
				id, ok := expected[specialist.Name]
				if !ok || id <= 0 || specialist.ManifestID != id {
					return false
				}
			}
		} else if len(prior.Specialists) != 1 || prior.Specialists[0].ManifestID != req.SpecialistManifestID {
			return false
		}
		if req.TeamMode {
			target, ok := prior.sourceProbeTarget()
			if !ok {
				return false
			}
			payload, err := sourceTeamProbeTargetBytes(req.ProbeURL)
			if err != nil || target.SHA256 != workflow.SHA256(string(payload)) {
				return false
			}
		}
		archive := query.Archive
		return archive.ID == s.archive.ID && archive.Version == s.archive.Version &&
			archive.SHA256 == s.archive.SHA256
	}
	n := len(s.corpus)
	if !prior.isMaterialCommission() || req.IncludeOriginals != prior.IncludeOriginals ||
		(req.LocalCheckRef != "") != prior.hasCommissionCheck() ||
		len(prior.Corpus) != n+len(s.bodies) || !slices.Equal(prior.Corpus[:n], s.corpus) {
		return false
	}
	for _, m := range req.Materials {
		body, ok := s.bodies[m.MaterialID]
		if !ok {
			continue
		}
		if n >= len(prior.Corpus) || prior.Corpus[n].Name != inputControlName(m.MaterialID, CommissionInput{Kind: "body"}) ||
			prior.Corpus[n].Artifact.SHA256 != workflow.SHA256(body) {
			return false
		}
		n++
	}
	return n == len(prior.Corpus)
}

// freezeMaterialBodies gives every selected body a fixed artifact version. An
// identical body already frozen for that material is reused, so a retried
// submission does not create a second copy of the same bytes.
func freezeMaterialBodies(ctx context.Context, tx *sql.Tx, project int64, materials []CommissionMaterial, bodies map[int64]string) (map[int64]workflow.ArtifactBinding, error) {
	out := map[int64]workflow.ArtifactBinding{}
	if len(bodies) == 0 {
		return out, nil
	}
	// Different commissions may freeze the same body for the first time.
	// Take all selected locks in ID order, but preserve the submitted order
	// in the plan. Do this before creating any artifact or audit event.
	ids := make([]int64, 0, len(bodies))
	for id := range bodies {
		ids = append(ids, id)
	}
	if _, err := tx.ExecContext(ctx, `SELECT id FROM materials
		WHERE project_id=$1 AND id=ANY($2) ORDER BY id FOR NO KEY UPDATE`, project, pq.Array(ids)); err != nil {
		return nil, err
	}
	for _, material := range materials {
		body, selected := bodies[material.MaterialID]
		if !selected {
			continue
		}
		sha := workflow.SHA256(body)
		var id, version int64
		var storedSHA string
		err := tx.QueryRowContext(ctx, `SELECT a.id, v.version, encode(v.sha256,'hex') FROM artifacts a
			JOIN artifact_versions v ON (v.project_id,v.artifact_id)=(a.project_id,a.id) AND v.version=a.latest_version
			WHERE a.project_id=$1 AND a.material_id=$2 AND a.name=$3`, project, material.MaterialID, bodyArtifactName(material.MaterialID)).
			Scan(&id, &version, &storedSHA)
		switch {
		case err == nil && storedSHA == sha:
		case err == nil:
			// The stored body of this material changed after an earlier freeze.
			return nil, platform.Reason(platform.ErrConflict, "material_body_changed")
		case errors.Is(err, sql.ErrNoRows):
			meta, createErr := artifact.CreateTx(ctx, tx, project, material.MaterialID,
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

// A material name is user-controlled and is not unique. Recover the original
// brief through the goal's actual version binding. This also avoids selecting
// an unrelated or abandoned namesake left by an older partial submission.
func pinCommissionGoal(ctx context.Context, tx *sql.Tx, project int64, requestKey, label, body string) (PinRef, int64, error) {
	key := commissionGoalPrefix + requestKey
	var pin PinRef
	var material int64
	var name, stored, artifactName string
	var version CommissionAttachmentVersion
	err := tx.QueryRowContext(ctx, `SELECT n.id, g.version, g.label, m.id, m.name, m.body,
		a.name, v.version, v.filename, encode(v.sha256,'hex')
		FROM graph_nodes n JOIN graph_node_versions g ON (g.project_id,g.node_id)=(n.project_id,n.id)
		JOIN artifact_versions v ON (v.project_id,v.artifact_id,v.version)=(g.project_id,g.artifact_id,g.artifact_version)
		JOIN artifacts a ON (a.project_id,a.id)=(v.project_id,v.artifact_id)
		JOIN materials m ON (m.project_id,m.id)=(a.project_id,a.material_id)
		WHERE n.project_id=$1 AND n.graph='exploration' AND n.kind='goal' AND n.node_key=$2
		ORDER BY g.version DESC LIMIT 1`, project, key).Scan(&pin.ID, &pin.Version, &pin.Label,
		&material, &name, &stored, &artifactName, &version.Version, &version.Filename, &version.SHA256)
	if err == nil {
		if pin.Label != label || artifactName != commissionGoalArtifact+requestKey ||
			!linkedCommissionBrief(name, stored, artifactName, version, label) {
			return PinRef{}, 0, platform.Reason(platform.ErrConflict, "commission_goal_changed")
		}
		if stored != body {
			return PinRef{}, 0, platform.Reason(platform.ErrConflict, "commission_brief_changed")
		}
		pin.Key = key
		return pin, material, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return PinRef{}, 0, err
	}
	material, err = catalog.AddMaterialTx(ctx, tx, project, commissionBriefPrefix+requestKey, body)
	if err != nil {
		return PinRef{}, 0, err
	}
	meta, err := artifact.CreateTx(ctx, tx, project, material, commissionGoalArtifact+requestKey, commissionGoalFilename, []byte(label))
	if err != nil {
		return PinRef{}, 0, err
	}
	if err = tx.QueryRowContext(ctx, `INSERT INTO graph_nodes(project_id,graph,kind,node_key) VALUES($1,'exploration','goal',$2) RETURNING id`,
		project, key).Scan(&pin.ID); err != nil {
		return PinRef{}, 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version)
		VALUES($1,$2,1,'exploration',$3,$4,$5)`, project, pin.ID, label, meta.ID, meta.Version); err != nil {
		return PinRef{}, 0, err
	}
	if err = platform.Audit(ctx, tx, project, "graph.node.create", pin.ID); err != nil {
		return PinRef{}, 0, err
	}
	pin.Version, pin.Key, pin.Label = 1, key, label
	return pin, material, nil
}

// The brief stays first. Originals join it only on the commissioner's
// explicit request. FreezeV2 verifies all the bytes before any dispatch.
func (s *Service) freezeCommissionBrief(ctx context.Context, tx *sql.Tx, project, material int64, body string, originals []contextmanager.FixedSourceV2) (int64, error) {
	brief := sourcePin("material", material, 1, commissionBriefRole, int64(len(body)), workflow.SHA256(body))
	snapshot, err := contextmanager.FreezeV2(ctx, tx, project, contextmanager.PinRequestV2{
		ContractVersion: 2, Sources: append([]contextmanager.FixedSourceV2{brief}, originals...),
	}, s.Conversation.Blobs)
	if err != nil {
		return 0, err
	}
	return snapshot.ID, nil
}

func blockerError(code string) error { return platform.Reason(platform.ErrConflict, code) }

func commissionCapabilityAllowed(ctx context.Context, tx *sql.Tx, project int64, key string) (bool, error) {
	if key == "" {
		return true, nil
	}
	_, err := agentcap.GrantEpoch(ctx, tx, project, key)
	if errors.Is(err, platform.ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// CommissionPresets reports what this project can accept right now. It reads
// only, and it authorises before touching the database state it reports, so an
// unauthorised caller is refused instead of learning anything about it.
func (s *Service) CommissionPresets(ctx context.Context, project int64) (CommissionPresets, error) {
	out := CommissionPresets{ContractVersion: 1, CanIncludeOriginals: true, Manifests: []ManifestPin{}, Limits: commissionLimits()}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return out, err
	}
	ceilings, err := readDatabaseCeilings(ctx, tx)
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
	tool, _, blocker, err := s.readToolPin(ctx, tx, project, MaterialReadTool)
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
	// A missing grant for one model configuration doesn't disqualify a
	// different one. Reuse checks only inside this request and transaction.
	grants := make(map[string]bool)
	available := false
	unavailable := blockCapabilityGrant
	for i, pin := range out.Manifests {
		allowed, known := grants[pin.Capability]
		if !known {
			allowed, err = commissionCapabilityAllowed(ctx, tx, project, pin.Capability)
			if err != nil {
				return out, err
			}
			grants[pin.Capability] = allowed
		}
		if !allowed {
			out.Manifests[i].Blocker = blockCapabilityGrant
			continue
		}
		mode, why := s.commissionCloudMode(pin)
		out.Manifests[i].ReasoningMode, out.Manifests[i].Blocker = mode, why
		if why != "" {
			unavailable = blockCloudDeployment
			continue
		}
		available = true
	}
	if len(out.Manifests) > 0 && !available {
		out.Blockers = append(out.Blockers, unavailable)
	}
	out.Ready = len(out.Blockers) == 0
	if out.Ready && commissionCounterFixture {
		out.LocalCheck, _, err = s.localCheckOption(ctx, tx, project)
		if err != nil {
			return out, err
		}
	}
	return out, tx.Commit()
}

// StartCommission pins the selected inputs, goal and initial snapshot in the
// same transaction as the run and its audit. No intermediate record becomes
// visible to the scheduler or the project if admission fails.
func (s *Service) StartCommission(ctx context.Context, project int64, req CommissionRequest) (CommissionResult, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return CommissionResult{}, err
	}
	defer tx.Rollback()
	// Authorisation precedes every other decision, so an unauthorised caller is
	// refused without learning whether the request body or the project state
	// would have been acceptable.
	if err = platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return CommissionResult{}, err
	}
	if err = validateCommissionRequest(req); err != nil {
		return CommissionResult{}, err
	}
	calls, executions, wall, err := commissionEnvelope(req.Budget)
	if err != nil {
		return CommissionResult{}, err
	}
	if req.SourceArchive != nil {
		if req.TeamMode {
			if calls < 8 || executions < 2 {
				return CommissionResult{}, platform.Reason(platform.ErrInvalid, "source_team_budget_insufficient")
			}
		} else if calls < 3 || executions < 1 {
			return CommissionResult{}, platform.Reason(platform.ErrInvalid, "source_archive_budget_insufficient")
		}
	}
	goal := strings.TrimSpace(req.Goal)
	scope := strings.TrimSpace(req.AuthorizationScope)
	ceilings, err := readDatabaseCeilings(ctx, tx)
	if err != nil {
		return CommissionResult{}, err
	}
	if blockers := ceilings.blockers(); len(blockers) > 0 {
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
		return CommissionResult{}, err
	}
	var specialist *ManifestPin
	if req.SourceArchive != nil {
		if req.SpecialistManifestID == manifest.ID {
			return CommissionResult{}, platform.Reason(platform.ErrInvalid, "source_worker_manifest_same")
		}
		worker, workerErr := readManifestPin(ctx, tx, project, req.SpecialistManifestID)
		if workerErr != nil {
			return CommissionResult{}, workerErr
		}
		allowedWorker, workerErr := commissionCapabilityAllowed(ctx, tx, project, worker.Capability)
		if workerErr != nil {
			return CommissionResult{}, workerErr
		}
		if !allowedWorker {
			return CommissionResult{}, blockerError(blockCapabilityGrant)
		}
		specialist = &worker
	}
	var teamWorkers commissionTeamWorkerPins
	if req.TeamMode {
		teamWorkers, err = readCommissionTeamWorkerManifests(ctx, tx, project, manifest, *specialist, req)
		if err != nil {
			return CommissionResult{}, err
		}
	}
	definition, err := readDefinitionPin(ctx, tx, project)
	if err != nil {
		return CommissionResult{}, err
	}
	tool, _, blocker, err := s.readToolPin(ctx, tx, project, MaterialReadTool)
	if err != nil {
		return CommissionResult{}, err
	}
	if blocker != "" {
		return CommissionResult{}, blockerError(blocker)
	}
	var probePin ToolPin
	if req.TeamMode {
		probe, _, probeBlocker, probeErr := s.readToolPin(ctx, tx, project, commissionSourceProbeTool)
		if probeErr != nil {
			return CommissionResult{}, probeErr
		}
		if probeBlocker != "" {
			return CommissionResult{}, platform.Reason(platform.ErrConflict, "source_team_probe_unavailable")
		}
		probePin = probe
	}
	if _, err = agentcap.GrantEpoch(ctx, tx, project, agentcap.ModelInvokeKey); err != nil {
		if errors.Is(err, platform.ErrForbidden) {
			return CommissionResult{}, blockerError(blockModelGrant)
		}
		return CommissionResult{}, err
	}
	allowed, err := commissionCapabilityAllowed(ctx, tx, project, manifest.Capability)
	if err != nil {
		return CommissionResult{}, err
	}
	if !allowed {
		return CommissionResult{}, blockerError(blockCapabilityGrant)
	}
	// The goal key and its brief are shared within the project. Serialize
	// that key before checking for an earlier submission. Under READ COMMITTED
	// a waiter will see the committed plan or a fully rolled back attempt.
	lockKey := fmt.Sprintf("commission/%d/%s", project, req.RequestKey)
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", lockKey); err != nil {
		return CommissionResult{}, err
	}
	selected, err := s.resolveCommissionInputs(ctx, tx, project, req)
	if err != nil {
		return CommissionResult{}, err
	}
	var check *LocalCheckOption
	var checker ToolPin
	if req.LocalCheckRef != "" {
		if calls < 2 || executions < 1 {
			return CommissionResult{}, platform.Reason(platform.ErrInvalid, "local_check_budget_insufficient")
		}
		check, checker, err = s.localCheckOption(ctx, tx, project)
		if err != nil {
			return CommissionResult{}, err
		}
		if check == nil || req.LocalCheckRef != check.Ref {
			return CommissionResult{}, blockerError("local_check_unavailable")
		}
		if len(selected.samples) == 0 {
			return CommissionResult{}, platform.Reason(platform.ErrInvalid, "local_check_no_compatible_input")
		}
	}
	// The verified local MCP resource may involve a subprocess. Resolve it
	// before taking any body locks or the project's audit ordering lock.
	resource, err := agentcap.ReadDigestSkill(ctx)
	if err != nil {
		return CommissionResult{}, execution.ErrUnavailable
	}
	bodyBindings, err := freezeMaterialBodies(ctx, tx, project, req.Materials, selected.bodies)
	if err != nil {
		return CommissionResult{}, err
	}
	corpus := selected.corpus
	for _, material := range req.Materials {
		binding, ok := bodyBindings[material.MaterialID]
		if !ok {
			continue
		}
		corpus = append(corpus, CorpusEntry{Name: inputControlName(material.MaterialID, CommissionInput{Kind: "body"}), Artifact: binding})
	}
	body := commissionBrief(goal, scope)
	goalPin, brief, err := pinCommissionGoal(ctx, tx, project, req.RequestKey, goal, body)
	if err != nil {
		return CommissionResult{}, err
	}
	var originals []contextmanager.FixedSourceV2
	if req.IncludeOriginals {
		for _, entry := range corpus {
			originals = append(originals, entry.documentPin(selected.sizes[entry.Name]))
		}
	}
	snapshot, err := s.freezeCommissionBrief(ctx, tx, project, brief, body, originals)
	if err != nil {
		return CommissionResult{}, err
	}
	var probeTarget workflow.ArtifactBinding
	if req.TeamMode {
		probeTarget, err = s.ensureCommissionProbeTarget(ctx, tx, project, brief, req.ProbeURL)
		if err != nil {
			return CommissionResult{}, err
		}
	}
	var plan Plan
	if selected.archive != nil {
		if req.TeamMode {
			plan = commissionSourceTeamPlan(req, goalPin, manifest, teamWorkers, definition, tool, *selected.archive,
				probePin, probeTarget, snapshot, calls, executions, wall)
		} else {
			plan = commissionSourcePlan(req, goalPin, manifest, *specialist, definition, tool, *selected.archive,
				snapshot, calls, executions, wall)
		}
	} else {
		plan = commissionPlan(req, goalPin, manifest, definition, tool, snapshot, corpus, calls, executions, wall)
		if check != nil {
			// A corrective request consumes the original call budget. Previously
			// accepted commissions keep the plan recorded at their own creation.
			plan.CorrectionContract = CorrectionContract
			for _, item := range corpus {
				if selected.samples[item.Name] {
					plan.Tools = append(plan.Tools, sampleControl(checker, item))
				}
			}
		}
	}
	if err = validatePlan(plan); err != nil {
		return CommissionResult{}, err
	}
	view, err := s.startTx(ctx, tx, project, plan, selected.titles, &resource)
	if err != nil {
		return CommissionResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return CommissionResult{}, err
	}
	manifest.ReasoningMode, _ = s.commissionCloudMode(manifest)
	return CommissionResult{Run: view, Pinned: CommissionPins{
		Manifest: manifest, Definition: definition, Tool: tool, Goal: goalPin, LocalCheck: check,
		BriefMaterial: brief, Snapshot: snapshot, Corpus: corpus,
		Budget:     BudgetLimits{MaxCalls: calls, MaxExecutions: executions, WallSeconds: wall},
		CostBudget: req.CostBudget,
		Ceilings:   ceilings,
	}}, nil
}
