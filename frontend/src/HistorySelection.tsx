import { useState } from "react";
import { useRead, useWorkbench } from "./shared";

type ID = string | number;
type Span = { start: number; end: number };
type Source = {
  historical_citation: number; name: string; id: ID; kind: string; role: string;
  version: number; original_sha256: string; range?: Span; representation: string; content?: string;
  output?: { execution_id: ID; role: string; ordinal: number };
};
type Choice = Pick<Source, "version" | "original_sha256" | "range"> & { invocation_id: string; citation: number; name: string };
type Grant = { id: ID; source_conversation_id: ID; summary_version: number; revoked: boolean };
type Summary = { version: number; sha256: string; parents: { invocation_id: ID }[] };
type Handoff = {
  origin: { invocation_id: ID };
  source_manifest: { configured_goal: string };
  destination_manifest: { configured_goal: string };
  sources: Source[];
};
export type HistoryChoice = { grant: string; sources: Choice[] };
const positive = (s: string) => /^[1-9][0-9]*$/.test(s);
const spanText = (s: Span) => `[${s.start}, ${s.end})`;

export function historyPayload(choice: HistoryChoice) {
  return { history_grant_id: BigInt(choice.grant), history_sources: {
    contract: "history-source-selection@1",
    sources: choice.sources.map(({ invocation_id, citation, version, original_sha256, range }) => ({
      invocation_id: BigInt(invocation_id), citation, version, original_sha256, ...(range ? { range } : {}),
    })),
  } };
}

