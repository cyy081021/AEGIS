import { useState } from "react";
import { ExperimentEvidenceView } from "./ExperimentEvidence";
import { LifecycleView, type LifecycleDetail, type CompressionMeter } from "./InvocationLifecycle";
import { JsonView, Panel, useRead, useWorkbench } from "./shared";
import { invocationStatus } from "./RuntimeStatus";
import { ProgressiveCatalog, ProgressiveReceipts } from "./ProgressiveRead";

type Span = { start: number; end: number };
type Choice = {
  snapshot_ordinal: number; citation_index?: number; required: boolean; role: string;
  representation: string; original_range?: Span; retained_range?: Span; status: string;
};
type Report = {
  count_mode?: string; context_window?: number; available_input_tokens?: number; input_tokens?: number;
  output_reserve?: number; safety_margin?: number; remaining_tokens?: number; template_boundary_tokens?: number;
  model?: string; tokenizer_ref?: string; template_sha256?: string;
  input_bytes?: number; max_input_bytes?: number;
  document_context_window?: {message_bytes?:number; profile_byte_limit?:number};
  segments?: {index: number; role: string; bytes: number; standalone_content_tokens: number}[];
};
type ContextMeter = {
  version: number; default_window_tokens: number; configured_window_tokens?: number;
  deployment_window_tokens?: number; effective_window_tokens?: number;
  available_input_tokens?: number; remaining_input_tokens?: number;
  preflight_measurement: "exact" | "unknown"; input_tokens?: number; reported_input_tokens?: number;
  compression?: CompressionMeter;
};
export type CapacityDetail = LifecycleDetail & {
  context_meter?: ContextMeter;
  capacity?: Report; capacity_status?: string; provider_prompt_tokens?: number | null; budget_plan?: Choice[];
  effective_messages?: {role:string;content:string}[] | null;
  action_review?: ResearchActionReview;
  source_refs?: SourceReference[];
};
type SourceReference = {
  id: string | number; version: number; role: string; kind: string; name?: string; citation_index?: number;
  snapshot_ordinal: number; representation: string; range?: Span; original_sha256: string; excerpt_sha256?: string;
  output?: { execution_id: string | number; role:string; ordinal:number };
  signed_reference?: unknown;
  historical_origin?: { source_conversation_id: string | number; invocation_id: string | number;
    historical_citation: number; summary_version: number; source_snapshot_id: string | number;
    historical_range?: Span; delivery: string };
};
export type InvocationDetail = CapacityDetail & {
  state: string; input_sha256: string; input_evidence: string;
  raw_result?: string; result_schema_ref?: {key:string;version:number};
  context_snapshot_id?: string | number; context_snapshot_digest?: string;
  provider_dispatch?: ProviderDispatch;
  provider_outcome?: {status:string; draft?:unknown; result_schema_ref?:{key:string;version:number}};
  signed_result_use?: {contract_version:number; validation?:string; decision?:string; reason?:string; decided_at?:string};
  output_receipt?: LifecycleDetail["output_receipt"] & {signed_http?:{http_status?:number;body_status:string;error_class?:string;body_bytes:number;bytes_seen:number}};
};
type ResearchActionReview = {
  status: "pending";
  model_action: string;
  rationale: string;
  source_indices: number[];
};
type ProviderUsage = {input_tokens?:number|null;output_tokens?:number|null;reasoning_tokens?:number|null;cache_hit_input_tokens?:number|null;cache_write_input_tokens?:number|null;uncached_input_tokens?:number|null}|null;
type ProviderReceipt = {stage:string;http_status?:number;request_id?:string;response_model?:string;usage_status:string;usage:ProviderUsage;credential_redacted?:boolean};
export type ProviderDispatch = {deployment:{provider:string;model:string;protocol:string;reasoning_effort?:string;max_input_bytes:number;provider_max_generation_tokens:number;timeout_seconds:number};request_sha256:string;receipt?:ProviderReceipt|null;request_body_utf8:string};
const tokenValue=(n?:number|null)=>n==null?"未报告":`${n} tokens`;
const usageValue=tokenValue;
const knownTokens=(n?:number)=>n==null?"未知":tokenValue(n);
const windowLabel=(n:number)=>n>0 && n%1024===0?`${n/1024}K（${n} tokens）`:tokenValue(n);
export const meteredInvocationURL=(url:string)=>url+"?context_meter=1";
const span = (s?: Span) => s ? `[${s.start}, ${s.end})` : "—";
const statusNames: Record<string,string> = {prepared:"已计数",verified:"派发前已核对",budget_exceeded:"必要资料超出预算",expired:"已过期",
  profile_byte_limit:"已超出 Profile 字节限额",counter_unavailable:"计数器不可用",deployment_changed:"部署已变更",input_changed:"输入已变更",unsupported_result_contract:"部署不支持结果契约"};

