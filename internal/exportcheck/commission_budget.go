package exportcheck

// Budget reporting for one run. ADR-016 keeps the user-level budget on total
// cost, run time and compute resources, and treats token, call and execution
// counts as metering, diagnosis, advanced configuration and run protection.
// This view therefore separates what the user configured, what the platform
// actually enforces, what the provider ledger actually recorded, and what
// cannot be stated yet.

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/cyy081021/AEGIS/internal/platform"
)

var costBudgetPattern = regexp.MustCompile(`^\d{1,9}(\.\d{1,4})?$`)

// validCostBudget accepts a plain non-negative decimal string. Money is kept as
// text so no binary rounding is introduced by a JSON number.
func validCostBudget(value string) bool {
	return value == "" || costBudgetPattern.MatchString(value)
}

// providerReceipt is the stored provider ledger receipt of one invocation. It
// carries transport stage and token usage; it carries no price or amount.
type providerReceipt struct {
	Stage       string `json:"stage"`
	UsageStatus string `json:"usage_status"`
	Usage       *struct {
		InputTokens           *int64 `json:"input_tokens"`
		OutputTokens          *int64 `json:"output_tokens"`
		ReasoningTokens       *int64 `json:"reasoning_tokens"`
		CacheHitInputTokens   *int64 `json:"cache_hit_input_tokens"`
		CacheWriteInputTokens *int64 `json:"cache_write_input_tokens"`
		UncachedInputTokens   *int64 `json:"uncached_input_tokens"`
	} `json:"usage"`
}

// ConfiguredBudget is what the user asked for.
type ConfiguredBudget struct {
	CostBudget  string `json:"cost_budget,omitempty"`
	WallSeconds int    `json:"wall_seconds"`
}

// EnforcedLimits is what the platform actually enforces. These are run
// protection and metering parameters, not the product budget.
type EnforcedLimits struct {
	MaxModelCalls int    `json:"max_model_calls"`
	MaxExecutions int    `json:"max_executions"`
	Deadline      string `json:"deadline"`
}

// RunMetering counts what this run has actually produced. An unconfirmed call
// is one whose provider outcome is not established: no stored receipt, or a
// receipt that records an unknown transport.
type RunMetering struct {
	RecordedCalls         int `json:"recorded_calls"`
	ReceiptedCalls        int `json:"receipted_calls"`
	SentConfirmedCalls    int `json:"sent_confirmed_calls"`
	NotSentCalls          int `json:"not_sent_calls"`
	UnknownTransportCalls int `json:"unknown_transport_calls"`
	UnconfirmedCalls      int `json:"unconfirmed_calls"`
	AdmittedActions       int `json:"admitted_actions"`
}

// UsageMetering totals the token usage the provider actually reported. Calls
// whose usage was missing or invalid are counted, never estimated.
type UsageMetering struct {
	ReportedCalls         int   `json:"reported_calls"`
	InvalidCalls          int   `json:"invalid_calls"`
	MissingCalls          int   `json:"missing_calls"`
	InputTokens           int64 `json:"input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	ReasoningTokens       int64 `json:"reasoning_tokens"`
	CacheHitInputTokens   int64 `json:"cache_hit_input_tokens"`
	CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
	UncachedInputTokens   int64 `json:"uncached_input_tokens"`
}

// CostStatus states whether cost figures exist. Available is false while the
// platform has no provider price data, and the reason says so instead of
// substituting a call count or a token count for money.
type CostStatus struct {
	Available bool   `json:"available"`
	Estimated string `json:"estimated,omitempty"`
	Confirmed string `json:"confirmed,omitempty"`
	Reason    string `json:"reason"`
}

// CommissionBudgetView is the budget and metering view of one run.
type CommissionBudgetView struct {
	ContractVersion int              `json:"contract_version"`
	RunID           int64            `json:"run_id,string"`
	State           string           `json:"state"`
	Configured      ConfiguredBudget `json:"configured"`
	Enforced        EnforcedLimits   `json:"enforced_limits"`
	Metering        RunMetering      `json:"metering"`
	Usage           UsageMetering    `json:"usage"`
	Cost            CostStatus       `json:"cost"`
}

func addUsage(total *UsageMetering, usage *struct {
	InputTokens           *int64 `json:"input_tokens"`
	OutputTokens          *int64 `json:"output_tokens"`
	ReasoningTokens       *int64 `json:"reasoning_tokens"`
	CacheHitInputTokens   *int64 `json:"cache_hit_input_tokens"`
	CacheWriteInputTokens *int64 `json:"cache_write_input_tokens"`
	UncachedInputTokens   *int64 `json:"uncached_input_tokens"`
}) {
	if usage == nil {
		return
	}
	for _, pair := range []struct {
		value *int64
		total *int64
	}{
		{usage.InputTokens, &total.InputTokens},
		{usage.OutputTokens, &total.OutputTokens},
		{usage.ReasoningTokens, &total.ReasoningTokens},
		{usage.CacheHitInputTokens, &total.CacheHitInputTokens},
		{usage.CacheWriteInputTokens, &total.CacheWriteInputTokens},
		{usage.UncachedInputTokens, &total.UncachedInputTokens},
	} {
		if pair.value != nil {
			*pair.total += *pair.value
		}
	}
}

// CommissionBudget reads the budget, metering and usage state of one owned run.
func (s *Service) CommissionBudget(ctx context.Context, project, id int64) (CommissionBudgetView, error) {
	out := CommissionBudgetView{ContractVersion: 1, RunID: id}
	if project <= 0 || id <= 0 {
		return out, platform.ErrInvalid
	}
	view, err := s.Read(ctx, project, id)
	if err != nil {
		return out, err
	}
	out.State = view.State
	out.Configured = ConfiguredBudget{CostBudget: view.Plan.CostBudget, WallSeconds: view.Plan.WallSeconds}
	out.Enforced = EnforcedLimits{
		MaxModelCalls: view.Plan.MaxCalls,
		MaxExecutions: view.Plan.MaxExecutions,
		Deadline:      view.Deadline.UTC().Format(time.RFC3339),
	}
	out.Metering.RecordedCalls = len(view.Invocations)
	out.Metering.AdmittedActions = len(view.Actions)
	for _, round := range view.Invocations {
		if len(round.Receipt) == 0 {
			out.Metering.UnconfirmedCalls++
			continue
		}
		out.Metering.ReceiptedCalls++
		var receipt providerReceipt
		if json.Unmarshal(round.Receipt, &receipt) != nil {
			out.Metering.UnconfirmedCalls++
			continue
		}
		switch receipt.Stage {
		case "before_send":
			out.Metering.NotSentCalls++
		case "receipt_unknown":
			out.Metering.UnknownTransportCalls++
			out.Metering.UnconfirmedCalls++
		default:
			out.Metering.SentConfirmedCalls++
		}
		switch receipt.UsageStatus {
		case "reported":
			out.Usage.ReportedCalls++
			addUsage(&out.Usage, receipt.Usage)
		case "invalid":
			out.Usage.InvalidCalls++
		default:
			out.Usage.MissingCalls++
		}
	}
	out.Cost = CostStatus{
		Available: false,
		Reason:    "平台没有供应商价格数据，无法给出估算费用或确认费用；调用次数、执行次数与 token 用量是计量与运行保护，不是费用控制。",
	}
	return out, nil
}
