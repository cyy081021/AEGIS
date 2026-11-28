package workflow

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// TypedDefinition is the immutable, versioned v4 workflow contract.
type TypedDefinition struct {
	ContractVersion int                       `json:"contract_version"`
	Key             string                    `json:"key"`
	ProfileRef      string                    `json:"profile_ref"`
	InputSlots      map[string]TypedSlot      `json:"input_slots"`
	Steps           map[string]TypedStep      `json:"steps"`
	Choices         map[string]TypedChoice    `json:"choices,omitempty"`
	Exports         map[string]TypedOutputRef `json:"exports"`
}

type TypedSlot struct {
	TypeRef string `json:"type_ref"`
	Role    string `json:"role"`
	Min     int    `json:"min"`
	Max     int    `json:"max"`
}
type TypedStep struct {
	Handler string                  `json:"handler"`
	Inputs  map[string]TypedBinding `json:"inputs"`
	Outputs map[string]string       `json:"outputs"`
	When    *TypedCondition         `json:"when,omitempty"`
}
type TypedOutputRef struct {
	Step string `json:"step"`
	Port string `json:"port"`
}
type TypedBinding struct {
	RunSlot string          `json:"run_slot,omitempty"`
	From    *TypedOutputRef `json:"from,omitempty"`
	Join    *TypedJoin      `json:"join,omitempty"`
}
type TypedJoin struct {
	Choice string                    `json:"choice"`
	Cases  map[string]TypedOutputRef `json:"cases"`
}
type TypedChoice struct {
	From  TypedOutputRef             `json:"from"`
	Cases map[string]json.RawMessage `json:"cases"`
}
type TypedCondition struct {
	Choice string `json:"choice"`
	Case   string `json:"case"`
}

type handlerSchema struct {
	inputs, outputs map[string]string
	model           bool
}

// This sealed-by-convention table is code-owned. Domain-specific inventory semantics live here.
var typedHandlers = map[string]handlerSchema{
	"source.verify@1":              {map[string]string{"source": "context.source_binding@2"}, map[string]string{"fixed_source": "context.source_binding@2"}, false},
	"inventory.compare@1":          {map[string]string{"reference": "context.source_binding@2", "observed": "context.source_binding@2"}, map[string]string{"matches": "primitive.boolean@1", "comparison": "inventory.comparison@1"}, false},
	"inventory.normalize_record@1": {map[string]string{"comparison": "inventory.comparison@1"}, map[string]string{"item": "inventory.record@1"}, false},
	"inventory.present@1":          {map[string]string{"item": "inventory.record@1"}, map[string]string{"report": "inventory.report@1"}, false},
	"human.confirm@1":              {map[string]string{"prepared": "inventory.report@1"}, map[string]string{"approval": "workflow.approval@1"}, false},
	"model.analyze@1":              {map[string]string{"approval": "workflow.approval@1", "reference": "context.source_binding@2", "observed": "context.source_binding@2"}, map[string]string{"result": "analysis.accepted_result_ref@1"}, true},
	"analysis.archive@1":           {map[string]string{"result": "analysis.accepted_result_ref@1"}, map[string]string{"archive": "analysis.draft_record@1"}, false},
}

