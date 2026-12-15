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

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

var costBudgetPattern = regexp.MustCompile(`^\d{1,9}(\.\d{1,4})?$`)

// validCostBudget accepts a plain non-negative decimal string. Money is kept as
// text so no binary rounding is introduced by a JSON number.
func validCostBudget(value string) bool {
	return value == "" || costBudgetPattern.MatchString(value)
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
	UnknownResults        int `json:"unknown_results"`
	AdmittedActions       int `json:"admitted_actions"`
}

// UsageMetering totals the token usage the provider actually reported. Calls
// whose usage was missing or invalid are counted, never estimated.
type UsageMetering struct {
	ReportedCalls int `json:"reported_calls"`
	InvalidCalls  int `json:"invalid_calls"`
	MissingCalls  int `json:"missing_calls"`
	// Keep nil when the provider omitted a metric in every receipt. An
	// explicit zero, including a cache miss, is a different observation.
	agentruntime.CloudUsage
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

// ModelMetering counts dispatch records, including interrupted requests. A
// matching model receipt does not establish output validity or research quality.
type ModelMetering struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Mode     string `json:"reasoning_mode"`
	Recorded int    `json:"records"`
	Matched  int    `json:"matching_responses"`
}

// CommissionBudgetView is the budget and metering view of one run.
type CommissionBudgetView struct {
	ContractVersion int              `json:"contract_version"`
	RunID           int64            `json:"run_id,string"`
	Revision        int64            `json:"revision"`
	State           string           `json:"state"`
	Configured      ConfiguredBudget `json:"configured"`
	Enforced        EnforcedLimits   `json:"enforced_limits"`
	Metering        RunMetering      `json:"metering"`
	Usage           UsageMetering    `json:"usage"`
	Cost            CostStatus       `json:"cost"`
	Models          []ModelMetering  `json:"model_requests,omitempty"`
}

func addUsage(total *UsageMetering, usage *agentruntime.CloudUsage) {
	for _, pair := range []struct {
		value *int64
		total **int64
	}{
		{usage.Input, &total.Input},
		{usage.Output, &total.Output},
		{usage.Reasoning, &total.Reasoning},
		{usage.CacheHit, &total.CacheHit},
		{usage.CacheWrite, &total.CacheWrite},
		{usage.Uncached, &total.Uncached},
	} {
		if pair.value == nil {
			continue
		}
		if *pair.total == nil {
			*pair.total = new(int64)
		}
		**pair.total += *pair.value
	}
}

// The standalone budget endpoint and the detail screen project the same
// authorized run and provider receipts. Neither writes a second budget ledger.
func (s *Service) CommissionBudget(ctx context.Context, project, id int64) (CommissionBudgetView, error) {
	if project <= 0 || id <= 0 {
		return CommissionBudgetView{}, platform.ErrInvalid
	}
	view, err := s.Read(ctx, project, id)
	if err != nil {
		return CommissionBudgetView{}, err
	}
	return *view.BudgetView, nil
}

func budgetFromView(view View) CommissionBudgetView {
	out := CommissionBudgetView{ContractVersion: 1, RunID: view.ID, Revision: view.Revision}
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
		out.meterRound(round)
	}
	out.Cost = CostStatus{
		Available: false,
		Reason:    "尚未配置供应商价格，估算和确认费用均不可用。调用与执行上限只约束次数，不是费用控制。",
	}
	return out
}

func (out *CommissionBudgetView) recordModel(d agentruntime.CloudDeployment) *ModelMetering {
	mode := d.ReasoningMode()
	for i := range out.Models {
		m := &out.Models[i]
		if m.Provider == d.Provider && m.Model == d.Model && m.Mode == mode {
			m.Recorded++
			return m
		}
	}
	out.Models = append(out.Models, ModelMetering{Provider: d.Provider, Model: d.Model, Mode: mode, Recorded: 1})
	return &out.Models[len(out.Models)-1]
}

// meterRound is shared by whole-run totals and the failed-call explanation.
// A status is meaningful only for a response actually received from the endpoint.
func (out *CommissionBudgetView) meterRound(round Round) (httpStatus int, headersOnly bool) {
	var model *ModelMetering
	if round.dispatch != nil {
		model = out.recordModel(*round.dispatch)
	}
	// A missing result is independent of whether a send was confirmed.
	if round.State == "unknown" {
		out.Metering.UnknownResults++
	}
	if len(round.Receipt) == 0 || string(round.Receipt) == "null" {
		out.Metering.UnconfirmedCalls++
		out.Usage.MissingCalls++
		return 0, false
	}
	var receipt agentruntime.CloudReceipt
	if json.Unmarshal(round.Receipt, &receipt) != nil {
		out.Metering.UnconfirmedCalls++
		out.Usage.InvalidCalls++
		return 0, false
	}
	out.Metering.ReceiptedCalls++
	if model != nil && receipt.Stage == "response_received" && receipt.HTTPStatus == 200 &&
		round.dispatch.ResponseModelMatches(receipt.Model) {
		model.Matched++
	}
	switch receipt.Stage {
	case "before_send":
		out.Metering.NotSentCalls++
	case "response_headers", "response_received":
		out.Metering.SentConfirmedCalls++
		headersOnly = receipt.Stage == "response_headers"
		if receipt.HTTPStatus >= 100 && receipt.HTTPStatus <= 599 {
			httpStatus = receipt.HTTPStatus
		}
	default:
		// Includes receipt_unknown and legacy/unrecognized stages.
		out.Metering.UnknownTransportCalls++
		out.Metering.UnconfirmedCalls++
	}
	switch receipt.UsageState {
	case "reported":
		if receipt.Usage == nil || (receipt.Usage.Input == nil && receipt.Usage.Output == nil) {
			out.Usage.InvalidCalls++
			return httpStatus, headersOnly
		}
		out.Usage.ReportedCalls++
		addUsage(&out.Usage, receipt.Usage)
	case "", "missing":
		out.Usage.MissingCalls++
	default:
		out.Usage.InvalidCalls++
	}
	return httpStatus, headersOnly
}
