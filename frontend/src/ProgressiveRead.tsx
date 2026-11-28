import {useEffect, useRef, useState} from "react";
import type {InvocationDetail} from "./InvocationCapacity";
import {ApiError} from "./api";
import {parse} from "./codec";
import {invocationStatus} from "./RuntimeStatus";
import {useRead, useWorkbench} from "./shared";

type ID = number | string;
type Span = {start: number; end: number};
type FixedSource = {
  kind: string; id: ID; version: number; representation: string;
  original_sha256: string; excerpt_sha256?: string; range?: Span; content?: string;
};
type Candidate = {
  handle: string; title: string; source: FixedSource; original_bytes: number;
  body_availability: "locator_only" | "bounded_range";
  delivery: "none" | "partial" | "complete"; covered_ranges?: Span[];
};
type Receipt = {handle: string; citation_index: number; content_state: string; source: FixedSource};
type Projection = {
  mode: "confirmed-ranges@1"; candidates: Candidate[]; available_actions: string[];
  remaining_model_calls_after_this_turn: number; remaining_tool_calls: number;
  remaining_token_budget_before_this_turn: number;
  tool_result?: {confirmed_ranges?: Receipt[]};
};
type Step = {action: "read"; handles: string[]} | {action: "search"; query: string};
type Approval = Span & {handle: string; version: number; original_sha256: string};
type RangeInput = {start: string; end: string; checked: boolean};
type FeedbackView = {mode: string; catalog_snapshot_id: ID; expires_at: string};
type Advance = {request_key: string; revision: number; confirm_read?: {proposal_invocation_id: bigint; ranges: Approval[]}};

export const progressiveMode = "confirmed-ranges@1";

function projectionFor(record: InvocationDetail) {
  if ((record.result_schema_ref ?? record.provider_outcome?.result_schema_ref)?.key !== "document-feedback")
    return null;
  const last = record.effective_messages?.at(-1);
  if (last?.role !== "user") return null;
  try {
    const value = parse<Projection>(last.content);
    return value?.mode === progressiveMode && Array.isArray(value.candidates) && Array.isArray(value.available_actions)
      ? value : null;
  } catch {
    return null;
  }
}

function spanLabel(span: Span) {
  return "[" + span.start + ", " + span.end + ") 字节";
}

function CandidateIdentity({candidate}: {candidate: Candidate}) {
  const {source} = candidate;
  return <>
    <div>{source.kind} #{source.id} v{source.version} · 原件 {candidate.original_bytes} 字节</div>
    <div>原件 SHA-256 <code>{source.original_sha256}</code></div>
    <div>{candidate.body_availability === "locator_only" ? "仅目录定位" :
      "目录允许范围 " + (source.range ? spanLabel(source.range) : "未知")}</div>
    <div>本轮账本覆盖 · {({none:"无正文", partial:"部分摘录", complete:"目录范围已完整选入"})[candidate.delivery]}
      {candidate.covered_ranges?.length ? " · " + candidate.covered_ranges.map(spanLabel).join("、") : ""}</div>
  </>;
}

function uncovered(candidate: Candidate) {
  const range = candidate.source.range;
  if (candidate.body_availability !== "bounded_range" || !range) return [];
  const open: Span[] = [];
  let start = range.start;
  for (const covered of candidate.covered_ranges ?? []) {
    if (start < covered.start) open.push({start, end: covered.start});
    start = covered.end;
  }
  if (start < range.end) open.push({start, end: range.end});
  return open;
}

function approvalFor(candidate: Candidate, input?: RangeInput): Approval | null {
  if (!input?.checked || !/^\d+$/.test(input.start) || !/^\d+$/.test(input.end)) return null;
  const start = Number(input.start), end = Number(input.end);
  if (start >= end || !uncovered(candidate).some(gap => start >= gap.start && end <= gap.end)) return null;
  const {version, original_sha256} = candidate.source;
  return {handle: candidate.handle, version, original_sha256, start, end};
}

export function readCatalogExcerpt(sources: FixedSource[], candidate: Candidate, range: Span) {
  const pin = candidate.source;
  const source = sources.find(s =>
    String(s.id) === String(pin.id) && s.kind === pin.kind && s.version === pin.version &&
    s.representation === pin.representation && s.original_sha256 === pin.original_sha256 &&
    s.excerpt_sha256 === pin.excerpt_sha256 && s.range?.start === pin.range?.start && s.range?.end === pin.range?.end);
  if (!source?.range || typeof source.content !== "string") throw new Error("预览的固定来源不可用");
  const bytes = new TextEncoder().encode(source.content);
  const start = range.start - source.range.start, end = range.end - source.range.start;
  if (start < 0 || start >= end || end > bytes.length || bytes.length !== source.range.end - source.range.start)
    throw new Error("所选范围超出目录固定区间");
  try {
    return new TextDecoder("utf-8", {fatal: true, ignoreBOM: true}).decode(bytes.subarray(start, end));
  } catch {
    throw new Error("所选范围截断了 UTF-8 字符");
  }
}

