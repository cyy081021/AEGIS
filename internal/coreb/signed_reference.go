package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// verifySignedInputs rebinds an accepted Invocation to its current authority
// and verifies the frozen source bytes before committing the dispatch checkpoint.
func (s Store) verifySignedInputs(ctx context.Context, tx *sql.Tx, p pending, messages []agentruntime.Message, count int) ([]contextmanager.ResolvedFixedSource, error) {
	conflict := platform.Reason(platform.ErrConflict, "signed_reference_input_changed")
	if count < 1 || len(messages) != count+2 {
		return nil, conflict
	}
	generation, err := agentcap.GrantEpoch(ctx, tx, p.project, agentcap.SkillReferenceModelUseKey)
	if err != nil {
		return nil, err
	}
	t := originalTurn{document: true, tail: messages[len(messages)-count-1:]}
	var ledger []byte
	err = tx.QueryRowContext(ctx, `SELECT b.snapshot_id,i.context_digest,i.user_data,i.budget_plan,u.content,i.source_refs
		FROM coreb_invocations i JOIN fixed_context_invocations b ON (b.project_id,b.invocation_id)=(i.project_id,i.id)
		JOIN coreb_messages u ON (u.project_id,u.conversation_id,u.seq)=(i.project_id,i.conversation_id,i.user_seq)
		WHERE (i.project_id,i.id)=($1,$2)`, p.project, p.invocation).
		Scan(&t.snapshot, &t.contextSHA, &t.data, &t.plan, &t.user, &ledger)
	if err != nil {
		return nil, err
	}
	fixed, err := contextmanager.LoadFixed(ctx, tx, p.project, t.snapshot, s.Blobs)
	if err != nil {
		return nil, err
	}
	if !contextmanager.HasSignedReferences(fixed.TypedSources) {
		return nil, conflict
	}
	if _, _, err = checkHistorySources(&t, fixed); err != nil {
		return nil, conflict
	}
	var stored []citation
	if json.Unmarshal(ledger, &stored) != nil || len(stored) != count || len(t.citations) != count {
		return nil, conflict
	}
	for i := range t.citations {
		t.citations[i].Content = ""
		if t.citations[i].SignedReference != nil {
			if stored[i].SignedReferenceGrantGeneration != generation {
				return nil, platform.Reason(platform.ErrForbidden, "signed_reference_grant_changed")
			}
			t.citations[i].SignedReferenceGrantGeneration = generation
		}
	}
	if !reflect.DeepEqual(stored, t.citations) {
		return nil, conflict
	}
	return fixed.TypedSources, nil
}

func rejectSignedInputs(ctx context.Context, tx *sql.Tx, p pending, err error) {
	if !invalidHistoryInput(err) {
		return
	}
	reason := "signed_reference_input_changed"
	if errors.Is(err, platform.ErrForbidden) {
		reason = "signed_reference_grant_changed"
	}
	var safe interface{ SafeReason() string }
	if errors.As(err, &safe) && strings.HasPrefix(safe.SafeReason(), "signed_reference_") {
		reason = safe.SafeReason()
	}
	// Keep the existing terminal vocabulary. Exact, non-capacity reasons are
	// retained in the audit record rather than inventing a capacity status.
	_ = rejectPreparedWithAudit(ctx, tx, p, "input_changed", reason)
}

// signedResultQualification uses only the Invocation's fixed ledger. It
// rechecks the additional grant without substituting for any original grant.
// Hold the original authorization locks first. This check acquires the
// signed grant, releases and keys, and then the project audit cursor.
func signedResultQualification(ctx context.Context, tx *sql.Tx, p pending, ledger []byte, count int) (time.Time, error) {
	changed := platform.Reason(platform.ErrConflict, "signed_reference_input_changed")
	var stored []citation
	if count < 1 || json.Unmarshal(ledger, &stored) != nil || len(stored) != count {
		return time.Time{}, changed
	}
	generation, grantErr := agentcap.GrantEpoch(ctx, tx, p.project, agentcap.SkillReferenceModelUseKey)
	if grantErr != nil && !errors.Is(grantErr, platform.ErrForbidden) {
		return time.Time{}, grantErr
	}
	sources := make([]contextmanager.ResolvedFixedSource, 0, count)
	for _, source := range stored {
		if source.SignedReference == nil {
			continue
		}
		if source.SignedReferenceGrantGeneration <= 0 {
			return time.Time{}, changed
		}
		if source.SignedReferenceGrantGeneration != generation {
			grantErr = platform.ErrForbidden
		}
		sources = append(sources, source.ResolvedFixedSource)
	}
	at, trustErr := contextmanager.CheckSignedResultReferences(ctx, tx, p.project, sources)
	if at.IsZero() || grantErr == nil {
		return at, trustErr
	}
	return at, platform.Reason(platform.ErrForbidden, "signed_reference_grant_changed")
}
