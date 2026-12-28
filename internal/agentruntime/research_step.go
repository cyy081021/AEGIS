package agentruntime

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

//go:embed research_step_v1.schema.json
var researchStepSchema []byte

// ResearchStep is the contract for a run that both asks and acts. The previous
// split (propose in one profile, act in another) forced the platform to decide
// what each round was for; here the model decides, which is the whole point.
//
// The contract fixes only the shapes. Whether a proposal cites a real
// observation, and whether a check settles a question, stays with the ledger.
const ResearchStep = "research-step"

// ResearchStepKinds are the four things a round can do.
const (
	StepPropose = "propose"
	StepCheck   = "check"
	StepAct     = "act"
	StepFinish  = "finish"
)

const (
	stepThoughtLimit = 12000
	// stepSummaryLimit bounds the closing statement. The mission requires a
	// per-declaration and per-object account plus the uncovered items, and two
	// recorded runs stopped at 828 and 816 code points against a limit of 800,
	// so the closing statement was the only thing standing between them and a
	// finished run. It was raised to 1200 for that, and a later run reading a
	// twenty-five file tree needs more room than that for the same account.
	stepSummaryLimit  = 16000
	stepToolMaxRunes         = 64
	stepCitationLimit        = 64
	stepPayloadBytes         = 96000
	stepBlackboardFocusLimit = 400
	stepBlackboardNoteLimit  = 1200
	stepBlackboardKeyLimit   = 180
)

// BlackboardNoteKinds are the allowed categories for optional sidecar notes.
var BlackboardNoteKinds = []string{"clue", "decision", "handoff", "warning"}

// ResearchBlackboardNoteBlock is an optional zero-extra-turn sidecar attached
// to any research-step round (act, propose, check, or finish) so Coordinator
// and Specialists can publish bounded working-memory clues or handoffs without
// spending a dedicated update_blackboard turn.
type ResearchBlackboardNoteBlock struct {
	ActiveFocus string `json:"active_focus,omitempty"`
	Kind        string `json:"kind,omitempty"`
	SurfaceKey  string `json:"surface_key,omitempty"`
	Note        string `json:"note,omitempty"`
}

// UnmarshalJSON decodes the optional blackboard_note sidecar while ignoring
// unknown cosmetic keys so an extra sidecar property never aborts a valid
// research-step round (top-level and core payloads stay DisallowUnknownFields).
func (b *ResearchBlackboardNoteBlock) UnmarshalJSON(data []byte) error {
	type alias ResearchBlackboardNoteBlock
	var dec alias
	if err := json.Unmarshal(data, &dec); err != nil {
		return err
	}
	*b = ResearchBlackboardNoteBlock(dec)
	return nil
}

// ResearchProposalBlock is the propose payload.
type ResearchProposalBlock struct {
	Statement string   `json:"statement"`
	Lenses    []string `json:"lenses,omitempty"`
	RaisedBy  string   `json:"raised_by"`
	Checks    []string `json:"checks"`
	Rationale string   `json:"rationale,omitempty"`
}

// ResearchCheckBlock is the check payload.
type ResearchCheckBlock struct {
	QuestionKey string `json:"question_key"`
	Check       string `json:"check"`
	Evidence    string `json:"evidence,omitempty"`
	Outcome     string `json:"outcome"`
	Basis       string `json:"basis,omitempty"`
}

// ResearchActionBlock is the act payload.
type ResearchActionBlock struct {
	Tool      string                     `json:"tool"`
	Arguments map[string]json.RawMessage `json:"arguments,omitempty"`
}

// ResearchStepValue is one decoded round.
type ResearchStepValue struct {
	SchemaVersion  int                          `json:"schema_version"`
	Kind           string                       `json:"kind"`
	Thought        string                       `json:"thought"`
	Citations      []int                        `json:"citations,omitempty"`
	Proposal       *ResearchProposalBlock       `json:"proposal,omitempty"`
	Check          *ResearchCheckBlock          `json:"check,omitempty"`
	Action         *ResearchActionBlock         `json:"action,omitempty"`
	Summary        string                       `json:"summary,omitempty"`
	BlackboardNote *ResearchBlackboardNoteBlock `json:"blackboard_note,omitempty"`
}

