import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";
import { ResearchReviewBrief } from "./ResearchReviewReads";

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

function render(data: unknown, role = "editor", error = "", loading = false) {
  read.mockReturnValue({ data, loading, error, reload: vi.fn() });
  workbench.mockReturnValue({ project: "2", role });
  return renderToStaticMarkup(createElement(ResearchReviewBrief, { run: "7" }));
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

it("hides downloads during revalidation and for absent, mismatched or inaccessible reports", () => {
  for (const html of [
    render({ ...brief, report_markdown: undefined }),
    render({ ...brief, run: { ...brief.run, id: "8" } }),
    render({ ...brief, contract_version: 2 }),
    render(brief, "editor", "读取失败"),
    render(brief, "editor", "", true),
    render(brief, "viewer"),
  ]) expect(html).not.toContain("下载");
});
