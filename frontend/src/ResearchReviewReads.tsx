import { useState } from "react";
import { Badge, Pager, Panel, useRead, useWorkbench } from "./shared";
import { researchStatus } from "./RuntimeStatus";

type ID = string | number;

type RunSummary = {
  id: ID;
  contract_version: number;
  revision: ID;
  state: string;
  goal_id: ID;
  goal_version: ID;
  reason?: string;
};

type RunPage = { contract_version: number; items: RunSummary[]; next_after: ID | null };
type Statement = { text: string; source_indices: number[] };
type ReviewSource = {
  citation_index: number;
  kind: string;
  id: string;
  version: ID;
  role: string;
  representation: string;
  range?: { start: ID; end: ID };
  excerpt_sha256?: string;
  output?: { execution_id: string; role: string; ordinal: number };
};
type ReviewEvidence = {
  kind: string;
  id: ID;
  version: ID;
  offset: ID;
  length: ID;
  sha256: string;
  excerpt_sha256: string;
};
type ReviewCheck = { kind: string; outcome: string; basis?: string; evidence?: ReviewEvidence | null };
type ReviewQuestion = {
  key: string;
  statement: string;
  state: string;
  reason?: string;
  checks: ReviewCheck[];
  pending_checks?: string[];
  legacy_label_only?: boolean;
  label_only_checks?: string[];
};
type FixedDelegationSource = {
  kind: string;
  id: ID;
  version: ID;
  origin: string;
  role: string;
  representation: string;
  original_sha256: string;
  range?: { start: ID; end: ID };
  excerpt_sha256?: string;
};
type Delegation = {
  result_citation_index: number;
  invocation_id: ID;
  snapshot_id: ID;
  fixed_source: FixedDelegationSource;
};
type SpecialistAssignment = {
  ordinal: number;
  specialist: string;
  question_key: string;
  purpose: string;
  source_invocation_id: ID;
  input_snapshot_id: ID;
  manifest: { manifest_id: ID; manifest_version: ID; manifest_sha256: string; capability: string; capability_epoch: ID };
  state: string;
  result_invocation_id?: ID;
  result_snapshot_id?: ID;
  summary?: string;
  result_sources?: Delegation[];
};
type AgentFindingAssessment = {
  question_key: string;
  question_outcome?: "supports" | "contradicts";
  title: string;
  severity: string;
  severity_basis: string;
  impact: string;
  conditions: string[];
  reproduction: string[];
  remediation: string;
};
type AgentFindingEvidence = {
  kind: string;
  id: ID;
  version: ID;
  sha256: string;
  excerpt_sha256: string;
  offset: ID;
  length: ID;
};
type AgentFindingRecord = {
  finding_id: ID;
  conclusion_id: ID;
  conclusion_version: ID;
  artifact_id: ID;
  artifact_version: ID;
  assessment_sha256: string;
  evidence_set_version: ID;
};
type AgentFindingRevision = {
  contract: string;
  disposition: "withdrawn" | "revised" | string;
  reason: string;
  previous: AgentFindingRecord;
};
type AgentModelFinding = {
  contract: string;
  assessment: AgentFindingAssessment;
  record: AgentFindingRecord;
  evidence: AgentFindingEvidence[];
  invocation_id: ID;
  snapshot_id: ID;
  question?: { statement: string; state: string; pending_checks: string[]; checks: { kind: string; outcome: string; basis: string; evidence?: AgentFindingEvidence }[] };
  revision?: AgentFindingRevision;
};
type ReviewDraft = {
  invocation_id: ID;
  snapshot_id: ID;
  result_schema_ref: { key: string; version: number; sha256: string };
  model_judgment: string;
  hypothesis: string;
  model_statements: Statement[];
  conditions: string[];
  unresolved: string[];
  stop_rationale: string;
  stop_source_indices: number[];
  sources: ReviewSource[];
  summary?: string;
  questions?: ReviewQuestion[];
  delegations?: SpecialistAssignment[];
};
type Brief = {
  contract_version: number;
  run: RunSummary;
  draft: ReviewDraft | null;
  model_findings?: AgentModelFinding[];
  report_markdown?: string;
};

export const workbenchPreviewMax = 16384;
const idPattern = /^[1-9]\d*$/;

