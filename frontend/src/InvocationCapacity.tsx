import { useState } from "react";
import { LifecycleView, type LifecycleDetail } from "./InvocationLifecycle";
import { Panel, useRead, useWorkbench } from "./shared";

type Span = { start: number; end: number };
type Choice = {
  snapshot_ordinal: number; citation_index?: number; required: boolean; role: string;
  representation: string; original_range?: Span; retained_range?: Span; status: string;
};
type Report = {
  count_mode: string; context_window: number; available_input_tokens: number; input_tokens: number;
  output_reserve: number; safety_margin: number; remaining_tokens: number; template_boundary_tokens: number;
  model: string; tokenizer_ref: string; template_sha256: string;
  segments: {index: number; role: string; bytes: number; standalone_content_tokens: number}[];
};
export type CapacityDetail = LifecycleDetail & {
  capacity?: Report; capacity_status?: string; provider_prompt_tokens?: number | null; budget_plan?: Choice[];
};
const span = (s?: Span) => s ? `[${s.start}, ${s.end})` : "—";
const statusNames: Record<string,string> = {prepared:"已计数",verified:"派发前已核对",budget_exceeded:"必要资料超出预算",
  profile_byte_limit:"已超出 Profile 字节限额",counter_unavailable:"计数器不可用",deployment_changed:"部署已变更",input_changed:"输入已变更",unsupported_result_contract:"部署不支持结果契约"};

export function CapacityView({record}:{record:CapacityDetail}) {
  const c=record.capacity;
  if (!record.capacity_status && !c) return <p>这次调用没有保存 Token 容量记录。</p>;
  return <section aria-label="调用预算">
    <h3>调用预算</h3>
    <p>{statusNames[record.capacity_status??""]??record.capacity_status}</p>
    {c && <>
      <dl><dt>部署模型</dt><dd>{c.model}</dd>
        <dt>部署窗口</dt><dd>{c.context_window} tokens</dd>
        <dt>可用输入</dt><dd>{c.available_input_tokens} tokens</dd>
        <dt>{c.count_mode==="exact"?"实际输入精确计数":"输入估算"}</dt><dd>{c.input_tokens} tokens</dd>
        <dt>模板和词元边界开销</dt><dd>{c.template_boundary_tokens} tokens</dd>
        <dt>输出预留 / 安全余量</dt><dd>{c.output_reserve} / {c.safety_margin} tokens</dd>
        <dt>余下输入空间</dt><dd>{c.remaining_tokens} tokens</dd>
        <dt>Provider 报告输入</dt><dd>{record.provider_prompt_tokens==null?"未报告":`${record.provider_prompt_tokens} tokens`}</dd>
      </dl>
      <details><summary>分词器、模板及分段计数</summary><p><code>{c.tokenizer_ref}</code></p><p>模板 SHA-256 <code>{c.template_sha256}</code></p>
        <ol>{c.segments.map(s=><li key={s.index}>{s.role} · {s.bytes} 字节 · 单独计数 {s.standalone_content_tokens} tokens</li>)}</ol></details>
    </>}
    {record.budget_plan?.length ? <details open><summary>来源预算明细</summary>
      <ul>{record.budget_plan.map(s=><li key={s.snapshot_ordinal}>
        #{s.snapshot_ordinal} {s.role} · {s.representation} · {s.required?"必要":"可选"} · {s.status==="selected"?`已选入，引用 ${s.citation_index}`:s.status==="shortened_optional_budget"?`因预算保留前段，引用 ${s.citation_index}`:s.status==="omitted_optional_budget"?"因预算省略":s.status}
        <div>原范围 {span(s.original_range)} · 保留范围 {span(s.retained_range)}</div>
      </li>)}</ul></details>:null}
    <LifecycleView record={record}/>
  </section>;
}

export function InvocationInspector() {
  const {project,params,navigate}=useWorkbench();
  const id=params.get("invocation")??"";
  const [input,setInput]=useState(id);
  const record=useRead<CapacityDetail & {input_sha256:string;input_evidence:string}>(/^\d+$/.test(id)&&project?`/projects/${project}/invocations/${id}`:null,"private");
  return <Panel title="模型调用输入">
    <form className="row" onSubmit={e=>{e.preventDefault();if (/^\d+$/.test(input)) navigate("context",{invocation:input});}}>
      <label>模型调用编号<input inputMode="numeric" required pattern="[0-9]+" value={input} onChange={e=>setInput(e.target.value)}/></label>
      <button>查看输入预算</button>
    </form>
    {record.error && <p role="alert">{record.error}</p>}
    {record.data && <><p>调用 #{id} · 输入 SHA-256 <code>{record.data.input_sha256}</code></p><CapacityView record={record.data}/></>}
  </Panel>;
}