export function ResearchActionReviewView({review}:{review?:ResearchActionReview}) {
  if(review?.status!=="pending")return null;
  return <section aria-label="研究行动复核">
    <h3>研究行动待人工复核</h3>
    <dl>
      <dt>模型原始标签</dt><dd><code>{review.model_action}</code></dd>
      <dt>模型原始说明</dt><dd>{review.rationale}</dd>
      {review.source_indices.length>0 && <><dt>当前引用</dt><dd>{review.source_indices.join("、")}</dd></>}
    </dl>
    <p>请核对说明提出的是现有实验、需要另外补充的资料，还是当前无法继续的条件。此条结果处于补证复核状态。</p>
  </section>;
}

export function InvocationTokenSummary({record}:{record:CapacityDetail}) {
  const c=record.capacity;
  const meter=record.context_meter?.version===1?record.context_meter:undefined;
  // Older servers have no projection. Only use native headroom if no separate policy is present.
  const legacy=!record.context_meter && c?.count_mode==="exact" ? c : undefined;
  const native=legacy?.document_context_window ? undefined : legacy;
  const available=meter?.available_input_tokens ?? native?.available_input_tokens;
  const input=meter?.preflight_measurement==="exact"?meter.input_tokens:legacy?.input_tokens;
  const remaining=meter?.remaining_input_tokens ?? native?.remaining_tokens;
  const bytes=c?.document_context_window?.message_bytes ?? c?.input_bytes;
  const byteLimit=c?.document_context_window?.profile_byte_limit;
  return <>
    <h4>本次调用的上下文</h4>
    <dl className="invocation-token-meter">
      {c?.model && <><dt>部署模型</dt><dd>{c.model}</dd></>}
      {meter && <><dt>平台默认窗口（参考）</dt><dd>{windowLabel(meter.default_window_tokens)}</dd></>}
      {meter?.configured_window_tokens!=null && <><dt>本次配置窗口</dt><dd>{windowLabel(meter.configured_window_tokens)}</dd></>}
      <dt>部署窗口</dt><dd>{knownTokens(meter?.deployment_window_tokens ?? legacy?.context_window)}</dd>
      <dt>本次有效窗口</dt><dd>{knownTokens(meter?.effective_window_tokens ?? native?.context_window)}</dd>
      <dt>可用输入</dt><dd>{knownTokens(available)}</dd>
      <dt>{input!=null?"实际输入精确计数":"发送前输入计数"}</dt><dd>{knownTokens(input)}</dd>
      {input!=null && available!=null && available>0 && <><dt>可用输入占用率</dt><dd>{(input/available*100).toFixed(1)}%</dd></>}
      {remaining!=null && remaining<0
        ? <><dt>超出可用输入</dt><dd>{tokenValue(-remaining)}</dd></>
        : <><dt>余下输入空间</dt><dd>{knownTokens(remaining)}</dd></>}
      <dt>Provider 报告输入</dt><dd>{usageValue(meter ? meter.reported_input_tokens : record.provider_prompt_tokens)}</dd>
      {c?.template_boundary_tokens!=null && <><dt>模板和词元边界开销</dt><dd>{tokenValue(c.template_boundary_tokens)}</dd></>}
      {(c?.output_reserve!=null || c?.safety_margin!=null) && <><dt>输出预留 / 安全余量</dt><dd>{tokenValue(c.output_reserve)} / {tokenValue(c.safety_margin)}</dd></>}
    </dl>
    {input==null && <p className="muted">
      {meter?.configured_window_tokens!=null && meter.preflight_measurement==="unknown"
        ? "发送前缺少精确计数，本次只记录配置窗口；Token 窗口未强制执行，仍按字节上限检查。发送后的用量回执单独列出。"
        : "发送前缺少精确计数。字节数和事后回执均单独列出。"}
    </p>}
    {(bytes!=null || byteLimit!=null || c?.max_input_bytes!=null) && <details>
      <summary>消息大小与字节限制</summary>
      <dl>
        {bytes!=null && <><dt>消息大小</dt><dd>{bytes} 字节</dd></>}
        {byteLimit!=null && <><dt>配置字节上限</dt><dd>{byteLimit} 字节</dd></>}
        {c?.max_input_bytes!=null && <><dt>部署字节上限</dt><dd>{c.max_input_bytes} 字节</dd></>}
      </dl>
    </details>}
  </>;
}

