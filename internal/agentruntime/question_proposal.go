package agentruntime

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

//go:embed question_proposal_v1.schema.json
var questionProposalSchema []byte

// QuestionProposal is the contract for the step that turns an observation into a
// research question. It fixes only the shape: the model states what it wants
// checked, which observation raised it, and which mechanical checks could settle
// it. Whether that observation exists is decided by the run, not here.
const QuestionProposal = "question-proposal"

const (
	proposalStatementLimit = 2000
	proposalRationaleLimit = 4000
	proposalLensLimit      = 3
	proposalCheckLimit     = 5
	proposalSourceLimit    = 512
	proposalPayloadBytes   = 32768
)

// ProposalChecks is the closed set of mechanical checks. A proposal that names
// anything else is refused: an unnameable check cannot be run, and a question
// nothing can settle is a capability gap rather than research.
var ProposalChecks = []string{"reproduce", "attribute", "exclude", "mechanism", "replay"}

func validProposalCheck(name string) bool {
	for _, known := range ProposalChecks {
		if name == known {
			return true
		}
	}
	return false
}

// QuestionProposalStep is one decoded proposal.
type QuestionProposalStep struct {
	SchemaVersion int      `json:"schema_version"`
	Decline       bool     `json:"decline,omitempty"`
	Statement     string   `json:"statement"`
	Lenses        []string `json:"lenses,omitempty"`
	RaisedBy      string   `json:"raised_by"`
	Checks        []string `json:"checks"`
	Rationale     string   `json:"rationale,omitempty"`
}

// DecodeQuestionProposal parses the wire shape without judging the claim.
func DecodeQuestionProposal(raw json.RawMessage) (QuestionProposalStep, error) {
	var step QuestionProposalStep
	if len(raw) == 0 || len(raw) > proposalPayloadBytes {
		return step, errOutput
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&step); err != nil {
		return QuestionProposalStep{}, errOutput
	}
	if decoder.More() {
		return QuestionProposalStep{}, errOutput
	}
	return step, nil
}

// ValidateQuestionProposal enforces the shape. Everything about provenance and
// evidence stays with the question ledger, which is the only place that knows
// which observations this run actually made.
func ValidateQuestionProposal(step QuestionProposalStep) error {
	if step.SchemaVersion != 1 {
		return errOutput
	}
	// "Nothing here is worth asking" is a legal answer. Without it the only way to
	// say so is a malformed reply, which looks like a model error.
	if step.Decline {
		if step.Statement != "" || len(step.Checks) > 0 || step.RaisedBy != "" {
			return errOutput
		}
		return nil
	}
	statement := strings.TrimSpace(step.Statement)
	if statement == "" || utf8.RuneCountInString(statement) > proposalStatementLimit {
		return errOutput
	}
	if strings.TrimSpace(step.RaisedBy) == "" || utf8.RuneCountInString(step.RaisedBy) > proposalSourceLimit {
		return errOutput
	}
	if len(step.Lenses) > proposalLensLimit {
		return errOutput
	}
	seenLens := map[string]bool{}
	for _, lens := range step.Lenses {
		trimmed := strings.TrimSpace(lens)
		if trimmed == "" || utf8.RuneCountInString(trimmed) > 32 || seenLens[trimmed] {
			return errOutput
		}
		seenLens[trimmed] = true
	}
	if len(step.Checks) == 0 || len(step.Checks) > proposalCheckLimit {
		return errOutput
	}
	seenCheck := map[string]bool{}
	for _, check := range step.Checks {
		if !validProposalCheck(check) || seenCheck[check] {
			return errOutput
		}
		seenCheck[check] = true
	}
	if utf8.RuneCountInString(step.Rationale) > proposalRationaleLimit {
		return errOutput
	}
	return nil
}

// ValidateQuestionProposalRaw is shape-only, for callers that hold no catalogue.
func ValidateQuestionProposalRaw(raw json.RawMessage) (QuestionProposalStep, error) {
	step, err := DecodeQuestionProposal(raw)
	if err != nil {
		return QuestionProposalStep{}, err
	}
	if err := ValidateQuestionProposal(step); err != nil {
		return QuestionProposalStep{}, err
	}
	return step, nil
}
