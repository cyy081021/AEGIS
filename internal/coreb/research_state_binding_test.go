package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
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

func TestCompactStateFenceKeepsRecordedPresentation(t *testing.T) {
	state := contextmanager.ResearchState{
		ProjectID: 9, Revision: contextmanager.ResearchRecordRef{Kind: "run", ID: "4", Revision: 2},
		Presentation:       contextmanager.CompactResearchPresentation,
		ExperimentEvidence: &contextmanager.ExperimentEvidence{Contract: contextmanager.ExperimentEvidenceContract},
	}
	raw, err := contextmanager.RenderResearchState(9, state, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	s := Store{ResearchStateFence: func(_ context.Context, _ *sql.Tx, _ int64, stamp contextmanager.ResearchStateStamp) error {
		calls++
		if stamp.Presentation != state.Presentation {
			t.Fatal("presentation not supplied to the authority")
		}
		return platform.ErrForbidden
	}}
	for _, projection := range []string{string(raw),
		strings.Replace(string(raw), state.Presentation, "unknown-renderer@9", 1),
		strings.Replace(string(raw), contextmanager.ExperimentEvidenceContract, "unknown-evidence@9", 1),
	} {
		input, err := json.Marshal([]agentruntime.Message{{Role: "system", Content: "System"},
			{Role: "user", Content: projection}, {Role: "user", Content: "Question"}})
		if err != nil {
			t.Fatal(err)
		}
		if reason, err := s.verifyResearchStateFence(context.Background(), nil, 9, input, 0); err != nil || reason != "input_changed" {
			t.Fatalf("projection not rejected: %q %v", reason, err)
		}
	}
	if calls != 1 {
		t.Fatalf("only the known presentation should reach the revoking authority: %d calls", calls)
	}
}

func TestCitationGuidanceIsStructuredAndStillChecksResearchAuthority(t *testing.T) {
	for _, presentation := range []string{"", contextmanager.CompactResearchPresentation} {
		state := contextmanager.ResearchState{ProjectID: 9, Revision: contextmanager.ResearchRecordRef{Kind: "run", ID: "4", Revision: 2},
			Presentation: presentation, ExperimentEvidence: &contextmanager.ExperimentEvidence{Contract: contextmanager.ExperimentEvidenceContract}}
		old, err := contextmanager.RenderResearchState(9, state, nil)
		if err != nil {
			t.Fatal(err)
		}
		oldSHA, _ := contextmanager.ResearchStateSHA(state)
		const guidance = "Use current citation 3 or \"obs:2\".\nDo not reuse old indices."
		state.CitationUsage = func(selected []contextmanager.ResearchCitation) (string, error) {
			return guidance, nil
		}
		projected, err := contextmanager.RenderResearchState(9, state, nil)
		if err != nil || !json.Valid(projected) || !strings.HasPrefix(string(projected), `{"contract":"research-working-state@`) {
			t.Fatalf("guidance damaged the state envelope: %s, %v", projected, err)
		}
		var view struct {
			contextmanager.ResearchStateStamp
			CitationUse string `json:"citation_use"`
		}
		if err := json.Unmarshal(projected, &view); err != nil || view.CitationUse != guidance || view.StateSHA != oldSHA {
			t.Fatalf("guidance changed state identity or its own text: %+v, %v", view, err)
		}
		if _, err := contextmanager.ReadHistoricalResearch(9, string(projected), 0); err != nil {
			t.Fatalf("historical reader rejected the structured projection: %v", err)
		}
		calls := 0
		revoked := false
		s := Store{ResearchStateFence: func(_ context.Context, _ *sql.Tx, _ int64, stamp contextmanager.ResearchStateStamp) error {
			calls++
			if revoked || stamp.StateSHA != oldSHA || stamp.Revision != state.Revision {
				return platform.ErrConflict
			}
			return nil
		}}
		check := func(content string, want string) {
			t.Helper()
			input, _ := json.Marshal([]agentruntime.Message{{Role: "system", Content: "System"}, {Role: "user", Content: content}, {Role: "user", Content: "Question"}})
			if reason, err := s.verifyResearchStateFence(context.Background(), nil, 9, input, 0); err != nil || reason != want {
				t.Fatalf("state check = %q, %v; want %q", reason, err, want)
			}
		}
		check(string(old)+"\n\ncitation_use: "+guidance, "input_changed")
		if calls != 0 {
			t.Fatal("malformed round-3 shape reached the authority fence")
		}
		check(string(old), "")
		check(string(projected), "")
		check(strings.Replace(string(projected), `"revision":2`, `"revision":3`, 1), "input_changed")
		revoked = true
		check(string(projected), "input_changed")
		if calls != 4 {
			t.Fatalf("guidance bypassed the current authority check: %d", calls)
		}
	}
}
