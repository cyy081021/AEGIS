import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { ReviewQuestions, SpecialistAssignments } from "./ResearchReviewReads";

describe("research review ledger and specialist cards", () => {
  it("renders question outcomes with fixed evidence and keeps unbound outcomes explicit", () => {
    const markup = renderToStaticMarkup(createElement(ReviewQuestions, { questions: [{
      key: "Q-1", statement: "Check the fixed sample", state: "answered", checks: [
        { kind: "match", outcome: "refuted", basis: "Bytes differ", evidence: {
          kind: "material", id: "12", version: 3, offset: "20", length: "9",
          sha256: "a".repeat(64), excerpt_sha256: "b".repeat(64),
        } },
        { kind: "integrity", outcome: "unknown" },
      ], pending_checks: ["context"],
    }] }));
    expect(markup).toContain("Q-1");
    expect(markup).toContain("refuted");
    expect(markup).toContain("固定证据");
    expect(markup).toContain("SHA-256");
    expect(markup).toContain("未绑定固定来源");
    expect(markup).toContain("待检查：context");
  });

  it("separates worker summary from result-source provenance", () => {
    const markup = renderToStaticMarkup(createElement(SpecialistAssignments, { assignments: [{
      ordinal: 1, specialist: "metadata", question_key: "Q-2", purpose: "Inspect structure",
      source_invocation_id: 80, input_snapshot_id: 81, state: "returned",
      manifest: { manifest_id: 17, manifest_version: 2, manifest_sha256: "c".repeat(64), capability: "read", capability_epoch: 4 },
      result_invocation_id: 82, result_snapshot_id: 83, summary: "Context summary",
      result_sources: [{ result_citation_index: 1, invocation_id: 82, snapshot_id: 83, fixed_source: {
        kind: "artifact", id: "22", version: 5, origin: "catalog", role: "reference", representation: "text",
        original_sha256: "a".repeat(64), range: { start: 12, end: 36 }, excerpt_sha256: "b".repeat(64),
      } }],
    }] }));
    expect(markup).toContain("上下文，不是原始证据");
    expect(markup).toContain("最终 worker 调用 #82");
    expect(markup).toContain("Manifest #17 v2");
    expect(markup).toContain("固定结果来源 #1");
    expect(markup).toContain("[12, 36)");
    expect(markup).not.toContain("original_sha256");
    expect(markup).toContain("原文 SHA-256");
  });
});
