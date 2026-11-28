package workflow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"

	"github.com/cyy081021/AEGIS/internal/platform"
)

type typedStepState struct {
	coreStep
	outputs map[string]json.RawMessage
}

type typedState struct {
	def            TypedDefinition
	order          []string
	members        map[string][]typedMember
	snapshotID     int64
	snapshotDigest string
	steps          map[string]typedStepState
	selected       map[string]string
}

func loadTypedState(ctx context.Context, tx *sql.Tx, p, run int64) (typedState, error) {
	var s typedState
	var raw, bindings []byte
	err := tx.QueryRowContext(ctx, `SELECT v.steps, b.snapshot_id,b.snapshot_digest,t.bindings
		FROM workflow_runs r
		JOIN workflow_definition_versions v ON (v.project_id,v.definition_id,v.version)=(r.project_id,r.definition_id,r.definition_version)
		JOIN workflow_context_runs b ON (b.project_id,b.run_id)=(r.project_id,r.id)
		JOIN workflow_typed_inputs t ON (t.project_id,t.run_id)=(r.project_id,r.id)
		WHERE r.project_id=$1 AND r.id=$2 AND v.contract_version=4`, p, run).Scan(&raw, &s.snapshotID, &s.snapshotDigest, &bindings)
	if err != nil {
		return s, err
	}
	if err = json.Unmarshal(raw, &s.def); err != nil {
		return s, err
	}
	if s.order, err = CompileTyped(s.def); err != nil {
		return s, err
	}
	if err = json.Unmarshal(bindings, &s.members); err != nil {
		return s, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT s.step_key,s.kind,s.state,s.generation,s.current_attempt,s.revision,c.outputs
		FROM workflow_steps s
		LEFT JOIN workflow_step_attempts a ON (a.project_id,a.run_id,a.step_key,a.attempt,a.step_generation)=(s.project_id,s.run_id,s.step_key,s.current_attempt,s.generation) AND a.state='succeeded'
		LEFT JOIN workflow_checkpoints c ON (c.project_id,c.run_id,c.step_key,c.attempt)=(a.project_id,a.run_id,a.step_key,a.attempt)
		WHERE s.project_id=$1 AND s.run_id=$2`, p, run)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	s.steps = map[string]typedStepState{}
	for rows.Next() {
		var row typedStepState
		var out []byte
		if err = rows.Scan(&row.key, &row.kind, &row.state, &row.generation, &row.attempt, &row.revision, &out); err != nil {
			return s, err
		}
		if out != nil {
			if err = json.Unmarshal(out, &row.outputs); err != nil {
				return s, err
			}
		}
		s.steps[row.key] = row
	}
	if err = rows.Err(); err != nil {
		return s, err
	}
	if err = rows.Close(); err != nil {
		return s, err
	}
	if len(s.steps) != len(s.order) {
		return s, platform.Reason(platform.ErrConflict, "typed_steps_changed")
	}
	for key, step := range s.def.Steps {
		if s.steps[key].kind != step.Handler {
			return s, platform.Reason(platform.ErrConflict, "typed_steps_changed")
		}
	}
	s.selected = map[string]string{}
	for key, choice := range s.def.Choices {
		var selection, step, port string
		var attempt int64
		var raw json.RawMessage
		err = tx.QueryRowContext(ctx, `SELECT case_key,predicate_step,predicate_attempt,predicate_port,predicate_value
			FROM workflow_choice_decisions WHERE project_id=$1 AND run_id=$2 AND choice_key=$3`, p, run, key).Scan(&selection, &step, &attempt, &port, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return s, err
		}
		value, ok, err := s.value(choice.From)
		if err != nil || !ok || choice.From.Step != step || choice.From.Port != port || s.steps[step].attempt != attempt ||
			!bytes.Equal(raw, value) || !bytes.Equal(raw, choice.Cases[selection]) {
			return s, platform.Reason(platform.ErrConflict, "predicate_invalid")
		}
		s.selected[key] = selection
	}
	return s, nil
}

func (s typedState) value(ref TypedOutputRef) (json.RawMessage, bool, error) {
	row := s.steps[ref.Step]
	if row.state != "succeeded" {
		return nil, false, nil
	}
	out := row.outputs[ref.Port]
	if len(out) == 0 || string(out) == "null" {
		return nil, false, platform.Reason(platform.ErrConflict, "missing_valid_checkpoint")
	}
	return out, true, nil
}

func (s typedState) inputs(step TypedStep) (map[string]json.RawMessage, bool, error) {
	out := make(map[string]json.RawMessage, len(step.Inputs))
	for port, b := range step.Inputs {
		if b.RunSlot != "" {
			members := s.members[b.RunSlot]
			if len(members) != 1 {
				return nil, false, platform.Reason(platform.ErrInvalid, "required_input_missing")
			}
			raw, err := json.Marshal(members[0])
			if err != nil {
				return nil, false, err
			}
			out[port] = raw
			continue
		}
		ref := b.From
		if b.Join != nil {
			choice, ok := s.selected[b.Join.Choice]
			if !ok {
				return nil, false, nil
			}
			src, ok := b.Join.Cases[choice]
			if !ok {
				return nil, false, platform.Reason(platform.ErrConflict, "join_case_missing")
			}
			ref = &src
		}
		if ref == nil {
			return nil, false, platform.ErrInvalid
		}
		value, ready, err := s.value(*ref)
		if err != nil || !ready {
			return nil, false, err
		}
		out[port] = value
	}
	return out, true, nil
}

func (s typedState) inputDigest(step TypedStep, values map[string]json.RawMessage) (string, error) {
	type source struct {
		Port                string
		Ref                 TypedOutputRef
		Attempt, Generation int64
	}
	refs := []source{}
	for name, b := range step.Inputs {
		ref := b.From
		if b.Join != nil {
			r := b.Join.Cases[s.selected[b.Join.Choice]]
			ref = &r
		}
		if ref != nil {
			producer := s.steps[ref.Step]
			refs = append(refs, source{name, *ref, producer.attempt, producer.generation})
		}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].Port < refs[j].Port })
	return fingerprint([]any{s.snapshotDigest, refs, values})
}
