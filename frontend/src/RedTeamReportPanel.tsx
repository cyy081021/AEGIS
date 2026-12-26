import { Badge, Panel, useRead, useWorkbench } from "./shared";

type MissionProfile = {
  mode: string;
  specialty?: string;
  require_verifier?: boolean;
};

type StatusSemantics = {
  run_state: string;
  stop_reason?: string;
  evidence_status: string;
  delivery_status: string;
  model_verification_status: string;
  formal_signoff_status: string;
};

type ObservabilitySummary = {
  reported_calls: number;
  missing_usage_calls: number;
  invalid_usage_calls: number;
  total_input_tokens?: number | null;
  cache_hit_input_tokens?: number | null;
  uncached_input_tokens?: number | null;
  cache_hit_rate_pct?: number | null;
  total_output_tokens?: number | null;
  reasoning_tokens?: number | null;
  cold_start_calls: number;
  cold_start_input_tokens?: number | null;
  cold_start_cache_hit_tokens?: number | null;
  cold_start_miss_share_pct?: number | null;
  compaction_epoch: number;
};

type ExecutiveSummary = {
  total_findings: number;
  confirmed_findings: number;
  downgraded_findings: number;
  refuted_findings: number;
  unverified_findings: number;
  settled_questions: number;
  open_questions: number;
  disagreements: number;
  model_calls: number;
  tool_executions: number;
  compaction_epoch: number;
};

type SurfaceSummary = {
  asset_nodes: number;
  asset_edges: number;
  exploration_nodes: number;
  exploration_edges: number;
  status_counts?: Record<string, number>;
  uncovered_surfaces?: string[];
};

type FindingEntry = {
  finding_id: number;
  question_key: string;
  title: string;
  original_severity: string;
  effective_severity: string;
  verification_status: string;
  verifier_specialist?: string;
  verifier_basis?: string;
  counter_controls_checked?: string[];
  impact: string;
  conditions?: string[];
  reproduction?: string[];
  remediation: string;
  evidence_sha256?: string[];
};

export type RedTeamReport = {
  contract: string;
  run_id: number;
  project_id: number;
  state: string;
  reason?: string;
  goal: string;
  mission?: MissionProfile;
  status_semantics?: StatusSemantics;
  observability?: ObservabilitySummary | null;
  executive_summary: ExecutiveSummary;
  attack_surface: SurfaceSummary;
  findings: FindingEntry[];
  known_unknowns?: string[];
  report_markdown?: string;
};

const missionLabels: Record<string, string> = {
  vuln_research: "漏洞深度研究",
  specialized_audit: "安全专项审计",
  comprehensive_redteam: "综合红队评估",
};

const verdictLabels: Record<string, string> = {
  confirmed: "已确认 (confirmed)",
  downgraded: "已降级 (downgraded)",
  refuted: "已证伪 (refuted)",
  needs_recheck: "待复检 (needs_recheck)",
  unverified: "待独立复核 (unverified)",
};

const evidenceLabels: Record<string, string> = {
  complete: "证据链完整",
  partial: "证据链部分缺失",
  none_recorded: "无入账成果（不计证据完整）",
  unknown: "证据状态未知",
};

const deliveryLabels: Record<string, string> = {
  complete: "完整交付",
  partial_with_findings: "部分交付（含已入账成果）",
  partial_no_findings: "部分交付（无入账成果）",
  in_progress: "运行中",
};

const signoffLabels: Record<string, string> = {
  pending_human_review: "待人工正式签收（模型复核≠正式签收）",
  not_applicable: "无待签收成果",
};

function fmtNum(v: number | null | undefined): string {
  return typeof v === "number" ? v.toLocaleString("en-US") : "未知";
}