export function CapacityView({record,project}:{record:CapacityDetail;project?:string}) {
  const c=record.capacity;
  if (!record.capacity_status && !c && !record.context_meter) return <p>这次调用没有保存 Token 容量记录。</p>;
  return <section aria-label="调用预算">
    <h3>调用预算</h3>
    <p>{record.capacity_status==="prepared" && record.context_meter?.preflight_measurement==="unknown"
      ? "输入已准备，发送前 Token 数未知"
      : (statusNames[record.capacity_status??""]??record.capacity_status) || "状态未知"}</p>
    <InvocationTokenSummary record={record}/>
    {c && <>
      {(c.tokenizer_ref || c.template_sha256 || c.segments?.length) ? <details><summary>分词器、模板及分段计数</summary><p><code>{c.tokenizer_ref}</code></p><p>模板 SHA-256 <code>{c.template_sha256}</code></p>
        <ol>{c.segments?.map(s=><li key={s.index}>{s.role} · {s.bytes} 字节 · 单独计数 {tokenValue(s.standalone_content_tokens)}</li>)}</ol></details>
      : null}
    </>}
    {record.budget_plan?.length ? <details open><summary>来源预算明细</summary>
      <ul>{record.budget_plan.map(s=><li key={s.snapshot_ordinal}>
        #{s.snapshot_ordinal} {s.role} · {s.representation} · {s.required?"必要":"可选"} · {s.status==="selected"?`已选入，引用 ${s.citation_index}`:s.status==="shortened_optional_budget"?`因预算保留前段，引用 ${s.citation_index}`:s.status==="omitted_optional_budget"?"因预算省略":s.status}
        <div>原范围 {span(s.original_range)} · 保留范围 {span(s.retained_range)}</div>
      </li>)}</ul></details>:null}
    <ExperimentEvidenceView messages={record.effective_messages}
      sourceCount={record.budget_plan?.filter(row => row.citation_index != null).length}
      sourceRefs={record.source_refs} inputEvidence={record.input_evidence} project={project}/>
    <LifecycleView record={record} compression={record.context_meter?.version===1 ? record.context_meter.compression : undefined}/>
  </section>;
}

