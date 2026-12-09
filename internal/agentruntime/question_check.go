package agentruntime

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

//go:embed question_check_v1.schema.json
var questionCheckSchema []byte

// QuestionCheck is the contract for reporting one completed check. The model
// supplies evidence and a verdict; it never states the conclusion. Whether the
// question is answered or refuted is derived by the ledger from the set of
// check outcomes, so a model cannot declare its own finding.
const QuestionCheck = "question-check"

const (
	checkKeyLimit      = 128
	checkEvidenceLimit = 512
	// checkBasisLimit bounds the argument for why an outcome holds. It was 400,
	// and a measured run stated a correct second-handler exclusion in 435
	// characters: the run was rejected as invalid output with the finding intact,
	// so the ceiling refused a sound argument rather than a sloppy one.
	checkBasisLimit   = 4000
	checkPayloadBytes = 16384
)

// QuestionCheckStep is one decoded check report.
type QuestionCheckStep struct {
	SchemaVersion int    `json:"schema_version"`
	QuestionKey   string `json:"question_key"`
	Check         string `json:"check"`
	Evidence      string `json:"evidence,omitempty"`
	Outcome       string `json:"outcome"`
	Basis         string `json:"basis,omitempty"`
}

// DecodeQuestionCheck parses the wire shape.
func DecodeQuestionCheck(raw json.RawMessage) (QuestionCheckStep, error) {
	var step QuestionCheckStep
	if len(raw) == 0 || len(raw) > checkPayloadBytes {
		return step, errOutput
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&step); err != nil {
		return QuestionCheckStep{}, errOutput
	}
	if decoder.More() {
		return QuestionCheckStep{}, errOutput
	}
	return step, nil
}

// ValidateQuestionCheck enforces shape. The decisive-verdict-needs-a-basis rule
// is applied here as well as in the ledger, so a malformed report is refused
// before it reaches storage.
func ValidateQuestionCheck(step QuestionCheckStep) error {
	if step.SchemaVersion != 1 {
		return errOutput
	}
	key := strings.TrimSpace(step.QuestionKey)
	if key == "" || utf8.RuneCountInString(key) > checkKeyLimit {
		return errOutput
	}
	if !validProposalCheck(step.Check) {
		return errOutput
	}
	// A check that ran produced something to point at. The ledger refuses an
	// evidence-free check, so the wire shape must refuse it too rather than let
	// a structurally valid report fail later for reasons the model cannot see.
	if strings.TrimSpace(step.Evidence) == "" || utf8.RuneCountInString(step.Evidence) > checkEvidenceLimit {
		return errOutput
	}
	switch step.Outcome {
	case "supports", "contradicts":
		if strings.TrimSpace(step.Basis) == "" {
			return errOutput
		}
	case "inconclusive":
	default:
		return errOutput
	}
	if utf8.RuneCountInString(step.Basis) > checkBasisLimit {
		return errOutput
	}
	return nil
}

// ValidateQuestionCheckRaw is shape-only, for callers that hold no catalogue.
func ValidateQuestionCheckRaw(raw json.RawMessage) (QuestionCheckStep, error) {
	step, err := DecodeQuestionCheck(raw)
	if err != nil {
		return QuestionCheckStep{}, err
	}
	if err := ValidateQuestionCheck(step); err != nil {
		return QuestionCheckStep{}, err
	}
	return step, nil
}