const inputStages: Record<string, string> = {
  prepared: "已装配，尚无派发证据",
  dispatch_checkpoint: "已登记派发，接收结果未知",
  response_recorded: "已记录接收端响应",
};

export function ProgressiveReceipts({record}: {record: InvocationDetail}) {
  const confirmed = projectionFor(record)?.tool_result?.confirmed_ranges;
  if (!confirmed?.length) return null;
  const evidence = record.input_evidence || "prepared";
  return <div className="stack" data-progressive-receipt data-invocation={record.id} data-content-state={evidence}>
    <p>补读确认 · 调用 #{record.id} · {inputStages[evidence] ?? "交付状态未知"}</p>
    <ul>{confirmed.map(({handle,citation_index,source,content_state}) => <li key={handle}>
      {handle} · 当前引用 #{citation_index} · {source.kind} #{source.id} v{source.version}
      {source.range && " · " + spanLabel(source.range)}
      <div>装配记录 · {content_state === "prepared" ? "已准备" : content_state}
        {source.excerpt_sha256 && <> · 片段 SHA-256 <code>{source.excerpt_sha256}</code></>}</div>
    </li>)}</ul>
  </div>;
}

export function ProgressiveCatalog({record}: {record: InvocationDetail}) {
  const projection = projectionFor(record);
  if (!projection) return null;
  return <details>
    <summary>本轮目录与正文覆盖</summary>
    <ul>{projection.candidates.map(candidate => <li key={candidate.handle}>
      <strong>{candidate.handle} · {candidate.title}</strong>
      <CandidateIdentity candidate={candidate}/>
    </li>)}</ul>
  </details>;
}

function RangePreview({path, selected, busy, onConfirm}: {
  path: string; selected: {candidate: Candidate; range: Approval}[]; busy: boolean; onConfirm: () => void;
}) {
  const catalog = useRead<{fixed_sources?: FixedSource[]}>(path, "private");
  if (catalog.loading) return <p role="status">正在核对预览原文…</p>;
  if (catalog.error) return <p role="alert">{catalog.error}</p>;
  if (!catalog.data) return null;
  let previews: string[];
  try {
    const sources = catalog.data.fixed_sources ?? [];
    previews = selected.map(({candidate, range}) => readCatalogExcerpt(sources, candidate, range));
  } catch (error) {
    return <p role="alert">{(error as Error).message}</p>;
  }
  return <section aria-label="所选范围预览" className="stack">
    <p>仅预览 · 尚未提交确认</p>
    {selected.map(({candidate, range}, i) => <div key={range.handle} data-progressive-preview={range.handle}>
      <strong>{candidate.title} · v{range.version} · {spanLabel(range)}</strong>
      <pre>{previews[i]}</pre>
    </div>)}
    <button className="primary" type="button" disabled={busy} onClick={onConfirm}>{busy ? "正在提交确认…" : "确认并继续"}</button>
  </section>;
}