export function ProviderDispatchView({dispatch}:{dispatch?:ProviderDispatch}) {
  if(!dispatch)return null;
  const d=dispatch.deployment,r=dispatch.receipt;
  return <section aria-label="Provider 派发记录">
    <h4>Provider 派发记录</h4>
    <dl><dt>部署</dt><dd>{d.provider} / {d.model} · {d.protocol}</dd>
      {d.reasoning_effort && <><dt>推理强度</dt><dd>{d.reasoning_effort}</dd></>}
      <dt>传输字节上限</dt><dd>{d.max_input_bytes} 字节</dd><dt>最大生成</dt><dd>{d.provider_max_generation_tokens} tokens</dd>
      <dt>超时</dt><dd>{d.timeout_seconds} 秒</dd><dt>请求 SHA-256</dt><dd><code>{dispatch.request_sha256}</code></dd>
    </dl>
    {r ? <><p>响应阶段：{r.stage||"未知"} · 用量状态：{r.usage_status||"未知"}{r.credential_redacted?" · 凭证字段已脱敏":""}</p>
      <dl>{r.http_status!=null&&<><dt>HTTP 状态</dt><dd>{r.http_status}</dd></>}
        {r.request_id&&<><dt>请求编号</dt><dd><code>{r.request_id}</code></dd></>}
        {r.response_model&&<><dt>响应模型</dt><dd>{r.response_model}</dd></>}
      </dl>
      {r.usage && <dl><dt>输入</dt><dd>{usageValue(r.usage.input_tokens)}</dd><dt>输出</dt><dd>{usageValue(r.usage.output_tokens)}</dd>
        <dt>推理</dt><dd>{usageValue(r.usage.reasoning_tokens)}</dd><dt>缓存命中输入</dt><dd>{usageValue(r.usage.cache_hit_input_tokens)}</dd>
        <dt>缓存写入输入</dt><dd>{usageValue(r.usage.cache_write_input_tokens)}</dd><dt>未缓存输入</dt><dd>{usageValue(r.usage.uncached_input_tokens)}</dd></dl>}
    </> : <p>尚无 Provider 响应回执。</p>}
    <details><summary>查看派发请求体</summary><pre>{dispatch.request_body_utf8}</pre></details>
  </section>;
}

export function SignedResultUseView({record}:{record:Pick<InvocationDetail,"signed_result_use"|"output_receipt">}) {
  const use=record.signed_result_use, http=record.output_receipt?.signed_http;
  if (!use && !http) return null;
  const decision=use?.decision;
  return <section aria-label="签名结果使用状态">
    <h4>签名结果处理</h4>
    {http && <dl><dt>HTTP 接收</dt><dd>{http.http_status == null ? "未报告 HTTP 状态" : `HTTP ${http.http_status}`}</dd>
      <dt>响应正文状态</dt><dd>{http.body_status}</dd>
      {http.error_class && <><dt>响应错误类别</dt><dd>{http.error_class}</dd></>}
      <dt>正文大小</dt><dd>{http.body_bytes} 字节 · 实际读取 {http.bytes_seen} 字节</dd>
    </dl>}
    <dl><dt>结构校验</dt><dd>{use?.validation ?? "待核验"}</dd>
      <dt>发布判定</dt><dd>{decision ?? (http ? "待判定" : "尚无响应回执")}</dd>
      {use?.reason && <><dt>判定说明</dt><dd>{use.reason}</dd></>}
      {use?.decided_at && <><dt>判定时间</dt><dd>{use.decided_at}</dd></>}
    </dl>
  </section>;
}

export function signedDraftVisible(record:Pick<InvocationDetail,"signed_result_use"|"output_receipt">) {
  return !(record.signed_result_use || record.output_receipt?.signed_http) || record.signed_result_use?.decision === "published";
}

