package modelcapacity

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestWindowBudget(t *testing.T) {
	for _, tc := range []struct{ configured, deployment, reserve, margin, total, limit int }{
		{DefaultWindowTokens, 180000, 512, 64, 131072, 130496},
		{DefaultWindowTokens, 8192, 512, 64, 8192, 7616},
		{1024, 8192, 1024, 64, 1024, 0},
		{1024, 0, 512, 64, 0, 0},
		{1024, 8192, -1, 64, 0, 0},
	} {
		total, limit := WindowBudget(tc.configured, tc.deployment, tc.reserve, tc.margin)
		if total != tc.total || limit != tc.limit {
			t.Errorf("%+v: %d %d", tc, total, limit)
		}
	}
}

func TestHistoryTokensUsesExactComparableInputs(t *testing.T) {
	r := func(n int, template string) string {
		return fmt.Sprintf(`{"count_mode":"exact","input_tokens":%d,"messages_sha256":"m","contract_sha256":"c","model_sha256":"id","tokenizer_ref":"tk","template_sha256":%q}`, n, template)
	}
	for _, tc := range []struct {
		after               string
		present, comparable bool
		saved               int
	}{
		{r(50, "a"), true, true, 50},
		{r(130, "a"), true, true, -30},
		{r(100, "a"), true, true, 0},
		{r(0, "a"), true, true, 100},
		{r(20, "b"), true, false, 0},
		{r(-1, "a"), false, false, 0},
		{`{"count_mode":"cloud_message_bytes@1","input_bytes":888}`, false, false, 0},
		{`{"count_mode":"exact","input_tokens":5,"messages_sha256":"wrong"}`, false, false, 0},
		{`{"count_mode":"exact","messages_sha256":"m"}`, false, false, 0},
		{`null`, false, false, 0},
	} {
		h := fmt.Sprintf(`{"before":{"bytes":1,"messages_sha256":"m","native":%s},"after":{"bytes":999,"messages_sha256":"m","native":%s}}`, r(100, "a"), tc.after)
		c := HistoryTokens([]byte(h))
		if c == nil || c.Before == nil || *c.Before != 100 || (c.After != nil) != tc.present ||
			c.Comparable != tc.comparable || (c.Saved != nil) != tc.comparable || (c.Saved != nil && *c.Saved != tc.saved) {
			t.Errorf("%s: %+v", tc.after, c)
		}
	}
}

func TestReadTokenMeter(t *testing.T) {
	for _, tc := range []struct {
		name, raw                           string
		window, available, input, remaining int
	}{
		{"native without policy", `{"count_mode":"exact","context_window":8192,"available_input_tokens":7428,"input_tokens":0}`, 8192, 7428, 0, 7428},
		{"smaller deployment", `{"count_mode":"exact","context_window":4096,"available_input_tokens":3500,"input_tokens":3500,"document_context_window":{"policy_version":1,"configured_window_tokens":131072,"effective_window_tokens":4096,"available_input_tokens":3500,"preflight_measurement":"exact"}}`, 4096, 3500, 3500, 0},
		{"rejected despite native headroom", `{"count_mode":"exact","context_window":180000,"available_input_tokens":179424,"input_tokens":153638,"remaining_tokens":25786,"document_context_window":{"policy_version":1,"configured_window_tokens":131072,"effective_window_tokens":131072,"available_input_tokens":130496,"preflight_measurement":"exact"}}`, 131072, 130496, 153638, -23142},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ReadTokenMeter([]byte(tc.raw), nil)
			if m.DefaultWindow != 131072 || m.Measurement != "exact" || m.Reported != nil ||
				m.EffectiveWindow == nil || *m.EffectiveWindow != tc.window ||
				m.InputLimit == nil || *m.InputLimit != tc.available ||
				m.Input == nil || *m.Input != tc.input ||
				m.Remaining == nil || *m.Remaining != tc.remaining {
				t.Fatalf("unexpected meter: %+v", m)
			}
		})
	}
}

