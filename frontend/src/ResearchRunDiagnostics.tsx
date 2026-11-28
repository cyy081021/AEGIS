import { useEffect, useState } from "react";
import { Badge, Panel, useRead, useWorkbench } from "./shared";
import { invocationStatus, researchStatus } from "./RuntimeStatus";

type ID = string | number;
type Member = { role:string; ordinal:number; artifact_id:ID; artifact_version:number; byte_length:number; sha256:string };
type Evidence = { id:ID; observation_id:ID; observation_version:number; evidence_id:ID;
  output_role:string; output_ordinal:number; byte_start?:number; byte_end?:number };
type Receipt = { execution_id:ID; tool:string; state:string; reason?:string; exit_code?:number; environment_id:ID;
  input_members:Member[]; output_members:Member[] };
type Run = {
  id:ID; state:string; reason?:string; goal_label:string; revision:number; conversation_id?:ID;
  plan:{tool:string; max_model_calls:number; max_executions:number; context_presentation?:string};
  invocations:{id:ID; state:string; suggested_action?:string; rationale?:string; unresolved?:string[]}[];
  actions:{ordinal:number; invocation_id:ID; capability:string; capability_version:string; control:string;
    state:string; admission?:string; execution_id?:ID; failure_category?:string;
    observation?:{observation_id:ID; artifact_version:number; label:string}}[];
};
const active = new Set(["pending_model","awaiting_model","pending_work","awaiting_work","awaiting_workflow","awaiting_execution","cancelling"]);
const range = (entry:Evidence) => entry.byte_start == null || entry.byte_end == null ? "整件" : `[${entry.byte_start}, ${entry.byte_end})`;

export function ResearchReceiptDetails({id}:{id:string}) {
  const { project, navigate }=useWorkbench();
  const base=/^[1-9]\d*$/.test(id) ? `/projects/${project}/research-executions/${id}` : null;
  const receipt=useRead<Receipt>(base,"private");
  const evidence=useRead<{items:Evidence[];next_after:ID|null}>(receipt.data && base ? `${base}/output-evidence?limit=20` : null,"private");
  const data=receipt.data;
  return <Panel title={`研究执行收据 #${id}`}>
    {receipt.loading && <p role="status">正在读取固定执行收据…</p>}
    {(receipt.error || evidence.error) && <p role="alert">{receipt.error || evidence.error}</p>}
    {data && <>
      <p>{data.tool} · {data.state} · 环境 #{data.environment_id} · 退出码 {data.exit_code ?? "未报告"}{data.reason && ` · ${data.reason}`}</p>
      <ul>{[...data.input_members,...data.output_members].map(m=><li key={`${m.role}/${m.ordinal}`}>
        {m.role}[{m.ordinal}] · 制品 #{m.artifact_id} v{m.artifact_version} · {m.byte_length} 字节 · <code>{m.sha256}</code>{" "}
        <a href={`/v1/projects/${project}/artifacts/${m.artifact_id}/versions/${m.artifact_version}/content`} download>下载固定原件</a>
      </li>)}</ul>
      {evidence.data && <section aria-label="执行观察出处"><h3>执行观察出处</h3>
        {evidence.data.items.length===0 && <p>此收据暂无登记的 Observation。</p>}
        <ul>{evidence.data.items.map(item=><li key={String(item.id)}>
          {item.output_role}[{item.output_ordinal}] · 字节 {range(item)} · Evidence #{item.evidence_id}{" "}
          <button type="button" onClick={()=>navigate("exploration",{id:String(item.observation_id),version:String(item.observation_version)})}>
            Observation #{item.observation_id} v{item.observation_version}
          </button>
        </li>)}</ul>
        {evidence.data.next_after!=null && <small>此处显示前 20 条观察出处。</small>}
      </section>}
    </>}
  </Panel>;
}

export function ResearchRunDiagnostics() {
  const {project,params,navigate}=useWorkbench();
  const id=params.get("researchRun") ?? "";
  const [input,setInput]=useState(id);
  const detail=useRead<Run>(/^[1-9]\d*$/.test(id) ? `/projects/${project}/research-checks/${id}` : null,"private");
  const run=detail.data;
  const reload=detail.reload;
  const pending=Boolean(run && active.has(run.state));
  useEffect(()=>{
    if (!pending) return;
    const interval=window.setInterval(reload,1000);
    return ()=>window.clearInterval(interval);
  },[pending,reload]);
  return <Panel title="固定验证运行诊断">
    <form className="toolbar" onSubmit={e=>{
      e.preventDefault();
      if (/^[1-9]\d*$/.test(input)) {navigate("executions",{researchRun:input});reload();}
    }}>
      <label>固定验证运行编号<input inputMode="numeric" pattern="[1-9][0-9]*" required value={input} onChange={e=>setInput(e.target.value)}/></label>
      <button>查看固定验证</button>
    </form>
    {detail.loading && <p role="status">正在读取固定验证运行…</p>}
    {detail.error && <p role="alert">{detail.error}</p>}
    {run && <div className="stack">
      <div><Badge>{researchStatus(run.state,run.reason)}</Badge> · 运行 #{run.id} · revision {run.revision}</div>
      <p>{run.goal_label}</p>
      {run.reason && <p>服务状态依据 · <code>{run.reason}</code></p>}
      <p>调用 {run.invocations.length} / {run.plan.max_model_calls} · 已接纳行动 {run.actions.length} / {run.plan.max_executions}{run.plan.context_presentation && ` · ${run.plan.context_presentation}`}</p>
      <div className="toolbar">
        {run.conversation_id && <button type="button" onClick={()=>navigate("agent",{conversation:String(run.conversation_id)})}>查看关联会话</button>}
        <button type="button" onClick={()=>navigate("capabilities")}>查看能力状态与授权</button>
      </div>
      <ol>{run.invocations.map(round=><li key={String(round.id)}>
        <button type="button" onClick={()=>navigate("context",{invocation:String(round.id)})}>Invocation #{round.id}</button>{" · "}{invocationStatus(round.state)}
        {round.suggested_action && <p>模型原始行动 · <code>{round.suggested_action}</code>{round.rationale && ` · ${round.rationale}`}</p>}
        {!!round.unresolved?.length && <p>未决事项 · {round.unresolved.join("；")}</p>}
      </li>)}</ol>
      {run.actions.length===0 ? <p>暂无已接纳的操作。</p> : <ul>{run.actions.map(action=><li key={action.ordinal}>
        #{action.ordinal} · {action.control} · {action.capability} {action.capability_version} · {action.state}
        {action.admission && ` · ${action.admission}`}{action.failure_category && ` · ${action.failure_category}`}
        {` · 来源调用 #${action.invocation_id}`}{" "}
        {action.execution_id && <button type="button" onClick={()=>navigate("executions",{id:String(action.execution_id),receipt:"research",researchRun:String(run.id)})}>Execution #{action.execution_id}</button>}
        {action.observation && <p>Observation #{action.observation.observation_id} · {action.observation.label}</p>}
      </li>)}</ul>}
    </div>}
  </Panel>;
}
