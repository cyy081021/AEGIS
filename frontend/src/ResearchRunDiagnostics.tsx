import { useState } from "react";
import { useResearchRecord, type ResearchRecord } from "./useResearchRecord";
import { Badge, Pager, Panel, useRead, useWorkbench } from "./shared";
import { researchStatus } from "./RuntimeStatus";
import { ResearchActivity } from "./ResearchActivity";

type ID = string | number;
type Member = { role:string; ordinal:number; artifact_id:ID; artifact_version:number; byte_length:number; sha256:string };
type Evidence = { id:ID; observation_id:ID; observation_version:number; evidence_id:ID;
  output_role:string; output_ordinal:number; byte_start?:number; byte_end?:number };
type Receipt = { execution_id:ID; tool:string; state:string; reason?:string; exit_code?:number; environment_id:ID;
  input_members:Member[]; output_members:Member[] };
const range = (entry:Evidence) => entry.byte_start == null || entry.byte_end == null ? "整件" : `[${entry.byte_start}, ${entry.byte_end})`;

export function ResearchReceiptDetails({id}:{id:string}) {
  const { project, page, params, navigate }=useWorkbench();
  const base=/^[1-9]\d*$/.test(id) ? `/projects/${project}/research-executions/${id}` : null;
  const receipt=useRead<Receipt>(base,"private");
  const [after,setAfter]=useState("");
  const evidence=useRead<{items:Evidence[];next_after:ID|null}>(
    receipt.data && base ? `${base}/output-evidence?limit=20${after ? "&after="+encodeURIComponent(after) : ""}` : null,"private");
  const data=receipt.data;
  return <Panel title={`研究执行收据 #${id}`}>
    {receipt.loading && <p role="status">正在读取固定执行收据…</p>}
    {receipt.error && <p role="alert">{receipt.error}</p>}
    {data && <>
      <p>{data.tool} · {data.state} · 环境 #{data.environment_id} · 退出码 {data.exit_code ?? "未报告"}{data.reason && ` · ${data.reason}`}</p>
      <ul>{[...data.input_members,...data.output_members].map(m=><li key={`${m.role}/${m.ordinal}`}>
        {m.role}[{m.ordinal}] · 制品 #{m.artifact_id} v{m.artifact_version} · {m.byte_length} 字节 · <code>{m.sha256}</code>{" "}
        {page==="research-workbench" && <button type="button" onClick={()=>navigate(page,
          {...Object.fromEntries(params),artifact:String(m.artifact_id),version:String(m.artifact_version),offset:"0"})}>
          预览固定字节
        </button>}{" "}
        <a href={`/v1/projects/${project}/artifacts/${m.artifact_id}/versions/${m.artifact_version}/content`} download>下载固定原件</a>
      </li>)}</ul>
      <section aria-label="执行观察出处"><h3>执行观察出处</h3>
        {evidence.loading && <p role="status">正在核对执行观察出处…</p>}
        {evidence.error && <div role="alert">{evidence.error}{" "}
          <button type="button" onClick={evidence.reload}>重试读取出处</button>
        </div>}
        {evidence.data?.items.length===0 && <p>{after ? "本页没有更多观察出处。" : "此收据暂无登记的 Observation。"}</p>}
        <ul>{evidence.data?.items.map(item=><li key={String(item.id)}>
          {item.output_role}[{item.output_ordinal}] · 字节 {range(item)} · Evidence #{item.evidence_id}{" "}
          <button type="button" onClick={()=>navigate("exploration",{node:String(item.observation_id),version:String(item.observation_version)})}>
            Observation #{item.observation_id} v{item.observation_version}
          </button>
        </li>)}</ul>
        {(after || evidence.data?.next_after!=null) &&
          <Pager after={after} next={evidence.data?.next_after} onChange={setAfter} />}
      </section>
    </>}
  </Panel>;
}

export function ResearchRunDiagnostics() {
  const { params } = useWorkbench();
  const record = useResearchRecord(params.get("researchRun") ?? "", false);
  return <RunDiagnosticPanel surface="executions" record={record} />;
}

export function RunDiagnosticPanel({surface,record}:{
  surface: "executions" | "research-workbench"; record: ResearchRecord;
}) {
  const {params,navigate}=useWorkbench();
  const id=params.get("researchRun") ?? "";
  const [input,setInput]=useState(id);
  const {detail,run}=record;
  return <Panel title={surface==="research-workbench" ? "研究运行记录" : "固定验证运行诊断"}>
    <form className="toolbar" onSubmit={e=>{
      e.preventDefault();
      if (!/^[1-9]\d*$/.test(input)) return;
      if (input===id) { detail.reload(); return; }
      const next=surface==="research-workbench" ? Object.fromEntries(params) : {};
      for (const field of ["id", "receipt", "artifact", "version", "offset", "limit", "finding"])
        delete next[field];
      navigate(surface,{...next,researchRun:input});
    }}>
      <label>固定验证运行编号<input inputMode="numeric" pattern="[1-9][0-9]*" required value={input} onChange={e=>setInput(e.target.value)}/></label>
      <button>查看固定验证</button>
    </form>
    {detail.loading && <p role="status">正在读取固定验证运行…</p>}
    {detail.error && <p role="alert">{detail.error}</p>}
    {run && <div className="stack">
      <div><Badge>{researchStatus(run.state,run.reason)}</Badge> · 运行 #{run.id} · revision {run.revision}</div>
      <p>{run.goal_label}</p>
      {surface==="research-workbench" && <dl className="record-list">
        {run.plan.goal_id != null && <><dt>固定目标</dt><dd>#{run.plan.goal_id} v{run.plan.goal_version}</dd></>}
        {run.plan.manifest_id != null && <><dt>固定 Manifest</dt><dd>#{run.plan.manifest_id} v{run.plan.manifest_version}</dd></>}
        {run.plan.wall_seconds != null && <><dt>时间预算</dt><dd>{run.plan.wall_seconds} 秒</dd></>}
      </dl>}
      {run.reason && <p>服务状态依据 · <code>{run.reason}</code></p>}
      <p>调用 {run.invocations.length} / {run.plan.max_model_calls} · 已接纳行动 {run.actions.length} / {run.plan.max_executions}{run.plan.context_presentation && ` · ${run.plan.context_presentation}`}</p>
      <div className="toolbar">
        {run.conversation_id && <button type="button" onClick={()=>navigate("agent",{conversation:String(run.conversation_id)})}>查看关联会话</button>}
        <button type="button" onClick={()=>navigate("capabilities")}>查看能力状态与授权</button>
      </div>
      <ResearchActivity run={run} surface={surface} />
    </div>}
  </Panel>;
}
