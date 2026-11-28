package contextmanager

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// ReadExperimentContext assembles a read-only projection for an action already
// authorized and selected by its state owner. It does not discover executions
// across runs. The caller remains responsible for action-to-execution admission.
func ReadExperimentContext(ctx context.Context, tx *sql.Tx, project int64, blobs artifact.Store,
	fixed FixedSnapshot, run ExperimentContextRun, policy []ExperimentDelivery) (ExperimentContextRun, error) {
	if _, err := platform.MemberEpoch(ctx, tx, project, platform.Actor(ctx), "editor"); err != nil {
		return run, err
	}
	if len(policy) > 32 || run.ExecutionID < 0 || run.Members != nil || run.Environment != nil || run.ExitCode != nil {
		return run, platform.ErrInvalid
	}
	run.Members = []ExperimentMember{}
	if run.ExecutionID == 0 {
		for _, rule := range policy {
			if !validExperimentDelivery(rule) || (rule.SourceRole != "" && experimentSource(fixed, rule.SourceRole) != nil) {
				return run, evidenceIntegrity("invalid_experiment_member")
			}
			reason := "not_run"
			if run.State == "unknown" {
				reason = "outcome_unknown"
			}
			run.Members = append(run.Members, ExperimentMember{ExperimentDelivery: rule, Missing: reason})
		}
		return run, nil
	}

	var exit sql.NullInt32
	var observedState string
	var stdoutTruncated, stderrTruncated bool
	env := &EnvironmentPin{}
	err := tx.QueryRowContext(ctx, `SELECT e.state,e.exit_code,v.id,v.tool_version,v.digest,v.runtime_os,v.arch,
		coalesce((a.manifest->>'stdout_truncated')::boolean,false),
		coalesce((a.manifest->>'stderr_truncated')::boolean,false)
		FROM executions e JOIN execution_environments v ON v.id=e.environment_id
		LEFT JOIN execution_fixture_attestations a ON (a.project_id,a.execution_id)=(e.project_id,e.id)
		WHERE e.project_id=$1 AND e.id=$2 AND e.actor=$3 FOR SHARE OF e`,
		project, run.ExecutionID, platform.Actor(ctx)).
		Scan(&observedState, &exit, &env.ID, &env.ToolVersion, &env.Digest, &env.OS, &env.Arch, &stdoutTruncated, &stderrTruncated)
	if errors.Is(err, sql.ErrNoRows) {
		return run, evidenceIntegrity("experiment_execution_not_available")
	}
	if err != nil {
		return run, err
	}
	if observedState == "interrupted" {
		observedState = "unknown"
	}
	if observedState == "cancel_requested" {
		observedState = "running"
	}
	if run.State != observedState {
		return run, evidenceIntegrity("experiment_execution_state_changed")
	}
	run.Environment = env
	if exit.Valid {
		value := int(exit.Int32)
		run.ExitCode = &value
	}
	for i, rule := range policy {
		if !validExperimentDelivery(rule) {
			return run, evidenceIntegrity("invalid_experiment_member")
		}
		member, err := readExperimentMember(ctx, tx, project, blobs, fixed, run, rule, i)
		if err != nil {
			return run, err
		}
		member.Truncated = member.Source != nil && rule.Direction == "output" &&
			((rule.Role == "stdout" && stdoutTruncated) || (rule.Role == "stderr" && stderrTruncated))
		run.Members = append(run.Members, member)
	}
	if run.Observation != nil {
		if err := checkExperimentObservation(ctx, tx, project, fixed, run); err != nil {
			return run, err
		}
	}
	return run, nil
}

