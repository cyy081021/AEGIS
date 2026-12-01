import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { AgentModelFindings, ReviewQuestions, SpecialistAssignments } from "./ResearchReviewReads";

describe("saved agent finding cards", () => {
  it("renders a supported candidate separately from formal independent review", () => {
    const markup = renderToStaticMarkup(createElement(AgentModelFindings, { findings: [{
      contract: "finding-assessment@1",
      assessment: {
        question_key: "Q-2", title: "Excess field export", severity: "high",
        severity_basis: "Observed synthetic internal note in output", impact: "Private notes could be published",
        conditions: ["Only when internal_note is present"], reproduction: ["Run the fixed export on the bound input"],
        remediation: "Allowlist public fields",
      },
      record: {
        finding_id: "15", conclusion_id: "18", conclusion_version: "1", artifact_id: "27",
        artifact_version: "1", assessment_sha256: "c".repeat(64), evidence_set_version: "1",
      },
      evidence: [{ kind: "observation", id: "32", version: "1", sha256: "a".repeat(64),
        excerpt_sha256: "b".repeat(64), offset: "4", length: "12" }],
      invocation_id: "81", snapshot_id: "91",
    }] }));
    expect(markup).toContain("模型评估候选");
    expect(markup).toContain("Excess field export");
    expect(markup).toContain("严重度：high");
    expect(markup).toContain("正式审查与研究执行分开");
    expect(markup).toContain("研究执行不会等待人工步骤");
    expect(markup).toContain("Finding</dt><dd>#15");
    expect(markup).toContain("#18 v1");
    expect(markup).toContain("#27 v1");
    expect(markup).toContain("#32 v1");
    expect(markup).toContain("字节偏移 4，长度 12");
    expect(markup).toContain("原文 SHA-256");
    expect(markup).not.toContain("待人工复核");
  });

  it("renders v2 assessment direction and incomplete checks", () => {
    const base = {
      record: {
        finding_id: "25", conclusion_id: "28", conclusion_version: "1", artifact_id: "37",
        artifact_version: "1", assessment_sha256: "d".repeat(64), evidence_set_version: "1",
      },
      evidence: [{ kind: "observation", id: "42", version: "1", sha256: "e".repeat(64),
        excerpt_sha256: "f".repeat(64), offset: "0", length: "50" }],
      invocation_id: "81", snapshot_id: "91",
    };
    const markup = renderToStaticMarkup(createElement(AgentModelFindings, { findings: [
      {
        ...base,
        contract: "finding-assessment@2",
        assessment: {
          question_key: "q-safety", question_outcome: "contradicts", title: "Staff note is exported",
          severity: "high", severity_basis: "The fixed output contains the staff-only field.",
          impact: "Staff notes could appear in publication output.", conditions: ["Input contains internal_note"],
          reproduction: ["Run the bound exporter on the fixed input"], remediation: "Allowlist public fields",
        },
        question: {
          statement: "The exporter omits staff-only internal_note fields.", state: "refuted",
          checks: [
            { kind: "reproduce", outcome: "contradicts", basis: "The captured output includes internal_note.", evidence: {
              kind: "observation", id: "42", version: "1", sha256: "e".repeat(64),
              excerpt_sha256: "f".repeat(64), offset: "0", length: "50",
            } },
            { kind: "exclude", outcome: "", basis: "" },
          ],
          pending_checks: ["exclude"],
        },
      },
      {
        ...base,
        contract: "finding-assessment@2",
        assessment: {
          question_key: "q-output", question_outcome: "supports", title: "Staff note is exported",
          severity: "high", severity_basis: "The captured output contains internal_note.",
          impact: "Staff notes could appear in publication output.", conditions: ["Input contains internal_note"],
          reproduction: ["Run the bound exporter on the fixed input"], remediation: "Allowlist public fields",
        },
        question: {
          statement: "The exporter emits internal_note verbatim when present.", state: "answered",
          checks: [{ kind: "reproduce", outcome: "supports", basis: "The captured output contains internal_note verbatim." }],
          pending_checks: [],
        },
      },
    ] }));

    expect(markup).toContain("The exporter omits staff-only internal_note fields.");
    expect(markup).toContain("refuted · 证据推翻原陈述，漏洞判断见下列依据");
    expect(markup).toContain("reproduce · contradicts · The captured output includes internal_note.");
    expect(markup).toContain("exclude · 尚未执行");
    expect(markup).toContain("尚未完成的检查：exclude");
    expect(markup).toContain("answered · 证据支持原陈述，漏洞判断见下列依据");
    expect(markup).not.toContain("refuted · 证据支持原陈述");
  });
});

describe("agent finding revision history", () => {
  it("marks superseded assessments and keeps a latest withdrawal inactive", () => {
    const record = (findingID: string, conclusionID: string, version: string, artifactID: string) => ({
      finding_id: findingID, conclusion_id: conclusionID, conclusion_version: version,
      artifact_id: artifactID, artifact_version: "1", assessment_sha256: "a".repeat(64), evidence_set_version: "1",
    });
    const finding = (findingID: string, title: string, version: string, conclusionID: string, revision?: {
      contract: string; disposition: "withdrawn" | "revised"; reason: string; previous: ReturnType<typeof record>;
    }, evidence: { kind: string; id: string; version: string; sha256: string; excerpt_sha256: string; offset: string; length: string }[] = []) => ({
      contract: "finding-assessment@2",
      assessment: {
        question_key: `q-${findingID}`, question_outcome: "contradicts" as const, title,
        severity: "critical", severity_basis: "A high impact was observed", impact: "Sensitive value may be exposed",
        conditions: ["Fixed condition"], reproduction: ["Repeat fixed step"], remediation: "Remove exposure",
      },
      record: record(findingID, conclusionID, version, `${Number(conclusionID) + 1}`),
      evidence, invocation_id: "81", snapshot_id: "91", revision,
    });
    const markup = renderToStaticMarkup(createElement(AgentModelFindings, { findings: [
      finding("25", "Old active assessment", "1", "250"),
      finding("25", "Revised active assessment", "2", "251", {
        contract: "finding-revision@1", disposition: "revised",
        reason: "A new fixed observation narrowed the affected condition.",
        previous: record("25", "250", "1", "252"),
      }, [{ kind: "observation", id: "46", version: "2", sha256: "b".repeat(64),
        excerpt_sha256: "c".repeat(64), offset: "14", length: "9" }]),
      finding("35", "Withdrawn assessment", "1", "350"),
      finding("35", "Withdrawn assessment", "2", "351", {
        contract: "finding-revision@1", disposition: "withdrawn",
        reason: "The earlier result was traced to a malformed synthetic fixture.",
        previous: record("35", "350", "1", "352"),
      }),
    ] }));

    expect(markup).toContain("Old active assessment");
    expect(markup).toContain("已被后续评估取代");
    expect(markup).toContain("结论版本 1 → 2");
    expect(markup).toContain("A new fixed observation narrowed the affected condition.");
    expect(markup).toContain("#46 v2");
    expect(markup).toContain("字节偏移 14，长度 9");
    expect(markup).toContain("当前 Agent 修订评估");
    expect(markup).toContain("Withdrawn assessment");
    expect(markup).toContain("已撤回");
    expect(markup).toContain("不属于当前有效发现");
    expect(markup).toContain("The earlier result was traced to a malformed synthetic fixture.");
    const latestWithdrawal = markup.slice(markup.lastIndexOf("<li>"));
    expect(latestWithdrawal).not.toContain("严重度：critical");
  });
});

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
