package exportcheck

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"unicode/utf8"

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
	items, err := observationQuestionSources(r, delivered)
	if err != nil {
		return nil, err
	}
	return bindQuestionEvidence(r, turn, items)
}

func observationQuestionSources(r run, delivered []contextmanager.ResearchCitation) ([]questionCitation, error) {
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
				SHA256: s.OriginalSHA256, ExcerptSHA256: s.ExcerptSHA256, Offset: s.Range.Start, Length: s.Range.End - s.Range.Start}
			if err := ref.ValidateSource(); err != nil {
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

// fixedMaterialEvidence maps only byte-bearing original material/artifact
// citations from this invocation's verified fixed-source delivery. Converted
// text and metadata have different byte coordinates (or no body), so neither
// can ground a persisted exact-byte question reference.
func fixedMaterialEvidence(r run, turn Round, delivered []contextmanager.ResearchCitation) ([]questionCitation, error) {
	items, err := fixedMaterialQuestionSources(delivered)
	if err != nil {
		return nil, err
	}
	return bindQuestionEvidence(r, turn, items)
}

func fixedMaterialQuestionSources(delivered []contextmanager.ResearchCitation) ([]questionCitation, error) {
	var result []questionCitation
	for _, entry := range delivered {
		s := entry.Source
		if s.Kind != "material" && s.Kind != "artifact" {
			continue
		}
		if s.SignedReference != nil || s.Representation != "original_excerpt" {
			continue
		}
		if entry.Index < 1 || s.ID <= 0 || s.Version <= 0 || s.Range == nil ||
			s.Range.Start < 0 || s.Range.End <= s.Range.Start || s.Range.End > s.ByteLength ||
			int64(len(s.Content)) != s.Range.End-s.Range.Start || !utf8.ValidString(s.Content) ||
			workflow.SHA256(s.Content) != s.ExcerptSHA256 {
			return nil, platform.Reason(platform.ErrConflict, "ledger_fixed_source_identity_mismatch")
		}
		ref := question.EvidenceRef{
			Kind: s.Kind, ID: s.ID, Version: s.Version,
			SHA256: s.OriginalSHA256, ExcerptSHA256: s.ExcerptSHA256,
			Offset: s.Range.Start, Length: s.Range.End - s.Range.Start,
		}
		if err := ref.ValidateSource(); err != nil {
			return nil, err
		}
		result = append(result, questionCitation{entry.Index, ref})
	}
	return result, nil
}

// questionEvidenceForDecision keeps evidence widening local to an opted-in
// specialist proposal. Checks and all historical/non-specialist paths remain
// bound to observations produced by a real action.
func questionEvidenceForDecision(r run, turn Round, delivered []contextmanager.ResearchCitation, profile string) ([]questionCitation, error) {
	items, err := questionSourcesForDecision(r, delivered, profile)
	if err != nil {
		return nil, err
	}
	return bindQuestionEvidence(r, turn, items)
}

// Selection is shared by the turn's guidance and the eventual action admission.
// It does not fabricate invocation identities while the input is being prepared.
func questionSourcesForDecision(r run, delivered []contextmanager.ResearchCitation, profile string) ([]questionCitation, error) {
	observations, err := observationQuestionSources(r, delivered)
	if err != nil {
		return nil, err
	}
	if profile != agentruntime.QuestionProposal || r.plan.QuestionSourcesContract != FixedSourceQuestionsContract {
		return observations, nil
	}
	materials, err := fixedMaterialQuestionSources(delivered)
	if err != nil {
		return nil, err
	}
	seen := make(map[int]bool, len(observations)+len(materials))
	for _, item := range observations {
		seen[item.index] = true
	}
	for _, item := range materials {
		if seen[item.index] {
			return nil, platform.Reason(platform.ErrConflict, "ledger_duplicate_source_citation")
		}
		seen[item.index] = true
		observations = append(observations, item)
	}
	return observations, nil
}

func bindQuestionEvidence(r run, turn Round, items []questionCitation) ([]questionCitation, error) {
	for i := range items {
		ref := &items[i].ref
		ref.ProjectID, ref.RunID = r.project, r.id
		ref.SnapshotID, ref.InvocationID = turn.Snapshot, turn.ID
		if err := ref.Validate(); err != nil {
			return nil, err
		}
	}
	return items, nil
}

// The existing v1 wire contracts use strings. A decimal citation addresses
// this one invocation. Old display labels must resolve in the same table.
// citationRejection names why a locator did not resolve. A number that was
// delivered but cannot ground this action is a different problem from a number
// that was never delivered, and reporting both as "not delivered" sends the
// reader looking for a missing source that is right there.
func (r run) citationRejection(locator string) error {
	if index, err := strconv.Atoi(locator); err == nil {
		if _, ok := r.deliveredKinds[index]; ok {
			return platform.Reason(platform.ErrInvalid, "ledger_citation_not_usable_for_action")
		}
	}
	return platform.Reason(platform.ErrInvalid, "ledger_citation_not_delivered")
}

func resolveQuestionCitation(items []questionCitation, locator string) (*question.EvidenceRef, []question.EvidenceRef, error) {
	refs := make([]question.EvidenceRef, 0, len(items))
	var matched *question.EvidenceRef
	for _, item := range items {
		refs = append(refs, item.ref)
		if locator != strconv.Itoa(item.index) && locator != evidenceLabel(item.ref) {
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

func evidenceLabel(ref question.EvidenceRef) string {
	if ref.Kind == "observation" {
		return observationLabel(ref.ID)
	}
	return ref.Kind + ":" + strconv.FormatInt(ref.ID, 10)
}

// Existing result consumers call this only when writing a question or a
// check. Source validation, authorization and the ledger write share one tx.
func (s *Service) writeQuestionDecision(ctx context.Context, r *run, profile string, raw json.RawMessage) (question.Question, error) {
	if len(r.Invocations) == 0 {
		return question.Question{}, platform.ErrConflict
	}
	return s.writeQuestionDecisionForTurn(ctx, r, r.Invocations[len(r.Invocations)-1], r.ConversationID, false, profile, raw)
}

func (s *Service) writeQuestionDecisionForTurn(ctx context.Context, r *run, expectedTurn Round, conversationID int64, allowParallel bool, profile string, raw json.RawMessage) (question.Question, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return question.Question{}, err
	}
	defer tx.Rollback()
	current, err := loadResearchRun(ctx, tx, r.project, r.id)
	if err != nil {
		return question.Question{}, err
	}
	if current.state != "awaiting_model" || len(current.Invocations) == 0 {
		return question.Question{}, platform.ErrConflict
	}
	turn := expectedTurn
	if !allowParallel {
		if current.revision != r.revision {
			return question.Question{}, platform.ErrConflict
		}
		last := current.Invocations[len(current.Invocations)-1]
		if last.ID != expectedTurn.ID || last.Snapshot != current.CurrentSnapshot {
			return question.Question{}, platform.ErrConflict
		}
		turn = last
		conversationID = current.ConversationID
	} else {
		// In parallel mode, use the live run actions so newly observed sibling
		// observations are visible for evidence binding.
		current.Actions = r.Actions
	}
	delivered, err := s.Conversation.DeliveredFixedCitations(ctx, tx, r.project, conversationID, turn.ID, turn.Snapshot)
	if err != nil {
		return question.Question{}, err
	}
	current.questionSources, err = questionEvidenceForDecision(current, turn, delivered, profile)
	if err == nil {
		current.deliveredKinds = make(map[int]string, len(delivered))
		for _, entry := range delivered {
			current.deliveredKinds[entry.Index] = entry.Source.Kind
		}
	}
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
		if err = syncQuestionGraphTx(ctx, tx, current, q); err != nil {
			return question.Question{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return question.Question{}, err
	}
	r.ledger = current.ledger
	return q, nil
}

// contractReason reads the public identifier attached by platform.Reason through
// any number of wrappers.
func contractReason(err error) string {
	var reason interface{ SafeReason() string }
	if errors.As(err, &reason) {
		return reason.SafeReason()
	}
	return ""
}