func readExperimentMember(ctx context.Context, tx *sql.Tx, project int64, blobs artifact.Store,
	fixed FixedSnapshot, run ExperimentContextRun, rule ExperimentDelivery, index int) (ExperimentMember, error) {
	member := ExperimentMember{ExperimentDelivery: rule}
	kind, table := "artifact", "execution_input_members"
	if rule.Direction == "output" {
		kind, table = "execution_output", "execution_output_members"
	}
	// table is selected from the two static catalog table names above.
	row := tx.QueryRowContext(ctx, `SELECT m.artifact_id,m.artifact_version,encode(v.sha256,'hex'),
		coalesce(b.byte_length,octet_length(v.content)) FROM `+table+` m
		JOIN artifact_versions v ON (v.project_id,v.artifact_id,v.version)=(m.project_id,m.artifact_id,m.artifact_version)
		LEFT JOIN artifact_blob_versions b ON (b.project_id,b.artifact_id,b.version)=(v.project_id,v.artifact_id,v.version)
		WHERE (m.project_id,m.execution_id,m.role,m.ordinal)=($1,$2,$3,$4)`, project, run.ExecutionID, rule.Role, rule.Ordinal)
	pin := FixedSourceV2{Kind: kind, Origin: "explicit", Role: fmt.Sprintf("experiment-member-%d", index+1), Representation: "metadata"}
	selected := experimentSource(fixed, rule.SourceRole)
	if err := row.Scan(&pin.ID, &pin.Version, &pin.OriginalSHA256, &member.ByteLength); errors.Is(err, sql.ErrNoRows) {
		if selected != nil {
			return member, evidenceIntegrity("unrecorded_experiment_member")
		}
		member.Missing = "not_recorded"
		if run.State == "unknown" {
			member.Missing = "outcome_unknown"
		}
		return member, nil
	} else if err != nil {
		return member, err
	}
	if input := rule.AdmittedInput; input != nil &&
		(pin.ID != input.ID || pin.Version != input.Version || pin.OriginalSHA256 != input.SHA256) {
		return member, evidenceIntegrity("experiment_admitted_input_mismatch")
	}
	if selected == nil {
		// A locator is also evidence. Verify the complete original through the
		// existing Store; metadata rendering itself reads no body into the prompt.
		resolved, err := resolveTyped(ctx, tx, project, pin, blobs)
		if err != nil {
			return member, err
		}
		selected = &resolved
	}
	if pin.Kind != selected.Kind || pin.ID != selected.ID || pin.Version != selected.Version ||
		pin.OriginalSHA256 != selected.OriginalSHA256 || member.ByteLength != selected.ByteLength {
		return member, evidenceIntegrity("experiment_member_identity_mismatch")
	}
	if rule.Direction == "output" &&
		(selected.Output == nil || *selected.Output != (FixedOutputRef{ExecutionID: run.ExecutionID, Role: rule.Role, Ordinal: rule.Ordinal})) {
		return member, evidenceIntegrity("experiment_member_execution_mismatch")
	}
	member.Source = &selected.FixedSourceV2
	return member, nil
}

func experimentSource(fixed FixedSnapshot, role string) *ResolvedFixedSource {
	for i := range fixed.TypedSources {
		if fixed.TypedSources[i].Role == role {
			return &fixed.TypedSources[i]
		}
	}
	return nil
}

func checkExperimentObservation(ctx context.Context, tx *sql.Tx, project int64, fixed FixedSnapshot, run ExperimentContextRun) error {
	observation := experimentSource(fixed, run.ObservationRole)
	if observation == nil || observation.Kind != "observation" || *run.Observation != (ResearchRecordRef{
		Kind: "observation", ID: fmt.Sprint(observation.ID), Revision: observation.Version,
	}) {
		return evidenceIntegrity("experiment_observation_mismatch")
	}
	var recorded bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM research_output_evidence
		WHERE (project_id,execution_id,observation_id,observation_version)=($1,$2,$3,$4))`,
		project, run.ExecutionID, observation.ID, observation.Version).Scan(&recorded)
	if err == nil && !recorded {
		err = evidenceIntegrity("experiment_observation_mismatch")
	}
	return err
}
