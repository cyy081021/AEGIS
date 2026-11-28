package coreb

import (
	"encoding/json"
	"testing"
)

func TestHistorySourceSelectionNeverFallsBackFromNull(t *testing.T) {
	for _, input := range []string{
		`{"history_grant_id":1,"history_sources":null}`,
		`{"history_grant_id":1,"history_sources":{"unknown":1}}`,
		`{"history_grant_id":1,"wrong_field":1}`,
	} {
		var q AppendRequest
		if err := json.Unmarshal([]byte(input), &q); err == nil {
			t.Fatalf("accepted malformed request: %s", input)
		}
	}
	var legacy AppendRequest
	if err := json.Unmarshal([]byte(`{"history_grant_id":1,"content":"ordinary note"}`), &legacy); err != nil ||
		legacy.HistoryGrantID != 1 || legacy.HistorySources != nil || legacy.Content != "ordinary note" {
		t.Fatalf("legacy import changed: %+v %v", legacy, err)
	}
	var selected AppendRequest
	if err := json.Unmarshal([]byte(`{"history_grant_id":1,"history_sources":{"contract":"history-source-selection@1","sources":[]}}`), &selected); err != nil ||
		selected.HistorySources == nil || selected.HistorySources.Contract != historySourceContract {
		t.Fatalf("explicit selection disappeared: %+v %v", selected, err)
	}
}
