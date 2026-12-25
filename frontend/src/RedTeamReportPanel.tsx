import { Badge, Panel, useRead, useWorkbench } from "./shared";

type MissionProfile = {
  mode: string;
  specialty?: string;
  require_verifier?: boolean;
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
