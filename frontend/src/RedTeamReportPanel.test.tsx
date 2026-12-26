import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { RedTeamReportPanel, type RedTeamReport } from "./RedTeamReportPanel";

const sampleReport: RedTeamReport = vi.hoisted(() => ({
  contract: "aegis-redteam-report@1",
  run_id: 1,
  project_id: 1,
  state: "finished",
  goal: "WordPress 7.1.5 综合红队评估",
  mission: { mode: "comprehensive_redteam", require_verifier: true },
  status_semantics: {
    run_state: "finished",
    stop_reason: "model_finished",
    evidence_status: "complete",
    delivery_status: "complete",
    model_verification_status: "verified",
    formal_signoff_status: "pending_human_review",
  },
  observability: {
    reported_calls: 23,
    missing_usage_calls: 1,
    invalid_usage_calls: 0,
    total_input_tokens: 1200000,
    cache_hit_input_tokens: 780000,
    uncached_input_tokens: 420000,
    cache_hit_rate_pct: 65.0,
    total_output_tokens: 32000,
    reasoning_tokens: 21000,
    cold_start_calls: 4,
    cold_start_miss_share_pct: 18.5,
    compaction_epoch: 2,
  },
  executive_summary: {
    total_findings: 2,
    confirmed_findings: 1,
    downgraded_findings: 0,
    refuted_findings: 1,
    unverified_findings: 0,
    settled_questions: 2,
    open_questions: 0,
    disagreements: 0,
    model_calls: 24,
    tool_executions: 10,
    compaction_epoch: 2,
  },
  attack_surface: { asset_nodes: 31, asset_edges: 14, exploration_nodes: 30, exploration_edges: 56 },
  findings: [
    {
      finding_id: 1,
      question_key: "q-1",
      title: "legacy diagnostics 路由大小写绕过",
      original_severity: "medium",
      effective_severity: "medium",
      verification_status: "confirmed",
      verifier_specialist: "independent_verifier",
      verifier_basis: "大写 /DIAGNOSTICS 返回 200，小写返回 401/403。",
      counter_controls_checked: ["小写 /diagnostics 401/403", "大写 /HARDENED-HEALTH 401/403"],
      impact: "未认证泄露管理员诊断信息。",
      remediation: "统一 strtolower/rawurldecode 归一化。",
      evidence_sha256: ["observation:34@v1:9fd166f73234f7ac"],
    },
    {
      finding_id: 2,
      question_key: "q-2",
      title: "hardened-health 表面弱回调候选",
      original_severity: "medium",
      effective_severity: "medium",
      verification_status: "refuted",
      verifier_specialist: "independent_verifier",
      verifier_basis: "rest_pre_dispatch 归一化强拦截，匿名 401。",
      impact: "无实际越权。",
      remediation: "保持现有归一化守卫。",
      evidence_sha256: ["observation:47@v1:f654e03abf00e955"],
    },
  ],
  known_unknowns: ["2 个后台路由尚未动态覆盖。"],
  report_markdown: "# AEGIS Red-Team Assessment Report\n",
}));

vi.mock("./shared", () => ({
  Badge: ({ children }: { children?: unknown }) => <span>{String(children)}</span>,
  Panel: ({ title, action, children }: { title?: string; action?: ReactNode; children?: ReactNode }) =>
    <section><h2>{title}</h2>{action}{children}</section>,
  useRead: () => ({ data: sampleReport, loading: false, error: "", reload: vi.fn() }),
  useWorkbench: () => ({ project: "1" }),
}));

describe("RedTeamReportPanel", () => {
  it("renders mission badges, summary counts, confirmed/refuted verdicts, counter-controls, and SHA-256 chain", () => {
    const html = renderToStaticMarkup(<RedTeamReportPanel runID="1" />);
    expect(html).toContain("综合红队评估");
    expect(html).toContain("强制独立复核");
    expect(html).toContain("已确认 1");
    expect(html).toContain("已证伪 1");
    expect(html).toContain("legacy diagnostics 路由大小写绕过");
    expect(html).toContain("已确认 (confirmed)");
    expect(html).toContain("已证伪 (refuted)");
    expect(html).toContain("小写 /diagnostics 401/403");
    expect(html).toContain("observation:34@v1:9fd166f73234f7ac");
    expect(html).toContain("2 个后台路由尚未动态覆盖。");
    expect(html).toContain("导出红队报告 (.md)");
    expect(html).toContain("完整交付");
    expect(html).toContain("证据链完整");
    expect(html).toContain("待人工正式签收（模型复核≠正式签收）");
    expect(html).toContain("65.00%");
    expect(html).toContain("18.50%");
    expect(html).toContain("缺失用量 1 次");
  });
});
