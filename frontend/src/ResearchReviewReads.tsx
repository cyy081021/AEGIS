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
};
type Brief = { contract_version: number; run: RunSummary; draft: ReviewDraft | null };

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
    <p><Badge>待人工复核</Badge> · 结果契约 {draft.result_schema_ref.key} v{draft.result_schema_ref.version} · 快照 #{draft.snapshot_id}</p>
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

export function ResearchReviewBrief({ run }: { run: string }) {
  const { project, role } = useWorkbench();
  const allowed = canReadRuns(role);
  const result = useRead<Brief>(allowed ? researchReadPaths(project, "", run).brief : null, "private");
  const brief = result.loading ? null : result.data;
  if (!allowed || !idPattern.test(run)) return null;
  const current = brief && brief.contract_version === 1 && String(brief.run.id) === run;
  return <Panel title="人工复核草稿" action={<button type="button" onClick={result.reload}>重新核验草稿</button>}>
    {result.loading && <p role="status">正在核验已接纳结果与引用…</p>}
    {result.error && <p role="alert">{result.error}</p>}
    {brief && !current && <p role="alert">复核草稿的版本或运行编号不匹配。</p>}
    {brief && current && (brief.draft
      ? <Draft draft={brief.draft} />
      : <p>该运行当前没有可供复核的草稿。<Badge>{researchStatus(brief.run.state, brief.run.reason)}</Badge></p>)}
  </Panel>;
}