// FirstExcessCitation reports the first reference above this turn's upper
// bound. Shape validation separately checks positivity and uniqueness.
func (step ResearchStepValue) FirstExcessCitation(sourceCount int) int {
	for _, index := range step.Citations {
		if index > sourceCount {
			return index
		}
	}
	return 0
}

// DecodeResearchStep parses the wire shape without judging the choice.
func DecodeResearchStep(raw json.RawMessage) (ResearchStepValue, error) {
	var step ResearchStepValue
	if len(raw) == 0 || len(raw) > stepPayloadBytes {
		return step, errOutput
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&step); err != nil {
		return ResearchStepValue{}, errOutput
	}
	if decoder.More() {
		return ResearchStepValue{}, errOutput
	}
	return step, nil
}

// ValidateResearchStep enforces the shape of exactly one kind. A round that sends
// two payloads, or none, is ambiguous about what it wants and is refused.
func ValidateResearchStep(step ResearchStepValue) error {
	if step.SchemaVersion != 1 {
		return errOutput
	}
	thought := strings.TrimSpace(step.Thought)
	if thought == "" || utf8.RuneCountInString(thought) > stepThoughtLimit {
		return errOutput
	}
	if len(step.Citations) > stepCitationLimit {
		return errOutput
	}
	seen := map[int]bool{}
	for _, citation := range step.Citations {
		if citation < 1 || seen[citation] {
			return errOutput
		}
		seen[citation] = true
	}
	if err := validateBlackboardNoteBlock(step.BlackboardNote); err != nil {
		return err
	}
	switch step.Kind {
	case StepPropose:
		return validateProposalBlock(step)
	case StepCheck:
		return validateCheckBlock(step)
	case StepAct:
		return validateActionBlock(step)
	case StepFinish:
		if step.Proposal != nil || step.Check != nil || step.Action != nil {
			return errOutput
		}
		if length := utf8.RuneCountInString(step.Summary); length > stepSummaryLimit {
			return &OutputIssue{Code: "summary_too_long", Field: "summary", Actual: strconv.Itoa(length), Limit: stepSummaryLimit}
		}
		return nil
	default:
		return errOutput
	}
}

func validateProposalBlock(step ResearchStepValue) error {
	if step.Proposal == nil || step.Check != nil || step.Action != nil || step.Summary != "" {
		return errOutput
	}
	block := step.Proposal
	if strings.TrimSpace(block.Statement) == "" || utf8.RuneCountInString(block.Statement) > proposalStatementLimit {
		return errOutput
	}
	if strings.TrimSpace(block.RaisedBy) == "" || utf8.RuneCountInString(block.RaisedBy) > proposalSourceLimit {
		return errOutput
	}
	if len(block.Lenses) > proposalLensLimit {
		return errOutput
	}
	if len(block.Checks) == 0 || len(block.Checks) > proposalCheckLimit {
		return errOutput
	}
	seen := map[string]bool{}
	for _, check := range block.Checks {
		if !validProposalCheck(check) {
			return &OutputIssue{Code: "enum_invalid", Field: "proposal.checks", Actual: check, Allowed: ProposalChecks}
		}
		if seen[check] {
			return errOutput
		}
		seen[check] = true
	}
	if utf8.RuneCountInString(block.Rationale) > proposalRationaleLimit {
		return errOutput
	}
	return nil
}

func validateCheckBlock(step ResearchStepValue) error {
	if step.Check == nil || step.Proposal != nil || step.Action != nil || step.Summary != "" {
		return errOutput
	}
	block := step.Check
	if strings.TrimSpace(block.QuestionKey) == "" || utf8.RuneCountInString(block.QuestionKey) > checkKeyLimit {
		return errOutput
	}
	if !validProposalCheck(block.Check) {
		return &OutputIssue{Code: "enum_invalid", Field: "check", Actual: block.Check, Allowed: ProposalChecks}
	}
	if strings.TrimSpace(block.Evidence) == "" || utf8.RuneCountInString(block.Evidence) > checkEvidenceLimit {
		return errOutput
	}
	switch block.Outcome {
	case "supports", "contradicts":
		if strings.TrimSpace(block.Basis) == "" {
			return errOutput
		}
	case "inconclusive":
	default:
		return &OutputIssue{Code: "enum_invalid", Field: "check.outcome", Actual: block.Outcome,
			Allowed: []string{"supports", "contradicts", "inconclusive"}}
	}
	if utf8.RuneCountInString(block.Basis) > checkBasisLimit {
		return errOutput
	}
	return nil
}

