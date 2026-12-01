import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { AgentAssessmentStatus } from "./index";

describe("generic research Finding agent assessment status", () => {
  it("labels a withdrawal as inactive and keeps the formal review separate", () => {
    const markup = renderToStaticMarkup(createElement(AgentAssessmentStatus, { assessment: {
      contract: "finding-revision@1", disposition: "withdrawn", conclusion_version: 3,
      artifact_id: "912", artifact_version: 1, reason: "A new fixed observation refuted the previous assessment.",
      previous: { conclusion_version: 2 },
    } }));
    expect(markup).toContain("Agent 评估已撤回，不属于当前有效候选");
    expect(markup).toContain("结论 v3");
    expect(markup).toContain("A new fixed observation refuted the previous assessment.");
    expect(markup).toContain("与正式独立复核分开");
  });

  it("renders revised and legacy assessed dispositions without inventing withdrawal", () => {
    const revised = renderToStaticMarkup(createElement(AgentAssessmentStatus, { assessment: {
      contract: "finding-revision@1", disposition: "revised", conclusion_version: 4,
      artifact_id: "913", artifact_version: 1, reason: "Narrowed by new evidence.",
      previous: { conclusion_version: 3 },
    } }));
    expect(revised).toContain("Agent 评估已修订");
    expect(revised).toContain("v3 → v4");
    const legacy = renderToStaticMarkup(createElement(AgentAssessmentStatus, { assessment: {
      contract: "finding-assessment@2", disposition: "assessed", conclusion_version: 1,
      artifact_id: "914", artifact_version: 1,
    } }));
    expect(legacy).toContain("Agent 评估状态：assessed · 结论 v1");
    expect(legacy).not.toContain("已撤回");
  });
});
