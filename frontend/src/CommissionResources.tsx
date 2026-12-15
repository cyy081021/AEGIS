import { Badge } from "./shared";

type ID = string | number;
export type BudgetView = {
  revision: ID;
  contract_version: number;
  run_id: ID;
  state: string;
  configured: { cost_budget?: string; wall_seconds: number };
  enforced_limits: { max_model_calls: number; max_executions: number; deadline: string };
  model_requests?: {
    provider: string;
    model: string;
    reasoning_mode: string;
    records: number;
    matching_responses: number;
  }[];
  metering: {
    recorded_calls: number;
    receipted_calls: number;
    sent_confirmed_calls: number;
    not_sent_calls: number;
    unknown_transport_calls: number;
    unconfirmed_calls: number;
    unknown_results?: number;
    admitted_actions: number;
  };
  usage: {
    reported_calls: number;
    invalid_calls: number;
    missing_calls: number;
    input_tokens: number | null;
    output_tokens: number | null;
    reasoning_tokens: number | null;
    cache_hit_input_tokens: number | null;
    cache_write_input_tokens: number | null;
    uncached_input_tokens: number | null;
  };
  cost: { available: boolean; estimated?: string; confirmed?: string; reason: string };
};

type ResourceRun = { id: ID; state: string; revision: ID; budget_view?: BudgetView };
const quantity = (amount: number | null) => amount == null ? "未报告" : amount.toLocaleString("zh-CN");

export function CommissionResources({ run }: { run: ResourceRun }) {
  const budget = run.budget_view;
  if (!budget || budget.contract_version !== 1 || String(budget.run_id) !== String(run.id) ||
      budget.state !== run.state || String(budget.revision) !== String(run.revision)) {
    return <p role="status">暂无与本次运行版本一致的预算与计量记录。</p>;
  }
  const { configured, enforced_limits: limits, metering: meter, usage, cost } = budget;
  const deadline = new Date(limits.deadline);
  return (
    <section className="commission-resources" aria-label="预算与资源">
      <h3>预算与资源</h3>
      <dl>
        <div><dt>运行时间上限</dt><dd>{configured.wall_seconds} 秒</dd></div>
        <div><dt>已记录调用 / 上限</dt><dd>{meter.recorded_calls} / {limits.max_model_calls} 次</dd></div>
        <div><dt>已接纳行动 / 执行上限</dt><dd>{meter.admitted_actions} / {limits.max_executions} 次</dd></div>
        <div><dt>发送未确认</dt><dd>{meter.unconfirmed_calls} 次调用</dd></div>
      </dl>
      {!!budget.model_requests?.length && (
        <div>
          {budget.model_requests.map((m) => (
            <p key={JSON.stringify([m.provider, m.model, m.reasoning_mode])}>
              {m.provider} / {m.model} · {m.reasoning_mode === "disabled" ? "推理关闭" :
                "请求推理档位 " + (m.reasoning_mode === "max" ? "Max" : m.reasoning_mode)}
              {" · "}派发记录 {m.records} 次，收到 HTTP 200 且型号匹配的完整响应 {m.matching_responses} 次。
            </p>
          ))}
          <small>档位取自当次请求。收到响应后，仍需核对答复是否获接纳及依据是否充分。</small>
        </div>
      )}
      {!!meter.unknown_results && (
        <p role="note">仍有 {meter.unknown_results} 次调用结果未知。停止本次委托不能证明已发请求已撤销或未产生费用。</p>
      )}
      <p>截止时间（本地）{" "}
        <time dateTime={limits.deadline}>{Number.isNaN(deadline.valueOf()) ? "未确认" : deadline.toLocaleString("zh-CN")}</time>
        {" · "}总费用额度 {configured.cost_budget ?? "未填写"}（仅记录，未强制）
      </p>
      {cost.available
        ? <p>估算费用 {cost.estimated ?? "未知"} · 确认费用 {cost.confirmed ?? "未知"}</p>
        : <p role="note"><Badge>费用核算未实现</Badge> {cost.reason}</p>}
      <p>本委托的供应商用量报告覆盖 {usage.reported_calls} 次调用，{usage.missing_calls} 次用量缺失，{usage.invalid_calls} 次用量无效。</p>
      <details>
        <summary>查看发送回执与用量明细</summary>
        <p>发送未确认包括没有可用回执、传输状态不明的调用。已确认发送的请求也可能缺少用量。</p>
        <dl>
          <div><dt>已有回执</dt><dd>{meter.receipted_calls} 次</dd></div>
          <div><dt>确认已发出</dt><dd>{meter.sent_confirmed_calls} 次</dd></div>
          <div><dt>确认未发出</dt><dd>{meter.not_sent_calls} 次</dd></div>
          <div><dt>传输结果未知</dt><dd>{meter.unknown_transport_calls} 次</dd></div>
        </dl>
        <h4>整项委托累计 Token（供应商报告）</h4>
        <p>各字段累计所有调用中已报告的数值。单次上下文占用按每次请求计算。</p>
        <p>推理和缓存等明细可能已计入输入或输出，请分别解读各字段。</p>
        <dl>
          <div><dt>输入</dt><dd>{quantity(usage.input_tokens)}</dd></div>
          <div><dt>输出</dt><dd>{quantity(usage.output_tokens)}</dd></div>
          <div><dt>推理</dt><dd>{quantity(usage.reasoning_tokens)}</dd></div>
          <div><dt>缓存命中</dt><dd>{quantity(usage.cache_hit_input_tokens)}</dd></div>
          <div><dt>缓存写入</dt><dd>{quantity(usage.cache_write_input_tokens)}</dd></div>
          <div><dt>未缓存输入</dt><dd>{quantity(usage.uncached_input_tokens)}</dd></div>
        </dl>
      </details>
    </section>
  );
}
