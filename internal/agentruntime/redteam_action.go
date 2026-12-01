package agentruntime

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

//go:embed redteam_action_v1.schema.json
var redTeamActionSchema []byte

// RedTeamAction is the free-exploration result contract: the model names any
// tool the run-time catalogue exposes and supplies its own arguments. The
// catalogue is supplied by the caller, so adding a capability never changes
// this contract and never changes a historical pin.
//
// The contract fixes only what the platform must be able to verify: which tool
// was chosen, with which arguments, and on which current sources. It does not
// enumerate the tools; that is a deployment fact, not a schema fact.
const RedTeamAction = "redteam-action"

// RedTeamFinish is the pseudo-tool that ends a run. Keeping it inside the same
// string field avoids a oneOf branch, which local grammars handle poorly.
const RedTeamFinish = "finish"

const (
	redTeamThoughtLimit  = 600
	redTeamSummaryLimit  = 800
	redTeamToolMaxRunes  = 64
	redTeamArgumentLimit = 16
	redTeamCitationLimit = 16
	redTeamPayloadBytes  = 20000
)

// RedTeamArgKind bounds one declared tool argument.
type RedTeamArgKind string

const (
	RedTeamText    RedTeamArgKind = "string"
	RedTeamInteger RedTeamArgKind = "integer"
	RedTeamFlag    RedTeamArgKind = "boolean"
)

// RedTeamArg is the accepted shape of a single tool argument. A tool cannot
// receive anything the deployment has not described here, so a model cannot
// invent extra parameters to reach an undeclared capability.
type RedTeamArg struct {
	Kind     RedTeamArgKind
	Required bool
	MaxRunes int
	Min, Max int64
}

// RedTeamTool is one entry of the run-time catalogue.
type RedTeamTool struct {
	Name      string
	Arguments map[string]RedTeamArg
}

// RedTeamCatalog is provided by the executing deployment; it is not persisted
// and not supplied by a model draft.
type RedTeamCatalog interface {
	LookupTool(string) (RedTeamTool, bool)
}

// RedTeamTools is the catalogue a deployment builds from its own capability
// set. Keeping it a plain map means adding a tool is a data change, not a
// branch in this package.
type RedTeamTools map[string]RedTeamTool

func (t RedTeamTools) LookupTool(name string) (RedTeamTool, bool) {
	tool, ok := t[name]
	return tool, ok
}

// Add registers one tool after bounding it, so a malformed deployment cannot
// widen the action space silently.
func (t RedTeamTools) Add(tool RedTeamTool) error {
	if t == nil {
		return fmt.Errorf("%w: catalogue is not initialised", errOutput)
	}
	if !validRedTeamToolName(tool.Name) || tool.Name == RedTeamFinish {
		return fmt.Errorf("%w: invalid catalogue tool name %q", errOutput, tool.Name)
	}
	if len(tool.Arguments) > redTeamArgumentLimit {
		return fmt.Errorf("%w: tool %q declares too many arguments", errOutput, tool.Name)
	}
	for name, rule := range tool.Arguments {
		if !validRedTeamArgumentName(name) {
			return fmt.Errorf("%w: tool %q declares an invalid argument name %q", errOutput, tool.Name, name)
		}
		switch rule.Kind {
		case RedTeamText:
			if rule.MaxRunes < 1 {
				return fmt.Errorf("%w: tool %q argument %q has no bound", errOutput, tool.Name, name)
			}
		case RedTeamInteger:
			if rule.Min > rule.Max {
				return fmt.Errorf("%w: tool %q argument %q has an empty range", errOutput, tool.Name, name)
			}
		case RedTeamFlag:
		default:
			return fmt.Errorf("%w: tool %q argument %q has an undeclared kind", errOutput, tool.Name, name)
		}
	}
	if _, exists := t[tool.Name]; exists {
		return fmt.Errorf("%w: tool %q is declared twice", errOutput, tool.Name)
	}
	t[tool.Name] = tool
	return nil
}

// RedTeamStep is a decoded, verified next step.
type RedTeamStep struct {
	Thought   string
	Tool      string
	Arguments map[string]json.RawMessage
	Finished  bool
	Summary   string
	Citations []int
}

