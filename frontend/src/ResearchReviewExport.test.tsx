import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import { ResearchReviewBrief } from "./ResearchReviewReads";
import { useResearchRecord } from "./useResearchRecord";

const { read, workbench } = vi.hoisted(() => ({ read: vi.fn(), workbench: vi.fn() }));
vi.mock("./shared", async (original) => ({
  ...(await original<typeof import("./shared")>()),
  useRead: read,
  useWorkbench: workbench,
}));

const brief = {
  contract_version: 1, run: { id: "7", revision: 3, state: "blocked" },
  draft: null, report_markdown: "Saved report",
};

const observedAction = {
  ordinal: 1, control: "compare_reference", state: "observed",
  invocation_id: "12", execution_id: "42", observation_id: "7",
  artifact_id: "18", artifact_version: 2, sha256: "b".repeat(64),
  input: { id: "17", version: 1, sha256: "a".repeat(64) },
};

const followup = {
  invocation_id: "13", snapshot_id: "24", output_index: 2, input_index: 5,
  output_referenced: true, input_referenced: false,
  action: "inspect_structure", judgment: "observed_conformance",
};

function WorkbenchReview() {
  const record = useResearchRecord("7");
  return createElement(ResearchReviewBrief, { record });
}

function render<T extends { run: typeof brief.run }>(data: T, role = "editor", error = "", loading = false, current = data.run) {
  read.mockImplementation((path: string | null) => ({
    data: !path ? null : path.endsWith("/review-brief") ? data : { ...current, id: "7" },
    loading, error, reload: vi.fn(),
  }));
  workbench.mockReturnValue({ project: "2", role });
  return renderToStaticMarkup(createElement(WorkbenchReview));
}

afterEach(() => vi.clearAllMocks());

it("offers the saved stage report while the final draft is unavailable", () => {
  const html = render(brief);
  expect(read).toHaveBeenCalledWith("/projects/2/research-checks/7/review-brief", "private");
  expect(html).toContain("下载阶段记录");
  expect(html).toContain("没有可供复核的草稿");
  expect(html).not.toContain("下载复核报告");
});

it("retains the original download for a verified final draft", () => {
  const html = render({ ...brief, run: { ...brief.run, state: "finished" },
    draft: { result_schema_ref: { key: "document-review", version: 1 }, invocation_id: 8, snapshot_id: 9 } });
  expect(html).toContain("下载复核报告");
  expect(html).not.toContain("下载阶段记录");
});

it("reads operations in order and distinguishes the originating call, followup delivery and recommendation references", () => {
  const html = render({ ...brief, recorded_actions: [
    { ...observedAction, followup: { ...followup, content: "PRIVATE PROVIDER BODY" }, label: "PRIVATE OBSERVATION LABEL" },
    { ordinal: 2, control: "inspect_structure", state: "unknown", invocation_id: "13", execution_id: "43" },
  ] });
  expect(html).toContain("操作、观察与后续回报");
  expect(html.indexOf("操作 #1")).toBeLessThan(html.indexOf("操作 #2"));
  expect(html).toContain("操作来源调用 #12");
  expect(html).toContain("执行回执 #42</button>");
  expect(html).toContain("观察 #7 · 输出制品 #18 v2");
  expect(html).toContain("固定输入制品 #17 v1");
  expect(html).toContain("后续调用 #13（快照 #24）");
  expect(html).toContain("收到完整输出 #2（本轮建议引用）");
  expect(html).toContain("收到完整固定输入 #5（本轮建议未引用）");
  expect(html).toContain("观察到符合预期 <code>observed_conformance</code>");
  expect(html).toContain("检查程序结构 <code>inspect_structure</code>");
  expect(html).toContain("未记录观察");
  expect(html).not.toContain("PRIVATE");
});

it("shows unreferenced output, unknown input delivery and an observed action with no verified followup", () => {
  const html = render({ ...brief, recorded_actions: [
    { ...observedAction, followup: { ...followup, output_referenced: false, input_index: undefined } },
    { ...observedAction, ordinal: 2, execution_id: "43", observation_id: "8" },
  ] });
  expect(html).toContain("收到完整输出 #2（本轮建议未引用）");
  expect(html).toContain("固定输入的送达编号未知");
  expect(html).toContain("观察 #8");
  expect(html).toContain("后续回报未知");
  expect(html).not.toContain("收到完整固定输入");
});

