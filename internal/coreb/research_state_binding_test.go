package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func TestResearchStateDispatchRequiresCurrentAuthority(t *testing.T) {
	state := contextmanager.ResearchState{
		ProjectID: 19, Revision: contextmanager.ResearchRecordRef{Kind: "run", ID: "5", Revision: 3},
	}
	projection, err := contextmanager.RenderResearchState(19, state, nil)
	if err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal([]agentruntime.Message{
		{Role: "system", Content: "Existing approved profile."},
		{Role: "user", Content: string(projection)},
		{Role: "user", Content: "Current question."},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if reason, _ := (Store{}).verifyResearchStateFence(ctx, nil, 19, input, 0); reason != "input_changed" {
		t.Fatalf("unconfigured fence accepted: %s", reason)
	}
	calls := 0
	s := Store{ResearchStateFence: func(_ context.Context, _ *sql.Tx, p int64, stamp contextmanager.ResearchStateStamp) error {
		calls++
		sha, _ := contextmanager.ResearchStateSHA(state)
		if p != 19 || stamp.ProjectID != p || stamp.Revision != state.Revision || stamp.StateSHA != sha {
			t.Fatal("wrong authoritative state checked")
		}
		if calls == 2 {
			return platform.ErrForbidden
		}
		return nil
	}}
	for i, want := range []string{"", "input_changed"} {
		reason, err := s.verifyResearchStateFence(ctx, nil, 19, input, 0)
		if err != nil || reason != want {
			t.Fatalf("attempt %d returned %q %v", i+1, reason, err)
		}
	}
	if reason, _ := s.verifyResearchStateFence(ctx, nil, 20, input, 0); reason != "input_changed" || calls != 2 {
		t.Fatal("foreign projection reached the state authority")
	}
}
