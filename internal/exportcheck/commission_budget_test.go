package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestCommissionModelRequestsKeepModesAndOutcomesSeparate(t *testing.T) {
	ds := agentruntime.CloudDeployment{Provider: "deepseek", Model: "deepseek-flash", Reasoning: "max",
		Protocol: agentruntime.DeepSeekProtocol, Endpoint: "https://api.deepseek.com/chat/completions",
		MaxInputBytes: 49152, MaxOutput: 4096, TimeoutSeconds: 100}
	legacy := ds
	legacy.Reasoning = ""
	mm := ds
	mm.Provider, mm.Model, mm.Protocol = "minimax", "MiniMax-M4", agentruntime.MiniMaxProtocol
	mm.Endpoint = "https://api.minimax.cn/v1/chat/completions"
	response := json.RawMessage(`{"stage":"response_received","response_model":"deepseek-flash","http_status":200}`)
	v := View{Invocations: []Round{
		{dispatch: &ds, Receipt: response, State: "invalid_output"},
		{dispatch: &legacy, Receipt: response},
		{dispatch: &mm, Receipt: response},
		{dispatch: &ds, Receipt: json.RawMessage(`{"stage":"response_headers","http_status":200,"response_model":"deepseek-flash"}`)},
		{dispatch: &ds, Receipt: json.RawMessage(`{"stage":"response_received","http_status":500,"response_model":"deepseek-flash"}`)},
		{dispatch: &mm, Receipt: json.RawMessage(`{"stage":"response_received","http_status":200,"response_model":"MiniMax-M4"}`)},
		{dispatch: &ds},
		{Provider: "deepseek", Model: "deepseek-flash", Receipt: response},
	}}
	got := budgetFromView(v)
	if len(got.Models) != 3 || got.Models[0] != (ModelMetering{"deepseek", "deepseek-flash", "max", 4, 1}) ||
		got.Models[1] != (ModelMetering{"deepseek", "deepseek-flash", "disabled", 1, 1}) ||
		got.Models[2] != (ModelMetering{"minimax", "MiniMax-M4", "max", 2, 1}) || got.Metering.RecordedCalls != 8 {
		t.Fatalf("mode, identity or response stage was conflated: %+v", got)
	}
	data, err := json.Marshal(v.Invocations)
	if err != nil || strings.Contains(string(data), "https://") {
		t.Fatal("deployment escaped into persisted round data")
	}
}

func TestCommissionBudgetKeepsUnknownSeparateFromZero(t *testing.T) {
	view := View{ID: 73, Revision: 12, State: "finished", Plan: Plan{CostBudget: "3.00", MaxCalls: 12, MaxExecutions: 4, WallSeconds: 300}}
	for _, body := range []string{
		"", "null", "bad json",
		`{"stage":"before_send","usage_status":"missing"}`,
		`{"stage":"receipt_unknown","usage_status":"invalid"}`,
		`{"stage":"unrecognized"}`,
		`{"stage":"response_headers","usage_status":"reported","usage":null}`,
		`{"stage":"response_received","usage_status":"reported","usage":{"input_tokens":7,"output_tokens":0}}`,
		`{"stage":"response_received","usage_status":"reported","usage":{"input_tokens":8}}`,
	} {
		view.Invocations = append(view.Invocations, Round{Receipt: json.RawMessage(body)})
	}
	got := budgetFromView(view)
	if got.Revision != view.Revision || got.RunID != view.ID || got.State != view.State || got.Cost.Available ||
		got.Configured.CostBudget != "3.00" || got.Enforced.MaxModelCalls != 12 || got.Enforced.MaxExecutions != 4 {
		t.Fatalf("wrong run projection: %+v", got)
	}
	if got.Metering != (RunMetering{RecordedCalls: 9, ReceiptedCalls: 6, NotSentCalls: 1, UnknownTransportCalls: 2,
		SentConfirmedCalls: 3, UnconfirmedCalls: 5}) {
		t.Fatalf("unexpected transport counts: %+v", got.Metering)
	}
	u := got.Usage
	if u.Input == nil || *u.Input != 15 || u.Output == nil || *u.Output != 0 || u.Reasoning != nil ||
		u.ReportedCalls != 2 || u.MissingCalls != 4 || u.InvalidCalls != 3 {
		t.Fatalf("unexpected usage measurements: %+v", u)
	}
	raw, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(raw), `"reasoning_tokens":null`) || !strings.Contains(string(raw), `"output_tokens":0`) {
		t.Fatalf("missing usage has become zero: %s %v", raw, err)
	}
}