function HistoryExcerpt({ source, invocation, onAdd, selected, disabled }: {
  source: Source; invocation: string; onAdd: (c: Choice) => void; selected: boolean; disabled: boolean;
}) {
  const { project, params } = useWorkbench();
  const [open, setOpen] = useState(false);
  const [partial, setPartial] = useState(false);
  const [start, setStart] = useState(String(source.range?.start ?? ""));
  const [end, setEnd] = useState(String(source.range?.end ?? ""));
  const grant = params.get("historyGrant");
  const conversation = params.get("conversation");
  const excerpt = useRead<{ source: Source }>(open && grant && conversation ?
    `/projects/${project}/conversations/${conversation}/history-grants/${grant}/handoff?invocation_id=${invocation}&citation=${source.historical_citation}` : null, "private");
  const range = { start: Number(start), end: Number(end) };
  const valid = !partial || (source.range && /^\d+$/.test(start) && /^\d+$/.test(end) &&
    range.start >= source.range.start && range.start < range.end && range.end <= source.range.end);
  const hasText = source.representation !== "metadata" && Boolean(source.range);
  return <li className="stack history-source">
    <div><strong>历史引用 #{source.historical_citation} · {source.name || source.role}</strong>
      <div>{source.kind} #{source.id} · v{source.version} · {source.range ? `原轮字节 ${spanText(source.range)}` : "仅原件定位"}</div>
      <code>{source.original_sha256}</code>
      {source.output && <div>执行 #{source.output.execution_id} · {source.output.role}[{source.output.ordinal}]</div>}
    </div>
    {hasText && <details onToggle={e=>setOpen(e.currentTarget.open)}><summary>预览历史原文</summary>
      {excerpt.loading && <p role="status">正在核验历史资料…</p>}
      {excerpt.error && <p role="alert">{excerpt.error}</p>}
      {excerpt.data && <pre>{excerpt.data.source.content}</pre>}
    </details>}
    {hasText && <label className="history-range-toggle"><input type="checkbox" checked={partial} onChange={e=>setPartial(e.target.checked)}/> 指定原件字节范围</label>}
    {hasText && partial && <div className="toolbar">
      <label>开始字节<input inputMode="numeric" value={start} onChange={e=>setStart(e.target.value)}/></label>
      <label>结束字节（不含）<input inputMode="numeric" value={end} onChange={e=>setEnd(e.target.value)}/></label>
    </div>}
    <button type="button" disabled={disabled || selected || !valid} onClick={()=>onAdd({
      invocation_id:invocation, citation:source.historical_citation, name:source.name || source.role,
      version:source.version, original_sha256:source.original_sha256, ...(partial ? { range } : {}),
    })}>{selected ? "已选入本轮" : hasText ? "选入此历史来源" : "选入原件定位"}</button>
  </li>;
}

export function HistorySelection({ project, destination, selection, setSelection, busy, perform, conversations }: {
  project: string; destination: string; selection: HistoryChoice | null; setSelection: (v: HistoryChoice | null) => void;
  busy: boolean; perform: (operation: () => Promise<void>) => Promise<void>; conversations: { id: ID }[];
}) {
  const { api, params, page, navigate, privateReadEpoch } = useWorkbench();
  const [source,setSource] = useState("");
  const [through,setThrough] = useState("");
  const [draftGrant,setDraftGrant] = useState("");
  const [round,setRound] = useState("");
  const [notice,setNotice] = useState("");
  const [expanded,setExpanded] = useState(false);
  const [revokedId,setRevokedId] = useState("");
  const base = `/projects/${project}/conversations`;
  const grant = params.get("historyGrant") ?? "";
  const path = positive(grant) ? `${base}/${destination}/history-grants/${grant}` : null;
  const opened = useRead<{grant:Grant;summary:Summary}>(expanded ? path : null,"private");
  const active = opened.data && !opened.data.grant.revoked && grant!==revokedId ? opened.data.grant : null;
  const parents = active ? opened.data?.summary.parents ?? [] : [];
  const sourceConversation = useRead<{messages:{seq:ID;role:string}[]}>(expanded && positive(source) ? `${base}/${source}` : null,"private");
  const actualRound = parents.some(item=>String(item.invocation_id)===round) ? round : "";
  const handoff = useRead<Handoff>(active ? `${path}/handoff${actualRound ? `?invocation_id=${actualRound}` : ""}` : null,"private");
  const selected = selection?.grant===grant ? selection.sources : [];
  const ready = privateReadEpoch !== null && !busy;
  const openGrant = (id: string) => {
    setSelection(null); setRound("");
    navigate(page,{...Object.fromEntries(params), conversation:destination, historyGrant:id});
    opened.reload();
  };
  return <details onToggle={e=>setExpanded(e.currentTarget.open)}>
    <summary>跨会话历史资料</summary>
    <section className="stack" aria-label="历史授权与来源选择">
      <p>授权固定源会话的成功前缀。逐条选择原文后，才随本轮固定快照提交。</p>
      <div className="toolbar">
        <label>源会话<select value={source} onChange={e=>{setSource(e.target.value);setThrough("");}}>
          <option value="">选择我的会话</option>
          {conversations.filter(row=>String(row.id)!==destination).map(row=><option key={String(row.id)} value={String(row.id)}>会话 #{row.id}</option>)}
        </select></label>
        <label>授权截至助手消息<select value={through} onChange={e=>setThrough(e.target.value)}>
          <option value="">选择历史前缀</option>
          {sourceConversation.data?.messages.filter(item=>item.role==="assistant").map(item=><option key={String(item.seq)} value={String(item.seq)}>消息 #{item.seq}</option>)}
        </select></label>
        <button type="button" disabled={!ready || !sourceConversation.data || !positive(through)} onClick={()=>perform(async()=>{
          const request_key=crypto.randomUUID();
          const pinned=await api.post<Summary>(`${base}/${source}/history-summaries`,{request_key,through_seq:BigInt(through)});
          const next=await api.post<Grant>(`${base}/${destination}/history-grants`,{
            request_key,source_conversation_id:BigInt(source),summary_version:pinned.version,summary_sha256:pinned.sha256,
          });
          openGrant(String(next.id));
          setNotice(`历史授权 #${next.id} 已建立。`);
        })}>授权所选历史前缀</button>
      </div>
      <div className="toolbar"><label>已有历史授权编号<input inputMode="numeric" value={draftGrant} onChange={e=>setDraftGrant(e.target.value)}/></label>
        <button type="button" disabled={!ready || !positive(draftGrant)} onClick={()=>openGrant(draftGrant)}>打开历史授权</button></div>
      {notice && <p role="status">{notice}</p>}
      {opened.loading && <p role="status">正在核验历史授权…</p>}
      {(sourceConversation.error || opened.error || handoff.error) && <p role="alert">{sourceConversation.error || opened.error || handoff.error}</p>}
      {active && <>
        <p>授权 #{active.id} · 会话 #{active.source_conversation_id} · 摘要 v{active.summary_version}</p>
        <button type="button" disabled={!ready} onClick={()=>perform(async()=>{
          if (!path) return;
          await api.delete(path,{});
          setRevokedId(grant); setSelection(null); opened.reload(); setNotice(`历史授权 #${active.id} 已撤销。`);
        })}>撤销此历史授权</button>
        <label>历史模型调用<select value={actualRound} onChange={e=>setRound(e.target.value)}>
          <option value="">授权前缀的最后一轮</option>
          {parents.map(item=><option key={String(item.invocation_id)} value={String(item.invocation_id)}>调用 #{item.invocation_id}</option>)}
        </select></label>
        {handoff.data && <>
          <dl className="record-list"><dt>当前会话目标</dt><dd>{handoff.data.destination_manifest.configured_goal}</dd>
            <dt>历史会话目标</dt><dd>{handoff.data.source_manifest.configured_goal}</dd></dl>
          <ul className="stack">{handoff.data.sources.filter(s=>s.historical_citation>0).map(s=>{
            const invocation=String(handoff.data!.origin.invocation_id);
            return <HistoryExcerpt key={`${grant}/${invocation}/${s.historical_citation}`} source={s} invocation={invocation}
              disabled={!ready || selected.length>=16} selected={selected.some(c=>c.invocation_id===invocation && c.citation===s.historical_citation)}
              onAdd={choice=>setSelection({grant,sources:[...selected,choice]})}/>;
          })}</ul>
        </>}
        {selected.length>0 && <ul>{selected.map(item=><li key={`${item.invocation_id}/${item.citation}`}>
          调用 #{item.invocation_id} / 历史引用 #{item.citation} · {item.name} v{item.version}{item.range && ` · ${spanText(item.range)}`} {" "}
          <button type="button" onClick={()=>{
            const sources=selected.filter(s=>s!==item);
            setSelection(sources.length ? {grant,sources} : null);
          }}>移除此来源</button>
        </li>)}</ul>}
      </>}
    </section>
  </details>;
}
