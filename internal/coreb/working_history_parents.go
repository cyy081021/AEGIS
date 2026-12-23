package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// Raw replay can retain the bytes of old sources and old assistant drafts.
// Validate the recorded parents before either representation can be reused.
// Failed and unknown model invocations are outside this successful history.
func (s Store) verifyWorkingHistoryParents(ctx context.Context, tx *sql.Tx, p, conv, before, after int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT coalesce(b.snapshot_id,0),i.context_digest,i.user_data,i.budget_plan,u.content,
		i.input_sha256=encode(sha256(convert_to(i.effective_messages,'UTF8')),'hex'),
		jsonb_path_query_array(i.effective_messages::jsonb,'$[last - $count to last]',jsonb_build_object('count',i.source_count)),
		i.effective_messages,
		m.result_profile IN ('document-review','document-feedback')
	FROM coreb_invocations i
	JOIN coreb_messages u ON (u.project_id,u.conversation_id,u.seq)=(i.project_id,i.conversation_id,i.user_seq)
	JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
	JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
	LEFT JOIN fixed_context_invocations b ON (b.project_id,b.invocation_id)=(i.project_id,i.id)
	WHERE i.project_id=$1 AND i.conversation_id=$2 AND u.seq>$4 AND u.seq<$3 AND u.role='user' AND i.state='succeeded'
	ORDER BY u.seq LIMIT 129`, p, conv, before, after)
	if err != nil {
		return err
	}
	defer rows.Close()
	var turns []originalTurn
	size := 0
	for rows.Next() {
		var turn originalTurn
		var hashOK bool
		var tail, allRaw []byte
		if err := rows.Scan(&turn.snapshot, &turn.contextSHA, &turn.data, &turn.plan, &turn.user, &hashOK, &tail, &allRaw, &turn.document); err != nil {
			return err
		}
		size += len(turn.data) + len(tail)
		if len(turns) == 128 || size > 16<<20 {
			return platform.Reason(platform.ErrInvalid, "history_dependency_limit")
		}
		if turn.snapshot == 0 || !hashOK || json.Unmarshal(tail, &turn.tail) != nil || json.Unmarshal(allRaw, &turn.allMessages) != nil {
			return platform.Reason(platform.ErrConflict, "history_source_unavailable")
		}
		turns = append(turns, turn)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	var fixed contextmanager.FixedSnapshot
	for _, turn := range turns {
		if fixed.ID != turn.snapshot {
			fixed, err = contextmanager.LoadFixed(ctx, tx, p, turn.snapshot, s.Blobs)
			if invalidHistoryInput(err) {
				return platform.Reason(platform.ErrConflict, "history_source_unavailable")
			}
			if err != nil {
				return err
			}
		}
		if contextmanager.HasSignedReferences(fixed.TypedSources) {
			return platform.Reason(platform.ErrConflict, "signed_reference_history_unsupported")
		}
		if _, _, err := checkHistorySources(&turn, fixed); err != nil {
			return platform.Reason(platform.ErrConflict, "history_source_unavailable")
		}
	}
	return nil
}

func (s Store) verifyRawWorkingDispatch(ctx context.Context, tx *sql.Tx, p pending, input []byte, after int64) (string, error) {
	var seq int64
	var count int
	var profile, historyView string
	if err := tx.QueryRowContext(ctx, `SELECT i.user_seq,i.source_count,coalesce(m.result_profile,''),coalesce(i.capacity->>'history_view','') FROM coreb_invocations i
	JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
	JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
	WHERE (i.project_id,i.id,i.conversation_id)=($1,$2,$3)`, p.project, p.invocation, p.conversation).Scan(&seq, &count, &profile, &historyView); err != nil {
		return "", err
	}
	// Research state is an application binding, not a property of the result
	// profile. Every bound projection must survive the authority/revision fence
	// on resumed accepted calls too. Inputs without that projection are unchanged.
	if reason, err := s.verifyResearchStateFence(ctx, tx, p.project, input, count); reason != "" || err != nil {
		return reason, err
	}
	if historyView != "" {
		document, allowed := historyViewAllowed(profile, historyView)
		if !allowed {
			return "input_changed", nil
		}
		var messages []agentruntime.Message
		if json.Unmarshal(input, &messages) != nil {
			return "input_changed", nil
		}
		// Research sources use the raw citation JSON; only document review uses
		// the document source envelope.
		if reason, err := s.verifyFixedTurnSources(ctx, tx, p, messages, count, document); reason != "" || err != nil {
			return reason, err
		}
	} else if profile == agentruntime.DocumentFeedback {
		f, err := feedbackRun(ctx, tx, p.project, p.conversation)
		if err != nil || f.mode != confirmedRangesMode {
			return "", err
		}
	} else if !agentruntime.IsFixedResearchResult(profile) && profile != agentruntime.ResearchStep {
		return "", nil
	}
	err := s.verifyWorkingHistoryParents(ctx, tx, p.project, p.conversation, seq, after)
	if invalidHistoryInput(err) || errors.Is(err, platform.ErrInvalid) {
		return "input_changed", nil
	}
	return "", err
}
