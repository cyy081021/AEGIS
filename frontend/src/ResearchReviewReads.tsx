import { useState } from "react";
import { canReadRuns, researchReadPaths, type ResearchRecord } from "./useResearchRecord";
import { FixedArtifactPreview, fixedArtifactPreviewMax as workbenchPreviewMax } from "./FixedArtifactPreview";
import { Badge, Pager, Panel, useRead, useWorkbench } from "./shared";
import { researchStatus } from "./RuntimeStatus";
import { CommissionResources, type BudgetView } from "./CommissionResources";
import { CommissionDelivery } from "./CommissionDelivery";

type ID = string | number;

export type RunSummary = {
  id: ID;
  contract_version: number;
  revision: ID;
  state: string;
  goal_label?: string;
  goal_id: ID;
  goal_version: ID;
  reason?: string;
  material_commission?: boolean;
  updated_at?: string;
  progress?: string;
  reading_summary?: string;
};

export type RunPage = { contract_version: number; items: RunSummary[]; next_after: ID | null };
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
  stop_source_indices: number[] | null;
  sources: ReviewSource[];
  summary?: string;
  questions?: ReviewQuestion[];
  delegations?: SpecialistAssignment[];
};
export type Delivery = {
  local_check?: { label: string; program_sha256: string; samples: number; without_result?: string[]; paired_samples?: number };
  correction_note?: string;
  authorization_scope?: string;
  progress: string;
  budget_view?: BudgetView;
  answer: string;
  next: string;
  question_count: number;
  bound_decisions: number;
  read_count: number;
  include_originals?: boolean;
  missing_citations?: number[];
  unlisted_markers?: string[];
  stage_questions?: ReviewQuestion[];
  inputs: {
    name: string;
    label: string;
    artifact: { id: ID; version: ID; sha256: string };
    observations?: ID[];
    interrupted_request?: number;
    final_indices?: number[];
    cited_indices?: number[];
    cited_output_indices?: number[];
    quote_checks?: {
      citation_index: number;
      text: string;
      match: "unique" | "absent" | "multiple" | "unavailable";
      range?: { start: number; end: number };
    }[];
  }[];
};

type ReviewFollowup = {
  invocation_id: ID;
  snapshot_id: ID;
  output_index: number;
  input_index?: number;
  output_referenced: boolean;
  input_referenced: boolean;
  action: string;
  judgment: string;
};

type ReviewAction = {
  measurement?: {
    label: string;
    input_index?: number;
    output_index?: number;
    has_closing_list: boolean;
    input_referenced: boolean;
    output_referenced: boolean;
  };
  ordinal: number;
  invocation_id?: ID;
  control: string;
  state: string;
  execution_id?: ID;
  observation_id?: ID;
  artifact_id?: ID;
  artifact_version?: number;
  sha256?: string;
  input?: { id: ID; version: ID; sha256: string };
  followup?: ReviewFollowup;
};

export type Brief = {
  delivery?: Delivery;
  evidence_request?: { invocation_id: ID; rationale: string; unresolved?: string[] };
  ledger_corrections?: string[];
  contract_version: number;
  run: RunSummary;
  draft: ReviewDraft | null;
  recorded_actions?: ReviewAction[];
  model_findings?: AgentModelFinding[];
  report_markdown?: string;
};

export { workbenchPreviewMax };