func TestStoppedCommissionUsesOnlyItsOwnFinalReceipt(t *testing.T) {
	first := Round{ID: 10, Snapshot: 4, State: "succeeded", Receipt: json.RawMessage(`{"stage":"response_received","http_status":201,"usage_status":"reported","usage":{"input_tokens":3}}`)}
	sample := func() View {
		return View{State: "blocked", ConversationID: 11, CurrentSnapshot: 5, Reason: "invocation_provider_error", Invocations: []Round{first, {ID: 11, Snapshot: 5, State: "provider_error"}}}
	}
	for _, tc := range []struct{ name, receipt, send, usage, code string }{
		{"endpoint", `{"http_status":504,"stage":"response_received","usage_status":"missing","request_id":"never-print","response_model":"never-print","message":"never-print"}`, "已发出", "用量缺失", "HTTP 504"},
		{"headers only", `{"http_status":429,"stage":"response_headers","usage_status":"reported","usage":{"input_tokens":0}}`, "已发出", "已收到用量报告", "HTTP 429"},
		{"before", `{"http_status":502,"stage":"before_send"}`, "确认未发出", "用量缺失", ""},
		{"unknown", `{"stage":"receipt_unknown","http_status":504,"usage_status":"invalid"}`, "是否发出尚未确认", "用量记录无效", ""},
		{"legacy", `{"stage":"never-print","usage_status":"reported","usage":{}}`, "是否发出尚未确认", "用量记录无效", ""},
		{"missing", "", "是否发出尚未确认", "用量缺失", ""},
		{"malformed", "{", "是否发出尚未确认", "用量记录无效", ""},
		{"no status", `{"stage":"response_headers","http_status":999}`, "已发出", "用量缺失", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := sample()
			v.Invocations[1].Receipt = json.RawMessage(tc.receipt)
			before := budgetFromView(v)
			d := CommissionDelivery{Answer: "受阻。"}
			terminal, sent := d.explainStoppedCall(v)
			if terminal.ID != v.Invocations[1].ID || sent != (tc.send == "已发出") {
				t.Fatalf("unexpected last round or delivery status: %d %v", terminal.ID, sent)
			}
			for _, want := range []string{"受阻。第 2 次调用", tc.send, tc.usage, tc.code, "费用未确认"} {
				if !strings.Contains(d.Answer, want) {
					t.Fatalf("missing %q in %s", want, d.Answer)
				}
			}
			if strings.Contains(strings.ReplaceAll(d.Answer, tc.code, ""), "HTTP ") || strings.Contains(d.Answer+d.Next, "never-print") {
				t.Fatal(d)
			}
			if strings.Contains(d.Answer, "仅确认收到响应头") != (tc.name == "headers only" || tc.name == "no status") {
				t.Fatal(d.Answer)
			}
			after := budgetFromView(v)
			if after.Metering != before.Metering || after.Usage.ReportedCalls != before.Usage.ReportedCalls || after.Metering.RecordedCalls != 2 {
				t.Fatal("metering changed")
			}
		})
	}
	for _, state := range []string{"unknown", "timed_out", "refused"} {
		v := sample()
		if state == "unknown" {
			v.State = state
		}
		v.Reason = "invocation_" + state
		v.Invocations[1].State = state
		d := CommissionDelivery{Next: "keep"}
		d.explainStoppedCall(v)
		if !strings.Contains(d.Answer, "是否发出尚未确认") || d.Next != "keep" {
			t.Fatal(d)
		}
	}
	for _, alter := range []func(*View){
		func(v *View) { v.State = "finished" },
		func(v *View) { v.State = "unknown" },
		func(v *View) { v.Reason = "invocation_input_rejected" },
		func(v *View) { v.Invocations[1].State = "succeeded" },
		func(v *View) { v.Invocations[1].Delegation = 1 },
		func(v *View) { v.Invocations[1].ConversationID++ },
		func(v *View) { v.CurrentSnapshot++ },
		func(v *View) { v.Invocations = nil },
	} {
		v := sample()
		alter(&v)
		d := CommissionDelivery{}
		terminal, sent := d.explainStoppedCall(v)
		if d.Answer != "" || d.Next != "" || sent || terminal.ID != 0 {
			t.Fatalf("misattributed failure: %+v", d)
		}
	}
}

