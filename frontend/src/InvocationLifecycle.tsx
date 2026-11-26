import {useMemo, useState} from "react";
import {parse} from "./codec";
import {useRead, useWorkbench} from "./shared";

type ID = string | number;
type Count = {bytes:number; status:string; native?:{input_tokens:number}};
type ImportRef = { grant_id: ID; source_conversation_id: ID; summary_version: ID; summary_sha256: string };
type Parent = {
  invocation_id:ID; input_sha256:string; context_snapshot_id:ID;
  messages: {seq:number;role:string;entry:number;start:number;end:number;sha256:string}[];
  source_plan: {snapshot_ordinal:number;citation_index?:number;required:boolean;role:string;status:string;retained_range?:{start:number;end:number}}[];
  prior_import?: ImportRef
};
type SourceSummary = {content:string;version:number;method:string;through_seq:number;parents:Parent[]};
export type LifecycleDetail = {
  id?:ID; conversation_id?:ID; input_evidence?:string;
  history_grants?: (ImportRef & {direct_use:boolean})[];
  history_compression?:{summary_version:number;through_seq:number;summary_sha256:string;before:Count;after:Count;
    exact_repetitions:number;omission_reason:string};
  output_receipt?:{receipt:string;storage:string;model_finish:string;bytes_seen:number;sha256?:string;reason:string};
};
const evidenceNames: Record<string,string> = {
  prepared:"已准备",dispatch_checkpoint:"已登记派发",response_recorded:"已记录响应"
};
const count = (v:Count) => v.bytes+" 字节 · "+(v.native ? v.native.input_tokens+" tokens" : "无原生计数");
const sourceStates:Record<string,string> = {selected:"已选入",shortened_optional_budget:"可选来源按预算截取",omitted_optional_budget:"可选来源因预算省略"};

function SourceIdentity({entry}:{entry:string}) {
  const s=parse<{kind:string;id:ID;version:number;representation:string;excerpt_sha256?:string}>(entry);
  const kinds:Record<string,string>={fact:"登记事实",observation:"观察",review:"具名复核",artifact:"制品",material:"材料",execution_output:"实验输出"};
  return <div>{kinds[s.kind]??s.kind} #{s.id} · v{s.version} · {s.representation}
    {s.excerpt_sha256 && <div><code>{s.excerpt_sha256}</code></div>}</div>;
}

export function LifecycleView({record}:{record:LifecycleDetail}) {
  const {project}=useWorkbench();
  const [open,setOpen]=useState(false);
  const h=record.history_compression;
  const path=h && record.conversation_id && project
    ? `/projects/${project}/conversations/${record.conversation_id}/history-summaries/${h.summary_version}` : null;
  const summary=useRead<SourceSummary>(open ? path : null,"private");
  const dictionary=useMemo(()=>summary.data ? parse<{entries:string[];turns:{fixed_citations:number[]}[]}>(summary.data.content) : null,[summary.data]);
  const receipt=record.output_receipt;
  return <>
    {h && <section aria-label="历史压缩">
      <h3>历史压缩</h3>
      <dl><dt>调用记录</dt><dd>{evidenceNames[record.input_evidence??""]??"准备状态未知"}</dd>
        <dt>原始输入</dt><dd>{count(h.before)}</dd><dt>压缩后输入</dt><dd>{count(h.after)}</dd>
        <dt>使用的摘要</dt><dd>版本 {h.summary_version} · 截至消息 #{h.through_seq}</dd>
        <dt>摘要 SHA-256</dt><dd><code>{h.summary_sha256}</code></dd>
        <dt>去重记录</dt><dd>相同内容重复出现 {h.exact_repetitions} 次，各次出现的顺序和角色均有记录。</dd>
      </dl>
      <details open={open} onToggle={e=>setOpen(e.currentTarget.open)}>
        <summary>父消息与固定出处</summary>
        {summary.loading && <p role="status">正在核对出处…</p>}
        {summary.error && <p role="alert">{summary.error}</p>}
        {summary.data && dictionary && <ol>{summary.data.parents.map((p,i)=><li key={String(p.invocation_id)}>
          调用 #{p.invocation_id} · 固定快照 #{p.context_snapshot_id}
          <ul>{p.messages.map(m=><li key={m.seq}>消息 #{m.seq} · {m.role==="assistant_draft"?"模型草稿":"用户记录"} · 条目 {m.entry} · 字节 [{m.start}, {m.end})
            <details><summary>查看记录摘录</summary><pre>{dictionary.entries[m.entry-1].slice(0,600)}</pre><code>{m.sha256}</code></details></li>)}
          {p.source_plan.map(s=><li key={s.snapshot_ordinal}>{s.role} · {s.required?"必要":"可选"} · {sourceStates[s.status]??s.status}
            {s.retained_range && ` · 字节 [${s.retained_range.start}, ${s.retained_range.end})`}
            {s.citation_index && <SourceIdentity entry={dictionary.entries[dictionary.turns[i].fixed_citations[s.citation_index-1]-1]}/>}</li>)}</ul>
          {p.prior_import && <p>历史输入曾获授权使用会话 #{p.prior_import.source_conversation_id} 的摘要 v{p.prior_import.summary_version}。再次选用原文需要有效授权。</p>}
        </li>)}</ol>}
      </details>
    </section>}
    {record.history_grants?.length ? <details><summary>跨会话授权出处</summary>
      <ul>{record.history_grants.map(g=><li key={String(g.grant_id)}>会话 #{g.source_conversation_id} · 摘要 v{g.summary_version} · {g.direct_use?"本轮明确选入":"派生内容所依赖的授权"} · <code>{g.summary_sha256}</code></li>)}</ul>
    </details> : null}
    {receipt && <details><summary>原始响应归档</summary>
      <dl><dt>接收状态</dt><dd>{receipt.receipt}</dd><dt>存储位置</dt><dd>{receipt.storage}</dd>
        <dt>已接收字节</dt><dd>{receipt.bytes_seen}</dd>{receipt.model_finish && <><dt>模型结束原因</dt><dd>{receipt.model_finish}</dd></>}
        {receipt.sha256 && <><dt>整件 SHA-256</dt><dd><code>{receipt.sha256}</code></dd></>}
        {receipt.reason && <><dt>归档说明</dt><dd>{receipt.reason}</dd></>}
      </dl>
    </details>}
  </>;
}
