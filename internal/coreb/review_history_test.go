package coreb

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestReviewHistoryPreservesScopedContent(t *testing.T) {
	head := strings.Repeat("复核公开字段与固定版本。", 16)
	tail := strings.Repeat("Condition applies only to the recorded export. ", 14)
	current := head + "当前版本 v2 尚待复核。\n" + tail
	earlier := head + "历史版本 v1 没有公开授权。\n" + tail
	msgs := []agentruntime.Message{{Role: "system", Content: "policy"},
		{Role: "user", Content: "source one, v1"}, {Role: "user", Content: earlier},
		{Role: "assistant", Content: "Draft for old #1 only."},
		{Role: "user", Content: "source one, v2"}, {Role: "user", Content: current}}
	before := append([]agentruntime.Message(nil), msgs...)
	compactReviewQuestions(msgs, []int{2}, current, false, reviewHistoryVersion)
	for i := range msgs {
		if i != 2 && msgs[i] != before[i] {
			t.Fatalf("changed message %d", i)
		}
	}
	var view reviewHistoryExcerpt
	if err := json.Unmarshal([]byte(msgs[2].Content), &view); err != nil {
		t.Fatal(err)
	}
	if view.View != reviewHistoryVersion || !strings.Contains(view.Middle, "v1 没有公开授权") ||
		view.Prefix == 0 || view.Suffix == 0 || !utf8.ValidString(view.Middle) ||
		!strings.HasSuffix(current[:view.Prefix], view.PrefixEnds) || !strings.HasPrefix(current[len(current)-view.Suffix:], view.SuffixStarts) {
		t.Fatalf("missing or wrong original turn: %+v", view)
	}
	if current[:view.Prefix]+view.Middle+current[len(current)-view.Suffix:] != earlier {
		t.Fatal("historical user message did not reconstruct exactly")
	}
}

func TestReviewHistorySkipsUnhelpfulProjections(t *testing.T) {
	for _, pair := range [][2]string{{"短文。", "短文。"}, {"observed v1", "observed v2"}, {"e\u0301", "é"}} {
		msgs := []agentruntime.Message{{Role: "user", Content: pair[0]}}
		compactReviewQuestions(msgs, []int{0}, pair[1], false, reviewHistoryVersion)
		if msgs[0].Content != pair[0] {
			t.Fatalf("unhelpful rewrite for %q", pair[0])
		}
	}
}

func TestNewReviewPicksByRenderedTokensAndRetainsRejection(t *testing.T) {
	preparedDoc := func(size, tokens int) prepared {
		return prepared{state: "input_rejected", status: "budget_exceeded", data: "fixed",
			messages: make([]byte, size), inputHash: "hash", capacity: fmt.Sprintf(`{"count_mode":"exact","input_tokens":%d,"messages_sha256":"hash","contract_sha256":"c","model_sha256":"id","tokenizer_ref":"tk","template_sha256":"t"}`, tokens)}
	}
	raw := preparedDoc(250, 200)
	p := documentWindowPolicy{Version: documentTokenPolicy, ConfiguredTokens: defaultDocumentWindowTokens}
	for _, v := range []prepared{preparedDoc(150, 220), preparedDoc(150, 200)} {
		if use, _ := p.preferHistoryView(raw, v); use {
			t.Fatal("byte reduction alone is insufficient")
		}
	}
	short := preparedDoc(320, 170)
	use, delta := p.preferHistoryView(raw, short)
	if !use || delta == nil || delta.Saved == nil || *delta.Saved != 30 || short.state != "input_rejected" {
		t.Fatal("larger wire message can still save tokens, but must remain rejected")
	}
	short.data = "changed"
	if use, delta := p.preferHistoryView(raw, short); use || delta != nil {
		t.Fatal("counted different sources")
	}
	short.state, short.status = "accepted", "prepared"
	if use, delta := p.preferHistoryView(raw, short); !use || delta != nil {
		t.Fatal("exposed false savings for different sources")
	}
	p.Version = 1
	if use, delta := p.preferHistoryView(raw, preparedDoc(150, 220)); !use || delta != nil {
		t.Fatal("changed old receipt behavior")
	}
}

func TestNewReviewDefersCandidateCostToFullTokenizer(t *testing.T) {
	msgs := []agentruntime.Message{{Role: "user", Content: "短文。"}}
	compactReviewQuestions(msgs, []int{0}, "短文。", true, reviewHistoryVersion)
	if !strings.Contains(msgs[0].Content, reviewHistoryVersion) {
		t.Fatal("discarded candidate by byte length before counting")
	}
}
