package server

import "testing"

func TestParallelPassageRequiresIndependentSupport(t *testing.T) {
	unit := make([]float32, 384)
	unit[0] = 1
	base := []semanticItem{
		{Material: 1, Family: "example", Edition: "2", Language: "en", Reason: "eligible", Semantic: .84, vector: unit},
		{Material: 2, Family: "example", Edition: "2", Language: "zh", Reason: "weak_support", Semantic: .55, vector: unit}}
	copyItems := func() []semanticItem { return append([]semanticItem(nil), base...) }
	items := copyItems()
	includeParallelPassages(items)
	if items[1].Peer != 1 || items[1].Reason != "eligible" {
		t.Fatal(items[1].Reason)
	}
	for _, change := range []func([]semanticItem){
		func(v []semanticItem) { v[1].Edition = "1" }, func(v []semanticItem) { v[1].Family = "other" },
		func(v []semanticItem) { v[1].Language = "en" }, func(v []semanticItem) { v[0].Reason = "insufficient_relevance" },
		func(v []semanticItem) { v[1].Semantic = .15 },
	} {
		v := copyItems()
		change(v)
		includeParallelPassages(v)
		if v[1].Peer != 0 {
			t.Fatal("unsupported source admitted")
		}
	}
	ambiguous := append(copyItems(), base[1])
	ambiguous[2].Material = 3
	includeParallelPassages(ambiguous)
	if ambiguous[1].Peer != 0 || ambiguous[2].Peer != 0 {
		t.Fatal("indistinguishable passages")
	}
}