function downloadMarkdown(runID: string, markdown: string) {
  const blob = new Blob([markdown], { type: "text/markdown;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = `aegis-redteam-report-run-${runID}.md`;
  a.click();
  URL.revokeObjectURL(url);
}

export function RedTeamReportPanel({ runID }: { runID: string }) {
  const { project } = useWorkbench();
  const path = /^[1-9]\d*$/.test(runID)
    ? `/projects/${project}/research-checks/${runID}/redteam-report`
    : null;
  const report = useRead<RedTeamReport>(path, "private");
  const data = report.data;
  const sem = data?.status_semantics;
  const obs = data?.observability;

  return (
    <Panel
      title="红队结构化评估报告与独立复核裁决"
      action={data?.report_markdown ? (
        <button type="button" onClick={() => downloadMarkdown(runID, data.report_markdown!)}>
          导出红队报告 (.md)
        </button>
      ) : undefined}
    >
      {report.loading && <p role="status">{data ? "正在刷新红队报告…" : "正在读取红队报告…"}</p>}
      {report.error && (
        <div role="alert">
          <p>{report.error}</p>
          <button type="button" onClick={report.reload}>重新读取报告</button>
        </div>
      )}
      <div className="toolbar">
        <button type="button" disabled={!path || report.loading} onClick={report.reload}>刷新红队报告</button>
        <small>由服务端直接汇总持久化发现、独立复核员裁决、双图谱覆盖与 SHA-256 证据链（aegis-redteam-report@1）。</small>
      </div>
      {data && (
        <div className="stack">
          {sem && (
            <p className="commission-notice" role="status">
              <Badge>运行态: {sem.run_state}{sem.stop_reason ? ` (${sem.stop_reason})` : ""}</Badge>{" "}
              <Badge>交付态: {deliveryLabels[sem.delivery_status] ?? sem.delivery_status}</Badge>{" "}
              <Badge>证据态: {evidenceLabels[sem.evidence_status] ?? sem.evidence_status}</Badge>{" "}
              <Badge>签收态: {signoffLabels[sem.formal_signoff_status] ?? sem.formal_signoff_status}</Badge>
            </p>
          )}
          <p>
            {data.mission?.mode && <Badge>{missionLabels[data.mission.mode] ?? data.mission.mode}</Badge>}{" "}
            {data.mission?.require_verifier && <Badge>强制独立复核</Badge>}{" "}
            发现总计 <strong>{data.executive_summary.total_findings}</strong>（
            已确认 {data.executive_summary.confirmed_findings} ·
            已降级 {data.executive_summary.downgraded_findings} ·
            已证伪 {data.executive_summary.refuted_findings} ·
            待复核 {data.executive_summary.unverified_findings}）·{" "}
            已结案问题 {data.executive_summary.settled_questions} ·
            调用 {data.executive_summary.model_calls} 次 ·
            执行 {data.executive_summary.tool_executions} 次 ·
            压缩纪元 {data.executive_summary.compaction_epoch}
          </p>
          {obs && (
            <p>
              <strong>SQL 账本可观测性</strong>：已回报用量 {obs.reported_calls} 次
              {obs.missing_usage_calls > 0 ? `（缺失用量 ${obs.missing_usage_calls} 次）` : ""}
              {obs.invalid_usage_calls > 0 ? `（无效用量 ${obs.invalid_usage_calls} 次）` : ""} ·{" "}
              缓存命中率 <strong>{typeof obs.cache_hit_rate_pct === "number" ? `${obs.cache_hit_rate_pct.toFixed(2)}%` : "未知"}</strong> ·{" "}
              冷启动未命中占比 {typeof obs.cold_start_miss_share_pct === "number" ? `${obs.cold_start_miss_share_pct.toFixed(2)}%` : "未知"}（{obs.cold_start_calls} 次冷启动）·{" "}
              输入 {fmtNum(obs.total_input_tokens)} / 推理 {fmtNum(obs.reasoning_tokens)} tokens
            </p>
          )}

          {data.findings.length === 0 ? (
            <p>当前报告尚未记录安全发现。</p>
          ) : (
            <div className="stack">
              {data.findings.map((f) => (
                <article key={f.finding_id} className="commission-notice">
                  <h4>
                    Finding #{f.finding_id}: {f.title}{" "}
                    <Badge>{verdictLabels[f.verification_status] ?? f.verification_status}</Badge>{" "}
                    <Badge>{f.effective_severity}</Badge>
                  </h4>
                  {f.verifier_basis && (
                    <p>
                      <strong>独立复核裁决（{f.verifier_specialist || "independent_verifier"}）</strong>：{f.verifier_basis}
                    </p>
                  )}
                  {!!f.counter_controls_checked?.length && (
                    <p>
                      <strong>负面对照核验</strong>：{f.counter_controls_checked.join("；")}
                    </p>
                  )}
                  <p><strong>影响</strong>：{f.impact}</p>
                  <p><strong>修复建议</strong>：{f.remediation}</p>
                  {!!f.evidence_sha256?.length && (
                    <small>
                      SHA-256 证据链：<code>{f.evidence_sha256.join(" , ")}</code>
                    </small>
                  )}
                </article>
              ))}
            </div>
          )}

          {!!data.known_unknowns?.length && (
            <section>
              <h3>已知盲区与未决边界</h3>
              <ul>
                {data.known_unknowns.map((item, idx) => <li key={idx}>{item}</li>)}
              </ul>
            </section>
          )}

          {data.report_markdown && (
            <details>
              <summary>查看红队报告 Markdown 原文</summary>
              <pre className="research-body" tabIndex={0}>{data.report_markdown}</pre>
            </details>
          )}
        </div>
      )}
    </Panel>
  );
}