func TestDocumentMeterRejectsInconsistentTotals(t *testing.T) {
	for _, tc := range []struct {
		saved, limit           int
		comparable, validLimit bool
	}{
		{50, 130496, true, true},
		{49, 130496, false, true},
		{50, 130497, true, false},
	} {
		raw := fmt.Sprintf(`{"count_mode":"exact","history_view":"review-history@1",
			"document_context_window":{"policy_version":2,"configured_window_tokens":131072,"effective_window_tokens":131072,
			"available_input_tokens":%d,"preflight_measurement":"exact"},"context_window":180000,"input_tokens":100,
			"output_reserve":512,"safety_margin":64,"available_input_tokens":179424,
			"document_compression":{"before_tokens":150,"after_tokens":100,"saved_tokens":%d,"comparable":true}}`, tc.limit, tc.saved)
		m := ReadTokenMeter([]byte(raw), nil)
		if m.Compression == nil || m.Compression.Comparable != tc.comparable ||
			(m.Compression.Saved != nil) != tc.comparable || (m.InputLimit != nil) != tc.validLimit ||
			(m.Remaining != nil) != tc.validLimit {
			t.Fatalf("inconsistent meter for %+v: %+v", tc, m)
		}
	}
	m := ReadTokenMeter([]byte(`{"count_mode":"cloud_message_bytes@1","history_view":"review-history@1",
		"document_context_window":{"configured_window_tokens":131072,"policy_version":2}}`), nil)
	if m.Compression == nil || m.Compression.Comparable || m.Compression.Saved != nil || m.Compression.After != nil {
		t.Fatal("inferred a token saving from a byte-based receipt")
	}
}

func TestGenericHistoryExcerptMeterIsComparable(t *testing.T) {
	raw := `{"count_mode":"exact","history_view":"history-excerpt@1",
		"document_context_window":{"policy_version":2,"configured_window_tokens":131072,"effective_window_tokens":131072,
			"available_input_tokens":130496,"preflight_measurement":"exact"},"context_window":180000,"input_tokens":100,
		"output_reserve":512,"safety_margin":64,"available_input_tokens":179424,
		"document_compression":{"before_tokens":150,"after_tokens":100,"saved_tokens":50,"comparable":true}}`
	m := ReadTokenMeter([]byte(raw), nil)
	if m.EffectiveWindow == nil || *m.EffectiveWindow != 131072 || m.Compression == nil ||
		!m.Compression.Comparable || m.Compression.Saved == nil || *m.Compression.Saved != 50 ||
		m.Compression.Before == nil || *m.Compression.Before != 150 {
		t.Fatalf("generic history excerpt meter was not read correctly: %+v", m)
	}
}

func TestTokenMeterKeepsReportedAndUnknownSeparate(t *testing.T) {
	for _, raw := range []string{
		`null`, `{}`, `invalid`,
		`{"count_mode":"cloud_message_bytes@1","input_bytes":111,"max_input_bytes":8000,"input_tokens":0}`,
		`{"document_context_window":{"policy_version":1,"configured_window_tokens":131072,"preflight_measurement":"unknown","message_bytes":41342}}`,
	} {
		zero := int64(0)
		m := ReadTokenMeter([]byte(raw), &zero)
		data, err := json.Marshal(m)
		var fields map[string]any
		if err != nil || json.Unmarshal(data, &fields) != nil || fields["reported_input_tokens"] != float64(0) ||
			m.Measurement != "unknown" || m.Input != nil || m.Remaining != nil || m.InputLimit != nil ||
			m.EffectiveWindow != nil || m.DeploymentWindow != nil {
			t.Errorf("unexpected counts for %s: %s", raw, data)
		}
	}
}

func TestTokenMeterDoesNotAssumeBrokenWindowIsNative(t *testing.T) {
	for _, window := range []string{
		`{"policy_version":3,"configured_window_tokens":131072}`,
		`{"policy_version":2,"configured_window_tokens":131072}`,
		`{"policy_version":1,"configured_window_tokens":131072,"effective_window_tokens":180000,"preflight_measurement":"exact","available_input_tokens":179424}`,
		`{"policy_version":1,"configured_window_tokens":131072,"effective_window_tokens":131072,"preflight_measurement":"exact","available_input_tokens":-1}`,
	} {
		m := ReadTokenMeter([]byte(`{"count_mode":"exact","input_tokens":120,"available_input_tokens":179424,"context_window":180000,"document_context_window":`+window+`}`), nil)
		if m.InputLimit != nil || m.Remaining != nil {
			t.Errorf("made up a limit for %s", window)
		}
	}
}