it("omits the operations section when checkpoint records are absent or empty", () => {
  expect(render(brief)).not.toContain("操作、观察与后续回报");
  expect(render({ ...brief, recorded_actions: [] })).not.toContain("操作、观察与后续回报");
});

it("attributes an evidence request to the model without implying any operation ran", () => {
  const request = { invocation_id: "42", rationale: "请核验 <example>", unresolved: ["结果如何"] };
  const stopped = { ...brief, run: { ...brief.run, state: "needs_evidence", reason: "model_requested_evidence" },
    evidence_request: request };
  const html = render(stopped);
  expect(html).toContain("模型请求补证后已停止");
  expect(html).toContain("请核验 &lt;example&gt;");
  expect(html).toContain("结果如何");
  expect(html).toContain("本次没有已登记的操作");
  expect(render({ ...stopped, recorded_actions: [observedAction] })).not.toContain("本次没有已登记的操作");
  expect(render({ ...stopped, run: brief.run })).not.toContain("请核验");
});

it("offers comparison only for an observed pair and does not read originals on first paint", () => {
  const html = render({ ...brief, recorded_actions: [observedAction] });
  expect(html).toContain("对照固定输入与实际输出");
  expect(html).toContain('aria-expanded="false"');
  expect(html).not.toContain("本次实际输出");
  expect(html).not.toContain("下载固定原件");
  for (const change of [
    { state: "unknown" }, { execution_id: undefined }, { observation_id: undefined },
    { input: undefined }, { sha256: undefined }, { artifact_version: undefined },
  ]) {
    expect(render({ ...brief, recorded_actions: [{ ...observedAction, ...change }] }))
      .not.toContain("对照固定输入与实际输出");
  }
});

it("shows commission corrections and evidence gaps before the single original reply", () => {
  const result = {
    ...brief, run: { ...brief.run, state: "finished" },
    recorded_actions: [observedAction],
    ledger_corrections: ["问题 q-1 · 结果已更正"],
    delivery: {
      question_count: 1, bound_decisions: 0, answer: "请核对依据", next: "仍有未决事项", read_count: 0,
      inputs: [{ label: "收工清单", name: "m4_body", artifact: { id: "5", version: 1, sha256: "b".repeat(64) } }],
    },
    draft: { result_schema_ref: { key: "research-step", version: 1 }, summary: "模型原先的说明",
      invocation_id: 8, snapshot_id: 9, stop_source_indices: [], sources: [] },
  };
  const html = render(result);
  expect(html).toContain("问题 q-1 · 结果已更正");
  expect(html).toContain("末轮原文送达 0 / 1");
  expect(html).toContain("收工清单");
  expect(html).not.toContain("操作、观察与后续回报");
  expect(html.split("模型原先的说明")).toHaveLength(2);
  expect(html.indexOf("结果已更正")).toBeLessThan(html.indexOf("模型原先的说明"));
  expect(html.indexOf("末轮原文送达")).toBeLessThan(html.indexOf("模型原先的说明"));
  expect(html).toContain("下载复核报告");
  const empty = render({ ...result, draft: { ...result.draft, summary: "  " } });
  expect(empty).toContain("下载阶段记录");
  expect(empty).not.toContain("下载复核报告");
});

it("hides downloads during revalidation and for absent, mismatched or inaccessible reports", () => {
  for (const html of [
    render({ ...brief, report_markdown: undefined }),
    render({ ...brief, run: { ...brief.run, id: "8" } }),
    render(brief, "editor", "", false, { ...brief.run, revision: 4 }),
    render(brief, "editor", "", false, { ...brief.run, state: "finished" }),
    render({ ...brief, contract_version: 2 }),
    render(brief, "editor", "读取失败"),
    render(brief, "editor", "", true),
    render(brief, "viewer"),
  ]) expect(html).not.toContain("下载");
});