// DecodeRedTeamStep checks only the shape of one model reply: field set, types,
// bounds and citation range. It does not know which tools exist.
//
// The split matters: the provider layer owns transport and shape, while the
// catalogue belongs to the run layer that actually holds the deployment's
// capabilities. Keeping the catalogue out of here is what lets a new tool be a
// data change instead of a change to the model-connection package.
func DecodeRedTeamStep(raw json.RawMessage, sourceCount int) (RedTeamStep, error) {
	var out RedTeamStep
	if len(raw) == 0 || len(raw) > redTeamPayloadBytes || !utf8.Valid(raw) {
		return out, fmt.Errorf("%w: red team action is not bounded utf-8", errOutput)
	}
	if sourceCount < 1 || sourceCount > redTeamCitationLimit {
		return out, fmt.Errorf("%w: source count out of range", errOutput)
	}
	if err := uniqueKeys(raw); err != nil {
		return out, fmt.Errorf("%w: %v", errOutput, err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return out, fmt.Errorf("%w: red team action is not an object", errOutput)
	}
	for key := range fields {
		switch key {
		case "schema_version", "thought", "action", "finished", "summary", "citations":
		default:
			return out, fmt.Errorf("%w: undeclared field %q", errOutput, key)
		}
	}
	var version int
	if fields["schema_version"] == nil || json.Unmarshal(fields["schema_version"], &version) != nil || version != 1 {
		return out, fmt.Errorf("%w: unsupported red team action version", errOutput)
	}
	if fields["thought"] == nil || json.Unmarshal(fields["thought"], &out.Thought) != nil ||
		!boundedText(out.Thought, redTeamThoughtLimit) {
		return out, fmt.Errorf("%w: thought must be 1..%d code points", errOutput, redTeamThoughtLimit)
	}
	if fields["finished"] == nil || json.Unmarshal(fields["finished"], &out.Finished) != nil {
		return out, fmt.Errorf("%w: finished must be boolean", errOutput)
	}
	if raw, ok := fields["summary"]; ok {
		if json.Unmarshal(raw, &out.Summary) != nil || !boundedText(out.Summary, redTeamSummaryLimit) {
			return out, fmt.Errorf("%w: summary must be 1..%d code points", errOutput, redTeamSummaryLimit)
		}
	}
	citations, err := redTeamCitations(fields["citations"], sourceCount)
	if err != nil {
		return out, err
	}
	out.Citations = citations

	var action map[string]json.RawMessage
	if fields["action"] == nil || json.Unmarshal(fields["action"], &action) != nil {
		return out, fmt.Errorf("%w: action must be an object", errOutput)
	}
	if len(action) != 2 || action["tool"] == nil || action["arguments"] == nil {
		return out, fmt.Errorf("%w: action requires exactly tool and arguments", errOutput)
	}
	if err := json.Unmarshal(action["tool"], &out.Tool); err != nil || !validRedTeamToolName(out.Tool) {
		return out, fmt.Errorf("%w: invalid tool name", errOutput)
	}
	arguments, err := redTeamArguments(action["arguments"])
	if err != nil {
		return out, err
	}
	out.Arguments = arguments

	if out.Tool == RedTeamFinish {
		if !out.Finished || len(arguments) != 0 || out.Summary == "" {
			return out, fmt.Errorf("%w: finish requires finished=true, empty arguments and a summary", errOutput)
		}
		return out, nil
	}
	if out.Finished {
		return out, fmt.Errorf("%w: a tool call cannot also finish the run", errOutput)
	}
	// Every acting step must name the current sources that justify it. This is
	// what keeps free exploration traceable without fixing the action space.
	if len(citations) == 0 {
		return out, fmt.Errorf("%w: an acting step requires at least one citation", errOutput)
	}
	return out, nil
}

// ValidateRedTeamStep checks a decoded step against the live catalogue. A nil
// catalogue fails closed: no run may act without a known action space.
func ValidateRedTeamStep(step RedTeamStep, catalog RedTeamCatalog) (RedTeamStep, error) {
	if catalog == nil {
		return step, fmt.Errorf("%w: red team catalogue unavailable", errOutput)
	}
	if step.Tool == RedTeamFinish {
		return step, nil
	}
	tool, ok := catalog.LookupTool(step.Tool)
	if !ok {
		return step, fmt.Errorf("%w: tool %q is not in the catalogue", errOutput, step.Tool)
	}
	if err := validateRedTeamArguments(tool, step.Arguments); err != nil {
		return step, err
	}
	return step, nil
}

// ValidateRedTeamAction is shape plus catalogue, for callers that hold both.
func ValidateRedTeamAction(raw json.RawMessage, sourceCount int, catalog RedTeamCatalog) (RedTeamStep, error) {
	step, err := DecodeRedTeamStep(raw, sourceCount)
	if err != nil {
		return step, err
	}
	return ValidateRedTeamStep(step, catalog)
}

func redTeamCitations(raw json.RawMessage, sourceCount int) ([]int, error) {
	if raw == nil {
		return nil, nil
	}
	var citations []int
	if json.Unmarshal(raw, &citations) != nil || len(citations) > redTeamCitationLimit {
		return nil, fmt.Errorf("%w: citations must be a bounded integer array", errOutput)
	}
	seen := map[int]bool{}
	for _, index := range citations {
		if index < 1 || index > sourceCount || seen[index] {
			return nil, fmt.Errorf("%w: citation out of range or repeated", errOutput)
		}
		seen[index] = true
	}
	return citations, nil
}

func redTeamArguments(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var arguments map[string]json.RawMessage
	if json.Unmarshal(raw, &arguments) != nil {
		return nil, fmt.Errorf("%w: arguments must be an object", errOutput)
	}
	if len(arguments) > redTeamArgumentLimit {
		return nil, fmt.Errorf("%w: too many arguments", errOutput)
	}
	return arguments, nil
}

func validateRedTeamArguments(tool RedTeamTool, arguments map[string]json.RawMessage) error {
	for name, rule := range tool.Arguments {
		value, present := arguments[name]
		if !present {
			if rule.Required {
				return fmt.Errorf("%w: tool %q requires argument %q", errOutput, tool.Name, name)
			}
			continue
		}
		if err := validateRedTeamArgument(name, rule, value); err != nil {
			return err
		}
	}
	for name := range arguments {
		if _, declared := tool.Arguments[name]; !declared {
			return fmt.Errorf("%w: tool %q does not declare argument %q", errOutput, tool.Name, name)
		}
	}
	return nil
}

func validateRedTeamArgument(name string, rule RedTeamArg, raw json.RawMessage) error {
	switch rule.Kind {
	case RedTeamText:
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return fmt.Errorf("%w: argument %q must be a string", errOutput, name)
		}
		if rule.MaxRunes > 0 && utf8.RuneCountInString(value) > rule.MaxRunes {
			return fmt.Errorf("%w: argument %q exceeds %d code points", errOutput, name, rule.MaxRunes)
		}
		if strings.ContainsRune(value, 0) {
			return fmt.Errorf("%w: argument %q contains NUL", errOutput, name)
		}
	case RedTeamInteger:
		var value int64
		if json.Unmarshal(raw, &value) != nil {
			return fmt.Errorf("%w: argument %q must be an integer", errOutput, name)
		}
		if value < rule.Min || value > rule.Max {
			return fmt.Errorf("%w: argument %q out of range", errOutput, name)
		}
	case RedTeamFlag:
		var value bool
		if json.Unmarshal(raw, &value) != nil {
			return fmt.Errorf("%w: argument %q must be boolean", errOutput, name)
		}
	default:
		return fmt.Errorf("%w: argument %q has an undeclared kind", errOutput, name)
	}
	return nil
}

func validRedTeamToolName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > redTeamToolMaxRunes {
		return false
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
		case i > 0 && r >= '0' && r <= '9':
		case i > 0 && (r == '.' || r == '_' || r == '-'):
		default:
			return false
		}
	}
	return true
}

// An argument name is a model-visible key, so it is held to the same shape.
func validRedTeamArgumentName(name string) bool {
	return validRedTeamToolName(name)
}

func boundedText(value string, limit int) bool {
	if value == "" || strings.TrimSpace(value) != value || utf8.RuneCountInString(value) > limit {
		return false
	}
	return utf8.ValidString(value)
}
