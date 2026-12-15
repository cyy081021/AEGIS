import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { CommissionResources, type BudgetView } from "./CommissionResources";

const budget: BudgetView = {
  run_id: "73", contract_version: 1, state: "finished", revision: 18,
  configured: { cost_budget: "5.00", wall_seconds: 300 },
  enforced_limits: { max_model_calls: 8, max_executions: 6, deadline: "2026-12-13T01:00:00Z" },
  metering: {
    recorded_calls: 3, admitted_actions: 2, receipted_calls: 2, sent_confirmed_calls: 1,
    not_sent_calls: 0, unknown_transport_calls: 1, unconfirmed_calls: 2,
  },
  usage: {
    reported_calls: 1, invalid_calls: 0, missing_calls: 2, input_tokens: 0,
    output_tokens: 42, reasoning_tokens: null, cache_hit_input_tokens: null,
    cache_write_input_tokens: null, uncached_input_tokens: null,
  },
  cost: { available: false, reason: "未配置价格" },
};
const current = { id: 73, revision: 18, state: "finished" };
describe("commission resources", () => {
  it("distinguishes the requested reasoning setting from a matching response", () => {
    const target = { provider: "minimax", model: "MiniMax-M4", reasoning_mode: "max", records: 3, matching_responses: 1 };
    const view = renderToStaticMarkup(<CommissionResources run={{ ...current, budget_view: {
      ...budget, model_requests: [target],
    } }} />);
    expect(view).toContain("MiniMax-M4 · 请求推理档位 Max");
    expect(view).toContain("派发记录 3 次，收到 HTTP 200 且型号匹配的完整响应 1 次");
    expect(renderToStaticMarkup(<CommissionResources run={{ ...current, budget_view: budget }} />))
      .not.toContain("请求推理档位");
  });

  it("distinguishes an unknown result from a missing send receipt", () => {
    const view = renderToStaticMarkup(<CommissionResources run={{ ...current, budget_view: {
      ...budget, metering: { ...budget.metering, unknown_results: 1, unconfirmed_calls: 0 },
    } }} />);
    expect(view).toContain("仍有 1 次调用结果未知");
    expect(view).toContain("发送未确认</dt><dd>0 次调用");
  });
  it("labels commission-wide usage and distinguishes reported zero from missing measurements", () => {
    const view = renderToStaticMarkup(<CommissionResources run={{ ...current, budget_view: budget }} />);
    expect(view).toContain("整项委托累计 Token（供应商报告）");
    expect(view).toContain("单次上下文占用按每次请求计算");
    expect(view).toContain("推理和缓存等明细可能已计入输入或输出");
    expect(view).toContain("<dt>输入</dt><dd>0</dd>");
    expect(view).toContain("<dt>输出</dt><dd>42</dd>");
    expect(view).toContain("推理</dt><dd>未报告");
    expect(view).toContain("5.00（仅记录，未强制）");
    expect(view).toContain("2 次用量缺失");
    expect(view).toContain("未配置价格");
    expect(view).not.toContain("确认费用 5.00");
  });
  it.each([{ revision: 17 }, { run_id: "74" }, { state: "cancelling" }, { contract_version: 2 }])(
    "withholds unrelated metering %o", (other) => {
      const view = renderToStaticMarkup(<CommissionResources run={{ ...current, budget_view: { ...budget, ...other } }} />);
      expect(view).toContain("暂无与本次运行版本一致");
      expect(view).not.toContain("5.00");
    },
  );
});