export function InvocationRecord({record}:{record:InvocationDetail}) {
  const {project,navigate}=useWorkbench();
  const refs=record.source_refs ?? [];
  const current=refs.filter(item=>!item.historical_origin);
  const historical=refs.filter(item=>Boolean(item.historical_origin));
  function renderSource(item:SourceReference) {
    const origin=item.historical_origin;
    return <li key={`${item.citation_index ?? item.snapshot_ordinal}/${item.id}`}>
      {item.citation_index != null && <>当前引用 #{item.citation_index} · </>}{item.name || item.role} · {item.kind} #{item.id} v{item.version}
      <div>{item.representation} · 实际字节 {span(item.range)} · 原件 SHA-256 <code>{item.original_sha256}</code></div>
      {item.excerpt_sha256 && item.excerpt_sha256!==item.original_sha256 && <div>账本片段 SHA-256 <code>{item.excerpt_sha256}</code></div>}
      {origin && <div>历史会话 #{origin.source_conversation_id} · 调用 #{origin.invocation_id} · 原引用 #{origin.historical_citation}
        {` · 摘要 v${origin.summary_version} · 原快照 #${origin.source_snapshot_id} · 原范围 ${span(origin.historical_range)} · ${origin.delivery}`}
      </div>}
      {item.output && <button type="button" onClick={()=>navigate("executions",{id:String(item.output!.execution_id),receipt:"research"})}>
        执行 #{item.output.execution_id} · {item.output.role}[{item.output.ordinal}]
      </button>}
      {item.kind==="observation" && <button type="button" onClick={()=>navigate("exploration",{node:String(item.id),version:String(item.version)})}>查看 Observation #{item.id}</button>}
    </li>;
  }
  return <div className="stack">
    <p role="status">{invocationStatus(record.state,record.capacity_status)}</p>
    <p>输入 SHA-256 <code>{record.input_sha256}</code></p>
    <p>输入证据 · {({prepared:"已准备",dispatch_checkpoint:"已登记派发",response_recorded:"已记录响应"} as Record<string,string>)[record.input_evidence] ?? record.input_evidence}</p>
    <SignedResultUseView record={record}/>
    {record.context_snapshot_id && <p>本轮快照 #{record.context_snapshot_id} · <code>{record.context_snapshot_digest}</code></p>}
    <ResearchActionReviewView review={record.action_review}/>
    <ProgressiveReceipts record={record}/>
    <ProgressiveCatalog record={record}/>
    {record.provider_outcome && <section aria-label="正式结果">
      <p>正式结果 · {invocationStatus(record.provider_outcome.status,record.capacity_status)}
        {record.provider_outcome.result_schema_ref && ` · ${record.provider_outcome.result_schema_ref.key}@${record.provider_outcome.result_schema_ref.version}`}</p>
      {record.provider_outcome.draft != null && signedDraftVisible(record) && <details><summary>已接纳的原始草稿</summary><JsonView value={record.provider_outcome.draft}/></details>}
    </section>}
    {!!current.length && <details><summary>当前任务来源（{current.length}）</summary><ul>{current.map(renderSource)}</ul></details>}
    {!!historical.length && <details><summary>{record.input_evidence==="prepared" ? "拟装配历史资料" : "已送达历史资料"}（{historical.length}）</summary><ul>{historical.map(renderSource)}</ul></details>}
    <CapacityView record={record} project={project}/>
    <ProviderDispatchView dispatch={record.provider_dispatch}/>
    {record.effective_messages===null && <p role="alert">调用记录中的消息未能解析。</p>}
    {record.effective_messages && <details><summary>{record.input_evidence==="prepared" ? "已装配的输入消息" : "实际输入消息"}</summary>{record.effective_messages.map((m,i)=><details key={i}><summary>消息 {i+1} · {m.role}</summary><pre>{m.content}</pre></details>)}</details>}
  </div>;
}

export function InvocationInspector() {
  const {project,params,navigate}=useWorkbench();
  const id=params.get("invocation")??"";
  const [input,setInput]=useState(id);
  const record=useRead<InvocationDetail>(/^\d+$/.test(id)&&project?meteredInvocationURL(`/projects/${project}/invocations/${id}`):null,"private");
  return <Panel title="模型调用输入">
    <form className="row" onSubmit={e=>{e.preventDefault();if (/^\d+$/.test(input)) navigate("context",{invocation:input});}}>
      <label>模型调用编号<input inputMode="numeric" required pattern="[0-9]+" value={input} onChange={e=>setInput(e.target.value)}/></label>
      <button>查看输入预算</button>
    </form>
    {record.error && <p role="alert">{record.error}</p>}
    {record.loading && <p role="status">正在读取模型调用…</p>}
    {record.data && <><p>模型调用 #{id}</p><InvocationRecord record={record.data}/></>}
  </Panel>;
}
