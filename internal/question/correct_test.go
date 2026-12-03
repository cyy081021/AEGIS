package question

import (
	"strings"
	"testing"
)

// The run that recorded a leak had the response in front of it and read the two
// identities the wrong way round. Reopening cannot express that: it demands an
// observation that was never cited. Correcting keeps the mistaken check and the
// observation beside it, and the question stops standing on a conclusion its
// checks no longer support.
func TestCorrectionKeepsTheMistakeBesideTheFix(t *testing.T) {
	l := NewLedger()
	ref := EvidenceRef{Kind: "observation", ID: 3, Version: 1, Length: 145, ProjectID: 2, RunID: 7, SnapshotID: 9, InvocationID: 4,
		SHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("b", 64)}
	if _, err := l.Raise(Question{
		Key: "q-leak", Statement: "跨租户读取不会返回 tenant_details",
		Origin: OriginAgent, RaisedBy: "obs:3", RaisedRef: &ref,
		Checks: []Check{{Kind: CheckAttribute}, {Kind: CheckExclude}},
	}); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if _, err := l.Record("q-leak", Check{
		Kind: CheckAttribute, Evidence: "obs:3", Ref: &ref, Outcome: Contradicts,
		Basis: "误读：把 mira 一侧的字段当成了 oren 的",
	}, ref); err != nil {
		t.Fatalf("record: %v", err)
	}
	if _, err := l.Close("q-leak", Refuted, ""); err != nil {
		t.Fatalf("close: %v", err)
	}

	if _, err := l.Correct("q-leak", "同一份响应：mira 209 字节含该字段，oren 145 字节不含，前次读反了", Check{
		Kind: CheckAttribute, Outcome: Supports, Basis: "oren 的响应体不含 tenant_details",
	}); err != nil {
		t.Fatalf("correct: %v", err)
	}

	got, ok := l.Get("q-leak")
	if !ok {
		t.Fatal("question vanished")
	}
	if got.State != Open {
		t.Fatalf("a refuted question with no contradiction left should be open again, got %s", got.State)
	}
	if got.Checks[0].Outcome != Supports {
		t.Fatalf("correction did not replace the outcome: %+v", got.Checks[0])
	}
	var kinds []EventKind
	for _, e := range l.Events() {
		kinds = append(kinds, e.Kind)
	}
	want := []EventKind{EventRaised, EventChecked, EventRefuted, EventCorrected}
	if len(kinds) != len(want) {
		t.Fatalf("history changed shape: %v", kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("history %v, want %v", kinds, want)
		}
	}
	events := l.Events()
	if events[1].Outcome != Contradicts || events[3].Outcome != Supports {
		t.Fatalf("the mistake and the fix are not both on record: %+v / %+v", events[1], events[3])
	}
}
