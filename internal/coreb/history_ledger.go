package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/modelcapacity"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// A local summary and a cross-conversation grant can be selected independently.
// Loaded once per admission; optional-source budget probes share the same
// transaction and verified history.
type historySelection struct {
	local                    *HistorySummary
	imported                 *agentruntime.Message
	selected                 historySourceImport
	projectWorking           workingHistoryStyle
	compactReview            bool
	excerptView              string
	measureReviewTokens      bool
	researchView             string
	historyCompactThroughSeq int64
	rolePersona              string
}

func (s Store) selectHistory(ctx context.Context, tx *sql.Tx, p, c, seq int64, b boundTurn) (historySelection, error) {
	var h historySelection
	if b.HistorySummaryVersion < 0 || b.HistoryGrantID < 0 {
		return h, platform.ErrInvalid
	}
	if b.HistorySummaryVersion > 0 {
		v, err := s.verifyHistorySummaryTx(ctx, tx, p, c, b.HistorySummaryVersion)
		if err != nil {
			return h, err
		}
		if v.ThroughSeq >= seq {
			return h, platform.ErrConflict
		}
		h.local = &v
	}
	if b.HistorySources != nil {
		selected, err := s.resolveHistorySources(ctx, tx, p, c, b.HistoryGrantID, *b.HistorySources)
		if err != nil {
			return h, err
		}
		h.selected, h.imported = selected, &selected.message
	} else if b.HistoryGrantID > 0 {
		m, err := s.historyImportMessage(ctx, tx, p, c, b.HistoryGrantID)
		if err != nil {
			return h, err
		}
		h.imported = &m
	}
	return h, nil
}

type historyCount struct {
	Bytes  int                   `json:"bytes"`
	SHA    string                `json:"messages_sha256"`
	Status string                `json:"status"`
	Native *modelcapacity.Report `json:"native,omitempty"`
}
type historyComparison struct {
	Version        int64        `json:"summary_version"`
	Through        int64        `json:"through_seq"`
	SHA            string       `json:"summary_sha256"`
	Before         historyCount `json:"before"`
	After          historyCount `json:"after"`
	DuplicateCount int          `json:"exact_repetitions"`
	Omission       string       `json:"omission_reason"`
}

func (s Store) compareHistory(ctx context.Context, tx *sql.Tx, p, c, seq int64, b boundTurn, h historySelection, v prepared) (*historyComparison, error) {
	if h.local == nil {
		return nil, nil
	}
	summary := h.local
	h.local = nil
	// Both arms use the *same selected fixed bytes*, including shortened optional
	// sources and import; only the representation of the successful prefix differs.
	raw, hash, err := prepareMessages(ctx, tx, p, c, seq, v.effectivePrompt(b.System), v.data, 2*maxHistoryBytes, true, h, b.Document)
	if err != nil {
		return nil, err
	}
	cmp := &historyComparison{Version: summary.Version, Through: summary.ThroughSeq, SHA: summary.Digest,
		DuplicateCount: summary.ExactRepetitions, Omission: "exact repeated bytes stored once; every occurrence and role retained",
		Before: historyCount{Bytes: len(raw), SHA: hash, Status: "counter_unavailable"},
		After:  historyCount{Bytes: len(v.messages), SHA: v.inputHash, Status: v.status}}
	for _, parent := range summary.Parents {
		if parent.PriorImport != nil {
			cmp.Omission += "; prior imports represented by grant metadata unless explicitly selected in this turn"
			break
		}
	}
	if r, ok := v.capacity.(string); ok {
		var after modelcapacity.Report
		if err = json.Unmarshal([]byte(r), &after); err != nil {
			return nil, err
		}
		cmp.After.Native = &after
	}
	if s.Capacity != nil {
		report, countErr := s.Capacity.Check(ctx, raw)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if countErr == nil || errors.Is(countErr, modelcapacity.ErrBudgetExceeded) {
			cmp.Before.Native = &report
			cmp.Before.Status = "counted"
			if countErr != nil {
				cmp.Before.Status = "budget_exceeded"
			}
		}
	}
	return cmp, nil
}

func recordHistory(ctx context.Context, tx *sql.Tx, p, c, id int64, cmp *historyComparison) error {
	if cmp == nil {
		return nil
	}
	raw, err := json.Marshal(cmp)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO coreb_invocation_history(project_id,conversation_id,invocation_id,summary_version,comparison)
        VALUES($1,$2,$3,$4,$5::jsonb)`, p, c, id, cmp.Version, string(raw))
	return err
}

// Caller has authorised the private invocation and all imported history dependencies.
func HistoryLedger(ctx context.Context, tx *sql.Tx, p, c, id int64) (any, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT comparison FROM coreb_invocation_history WHERE project_id=$1 AND conversation_id=$2 AND invocation_id=$3`, p, c, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

// A sealed input can no longer be dispatched when its required bytes or grants
// have changed. Transient database/counter failures remain retryable.
func invalidHistoryInput(err error) bool {
	return errors.Is(err, artifact.ErrIntegrity) || errors.Is(err, platform.ErrInvalid) || errors.Is(err, platform.ErrConflict) || errors.Is(err, platform.ErrForbidden) || errors.Is(err, sql.ErrNoRows)
}

func (s Store) verifyDispatchHistory(ctx context.Context, tx *sql.Tx, p pending, raw []byte) (string, error) {
	var version int64
	err := tx.QueryRowContext(ctx, `SELECT summary_version FROM coreb_invocation_history WHERE project_id=$1 AND conversation_id=$2 AND invocation_id=$3`, p.project, p.conversation, p.invocation).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return s.verifyRawWorkingDispatch(ctx, tx, p, raw, 0)
	}
	if err != nil {
		return "", err
	}
	v, err := s.verifyHistorySummaryTx(ctx, tx, p.project, p.conversation, version)
	if invalidHistoryInput(err) {
		return "input_changed", nil
	}
	if err != nil {
		return "", err
	}
	var msgs []agentruntime.Message
	if json.Unmarshal(raw, &msgs) != nil || len(msgs) < 2 || msgs[1].Role != "user" || msgs[1].Content != v.Content {
		return "input_changed", nil
	}
	return s.verifyRawWorkingDispatch(ctx, tx, p, raw, v.ThroughSeq)
}
