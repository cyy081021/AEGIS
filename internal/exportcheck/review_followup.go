package exportcheck

import (
	"context"
	"database/sql"
	"slices"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

// ReviewFollowup describes one subsequent decision in a fixed-input study.
// References here belong only to that decision's recommendation. They do not
// say the observation caused a change of mind or prove a model statement.
type ReviewFollowup struct {
	InvocationID     int64  `json:"invocation_id,string"`
	SnapshotID       int64  `json:"snapshot_id,string"`
	OutputIndex      int    `json:"output_index"`
	InputIndex       int    `json:"input_index,omitempty"`
	OutputReferenced bool   `json:"output_referenced"`
	InputReferenced  bool   `json:"input_referenced"`
	Action           string `json:"action"`
	Judgment         string `json:"judgment"`
}

// Use the same owner, membership generation and transaction as ReadReviewBrief.
// The order of the checkpoint identifies only a candidate followup. Reconstruct
// the actual delivery before relating any invocation to a measured result.
func (s *Service) linkReviewFollowups(ctx context.Context, tx *sql.Tx, r run, records []ReviewAction) error {
	for i, a := range r.Actions {
		record := &records[i]
		for _, input := range a.Inputs {
			if input.Kind == "artifact" && isExperimentOperand(input.Role) {
				record.Input = &input
				break
			}
		}
		next, ok := r.nextReviewDecision(a)
		if !ok {
			continue
		}
		sources, err := s.Conversation.DeliveredFixedCitations(ctx, tx, r.project, r.ConversationID, next.ID, next.Snapshot)
		if err != nil {
			if unavailableReviewSource(err) {
				continue // No reconstructed bytes, no claim of delivery.
			}
			return err
		}
		record.Followup = measuredFollowup(a, record.Input, next, sources)
	}
	return nil
}

func (r run) nextReviewDecision(a Action) (Round, bool) {
	if a.State != "observed" || a.InvocationID <= 0 || a.ExecutionID <= 0 ||
		a.Observation == nil || a.Observation.ObservationID <= 0 {
		return Round{}, false
	}
	for i, turn := range r.Invocations {
		if turn.ID != a.InvocationID || i+1 == len(r.Invocations) {
			continue
		}
		next := r.Invocations[i+1]
		if r.ConversationID <= 0 || turn.conversation(r.ConversationID) != r.ConversationID ||
			next.conversation(r.ConversationID) != r.ConversationID || turn.Delegation != 0 || next.Delegation != 0 ||
			turn.State != "succeeded" || turn.Action != a.Control || next.State != "succeeded" ||
			next.ID <= 0 || next.ID == turn.ID || next.Snapshot <= 0 || next.Action == "" || next.Judgment == "" {
			return Round{}, false
		}
		return next, true
	}
	return Round{}, false
}

func measuredIndices(a Action, input *contextmanager.ArtifactBinding, role string, sources []contextmanager.ResearchCitation) (int, int) {
	var outputIndex, inputIndex int
	for _, entry := range sources {
		s := entry.Source
		if entry.Index < 1 || s.Range == nil || s.Range.Start != 0 || s.Range.End != s.ByteLength ||
			s.ByteLength < 1 || int64(len(s.Content)) != s.ByteLength || s.OriginalSHA256 != s.ExcerptSHA256 ||
			s.ExcerptSHA256 != workflow.SHA256(s.Content) {
			continue
		}
		source := ReviewSource{Kind: s.Kind, ID: s.ID, Version: s.Version, Role: s.Role, Range: s.Range,
			Output: s.Output, Representation: s.Representation, ExcerptSHA256: s.ExcerptSHA256}
		if source.matchesActionOutput(a) {
			if outputIndex != 0 {
				return 0, 0
			}
			outputIndex = entry.Index
		}
		if input != nil && s.Role == role && source.matchesInput(*input) {
			if inputIndex != 0 {
				return 0, 0
			}
			inputIndex = entry.Index
		}
	}
	return inputIndex, outputIndex
}

func measuredFollowup(a Action, input *contextmanager.ArtifactBinding, next Round, sources []contextmanager.ResearchCitation) *ReviewFollowup {
	inputIndex, outputIndex := measuredIndices(a, input, a.Control+"-input", sources)
	if outputIndex == 0 {
		return nil
	}
	return &ReviewFollowup{
		InvocationID: next.ID, SnapshotID: next.Snapshot, Action: next.Action, Judgment: next.Judgment,
		OutputIndex: outputIndex, InputIndex: inputIndex,
		OutputReferenced: slices.Contains(next.References, outputIndex),
		InputReferenced:  inputIndex > 0 && slices.Contains(next.References, inputIndex),
	}
}
