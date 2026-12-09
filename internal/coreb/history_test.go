package coreb

import (
	"encoding/json"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
)

func TestSummaryParentChecksDeliveredBytesAndRestoredPins(t *testing.T) {
	content := "版本二：共 24 件。"
	sha := requestHash([]byte(content))
	fixed := contextmanager.FixedSnapshot{ContractVersion: 2, Digest: "snapshot", TypedSources: []contextmanager.ResolvedFixedSource{
		{FixedSourceV2: contextmanager.FixedSourceV2{Kind: "material", ID: 17, Version: 2, Representation: "original_excerpt", OriginalSHA256: sha, Role: "manual", Range: &contextmanager.ByteRange{Start: 0, End: int64(len(content))}, ExcerptSHA256: sha}, Content: content},
		{FixedSourceV2: contextmanager.FixedSourceV2{Kind: "material", ID: 23, Version: 3, Representation: "original_excerpt", OriginalSHA256: sha, Role: "optional", Range: &contextmanager.ByteRange{Start: 0, End: int64(len(content))}, ExcerptSHA256: sha}, Content: content, Optional: true},
	}}
	selected, plan := selectFixed(fixed.TypedSources, map[int]int{1: 0})
	data, _ := json.Marshal(selected)
	planJSON, _ := json.Marshal(plan)
	messages, err := appendSourceData(nil, string(data), true, false)
	if err != nil {
		t.Fatal(err)
	}
	turn := originalTurn{contextSHA: "snapshot", user: "Read beide.", data: string(data), plan: planJSON, tail: append(messages, agentruntime.Message{Role: "user", Content: "Read beide."})}
	values, verified, err := checkHistorySources(&turn, fixed)
	if err != nil || len(values) != 1 || len(verified) != 2 || verified[1].Status != "omitted_optional_budget" {
		t.Fatal(values, verified, err)
	}
	wrong := turn
	wrong.tail = append([]agentruntime.Message(nil), turn.tail...)
	wrong.tail[0].Content = "other message"
	if _, _, err = checkHistorySources(&wrong, fixed); err == nil {
		t.Fatal("accepted changed original model input")
	}
	fixed.TypedSources[0].Version = 3
	if _, _, err = checkHistorySources(&turn, fixed); err == nil {
		t.Fatal("accepted changed version")
	}
}

func TestSummaryThroughSequenceResourceBoundary(t *testing.T) {
	// The odd value and the one past the ceiling each have to be refused, and the
	// ceiling is derived so raising it does not silently turn this test into a
	// nil-transaction panic on an accepted input.
	for _, seq := range []int64{-1, 0, 1, 3, MaxHistoryThroughSeq + 1, MaxHistoryThroughSeq + 2} {
		if _, err := readHistoryTurns(nil, nil, 0, 0, seq); err == nil {
			t.Fatalf("accepted %d", seq)
		}
	}
}
