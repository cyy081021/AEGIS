package coreb

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

func TestHistoryCatalogKeepsResearchGapsAndDraftsScoped(t *testing.T) {
	body := `{"contract":"research-working-state@1","state_sha256":"` + strings.Repeat("a", 64) + `",
		"project_id":"1","revision":{"kind":"run","id":"4","revision":2},
		"goal":{"record":{"kind":"goal","id":"7","revision":3},"text":"historical full goal"},
		"unresolved":[{"record":{"kind":"condition","id":"8","revision":1},"text":"historical full question"}],
		"experiments":[{"record":{"kind":"execution","id":"9","revision":1},"state":"unknown"}]}`
	state, err := contextmanager.ReadHistoricalResearch(1, body, 0)
	if err != nil {
		t.Fatal(err)
	}
	items := catalogTurnItems(HistoryGrant{ID: 5, Source: 3, Version: 1}, historyParent{
		Invocation: 11, Messages: []historyMessageRef{{Seq: 1, Role: "user"}, {Seq: 2, Role: "assistant_draft"}},
	}, verifiedHistoryTurn{research: state})
	want := []string{"model_draft", "unresolved_condition", "unknown_outcome"}
	if len(items) != len(want) {
		t.Fatalf("lost lifecycle metadata: %+v", items)
	}
	for i, item := range items {
		if item.RecordType != want[i] || item.Applicability != "historical" || item.Ordinal != int64(i+1) ||
			item.Goal == nil || item.Goal.Revision != 3 {
			t.Fatalf("wrong historical scope: %+v", item)
		}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "historical full") || strings.Contains(string(raw), "confirmed") {
		t.Fatalf("catalog exposed a body or promoted a record: %s", raw)
	}
}