export function sourcePreviewLength(range?: ReviewSource["range"]) {
  if (!range) return "4096";
  const isOffset = (value: ID) => /^(0|[1-9]\d*)$/.test(String(value));
  if (!isOffset(range.start) || !isOffset(range.end)) return null;
  const bytes = BigInt(range.end) - BigInt(range.start);
  if (bytes <= 0n) return null;
  return String(bytes < BigInt(workbenchPreviewMax) ? bytes : workbenchPreviewMax);
}
const canReadRuns = (role: string) => role === "editor" || role === "owner";

export function researchReadPaths(project: string, after: string, run: string) {
  const base = idPattern.test(project) ? "/projects/" + project + "/research-checks" : null;
  return {
    list: base && (!after || idPattern.test(after)) ? base + "?" +
      new URLSearchParams(after ? { limit: "20", after } : { limit: "20" }).toString() : null,
    brief: base && idPattern.test(run) ? base + "/" + run + "/review-brief" : null,
  };
}

function useOpenRun() {
  const { navigate, params } = useWorkbench();
  return (id: ID) => {
    const next = new URLSearchParams(params);
    if (next.get("researchRun") === String(id)) return;
    for (const key of ["id", "receipt", "artifact", "version", "offset", "limit", "finding"])
      next.delete(key);
    next.set("researchRun", String(id));
    navigate("research-workbench", Object.fromEntries(next));
  };
}

