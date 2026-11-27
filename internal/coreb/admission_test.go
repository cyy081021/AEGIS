package coreb

import (
	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestOptionalSelectionPreservesFixedOrdinalsAndReassignsOnlyCitations(t *testing.T) {
	src := []contextmanager.ResolvedFixedSource{
		{FixedSourceV2: contextmanager.FixedSourceV2{Role: "one"}, Content: "a", Optional: true},
		{FixedSourceV2: contextmanager.FixedSourceV2{Role: "two", Range: &contextmanager.ByteRange{Start: 2, End: 5}}, Content: "two"},
		{FixedSourceV2: contextmanager.FixedSourceV2{Role: "three"}, Content: "c", Optional: true},
	}
	omitted := map[int]int{0: 0, 2: 0}
	kept, plan := selectFixed(src, omitted)
	if len(kept) != 1 || kept[0].Ordinal != 2 || kept[0].Citation != 1 || kept[0].Content != "two" {
		t.Fatal(kept)
	}
	if plan[0].Retained != nil || plan[0].Status != "omitted_optional_budget" || !plan[1].Required || plan[1].Retained.End != 5 || plan[1].RetainedBytes != 3 {
		t.Fatal(plan)
	}
}
func TestBusinessProfileCannotReplacePublicPolicyAndPins(t *testing.T) {
	s := agentconfig.Snapshot{Profile: "fixture", Version: 3, Config: agentconfig.Config{System: "Review the material", Role: "reader"}}
	a, ap, err := v2Profile(s, "archive-draft")
	if err != nil {
		t.Fatal(err)
	}
	b, bp, err := v2Profile(s, "experiment-draft")
	if err != nil {
		t.Fatal(err)
	}
	if a.Policy != b.Policy || a.Protocol != b.Protocol || a.Result == b.Result || a.Profile == b.Profile || ap == bp || !strings.HasPrefix(ap, policyV4) {
		t.Fatal("contract layers are not independently pinned")
	}
	s.Config.Role = "reviewer"
	next, np, err := v2Profile(s, "archive-draft")
	if err != nil || next.Policy != a.Policy || next.Result != a.Result || next.Profile == a.Profile || np == ap {
		t.Fatal("role was not effective and pinned")
	}
}

func TestOptionalTextBudgetRebindsOnlyRetainedPrefix(t *testing.T) {
	original := "自制结果☔abcd"
	hash := requestHash([]byte(original))
	src := []contextmanager.ResolvedFixedSource{
		{FixedSourceV2: contextmanager.FixedSourceV2{Role: "appendix", Representation: "converted_text", OriginalSHA256: hash, ExcerptSHA256: hash, Range: &contextmanager.ByteRange{Start: 7, End: 7 + int64(len(original))}}, Content: original, Optional: true},
		{FixedSourceV2: contextmanager.FixedSourceV2{Role: "manual", Representation: "metadata"}},
		{FixedSourceV2: contextmanager.FixedSourceV2{Role: "label", Representation: "metadata"}, Optional: true},
	}
	var finalPlan []sourceChoice
	var first string
	probes := 0
	evaluator := func(limits map[int]int) (prepared, error) {
		probes++
		selected, plan := selectFixed(src, limits)
		// Fixture with room for one UTF-8 scalar beside the required source,
		// and no remaining room for the optional indivisible metadata.
		if plan[0].RetainedBytes > 3 || plan[2].Citation != 0 {
			return prepared{state: "input_rejected", status: "budget_exceeded"}, nil
		}
		finalPlan = plan
		if plan[0].Citation != 0 {
			first = selected[0].Content
			if !utf8.ValidString(first) || selected[0].OriginalSHA256 != hash || selected[0].ExcerptSHA256 != requestHash([]byte(first)) {
				t.Fatal(selected)
			}
		}
		return prepared{state: "accepted"}, nil
	}
	result, err := chooseOptional(src, evaluator)
	if err != nil || result.state != "accepted" || probes > 12 || first != "自" || finalPlan[0].Retained.Start != 7 || finalPlan[0].Retained.End != 10 || finalPlan[0].Status != "shortened_optional_budget" || finalPlan[0].OriginalSHA != hash || finalPlan[2].Status != "omitted_optional_budget" {
		t.Fatalf("result=%+v plan=%+v prefix=%q", result, finalPlan, first)
	}
	if src[0].Content != original || src[0].Range.End != 7+int64(len(original)) {
		t.Fatal("immutable snapshot was modified")
	}
}