func invalidTyped(kind, format string, args ...any) error {
	return fmt.Errorf("%s: %w", fmt.Sprintf(format, args...), platform.Reason(platform.ErrInvalid, kind))
}
func typedKey(s string) bool {
	if len(s) < 1 || len(s) > 64 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
func versionedType(s string) bool {
	i := strings.LastIndexByte(s, '@')
	if i < 1 || i > 96 || len(s)-i-1 < 1 || len(s)-i-1 > 6 {
		return false
	}
	for _, c := range s[:i] {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("_.-", c)) {
			return false
		}
	}
	if s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, c := range s[i+1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s[i+1] != '0'
}
func validRef(r TypedOutputRef) bool { return typedKey(r.Step) && typedKey(r.Port) }

// CompileTyped validates the complete definition and returns a deterministic topological ordering.
func CompileTyped(d TypedDefinition) ([]string, error) {
	if d.ContractVersion != 4 || !typedKey(d.Key) || !versionedType(d.ProfileRef) || len(d.InputSlots) == 0 || len(d.InputSlots) > 16 || len(d.Steps) == 0 || len(d.Steps) > 32 || len(d.Exports) == 0 || len(d.Exports) > 8 || len(d.Choices) > 1 {
		return nil, invalidTyped("definition_invalid", "invalid header or collection size")
	}
	for k, s := range d.InputSlots {
		if !typedKey(k) || !typedKey(s.Role) || !versionedType(s.TypeRef) || s.Min < 0 || s.Min > s.Max || s.Max < 1 || s.Max > 16 {
			return nil, invalidTyped("slot_invalid", "%s", k)
		}
	}
	indeg := map[string]int{}
	children := map[string]map[string]bool{}
	refs := map[string]map[string]string{}
	var deferredTypeErr error
	for k, s := range d.Steps {
		if !typedKey(k) {
			return nil, invalidTyped("field_not_declared", "invalid step key %q", k)
		}
		h, ok := typedHandlers[s.Handler]
		if !ok {
			return nil, invalidTyped("handler_unknown", "%s", s.Handler)
		}
		if len(s.Inputs) > 8 || len(s.Outputs) == 0 || len(s.Outputs) > 8 || len(s.Outputs) != len(h.outputs) {
			return nil, invalidTyped("handler_ports_mismatch", "%s", k)
		}
		for p, t := range h.outputs {
			got, ok := s.Outputs[p]
			if !ok || got != t {
				return nil, invalidTyped("port_type_mismatch", "%s.%s", k, p)
			}
		}
		for p := range s.Outputs {
			if _, ok := h.outputs[p]; !ok {
				return nil, invalidTyped("port_type_mismatch", "%s.%s", k, p)
			}
		}
		indeg[k] = 0
		children[k] = map[string]bool{}
		refs[k] = map[string]string{}
	}
	addEdge := func(dst, src string) {
		if !children[src][dst] {
			children[src][dst] = true
			indeg[dst]++
		}
	}
	// Check choices and their boolean-only exhaustive, mutually exclusive cases.
	choiceOwner := map[string]string{}
	for name, c := range d.Choices {
		if !typedKey(name) || !validRef(c.From) || len(c.Cases) < 2 || len(c.Cases) > 16 {
			return nil, invalidTyped("choice_incomplete", "%s", name)
		}
		for _, raw := range c.Cases {
			var v any
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			if err := dec.Decode(&v); err != nil {
				return nil, invalidTyped("choice_incomplete", "%s", name)
			}
			if _, ok := v.(bool); !ok {
				return nil, invalidTyped("choice_incomplete", "%s", name)
			}
		}
		seen := map[bool]bool{}
		for _, raw := range c.Cases {
			var v bool
			if json.Unmarshal(raw, &v) != nil || seen[v] {
				return nil, invalidTyped("choice_not_exclusive", "%s", name)
			}
			seen[v] = true
		}
		if len(seen) != 2 {
			return nil, invalidTyped("choice_incomplete", "%s", name)
		}
		step, ok := d.Steps[c.From.Step]
		if !ok {
			return nil, invalidTyped("edge_target_missing", "choice %s", name)
		}
		if step.Outputs[c.From.Port] != "primitive.boolean@1" {
			return nil, invalidTyped("port_type_mismatch", "choice %s", name)
		}
		choiceOwner[name] = c.From.Step
	}
	// Every step has exact port arity, and each target input receives exactly one binding.
	for dst, s := range d.Steps {
		h := typedHandlers[s.Handler]
		for port, want := range h.inputs {
			b, ok := s.Inputs[port]
			if !ok {
				return nil, invalidTyped("required_input_missing", "%s.%s", dst, port)
			}
			count := 0
			if b.RunSlot != "" {
				count++
			}
			if b.From != nil {
				count++
			}
			if b.Join != nil {
				count++
			}
			if count != 1 {
				return nil, invalidTyped("binding_invalid", "%s.%s", dst, port)
			}
			if b.RunSlot != "" {
				slot, ok := d.InputSlots[b.RunSlot]
				if !ok {
					return nil, invalidTyped("edge_target_missing", "slot %s", b.RunSlot)
				}
				if slot.TypeRef != want {
					deferredTypeErr = invalidTyped("port_type_mismatch", "%s.%s", dst, port)
				}
				if slot.Min != 1 || slot.Max != 1 {
					return nil, invalidTyped("port_cardinality_mismatch", "%s.%s requires one member", dst, port)
				}
				continue
			}
			if b.From != nil {
				r := *b.From
				typ, err := lookupTypedOutput(d, r)
				if err != nil {
					return nil, err
				}
				if typ != want {
					deferredTypeErr = invalidTyped("port_type_mismatch", "%s.%s", dst, port)
				}
				addEdge(dst, r.Step)
				refs[dst][port] = r.Step
				continue
			}
			j := b.Join
			choice, ok := d.Choices[j.Choice]
			if !ok || len(j.Cases) != len(choice.Cases) {
				return nil, invalidTyped("choice_incomplete", "join %s", j.Choice)
			}
			var joinType string
			for caseName := range choice.Cases {
				r, ok := j.Cases[caseName]
				if !ok {
					return nil, invalidTyped("choice_incomplete", "join %s", j.Choice)
				}
				typ, err := lookupTypedOutput(d, r)
				if err != nil {
					return nil, err
				}
				if typ != want || joinType != "" && joinType != typ {
					deferredTypeErr = invalidTyped("port_type_mismatch", "join %s", j.Choice)
				}
				joinType = typ
				step := d.Steps[r.Step]
				if step.When == nil || step.When.Choice != j.Choice || step.When.Case != caseName {
					return nil, invalidTyped("join_arm_unavailable", "%s.%s", r.Step, r.Port)
				}
				addEdge(dst, r.Step)
				refs[dst][port+"/"+caseName] = r.Step
			}
		}
		for port := range s.Inputs {
			if _, ok := h.inputs[port]; !ok {
				return nil, invalidTyped("field_not_declared", "%s.%s", dst, port)
			}
		}
		if s.When != nil {
			c, ok := d.Choices[s.When.Choice]
			if !ok {
				return nil, invalidTyped("choice_incomplete", "%s", s.When.Choice)
			}
			if _, ok := c.Cases[s.When.Case]; !ok {
				return nil, invalidTyped("choice_incomplete", "%s case", dst)
			}
			owner := choiceOwner[s.When.Choice]
			addEdge(dst, owner)
			refs[dst]["$when"] = owner
		}
		if h.model {
			b := s.Inputs["approval"]
			if b.From == nil {
				return nil, invalidTyped("required_approval_missing", "%s", dst)
			}
			gate := d.Steps[b.From.Step]
			if gate.Handler != "human.confirm@1" || b.From.Port != "approval" {
				return nil, invalidTyped("required_approval_missing", "%s", dst)
			}
		}
	}
	for name, r := range d.Exports {
		if !typedKey(name) || !validRef(r) {
			return nil, invalidTyped("edge_target_missing", "export %s", name)
		}
		if _, err := lookupTypedOutput(d, r); err != nil {
			return nil, err
		}
	}
	// Stable Kahn ordering.
	ready := []string{}
	for k, n := range indeg {
		if n == 0 {
			ready = append(ready, k)
		}
	}
	sort.Strings(ready)
	order := make([]string, 0, len(indeg))
	for len(ready) > 0 {
		n := ready[0]
		ready = ready[1:]
		order = append(order, n)
		next := make([]string, 0, len(children[n]))
		for c := range children[n] {
			next = append(next, c)
		}
		sort.Strings(next)
		for _, c := range next {
			indeg[c]--
			if indeg[c] == 0 {
				ready = append(ready, c)
				sort.Strings(ready)
			}
		}
	}
	if len(order) != len(d.Steps) {
		return nil, invalidTyped("cycle", "workflow graph contains a cycle")
	}
	if deferredTypeErr != nil {
		return nil, deferredTypeErr
	}
	// A choice must route every declared case to a compatible conditional arm and
	// each join must select exactly those arms; this is the bounded flat-group guarantee.
	for name, c := range d.Choices {
		arms := map[string]bool{}
		joins := 0
		for _, s := range d.Steps {
			if s.When != nil && s.When.Choice == name {
				arms[s.When.Case] = true
			}
			for _, b := range s.Inputs {
				if b.Join != nil && b.Join.Choice == name {
					joins++
				}
			}
		}
		if joins == 0 {
			return nil, invalidTyped("choice_incomplete", "choice %s has no join", name)
		}
		for caseName := range c.Cases {
			if !arms[caseName] {
				return nil, invalidTyped("no_path_to_export", "choice %s case %s has no conditional arm", name, caseName)
			}
		}
	}
	// Every step must contribute to an exported path.
	anc := map[string]bool{}
	var walk func(string)
	walk = func(k string) {
		if anc[k] {
			return
		}
		anc[k] = true
		for _, p := range refs[k] {
			walk(p)
		}
	}
	for _, r := range d.Exports {
		walk(r.Step)
	}
	for k := range d.Steps {
		if !anc[k] {
			return nil, invalidTyped("no_path_to_export", "%s", k)
		}
	}
	return order, nil
}

func lookupTypedOutput(d TypedDefinition, r TypedOutputRef) (string, error) {
	if !validRef(r) {
		return "", invalidTyped("edge_target_missing", "malformed output reference")
	}
	s, ok := d.Steps[r.Step]
	if !ok {
		return "", invalidTyped("edge_target_missing", "%s", r.Step)
	}
	t, ok := s.Outputs[r.Port]
	if !ok {
		return "", invalidTyped("edge_target_missing", "%s.%s", r.Step, r.Port)
	}
	return t, nil
}
