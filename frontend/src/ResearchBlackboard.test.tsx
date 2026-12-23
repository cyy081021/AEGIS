import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { ResearchBlackboardPanel } from "./ResearchBlackboard";

const board = vi.hoisted(() => ({
  contract_version: 1,
  run: { state: "finished", revision: 9, goal_label: "评估本地服务访问控制" },
  workers: [
    { name: "source_static", state: "returned", assignments: [{ state: "returned", summary: "源码中发现管理员检查。" }] },
    { name: "dynamic_http", state: "returned", assignments: [{ state: "returned", summary: "未认证请求返回 200。" }] },
  ],
  questions: [{
    key: "q-1", statement: "管理员策略在运行时得到执行。", state: "refuted",
    checks: [
      { check: "mechanism", outcome: "supports", worker: "source_static", evidence: "obs:21" },
      { check: "reproduce", outcome: "contradicts", worker: "dynamic_http", evidence: "obs:22" },
    ],
  }],
  disagreements: [{
    question_key: "q-1", statement: "管理员策略在运行时得到执行。", state: "refuted",
    checks: [
      { check: "mechanism", outcome: "supports", worker: "source_static" },
      { check: "reproduce", outcome: "contradicts", worker: "dynamic_http" },
    ],
  }],
  unresolved: [],
  evidence: [
    { observation_id: 21, control: "read_source", worker: "source_static", label: "source read" },
    { observation_id: 22, control: "probe", worker: "dynamic_http", label: "probe result" },
  ],
}));

vi.mock("./shared", () => ({
  Badge: ({ children }: { children?: unknown }) => <span>{String(children)}</span>,
  Panel: ({ title, children }: { title?: string; children?: ReactNode }) =>
    <section><h2>{title}</h2>{children}</section>,
  useRead: () => ({ data: board, loading: false, error: "", reload: vi.fn() }),
  useWorkbench: () => ({ project: "1" }),
}));

describe("shared research blackboard panel", () => {
  it("shows goals, worker states, attributed checks, disagreement and evidence", () => {
    const view = renderToStaticMarkup(<ResearchBlackboardPanel runID="7" />);
    expect(view).toContain("共享黑板（当前任务公共工作记忆）");
    expect(view).toContain("评估本地服务访问控制");
    expect(view).toContain("source_static");
    expect(view).toContain("dynamic_http");
    expect(view).toContain("管理员策略在运行时得到执行。");
    expect(view).toContain("mechanism：支持");
    expect(view).toContain("reproduce：反驳");
    expect(view).toContain("关键分歧");
    expect(view).toContain("重要证据引用（2 次实际观察）");
    expect(view).toContain("observation #21");
  });
});