func validateActionBlock(step ResearchStepValue) error {
	if step.Action == nil || step.Proposal != nil || step.Check != nil || step.Summary != "" {
		return errOutput
	}
	tool := strings.TrimSpace(step.Action.Tool)
	if tool == "" || utf8.RuneCountInString(tool) > stepToolMaxRunes || !validRedTeamToolName(tool) {
		return errOutput
	}
	if len(step.Action.Arguments) > 16 {
		return errOutput
	}
	return nil
}

func validateBlackboardNoteBlock(block *ResearchBlackboardNoteBlock) error {
	if block == nil {
		return nil
	}
	focus := strings.TrimSpace(block.ActiveFocus)
	note := strings.TrimSpace(block.Note)
	surfaceKey := strings.TrimSpace(block.SurfaceKey)
	if focus == "" && note == "" {
		return &OutputIssue{Code: "blackboard_note_empty", Field: "blackboard_note"}
	}
	if n := utf8.RuneCountInString(focus); n > stepBlackboardFocusLimit {
		return &OutputIssue{Code: "blackboard_focus_too_long", Field: "blackboard_note.active_focus", Actual: strconv.Itoa(n), Limit: stepBlackboardFocusLimit}
	}
	if n := utf8.RuneCountInString(note); n > stepBlackboardNoteLimit {
		return &OutputIssue{Code: "blackboard_note_too_long", Field: "blackboard_note.note", Actual: strconv.Itoa(n), Limit: stepBlackboardNoteLimit}
	}
	if n := utf8.RuneCountInString(surfaceKey); n > stepBlackboardKeyLimit {
		return &OutputIssue{Code: "blackboard_surface_key_too_long", Field: "blackboard_note.surface_key", Actual: strconv.Itoa(n), Limit: stepBlackboardKeyLimit}
	}
	if kind := strings.ToLower(strings.TrimSpace(block.Kind)); kind != "" {
		switch kind {
		case "clue", "decision", "handoff", "warning":
		default:
			return &OutputIssue{Code: "enum_invalid", Field: "blackboard_note.kind", Actual: block.Kind, Allowed: BlackboardNoteKinds}
		}
	}
	return nil
}

// ResearchStepSummaryLimit is the closing-statement limit, exported so the prompt
// that tells the model about it is built from the same number.
func ResearchStepSummaryLimit() int { return stepSummaryLimit }

// ResearchStepLengthGuidance states the validation limits to the model. It is
// built from the constants the validator actually enforces, because a prompt that
// names a different number than the validator is a contract the model cannot
// satisfy: the summary limit rose to 1200 while the prompt kept saying 800, and
// a run whose closing statement obeyed the prompt was still refused.
func ResearchStepLengthGuidance() string {
	return fmt.Sprintf(
		" Length limits are Unicode code points: thought at most %d; finish.summary at most %d; "+
			"proposal.statement at most %d, proposal.raised_by at most %d and proposal.rationale at most %d; "+
			"check.question_key at most %d, check.evidence at most %d, check.basis at most %d; action.tool at most %d. "+
			"citations has at most %d distinct positive current source indices. Keep the entire JSON result within %d UTF-8 bytes. "+
			"These are strict validation limits; write concise evidence-based explanations within them.",
		stepThoughtLimit, stepSummaryLimit,
		proposalStatementLimit, proposalSourceLimit, proposalRationaleLimit,
		checkKeyLimit, checkEvidenceLimit, checkBasisLimit,
		stepToolMaxRunes, stepCitationLimit, stepPayloadBytes)
}

// ValidateResearchStepRaw is shape-only, for callers that hold no catalogue.
func ValidateResearchStepRaw(raw json.RawMessage) (ResearchStepValue, error) {
	step, err := DecodeResearchStep(raw)
	if err != nil {
		return ResearchStepValue{}, err
	}
	if err := ValidateResearchStep(step); err != nil {
		return ResearchStepValue{}, err
	}
	return step, nil
}
