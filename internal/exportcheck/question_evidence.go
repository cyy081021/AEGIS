package exportcheck

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

type questionCitation struct {
	index int
	ref   question.EvidenceRef
}

// Match a committed observation to the bytes delivered in this invocation.
// The observation text and its parent stdout are independently hashed.
func observationEvidence(r run, turn Round, delivered []contextmanager.ResearchCitation) ([]questionCitation, error) {
	var result []questionCitation
	for _, action := range r.Actions {
		o := action.Observation
		if o == nil {
			continue
		}
		if action.State != "observed" || o.ObservationID <= 0 {
			return nil, platform.Reason(platform.ErrConflict, "ledger_observation_uncommitted")
		}
		found := false
		for _, entry := range delivered {
			s := entry.Source
			if s.Kind != "observation" || s.ID != o.ObservationID {
				continue
			}
			if found || entry.Index < 1 || s.Version != 1 || s.Range == nil || s.Range.Start < 0 ||
				s.Range.End <= s.Range.Start || s.Range.End > int64(len(o.Label)) || s.Representation != "original_excerpt" ||
				s.OriginalSHA256 != workflow.SHA256(o.Label) || s.Content != o.Label[s.Range.Start:s.Range.End] ||
				s.ExcerptSHA256 != workflow.SHA256(s.Content) || len(s.Lineage) != 1 {
				return nil, platform.Reason(platform.ErrConflict, "ledger_observation_identity_mismatch")
			}
			parent := s.Lineage[0]
			if parent.Kind != "artifact" || parent.ID != o.ArtifactID || parent.Version != o.ArtifactVersion || parent.SHA256 != o.SHA256 {
				return nil, platform.Reason(platform.ErrConflict, "ledger_observation_parent_mismatch")
			}
			ref := question.EvidenceRef{Kind: s.Kind, ID: s.ID, Version: s.Version,
				SHA256: s.OriginalSHA256, ExcerptSHA256: s.ExcerptSHA256, Offset: s.Range.Start, Length: s.Range.End - s.Range.Start,
				ProjectID: r.project, RunID: r.id, SnapshotID: turn.Snapshot, InvocationID: turn.ID}
			if err := ref.Validate(); err != nil {
				return nil, err
			}
			result = append(result, questionCitation{entry.Index, ref})
			found = true
		}
		if !found {
			return nil, platform.Reason(platform.ErrConflict, "ledger_observation_not_delivered")
		}
	}
	return result, nil
}

// The existing v1 wire contracts use strings. A decimal citation addresses
// this one invocation. Old display labels must resolve in the same table.
func resolveQuestionCitation(items []questionCitation, locator string) (*question.EvidenceRef, []question.EvidenceRef, error) {
	refs := make([]question.EvidenceRef, 0, len(items))
	var matched *question.EvidenceRef
	for _, item := range items {
		refs = append(refs, item.ref)
		if locator != strconv.Itoa(item.index) && locator != observationLabel(item.ref.ID) {
			continue
		}
		if matched != nil {
			return nil, nil, platform.Reason(platform.ErrConflict, "ledger_ambiguous_citation")
		}
		ref := item.ref
		matched = &ref
	}
	if matched == nil {
		return nil, nil, platform.Reason(platform.ErrInvalid, "ledger_citation_not_delivered")
	}
	return matched, refs, nil
}

func observationLabel(id int64) string { return "obs:" + strconv.FormatInt(id, 10) }

// Existing result consumers call this only when writing a question or a
// check. Source validation, authorization and the ledger write share one tx.
func (s *Service) writeQuestionDecision(ctx context.Context, r *run, profile string, raw json.RawMessage) (question.Question, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return question.Question{}, err
	}
	defer tx.Rollback()
	current, err := loadResearchRun(ctx, tx, r.project, r.id)
	if err != nil {
		return question.Question{}, err
	}
	if current.revision != r.revision || current.state != "awaiting_model" || len(current.Invocations) == 0 {
		return question.Question{}, platform.ErrConflict
	}
	turn := current.Invocations[len(current.Invocations)-1]
	if len(r.Invocations) == 0 || turn.ID != r.Invocations[len(r.Invocations)-1].ID || turn.Snapshot != current.CurrentSnapshot {
		return question.Question{}, platform.ErrConflict
	}
	delivered, err := s.Conversation.DeliveredFixedCitations(ctx, tx, r.project, current.ConversationID, turn.ID, turn.Snapshot)
	if err != nil {
		return question.Question{}, err
	}
	current.questionSources, err = observationEvidence(current, turn, delivered)
	if err != nil {
		return question.Question{}, err
	}
	current.ledger, err = loadLedger(ctx, tx, r.project, r.id)
	if err != nil {
		return question.Question{}, err
	}
	// A committed ledger transaction may survive an interrupted run checkpoint.
	// Only the immutable receipt from the same invocation can satisfy a retry.
	for _, event := range current.ledger.Events() {
		if event.EvidenceRef == nil || event.EvidenceRef.InvocationID != turn.ID {
			continue
		}
		if (profile == agentruntime.QuestionProposal && event.Kind == question.EventRaised) ||
			(profile == agentruntime.QuestionCheck && event.Kind == question.EventChecked) {
			q, ok := current.ledger.Get(event.QuestionKey)
			if !ok {
				return question.Question{}, platform.ErrConflict
			}
			r.ledger = current.ledger
			return q, nil
		}
	}
	var q question.Question
	switch profile {
	case agentruntime.QuestionProposal:
		q, _, err = admitQuestion(current, raw)
	case agentruntime.QuestionCheck:
		q, _, err = recordQuestionCheck(current, raw)
	default:
		return question.Question{}, platform.ErrInvalid
	}
	if err != nil {
		return question.Question{}, err
	}
	if q.Key != "" {
		if err = saveLedger(ctx, tx, r.project, r.id, current.ledger); err != nil {
			return question.Question{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return question.Question{}, err
	}
	r.ledger = current.ledger
	return q, nil
}
