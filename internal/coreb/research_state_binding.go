package coreb

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// ResearchStateReader runs inside the authorised Core-B binding transaction.
// Only trusted application services can install it; it is not an HTTP option.
type ResearchStateReader func(context.Context, *sql.Tx, int64, contextmanager.FixedSnapshot) (contextmanager.ResearchState, error)

// ResearchStateFence is installed once at composition, including on restart.
// It rechecks the current authorised state and revision under the dispatch
// transaction. Business loss of the state or grant is a conflict/forbidden error.
type ResearchStateFence func(context.Context, *sql.Tx, int64, contextmanager.ResearchStateStamp) error

type researchStateReaderKey struct{}

func WithResearchStateReader(ctx context.Context, read ResearchStateReader) context.Context {
	return context.WithValue(ctx, researchStateReaderKey{}, read)
}

func (s Store) bindResearchState(ctx context.Context, tx *sql.Tx, project int64, m Manifest, fixed contextmanager.FixedSnapshot) (*contextmanager.ResearchState, error) {
	read, _ := ctx.Value(researchStateReaderKey{}).(ResearchStateReader)
	if read == nil {
		return nil, nil
	}
	if s.ResearchStateFence == nil || m.Contracts == nil {
		return nil, platform.Reason(platform.ErrInvalid, "research_state_profile_unavailable")
	}
	// Bind the current authoritative state for every profile. Admission appends
	// its projection alongside verified conversation history; it does not replace
	// that history. The final assembled input must still pass capacity admission.
	state, err := read(ctx, tx, project, fixed)
	if err != nil {
		return nil, err
	}
	if state.ProjectID != project {
		return nil, platform.ErrForbidden
	}
	return &state, nil
}

func (s Store) verifyResearchStateFence(ctx context.Context, tx *sql.Tx, project int64, input []byte, sourceCount int) (string, error) {
	var messages []agentruntime.Message
	if json.Unmarshal(input, &messages) != nil || sourceCount < 0 || len(messages) < 2 {
		return "input_changed", nil
	}
	// Check both the append-only tail position (msg[-2], immediately before the
	// current question) and the legacy pre-source position (msg[len-sourceCount-2])
	// so both new and historical stored invocations remain strictly fenced.
	var msg agentruntime.Message
	found := false
	for _, idx := range []int{len(messages) - 2, len(messages) - sourceCount - 2} {
		if idx >= 0 && idx < len(messages) &&
			messages[idx].Role == "user" && strings.HasPrefix(messages[idx].Content, "{\"contract\":\"research-working-state@") {
			msg = messages[idx]
			found = true
			break
		}
	}
	if !found {
		return "", nil
	}
	var stamp contextmanager.ResearchStateStamp
	if json.Unmarshal([]byte(msg.Content), &stamp) != nil || stamp.Contract != contextmanager.ResearchStateContract || stamp.ProjectID != project ||
		len(stamp.StateSHA) != 64 || stamp.Revision.Kind == "" || stamp.Revision.ID == "" ||
		stamp.Revision.Revision < 1 || s.ResearchStateFence == nil {
		return "input_changed", nil
	}
	if _, err := hex.DecodeString(stamp.StateSHA); err != nil {
		return "input_changed", nil
	}
	if stamp.Presentation != "" && (stamp.Presentation != contextmanager.CompactResearchPresentation ||
		stamp.ExperimentEvidence == nil || stamp.ExperimentEvidence.Contract != contextmanager.ExperimentEvidenceContract) {
		return "input_changed", nil
	}
	err := s.ResearchStateFence(ctx, tx, project, stamp)
	if invalidHistoryInput(err) {
		return "input_changed", nil
	}
	return "", err
}
