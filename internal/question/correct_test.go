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

// The other shape is not a withdrawal. One report did leak and the other did not,
// so the finding kept its real part and lost the claim about the object that was
// fine. Correcting the overstated check must not disturb the genuine one.
func TestCorrectionCanDropAnOverstatementAndKeepTheRealFinding(t *testing.T) {
	l := NewLedger()
	leak := EvidenceRef{Kind: "observation", ID: 2, Version: 1, Length: 209, ProjectID: 2, RunID: 8, SnapshotID: 9, InvocationID: 4,
		SHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("b", 64)}
	clean := EvidenceRef{Kind: "observation", ID: 3, Version: 1, Length: 145, ProjectID: 2, RunID: 8, SnapshotID: 9, InvocationID: 5,
		SHA256: strings.Repeat("c", 64), ExcerptSHA256: strings.Repeat("d", 64)}
	if _, err := l.Raise(Question{
		Key: "q-scope", Statement: "两个报告都会向跨租户泄露 tenant_details",
		Origin: OriginAgent, RaisedBy: "obs:2", RaisedRef: &leak,
		Checks: []Check{{Kind: CheckReproduce}, {Kind: CheckAttribute}},
	}); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if _, err := l.Record("q-scope", Check{Kind: CheckReproduce, Evidence: "obs:2", Ref: &leak, Outcome: Contradicts,
		Basis: "第一份报告向跨租户身份返回了 tenant_details"}, leak); err != nil {
		t.Fatalf("record reproduce: %v", err)
	}
	if _, err := l.Record("q-scope", Check{Kind: CheckAttribute, Evidence: "obs:3", Ref: &clean, Outcome: Contradicts,
		Basis: "误读：第二份报告的跨租户响应不含该字段"}, clean); err != nil {
		t.Fatalf("record attribute: %v", err)
	}
	if _, err := l.Close("q-scope", Refuted, ""); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := l.Correct("q-scope", "第二份报告 145 字节且不含 tenant_details，属正常隔离，不应计入影响范围",
		Check{Kind: CheckAttribute, Outcome: Supports, Basis: "跨租户响应不含该字段"}); err != nil {
		t.Fatalf("correct: %v", err)
	}
	got, _ := l.Get("q-scope")
	if got.State != Refuted {
		t.Fatalf("the genuine contradiction must still settle the question, got %s", got.State)
	}
	var attribute Outcome
	for _, check := range got.Checks {
		if check.Kind == CheckAttribute {
			attribute = check.Outcome
		}
	}
	if attribute != Supports {
		t.Fatalf("the overstated check was not corrected: %s", attribute)
	}
}