export function ResearchRunDiscovery() {
  const { project, role, params } = useWorkbench();
  const [after, setAfter] = useState("");
  const openRun = useOpenRun();
  const allowed = canReadRuns(role);
  const result = useRead<RunPage>(allowed ? researchReadPaths(project, after, "").list : null, "private");
  const page = result.loading ? null : result.data;
  const current = params.get("researchRun");
  return <Panel title="我的研究运行" action={allowed && <button type="button" onClick={result.reload}>刷新运行列表</button>}>
    {!allowed && <p>需要项目编辑权限才能读取自己的研究运行。</p>}
    {result.loading && <p role="status">正在读取运行列表…</p>}
    {result.error && <p role="alert">{result.error}</p>}
    {page && (page.contract_version !== 1 ? <p role="alert">运行列表版本暂不支持。</p> : <>
      {!page.items.length && <p>当前成员代次没有可见运行。</p>}
      {!!page.items.length && <ul className="research-workbench-runs">
        {page.items.map(run => <li key={String(run.id)}>
          <button type="button" aria-current={current === String(run.id) ? "true" : undefined}
            onClick={() => openRun(run.id)}>查看运行 #{run.id}</button>
          <div><Badge>{researchStatus(run.state, run.reason)}</Badge>
            {run.goal_id ? <span>目标 #{run.goal_id} v{run.goal_version}</span> : null}
            <span>契约 v{run.contract_version} · 修订 {run.revision}</span>
          </div>
        </li>)}
      </ul>}
      <Pager after={after} next={page.next_after} onChange={setAfter} />
    </>)}
  </Panel>;
}

function Citations({ indices }: { indices: number[] }) {
  return indices.length ? <span className="muted"> · 引用 {indices.map(n => "#" + n).join("、")}</span> : null;
}

export function ReviewQuestions({ questions }: { questions: ReviewQuestion[] }) {
  if (!questions.length) return null;
  return <section>
    <h3>问题记录与判定</h3>
    <ul className="research-workbench-runs">{questions.map(question => <li key={question.key}>
      <p><strong>{question.key}</strong> · <Badge>{question.state}</Badge></p>
      <p>{question.statement}</p>
      {question.reason && <p>记录原因：{question.reason}</p>}
      {question.legacy_label_only && <p className="muted">此问题没有绑定来源引用，无法从原始字节追溯。</p>}
      {!question.checks?.length && <p className="muted">没有记录检查项。</p>}
      {!!question.checks?.length && <ul>{question.checks.map((check, i) => <li key={`${check.kind}-${i}`}>
        <p>检查 {check.kind} · 结果：{check.outcome || "未记录"}{check.basis ? ` · 依据：${check.basis}` : ""}</p>
        {check.evidence
          ? <p className="muted">固定证据：{check.evidence.kind} #{check.evidence.id} v{check.evidence.version} · 字节偏移 {check.evidence.offset}，长度 {check.evidence.length} · 原文 SHA-256 <code>{check.evidence.sha256}</code> · 摘录 SHA-256 <code>{check.evidence.excerpt_sha256}</code></p>
          : check.outcome
            ? <p className="muted">此结果未绑定固定来源，当前无法独立追溯。</p>
            : <p className="muted">结果尚未记录。</p>}
      </li>)}</ul>}
      {!!question.pending_checks?.length && <p>待检查：{question.pending_checks.join("、")}</p>}
      {!!question.label_only_checks?.length && <p className="muted">未绑定来源的标签式判定：{question.label_only_checks.join("、")}</p>}
    </li>)}</ul>
  </section>;
}

export function SpecialistAssignments({ assignments }: { assignments: SpecialistAssignment[] }) {
  if (!assignments.length) return null;
  return <section>
    <h3>Specialist 分工记录</h3>
    <p className="muted">分工摘要仅作上下文，不是原始证据；请按下列固定结果来源追溯材料。</p>
    <ul className="research-workbench-runs">{assignments.map(assignment => <li key={assignment.ordinal}>
      <p><strong>{assignment.specialist}</strong> · <Badge>{assignment.state}</Badge> · 问题 {assignment.question_key}</p>
      <p>任务：{assignment.purpose}</p>
      <p>起始调用 #{assignment.source_invocation_id} · 输入快照 #{assignment.input_snapshot_id}</p>
      <p>Manifest #{assignment.manifest.manifest_id} v{assignment.manifest.manifest_version} · SHA-256 <code>{assignment.manifest.manifest_sha256}</code></p>
      <p>Capability {assignment.manifest.capability} · 授权代次 {assignment.manifest.capability_epoch}</p>
      {assignment.result_invocation_id && <p>最终 worker 调用 #{assignment.result_invocation_id}
        {assignment.result_snapshot_id ? ` · 结果快照 #${assignment.result_snapshot_id}` : ""}</p>}
      {!assignment.result_invocation_id && <p className="muted">尚无最终 worker 调用。</p>}
      {assignment.summary && <p>Worker 摘要（上下文，不是原始证据）：{assignment.summary}</p>}
      {!!assignment.result_sources?.length
        ? <ul>{assignment.result_sources.map((item, i) => <li key={`${item.invocation_id}-${item.result_citation_index}-${i}`}>
          固定结果来源 #{item.result_citation_index} · 调用 #{item.invocation_id} · 快照 #{item.snapshot_id} · {item.fixed_source.kind} #{item.fixed_source.id} v{item.fixed_source.version} · {item.fixed_source.role} · {item.fixed_source.representation}
          {item.fixed_source.range && <> · 字节范围 [{item.fixed_source.range.start}, {item.fixed_source.range.end})</>}
          <div>原文 SHA-256 <code>{item.fixed_source.original_sha256}</code>
            {item.fixed_source.excerpt_sha256 && <> · 摘录 SHA-256 <code>{item.fixed_source.excerpt_sha256}</code></>}
          </div>
        </li>)}</ul>
        : <p className="muted">没有固定结果来源记录。</p>}
    </li>)}</ul>
  </section>;
}

export function AgentModelFindings({ findings }: { findings: AgentModelFinding[] }) {
  if (!findings.length) return null;
  const latest = new Map<string, number>();
  findings.forEach((finding, index) => {
    const key = String(finding.record.finding_id);
    const previous = latest.get(key);
    if (previous === undefined || BigInt(findings[previous].record.conclusion_version) <= BigInt(finding.record.conclusion_version))
      latest.set(key, index);
  });
  return <section>
    <h3>模型评估候选</h3>
    <p className="muted">这是模型明确保存、并绑定固定证据的候选评估；不等同于正式独立审查结论。正式审查与研究执行分开，研究执行不会等待人工步骤。</p>
    <ul className="research-workbench-runs">{findings.map((finding, index) => {
      const { assessment, record } = finding;
      const isLatest = latest.get(String(record.finding_id)) === index;
      const revision = finding.revision?.contract === "finding-revision@1" ? finding.revision : undefined;
      const withdrawn = isLatest && revision?.disposition === "withdrawn";
      const superseding = latest.get(String(record.finding_id));
      return <li key={`${record.finding_id}-${index}`}>
        <p><strong>{assessment.title}</strong> · {withdrawn
          ? <><Badge>已撤回</Badge> · 不属于当前有效发现</>
          : !isLatest
            ? <><Badge>历史评估</Badge> · 已被后续评估取代（结论版本 {record.conclusion_version} → {findings[superseding!].record.conclusion_version}）</>
            : <><Badge>{revision?.disposition === "revised" ? "当前 Agent 修订评估" : "Agent 评估候选"}</Badge> · 严重度：{assessment.severity}</>}</p>
        {isLatest && revision && <p>结论版本 {revision.previous.conclusion_version} → {record.conclusion_version} · 修订原因：{revision.reason}</p>}
        {withdrawn && <dl className="record-list"><dt>历史结论身份</dt><dd>Finding #{record.finding_id} · 结论 #{record.conclusion_id} v{record.conclusion_version} · Artifact #{record.artifact_id} v{record.artifact_version}</dd></dl>}
        {!withdrawn && <>
        <dl className="record-list">
          <dt>问题记录</dt><dd>{assessment.question_key}</dd>
          {finding.question && <>
            <dt>原始问题陈述</dt><dd>{finding.question.statement}</dd>
            <dt>问题结论与评估关系</dt><dd>{finding.question.state} · {assessment.question_outcome === "contradicts" ? "证据推翻原陈述，漏洞判断见下列依据" : "证据支持原陈述，漏洞判断见下列依据"}</dd>
          </>}
          <dt>严重度依据</dt><dd>{assessment.severity_basis}</dd>
          <dt>影响</dt><dd>{assessment.impact}</dd>
          <dt>修复建议</dt><dd>{assessment.remediation}</dd>
          <dt>Finding</dt><dd>#{record.finding_id}</dd>
          <dt>结论节点</dt><dd>#{record.conclusion_id} v{record.conclusion_version}</dd>
          <dt>评估 Artifact</dt><dd>#{record.artifact_id} v{record.artifact_version} · SHA-256 <code>{record.assessment_sha256}</code></dd>
          <dt>Evidence set</dt><dd>v{record.evidence_set_version}</dd>
          <dt>来源调用</dt><dd>#{finding.invocation_id} · 固定快照 #{finding.snapshot_id}</dd>
        </dl>
        {finding.question && <>
          <h4>原问题的检查记录</h4>
          <ul>{finding.question.checks.map((check, i) => <li key={i}>{check.kind} · {check.outcome || "尚未执行"} · {check.basis}</li>)}</ul>
          {!!finding.question.pending_checks.length && <p>尚未完成的检查：{finding.question.pending_checks.join("、")}</p>}
        </>}
        {!!assessment.conditions?.length && <><h4>适用条件</h4><ul>{assessment.conditions.map((item, i) => <li key={i}>{item}</li>)}</ul></>}
        {!!assessment.reproduction?.length && <><h4>复现步骤</h4><ol>{assessment.reproduction.map((item, i) => <li key={i}>{item}</li>)}</ol></>}
        <h4>固定证据</h4>
        {!!finding.evidence?.length
          ? <ul>{finding.evidence.map((evidence, i) => <li key={`${evidence.kind}-${evidence.id}-${i}`}>
            {evidence.kind} #{evidence.id} v{evidence.version} · 字节偏移 {evidence.offset}，长度 {evidence.length}
            <div>原文 SHA-256 <code>{evidence.sha256}</code> · 摘录 SHA-256 <code>{evidence.excerpt_sha256}</code></div>
          </li>)}</ul>
          : <p className="muted">此候选没有固定证据条目。</p>}
        </>}
      </li>;
    })}</ul>
  </section>;
}

function Draft({ draft }: { draft: ReviewDraft }) {
  const { navigate, params } = useWorkbench();
  function readSource(source: ReviewSource) {
    const limit = sourcePreviewLength(source.range);
    if (!limit) return;
    const next = new URLSearchParams(params);
    next.set("artifact", source.id);
    next.set("version", String(source.version));
    next.set("offset", String(source.range?.start ?? 0));
    next.set("limit", limit);
    navigate("research-workbench", Object.fromEntries(next));
  }
  return <div className="stack">
    <p><Badge>正式独立复核草稿</Badge> · 结果契约 {draft.result_schema_ref.key} v{draft.result_schema_ref.version} · 快照 #{draft.snapshot_id}</p>
    <button type="button" onClick={() => navigate("context", { invocation: String(draft.invocation_id) })}>
      查看来源调用 #{draft.invocation_id}
    </button>
    <dl className="record-list">
      <dt>模型判断</dt><dd>{draft.model_judgment}</dd>
      <dt>模型假设</dt><dd>{draft.hypothesis}</dd>
      <dt>停止依据</dt><dd>{draft.stop_rationale}<Citations indices={draft.stop_source_indices ?? []} /></dd>
      {!!draft.conditions?.length && <><dt>适用条件</dt><dd>{draft.conditions.join("；")}</dd></>}
      {!!draft.unresolved?.length && <><dt>未决事项</dt><dd>{draft.unresolved.join("；")}</dd></>}
    </dl>
    {draft.summary && <section><h3>账本摘要</h3><p>{draft.summary}</p><p className="muted">这是运行摘要，不替代问题判定或固定来源。</p></section>}
    <ReviewQuestions questions={draft.questions ?? []} />
    <SpecialistAssignments assignments={draft.delegations ?? []} />
    {!!draft.model_statements?.length && <section>
      <h3>模型陈述</h3>
      <ul>{draft.model_statements.map((statement, i) => <li key={i}>
        {statement.text}<Citations indices={statement.source_indices} />
      </li>)}</ul>
    </section>}
    <section>
      <h3>引用的固定来源</h3>
      <ul className="research-workbench-runs">
        {(draft.sources ?? []).map(source => <li key={source.citation_index}>
          <p>#{source.citation_index} · {source.role} · {source.kind} #{source.id} v{source.version} · {source.representation}
            {source.range && <> · [{source.range.start}, {source.range.end})</>}
          </p>
          {source.excerpt_sha256 && <code>{source.excerpt_sha256}</code>}
          <div className="toolbar">
            {source.output && <button type="button" onClick={() => navigate("research-workbench", {
              ...Object.fromEntries(params), id: source.output!.execution_id, receipt: "research",
            })}>查看执行收据 #{source.output.execution_id}</button>}
            {(source.kind === "artifact" || source.kind === "execution_output") && sourcePreviewLength(source.range) &&
              <button type="button" onClick={() => readSource(source)}>
                {source.range ? "从引用范围起点预览" : "预览固定制品"}
              </button>}
          </div>
        </li>)}
      </ul>
    </section>
  </div>;
}

function downloadReport(markdown: string, filename: string) {
  const blob = new Blob([markdown], { type: "text/markdown;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  try {
    const link = document.createElement("a");
    link.href = url;
    link.download = filename;
    link.click();
  } finally {
    window.setTimeout(() => URL.revokeObjectURL(url), 0);
  }
}

export function ResearchReviewBrief({ run }: { run: string }) {
  const { project, role } = useWorkbench();
  const allowed = canReadRuns(role);
  const result = useRead<Brief>(allowed ? researchReadPaths(project, "", run).brief : null, "private");
  const brief = result.loading || result.error ? null : result.data;
  if (!allowed || !idPattern.test(run)) return null;
  const current = brief && brief.contract_version === 1 && String(brief.run.id) === run;
  const markdown = brief?.report_markdown;
  return <Panel title="研究运行与证据" action={<button type="button" onClick={result.reload}>重新核验记录</button>}>
    {result.loading && <p role="status">正在核验已接纳结果与引用…</p>}
    {result.error && <p role="alert">{result.error}</p>}
    {brief && !current && <p role="alert">复核草稿的版本或运行编号不匹配。</p>}
    {brief && current && <>
      <AgentModelFindings findings={brief.model_findings ?? []} />
      {brief.draft
        ? <Draft draft={brief.draft} />
        : <p>该运行当前没有可供复核的草稿。<Badge>{researchStatus(brief.run.state, brief.run.reason)}</Badge></p>}
      {markdown && <button type="button" onClick={() => downloadReport(markdown,
        brief.draft ? `research-run-${run}.md` : `research-run-${run}-revision-${brief.run.revision}.md`)}>
        {brief.draft ? "下载复核报告（Markdown）" : "下载阶段记录（Markdown）"}
      </button>}
    </>}
  </Panel>;
}
