package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func TestCommissionQuotesRemainLiteralAndBound(t *testing.T) {
	const prefix = "调度表 📅\n负责人说我已看到"
	const quoted = "今晚的安排"
	const body = prefix + quoted + "，还没决定。哈哈哈。"
	entry := readoutRun().plan.Corpus[0]
	entry.Artifact.SHA256 = workflow.SHA256(body)
	full := contextmanager.ResolvedFixedSource{FixedSourceV2: entry.documentPin(int64(len(body))), Content: body, ByteLength: int64(len(body))}
	fresh := func() *CommissionDelivery {
		return &CommissionDelivery{Inputs: []DeliveryInput{{
			CorpusEntry: entry, CitedIndices: []int{5}, FinalIndices: []int{5, 9}, CitedOutputIndices: []int{2},
		}}}
	}
	d := fresh()
	if d.collectQuotes("普通 #5、#05「今晚的安排」、#1「a」、#9「已送达但未引用」、#2「输出」、#5「 」和 #5「不闭合") {
		t.Fatal("a loose number or non-original received a quote check")
	}
	summary := "答复 #5「今晚的安排」 #5「哈哈」 #5「今晚…安排」 #5「今晚的安排 」 #5「<b>另一份</b>」"
	if !d.collectQuotes(summary) {
		t.Fatal("missing literal")
	}
	d.locateQuotes(readoutRun(), []contextmanager.ResearchCitation{{Index: 5, Source: full}})
	q := d.Inputs[0].QuoteChecks
	if len(q) != 5 || q[0].Match != "unique" || q[0].Range == nil || q[0].Range.Start != int64(len(prefix)) ||
		q[0].Range.End != int64(len(prefix+quoted)) || q[1].Match != "multiple" || q[1].Range != nil {
		t.Fatalf("bad byte location or overlapping match: %+v", q)
	}
	for _, number := range []int{2, 3, 4} {
		if q[number].Match != "absent" || q[number].Range != nil {
			t.Fatalf("unexpected normalization: %+v", q[number])
		}
	}
	var b strings.Builder
	writeAnswerReferences(&b, &ReviewDraft{Summary: summary, StopSourceIndices: []int{5}, Sources: []ReviewSource{{
		Citation: 5, Kind: "artifact", ID: entry.Artifact.ID, Version: entry.Artifact.Version, Representation: full.Representation,
		Range: full.Range, ExcerptSHA256: entry.Artifact.SHA256,
	}}}, d)
	if strings.Contains(b.String(), "<b>") || strings.Contains(b.String(), "负责人说") || !strings.Contains(b.String(), "请查看前后文") {
		t.Fatalf("raw markup, unquoted text, or missing limitation: %s", b.String())
	}
	for name, alter := range map[string]func(*contextmanager.ResearchCitation){
		"index":          func(v *contextmanager.ResearchCitation) { v.Index++ },
		"role":           func(v *contextmanager.ResearchCitation) { v.Source.Role = "read_m4_a5-input" },
		"kind":           func(v *contextmanager.ResearchCitation) { v.Source.Kind = "execution_output" },
		"other document": func(v *contextmanager.ResearchCitation) { v.Source.ID++ },
		"new edition":    func(v *contextmanager.ResearchCitation) { v.Source.Version++ },
		"optional":       func(v *contextmanager.ResearchCitation) { v.Source.Optional = true },
		"changed after receipt": func(v *contextmanager.ResearchCitation) {
			v.Source.Content = strings.ReplaceAll(body, "决定", "确定")
		},
		"shorter": func(v *contextmanager.ResearchCitation) { v.Source.ByteLength-- },
		"different range": func(v *contextmanager.ResearchCitation) {
			v.Source.Range = &contextmanager.ByteRange{Start: 1, End: int64(len(body))}
		},
	} {
		item := contextmanager.ResearchCitation{Index: 5, Source: full}
		alter(&item)
		other := fresh()
		other.collectQuotes(summary)
		other.locateQuotes(readoutRun(), []contextmanager.ResearchCitation{item})
		for _, c := range other.Inputs[0].QuoteChecks {
			if c.Range != nil || c.Match != "unavailable" {
				t.Errorf("%s accepted: %+v", name, c)
			}
		}
	}
}
