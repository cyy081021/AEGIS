package workflow

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func fixtureTyped(t *testing.T) (TypedDefinition, map[string]any) {
	t.Helper()
	b, err := os.ReadFile("../../integration/fixtures/track_c02/acceptance.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	db, err := json.Marshal(doc["definition"])
	if err != nil {
		t.Fatal(err)
	}
	var d TypedDefinition
	if err = json.Unmarshal(db, &d); err != nil {
		t.Fatal(err)
	}
	return d, doc
}
func cloneTyped(t *testing.T, d TypedDefinition) TypedDefinition {
	t.Helper()
	b, e := json.Marshal(d)
	if e != nil {
		t.Fatal(e)
	}
	var c TypedDefinition
	if e = json.Unmarshal(b, &c); e != nil {
		t.Fatal(e)
	}
	return c
}

func TestCompileTypedFixtureDeterministic(t *testing.T) {
	d, _ := fixtureTyped(t)
	want := []string{"verify_observed", "verify_reference", "compare", "differs_record", "same_record", "selected", "approval", "analyze", "record"}
	a, err := CompileTyped(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(a, ",") != strings.Join(want, ",") {
		t.Fatalf("order %v, want %v", a, want)
	}
	b, err := CompileTyped(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(a, ",") != strings.Join(b, ",") {
		t.Fatalf("nondeterministic order %v vs %v", a, b)
	}
}

func TestCompileTypedAllowsNoChoice(t *testing.T) {
	d, _ := fixtureTyped(t)
	d.Choices = nil
	d.Steps = map[string]TypedStep{}
	d.Steps["selected"] = TypedStep{Handler: "source.verify@1", Inputs: map[string]TypedBinding{"source": {RunSlot: "reference"}}, Outputs: map[string]string{"fixed_source": "context.source_binding@2"}}
	d.Exports = map[string]TypedOutputRef{"source": {Step: "selected", Port: "fixed_source"}}
	if _, err := CompileTyped(d); err != nil {
		t.Fatal(err)
	}
}

func TestCompileTypedDefinitionMutations(t *testing.T) {
	base, _ := fixtureTyped(t)
	tests := []struct {
		name, kind string
		mutate     func(*TypedDefinition)
	}{
		{"WF-02-missing-target-port", "required_input_missing", func(d *TypedDefinition) {
			s := d.Steps["compare"]
			delete(s.Inputs, "observed")
			d.Steps["compare"] = s
		}},
		{"WF-02-wrong-source-type", "port_type_mismatch", func(d *TypedDefinition) {
			s := d.Steps["same_record"]
			r := *s.Inputs["comparison"].From
			r.Port = "matches"
			s.Inputs["comparison"] = TypedBinding{From: &r}
			d.Steps["same_record"] = s
		}},
		{"WF-02-cycle", "cycle", func(d *TypedDefinition) {
			s := d.Steps["verify_reference"]
			r := TypedOutputRef{Step: "compare", Port: "comparison"}
			s.Inputs["source"] = TypedBinding{From: &r}
			d.Steps["verify_reference"] = s
		}},
		{"WF-02-unreachable", "no_path_to_export", func(d *TypedDefinition) {
			d.Steps["unreachable"] = TypedStep{Handler: "source.verify@1", Inputs: map[string]TypedBinding{"source": {RunSlot: "reference"}}, Outputs: map[string]string{"fixed_source": "context.source_binding@2"}}
		}},
		{"WF-02-unknown-source", "edge_target_missing", func(d *TypedDefinition) {
			s := d.Steps["compare"]
			r := *s.Inputs["reference"].From
			r.Step = "missing_node"
			s.Inputs["reference"] = TypedBinding{From: &r}
			d.Steps["compare"] = s
		}},
		{"WF-02-incomplete-choice", "choice_incomplete", func(d *TypedDefinition) {
			c := d.Choices["comparison_route"]
			delete(c.Cases, "differs")
			d.Choices["comparison_route"] = c
		}},
		{"WF-02-crossed-join", "join_arm_unavailable", func(d *TypedDefinition) {
			s := d.Steps["selected"]
			r := s.Inputs["item"]
			r.Join.Cases["same"] = TypedOutputRef{Step: "differs_record", Port: "item"}
			s.Inputs["item"] = r
			d.Steps["selected"] = s
		}},
		{"WF-02-duplicate-predicate", "choice_not_exclusive", func(d *TypedDefinition) {
			c := d.Choices["comparison_route"]
			c.Cases["differs"] = json.RawMessage("true")
			d.Choices["comparison_route"] = c
		}},
		{"WF-02-unapproved-analysis", "required_approval_missing", func(d *TypedDefinition) {
			s := d.Steps["analyze"]
			r := TypedOutputRef{Step: "selected", Port: "report"}
			s.Inputs["approval"] = TypedBinding{From: &r}
			d.Steps["analyze"] = s
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := cloneTyped(t, base)
			tt.mutate(&d)
			_, err := CompileTyped(d)
			if err == nil || !strings.Contains(err.Error(), tt.kind) {
				t.Fatalf("got %v, want kind %s", err, tt.kind)
			}
			if !errorsIsInvalid(err) {
				t.Fatalf("error does not wrap ErrInvalid: %v", err)
			}
		})
	}
}

func TestTypedDefinitionRejectsUndeclaredJSONFields(t *testing.T) {
	_, doc := fixtureTyped(t)
	d := doc["definition"].(map[string]any)
	steps := d["steps"].(map[string]any)
	analyze := steps["analyze"].(map[string]any)
	analyze["command"] = "fixture-only"
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var got TypedDefinition
	if err = dec.Decode(&got); err == nil || !strings.Contains(err.Error(), "command") {
		t.Fatalf("unknown command field accepted: %v", err)
	}
}

func errorsIsInvalid(err error) bool {
	return err != nil && (err == platform.ErrInvalid || strings.Contains(err.Error(), platform.ErrInvalid.Error()))
}