function Proposal({record, projection, proposal, settings, conversation, revision, readonly, onChanged}: {
  record: InvocationDetail; projection: Projection; proposal: Step; settings: FeedbackView;
  conversation: ID; revision: number; readonly: boolean; onChanged: () => void;
}) {
  const {api, project} = useWorkbench();
  const [entries, setEntries] = useState<Record<string, RangeInput>>({});
  const [preview, setPreview] = useState(false);
  const [busy, setBusy] = useState(false);
  const [posted, setPosted] = useState(false);
  const [note, setNote] = useState("");
  const [error, setError] = useState("");
  const expires = Date.parse(settings.expires_at);
  const [expired, setExpired] = useState(() => !(Date.now() < expires));
  const request = useRef<Advance | null>(null);
  const submitting = useRef(false);
  useEffect(() => {
    const timer = window.setTimeout(() => setExpired(true), Math.max(0, expires - Date.now()));
    return () => window.clearTimeout(timer);
  }, [expires]);
  const selected = projection.candidates.flatMap(candidate => {
    const range = approvalFor(candidate, entries[candidate.handle]);
    return range ? [{candidate, range}] : [];
  });
  const chosen = Object.values(entries).filter(value => value.checked).length;
  const canPreview = chosen > 0 && chosen === selected.length && chosen <= projection.remaining_tool_calls;
  const blocked = readonly || expired || posted || !projection.available_actions.includes(proposal.action);
  function update(handle: string, value: RangeInput) {
    setEntries({...entries, [handle]: value});
    setPreview(false);
    setNote("");
    setError("");
    request.current = null;
  }
  async function advance() {
    if (submitting.current || blocked || !record.id || (proposal.action === "read" && (!preview || !canPreview))) return;
    const payload = request.current ?? {request_key: crypto.randomUUID(), revision,
      ...(proposal.action === "read" ? {confirm_read: {
        proposal_invocation_id: BigInt(record.id), ranges: selected.map(entry => entry.range),
      }} : {}),
    };
    request.current = payload;
    submitting.current = true;
    setBusy(true);
    setError("");
    try {
      await api.post("/projects/" + project + "/conversations/" + conversation + "/document-feedback/advance", payload);
      setPosted(true);
      setNote("确认已接纳，正在更新调用记录。");
    } catch (e) {
      setError(e instanceof Error ? e.message : "无法确认，请刷新调用记录");
      if (e instanceof ApiError && e.status < 500) request.current = null;
    } finally {
      submitting.current = false;
      setBusy(false);
      onChanged();
    }
  }
  const proposed = new Set(proposal.action === "read" ? proposal.handles : []);
  return <section className="stack" aria-label="补读提议" data-progressive-proposal data-invocation={record.id}>
    <h4>待确认提议 · 调用 #{record.id}</h4>
    <details><summary>{record.raw_result ? "模型原始补读提议" : "账本已接纳提议"}</summary>
      <pre>{record.raw_result ?? JSON.stringify(proposal, null, 2)}</pre></details>
    <p>剩余模型轮次 {projection.remaining_model_calls_after_this_turn} · 剩余读取次数 {projection.remaining_tool_calls}
      {" · 提议轮前总预算 " + projection.remaining_token_budget_before_this_turn + " tokens"}</p>
    {projection.candidates.map(candidate => {
      const gap = uncovered(candidate)[0];
      const handle = candidate.handle;
      const input = entries[handle] ?? {start: String(gap?.start ?? ""), end: String(gap?.end ?? ""), checked: false};
      return <div className="panel stack" key={handle} data-progressive-handle={handle}>
        <strong>{handle} · {candidate.title}{proposed.has(handle) && " · 模型提议"}</strong>
        <CandidateIdentity candidate={candidate}/>
        {proposed.has(handle) && gap && <fieldset disabled={busy || blocked}>
          <label className="row"><input type="checkbox" checked={input.checked}
            onChange={e => update(handle, {...input, checked: e.target.checked})}/>选择 {handle}</label>
          {input.checked && <div className="grid2">
            <label>起始字节 {handle}<input type="number" min={0} step={1} value={input.start}
              onChange={e => update(handle, {...input, start: e.target.value})}/></label>
            <label>结束字节 {handle}<input type="number" min={1} step={1} value={input.end}
              onChange={e => update(handle, {...input, end: e.target.value})}/></label>
          </div>}
        </fieldset>}
      </div>;
    })}
    {expired && <p role="status">提议已过期 · {new Date(expires).toLocaleString()}</p>}
    {proposal.action === "read" && !blocked && <>
      {chosen > 0 && !canPreview && <p role="status">请选择尚未覆盖的有效字节区间，并核对剩余读取次数。</p>}
      <div className="row">
        <button type="button" disabled={!canPreview || busy} onClick={() => {setPreview(true);setNote("");}}>预览所选范围</button>
        <button type="button" disabled={busy} onClick={() => {
          setEntries({});setPreview(false);setError("");setNote("已取消本次选择。原提议仍可查看。");request.current = null;
        }}>取消本次选择</button>
      </div>
      {preview && canPreview && <RangePreview path={"/projects/" + project + "/fixed-context-snapshots/" + settings.catalog_snapshot_id}
        selected={selected} busy={busy} onConfirm={() => void advance()}/>}
    </>}
    {proposal.action === "search" && !blocked && <button type="button" disabled={busy} onClick={() => void advance()}>查询目录并继续</button>}
    {error && <p role="alert">{error}</p>}
    {note && <p role="status">{note}</p>}
  </section>;
}

export function ProgressiveTurn({url, current, settings, conversation, revision, readonly, onChanged}: {
  url: string; current: boolean; settings: FeedbackView; conversation: ID; revision: number;
  readonly: boolean; onChanged: () => void;
}) {
  const {privateReadEpoch} = useWorkbench();
  const {data, error, loading, reload} = useRead<InvocationDetail>(url, "private");
  if (!data) return current && (error ? <p role="alert">{error}</p> : loading && <p role="status">正在读取补读记录…</p>);
  const projection = projectionFor(data);
  const proposal = data.provider_outcome?.draft as Step | undefined;
  const pendingProposal = current && projection && data.state === "succeeded" &&
    (proposal?.action === "read" || proposal?.action === "search");
  return <>
    <ProgressiveReceipts record={data}/>
    {current && !pendingProposal && <ProgressiveCatalog record={data}/>}
    {current && data.state === "input_rejected" && <p role="alert">
      {invocationStatus(data.state, data.capacity_status)} · {data.capacity_status} · 未派发
    </p>}
    {pendingProposal &&
      <Proposal key={[privateReadEpoch, revision, data.id].join("/")} record={data} settings={settings} projection={projection}
        proposal={proposal} conversation={conversation} revision={revision} readonly={readonly}
        onChanged={() => {reload();onChanged();}}/>}
  </>;
}