export function sourcePreviewLength(range?: ReviewSource["range"]) {
  if (!range) return "4096";
  const isOffset = (value: ID) => /^(0|[1-9]\d*)$/.test(String(value));
  if (!isOffset(range.start) || !isOffset(range.end)) return null;
  const bytes = BigInt(range.end) - BigInt(range.start);
  if (bytes <= 0n) return null;
  return String(bytes < BigInt(workbenchPreviewMax) ? bytes : workbenchPreviewMax);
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
            {run.goal_label && <strong>{run.goal_label}</strong>}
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

const questionStates: Record<string, string> = {
  open: "仍待核对", answered: "原陈述获支持", refuted: "原陈述被反驳",
  unresolved: "尚无定论", unanswerable: "现有条件无法回答",
};

export function ReviewQuestions({ questions }: { questions: ReviewQuestion[] }) {
  if (!questions.length) return null;
  return <section>
    <h3>问题记录与判定</h3>
    <ul className="research-workbench-runs">{questions.map(question => <li key={question.key}>
      <p><strong>{question.key}</strong> · <Badge>{questionStates[question.state] ?? question.state}</Badge> <small>{question.state}</small></p>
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

export function ReviewDraftDetails({ draft, runID, showSummary = true, foldSources = false }: {
  draft: ReviewDraft; runID: ID; showSummary?: boolean; foldSources?: boolean;
}) {
  const ledger = draft.result_schema_ref.key === "research-step";
  const { navigate } = useWorkbench();
  // Carry the reviewed run, never unrelated selections from the current URL.
  const researchRun = String(runID);
  function readSource(source: ReviewSource) {
    const limit = sourcePreviewLength(source.range);
    if (!limit) return;
    navigate("research-workbench", {
      researchRun, artifact: source.id, version: String(source.version),
      offset: String(source.range?.start ?? 0), limit,
    });
  }
  const sourceRecords = <>
    <button type="button" onClick={() => navigate("context", { invocation: String(draft.invocation_id) })}>
      查看来源调用 #{draft.invocation_id}
    </button>
    <span className="muted"> · {draft.result_schema_ref.key} v{draft.result_schema_ref.version} · 快照 #{draft.snapshot_id}</span>
    <ul className="research-workbench-runs">
      {(draft.sources ?? []).map(source => <li key={source.citation_index}>
        {ledger && draft.stop_source_indices?.includes(source.citation_index) && <Badge>收尾已引用</Badge>}
        <p>#{source.citation_index} · {source.role} · {source.kind} #{source.id} v{source.version} · {source.representation}
          {source.range && <> · [{source.range.start}, {source.range.end})</>}
        </p>
        {source.excerpt_sha256 && <code>{source.excerpt_sha256}</code>}
        <div className="toolbar">
          {source.output && <button type="button" onClick={() => navigate("research-workbench", {
            researchRun, id: source.output!.execution_id, receipt: "research",
          })}>查看执行收据 #{source.output.execution_id}</button>}
          {(source.kind === "artifact" || source.kind === "execution_output") && sourcePreviewLength(source.range) &&
            <button type="button" onClick={() => readSource(source)}>
              {source.range ? "从引用范围起点预览" : "预览固定制品"}
            </button>}
        </div>
      </li>)}
    </ul>
  </>;
  return <div className="stack">
    {showSummary && draft.summary && <section>
      <h3>模型收尾说明</h3>
      <p>{draft.summary}</p>
      <p className="muted">请对照下方问题判定和固定来源核实这段说明。</p>
    </section>}
    {!ledger && draft.model_judgment && draft.model_judgment !== "finished" && <p>模型判断 · {draft.model_judgment}</p>}
    {draft.hypothesis && <p>模型假设 · {draft.hypothesis}</p>}
    {draft.stop_rationale && <p>停止依据 · {draft.stop_rationale}<Citations indices={draft.stop_source_indices ?? []} /></p>}
    {!!draft.conditions?.length && <p>适用条件 · {draft.conditions.join("、")}</p>}
    {!!draft.unresolved?.length && <p>未决事项 · {draft.unresolved.map(item =>
      item === "the agent proposed no question" ? "没有登记研究问题" :
      item === "the run finished without a question record" ? "运行结束时没有问题记录" : item
    ).join("、")}</p>}
    <ReviewQuestions questions={draft.questions ?? []} />
    <SpecialistAssignments assignments={draft.delegations ?? []} />
    {!!draft.model_statements?.length && <section>
      <h3>模型陈述</h3>
      <ul>{draft.model_statements.map((statement, i) => <li key={i}>
        {statement.text}<Citations indices={statement.source_indices} />
      </li>)}</ul>
    </section>}
    <section>
      <h3>{ledger ? "末轮送达的来源" : "引用的固定来源"}</h3>
      {ledger && <p>{draft.stop_source_indices == null
        ? "没有可核对的收尾引用清单。"
        : draft.stop_source_indices.length
          ? <>收尾明确引用了 {draft.stop_source_indices.map(n => "#" + n).join("、")}。编号仅在末轮有效。</>
          : "收尾未明确引用来源。"}</p>}
      {foldSources ? <details className="commission-source-records">
        <summary>查看全部 {draft.sources?.length ?? 0} 条来源及执行收据</summary>
        {sourceRecords}
      </details> : sourceRecords}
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

export function ReviewOutcome({ brief }: { brief: Brief }) {
  return <>
    {!!brief.ledger_corrections?.length && (
      <section className="commission-notice" data-limited="true" aria-label="问题判定更正">
        <h3>问题判定有更正</h3>
        <p>请先核对更正与当前判定。事件序号只表示账本内的顺序，无法据此判断模型答复是否已反映更正。</p>
        <ul>{brief.ledger_corrections.map((note, i) => <li key={i}>{note}</li>)}</ul>
      </section>
    )}
    {brief.delivery && <CommissionDelivery brief={brief}>
      {brief.delivery.local_check && <RecordedActions
        key={String(brief.run.id)} runID={brief.run.id} check={brief.delivery.local_check}
        actions={(brief.recorded_actions ?? []).filter(action => action.measurement)} />}
    </CommissionDelivery>}
  </>;
}

export function ReportDownload({ brief }: { brief: Brief }) {
  const markdown = brief.report_markdown;
  if (!markdown) return null;
  const final = brief.run.state === "finished" && brief.draft && (!brief.delivery || brief.draft.summary?.trim());
  const name = "research-run-" + brief.run.id + (final ? "" : "-revision-" + brief.run.revision);
  return <button type="button" onClick={() => downloadReport(markdown, name + ".md")}>
    {final ? "下载复核报告（Markdown）" : "下载阶段记录（Markdown）"}
  </button>;
}

const actionLabels = new Map([
  ["normal_input", "核对常规输入"],
  ["missing_public_id_input", "核对缺少公开标识的输入"],
  ["compare_reference", "比较参考样本"],
  ["compare_boundary", "比较边界样本"],
  ["inspect_structure", "检查程序结构"],
  ["request_evidence", "请求补充证据"],
  ["finish", "收尾"],
]);
const actionStateLabels = new Map([
  ["admitted", "已接纳"],
  ["work_enqueued", "已排队"],
  ["binding_inputs", "正在固定输入"],
  ["executing", "执行中"],
  ["observed", "已记录观察"],
  ["failed", "失败"],
  ["cancelled", "已取消"],
  ["unknown", "未知"],
]);
const judgmentLabels = new Map([
  ["pending", "待判断"],
  ["observed_conformance", "观察到符合预期"],
  ["observed_nonconformance", "观察到偏离预期"],
  ["insufficient", "证据不足"],
]);

function RecordedActions({ actions, runID, check }: {
  actions: ReviewAction[]; runID: ID; check?: Delivery["local_check"];
}) {
  const { navigate } = useWorkbench();
  const [comparing, setComparing] = useState<number | null>(null);
  const heading = check?.label ?? "操作、观察与后续回报";
  return <section aria-label={heading}>
    <h3>{heading}</h3>
    {check && <>
      <p>本次允许校验 {check.samples} 项固定样本。{!actions.length && "尚无登记的本机校验操作。"}</p>
      {check.without_result && <p>
        <strong>已取得实测结果 {check.samples - check.without_result.length} / {check.samples} 项</strong>
        {check.without_result.length > 0 && <span className="commission-gap"> · 未取得结果的样本为 {check.without_result.join("、")}</span>}
      </p>}
      <details><summary>核对固定程序版本</summary><p>SHA-256 <code>{check.program_sha256}</code></p></details>
    </>}
    <ol className="research-workbench-runs">{actions.map(action => {
      const next = action.followup;
      const measured = action.measurement;
      const input = action.input;
      const output = action.state === "observed" && action.execution_id && action.observation_id &&
        action.artifact_id && action.artifact_version && action.sha256 &&
        { id: action.artifact_id, version: action.artifact_version, sha256: action.sha256 };
      const open = comparing === action.ordinal;
      return <li key={action.ordinal}>
        <p><strong>操作 #{action.ordinal} · {measured?.label ?? actionLabels.get(action.control) ?? action.control}</strong>
          {" · "}{actionStateLabels.get(action.state) ?? action.state}</p>
        {measured ? <>
          {measured.input_index && <p>末轮样本 #{measured.input_index}
            {measured.has_closing_list && (measured.input_referenced ? "（已引用）" : "（未引用）")}</p>}
          {measured.output_index ? <p>末轮实测输出 #{measured.output_index}
            {measured.has_closing_list && (measured.output_referenced ? "（已引用）" : "（未引用）")}</p>
            : <p>尚未核实末轮收到完整输出。</p>}
          {output && <small>请对照原件核实答复。引用本身不能证明判断正确。</small>}
        </> : next ? <>
          <p>收到结果后，模型{next.judgment === "pending" ? "尚未下结论" :
            next.judgment === "insufficient" ? "认为证据不足" : judgmentLabels.get(next.judgment) ?? next.judgment}，建议{actionLabels.get(next.action) ?? next.action}。</p>
          <ul>
            <li>收到完整输出 #{next.output_index}（本轮建议{next.output_referenced ? "引用" : "未引用"}）</li>
            {next.input_index ? <li>收到完整固定输入 #{next.input_index}（本轮建议{next.input_referenced ? "引用" : "未引用"}）</li>
              : action.input && <li>固定输入的送达编号未知。</li>}
          </ul>
        </> : action.observation_id ? <p>后续回报未知。尚未核实完整输出的送达和建议引用。</p> : <p>未记录观察</p>}
        <div className="toolbar">
          {input && !!output && <button type="button" aria-expanded={open}
            onClick={() => setComparing(open ? null : action.ordinal)}>{open ? "收起原件对照" : "对照固定输入与实际输出"}</button>}
          {action.execution_id && <button type="button" onClick={() => navigate("research-workbench", {
            id: String(action.execution_id), receipt: "research", researchRun: String(runID),
          })}>执行回执 #{action.execution_id}</button>}
        </div>
        {open && input && !!output && <div className="research-workbench-columns measured-pair">
          <section aria-label="本次固定输入"><h4>固定输入</h4><FixedArtifactPreview artifact={input} /></section>
          <section aria-label="本次实际输出"><h4>实际输出</h4><FixedArtifactPreview artifact={output} /></section>
        </div>}
        <details>
          <summary>核对调用、观察和原件版本</summary>
          <p>{action.invocation_id ? `操作来源调用 #${action.invocation_id}` : "操作来源调用未知"} · <code>{action.control}</code> · <code>{action.state}</code></p>
          {action.observation_id && <p>观察 #{action.observation_id}
            {action.artifact_id && action.artifact_version && <> · 输出制品 #{action.artifact_id} v{action.artifact_version}
              {action.sha256 && <> · SHA-256 <code>{action.sha256}</code></>}
            </>}</p>}
          {input && <p>固定输入制品 #{input.id} v{input.version} · SHA-256 <code>{input.sha256}</code></p>}
          {next && <>
            <p>后续调用 #{next.invocation_id}（快照 #{next.snapshot_id}）</p>
            <p>本轮模型判断 {judgmentLabels.get(next.judgment)} <code>{next.judgment}</code>
              {" · "}建议动作 {actionLabels.get(next.action)} <code>{next.action}</code></p>
          </>}
        </details>
      </li>;
    })}</ol>
  </section>;
}

export function ResearchReviewBrief({ record }: { record: ResearchRecord }) {
  const { navigate, actor, project, role, epoch, privateReadEpoch } = useWorkbench();
  const { detail, brief: result, snapshot: brief } = record;
  if (!record.allowed || !record.base) return null;
  const loading = detail.loading || result.loading;
  return <Panel title="研究运行与证据" action={<button type="button" onClick={() => {
    detail.reload();
    result.reload();
  }}>重新核验记录</button>}>
    {loading && !brief && <p role="status">正在核验已接纳结果与引用…</p>}
    {result.error && <p role="alert">{result.error}</p>}
    {!loading && !brief && result.data && <p role="alert">暂无与当前运行版本一致的报告。</p>}
    {brief && <>
      {brief.run.goal_label && <h3>{brief.run.goal_label}</h3>}
      {brief.delivery && <div className="toolbar">
        <span>{brief.delivery.progress}</span>
        <button type="button" onClick={() => navigate("research-commission", { run: String(brief.run.id) })}>
          返回这项委托
        </button>
      </div>}
      <ReviewOutcome brief={brief} />
      {brief.evidence_request && !brief.draft && brief.run.state === "needs_evidence" &&
        brief.run.reason === "model_requested_evidence" && <section aria-label="模型补证请求">
        <h3>模型请求补证后已停止</h3>
        <p>模型给出的理由（调用 #{brief.evidence_request.invocation_id}）　{brief.evidence_request.rationale}</p>
        {!!brief.evidence_request.unresolved?.length && <details>
          <summary>模型仍有的疑问</summary>
          <ul>{brief.evidence_request.unresolved.map((item, i) => <li key={i}>{item}</li>)}</ul>
        </details>}
        {!brief.recorded_actions?.length && <p>本次没有已登记的操作。</p>}
        <p>这次请求没有发起操作，也不会自动继续。请先核对已有材料和实际执行记录，再决定是否需要补充。</p>
      </section>}
      {brief.delivery?.budget_view && <details>
        <summary>查看本次记录的预算与用量</summary>
        <CommissionResources run={{ ...brief.run, budget_view: brief.delivery.budget_view }} />
      </details>}
      <AgentModelFindings findings={brief.model_findings ?? []} />
      {!brief.delivery && !!brief.recorded_actions?.length && <RecordedActions
        key={JSON.stringify([actor, project, role, epoch, privateReadEpoch, brief.run.id, brief.run.revision])}
        actions={brief.recorded_actions} runID={brief.run.id} />}
      {brief.draft
        ? <ReviewDraftDetails draft={brief.draft} runID={brief.run.id} showSummary={!brief.delivery} foldSources={Boolean(brief.delivery)} />
        : <p>该运行当前没有可供复核的草稿。<Badge>{researchStatus(brief.run.state, brief.run.reason)}</Badge></p>}
      {!brief.draft && <ReviewQuestions questions={brief.delivery?.stage_questions ?? []} />}
      {!loading && <ReportDownload brief={brief} />}
    </>}
  </Panel>;
}