func TestLengthNoticeNeedsTheActualTerminalResponse(t *testing.T) {
	d := &agentruntime.CloudDeployment{Provider: "deepseek", Model: "deepseek-flash", Reasoning: "max", MaxOutput: 4096}
	receipt := `{"stage":"response_received","http_status":200,"response_model":"deepseek-flash","usage_status":"reported","usage":{"output_tokens":4096}}`
	last := Round{ID: 5, State: "invalid_output", ConversationID: 3, Snapshot: 7,
		dispatch: d, lengthStop: true, Receipt: json.RawMessage(receipt)}
	check := func(last Round) CommissionDelivery {
		t.Helper()
		v := View{State: "blocked", CurrentSnapshot: 7, ConversationID: 3, Reason: "invocation_invalid_output",
			Invocations: []Round{{ID: 4, State: "succeeded"}, last}}
		var result CommissionDelivery
		result.explainStoppedCall(v)
		return result
	}
	if got := check(last); !strings.Contains(got.Answer, "第 2 次调用因长度限制停止生成") ||
		!strings.Contains(got.Answer, "4096") || !strings.Contains(got.Next, "未被采纳") {
		t.Fatal(got)
	}
	for _, sample := range []struct {
		usage string
		all   bool
	}{
		{`"output_tokens":4096,"reasoning_tokens":4096`, true},
		{`"output_tokens":4096,"reasoning_tokens":4010`, false},
		{`"output_tokens":0,"reasoning_tokens":0`, false},
		{`"output_tokens":4096`, false},
	} {
		v := last
		v.Receipt = json.RawMessage(strings.Replace(receipt, `"output_tokens":4096`, sample.usage, 1))
		if got := check(v); strings.Contains(got.Answer, "全部计入推理") != sample.all {
			t.Fatal(got.Answer)
		}
	}
	for _, change := range []func(*Round){
		func(v *Round) { v.lengthStop = false },
		func(v *Round) { v.dispatch = nil },
		func(v *Round) { v.Snapshot++ },
		func(v *Round) { v.Receipt = nil },
		func(v *Round) {
			v.Receipt = json.RawMessage(strings.Replace(receipt, "deepseek-flash", "different", 1))
		},
		func(v *Round) {
			v.Receipt = json.RawMessage(strings.Replace(receipt, "response_received", "response_headers", 1))
		},
		func(v *Round) { v.Receipt = json.RawMessage(strings.Replace(receipt, "200", "503", 1)) },
	} {
		v := last
		change(&v)
		if got := check(v); got.Answer != "" || got.Next != "" {
			t.Fatal("unsupported diagnosis", got)
		}
	}
}

func TestCommissionDoesNotGuessInputLimitWhenNoConnectionWasMade(t *testing.T) {
	r := readoutRun()
	r.state, r.Reason = "blocked", "invocation_input_rejected"
	r.plan.IncludeOriginals = true
	if h := r.historySummary(); strings.Contains(h.Progress, "输入未通过") {
		t.Fatal(h.Progress)
	}
	d := describeCommission(r, nil)
	v := View{State: r.state, ConversationID: 12, CurrentSnapshot: 7, Reason: r.Reason,
		Invocations: []Round{{ID: 5, Snapshot: 7, State: "input_rejected",
			Receipt: json.RawMessage(`{"stage":"before_send","usage_status":"missing"}`)}}}
	_, sent := d.explainStoppedCall(v)
	if sent || !strings.Contains(d.Answer, "确认未发出") || !strings.Contains(d.Next, "连接") ||
		strings.Contains(d.Answer+d.Next, "容量") || strings.Contains(d.Answer, "输入未通过检查") {
		t.Fatal(d.Answer, d.Next)
	}
}

func TestPartialResponseNeverTurnsIntoACompletedResult(t *testing.T) {
	v := View{State: "unknown", Reason: "invocation_unknown", ConversationID: 3, CurrentSnapshot: 2,
		Invocations: []Round{{ID: 5, State: "unknown", Snapshot: 2,
			Receipt: json.RawMessage(`{"stage":"response_headers","http_status":200,"usage_status":"missing"}`)}}}
	d := CommissionDelivery{Next: "避免重复提交"}
	last, sent := d.explainStoppedCall(v)
	b := budgetFromView(v)
	if !sent || last.State != "unknown" || !strings.Contains(d.Answer, "HTTP 200，仅确认收到响应头，未确认完整响应") ||
		d.Next != "避免重复提交" || b.Metering.SentConfirmedCalls != 1 || b.Metering.UnknownResults != 1 ||
		b.Usage.MissingCalls != 1 || b.Usage.ReportedCalls != 0 {
		t.Fatalf("partial response: %+v, %+v", d, b)
	}
}

func TestCommissionBudgetCreatedRunDoesNotInventReceiptData(t *testing.T) {
	r := readoutRun()
	if r.view().BudgetView != nil {
		t.Fatal("checkpoint-only read must not contain an assumed metering projection")
	}
	v := r.view()
	v.Invocations = []Round{{Receipt: json.RawMessage(`{"stage":"response_received","usage_status":"missing"}`)}}
	b := budgetFromView(v)
	if b.Metering.SentConfirmedCalls != 1 || b.Usage.ReportedCalls != 0 || b.Usage.MissingCalls != 1 ||
		b.Usage.Input != nil || b.Usage.Output != nil || b.Cost.Available {
		t.Fatal("receipt is not confirmation of tokens or cost")
	}
}
