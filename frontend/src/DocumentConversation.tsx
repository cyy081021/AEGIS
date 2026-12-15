import {useEffect,useState} from "react";
import {Panel,useRead,useWorkbench} from "./shared";

import {InvocationRecord, meteredInvocationURL, type InvocationDetail} from "./InvocationCapacity";
import {HistorySelection, historyPayload, type HistoryChoice} from "./HistorySelection";
import {invocationStatus} from "./RuntimeStatus";
import {ProgressiveTurn, progressiveMode} from "./ProgressiveRead";

type ID=number|string;
type Profile={profile:string;version:number};
type Material={id:ID;name:string};
type ContractPin={key:string;version:number;sha256:string};
type AssemblyComponent={kind:string;key:string;version:number;sha256:string;source:string};
type Manifest={id:ID;version:number;digest:string;profile:string;contract_version?:number;capacity_sha256?:string;
 effective?:{provider?:string;model?:string;system?:string;budget?:number;config?:{goal?:string;provider?:string;model?:string;system?:string;budget?:number};assembly?:{version:number;sha256:string;components:AssemblyComponent[]}};
 contracts?:{result_schema_ref?:ContractPin;profile_ref?:ContractPin;policy_ref?:ContractPin;provider_protocol_ref?:ContractPin}};
type AssemblyView={manifest:Manifest;reconstruction:string;configuration:string;reason?:string};

const pinLabel=(pin?:ContractPin)=>pin?`${pin.key} v${pin.version}`:"未声明";

const documentStatuses:Record<string,string>={complete:"完整回答",partial:"部分回答",insufficient_sources:"资料不足",conflicting_sources:"资料冲突"};
const historyProfiles=new Set(["archive-draft","document-review","experiment-draft"]);

export function DocumentDraft({content}:{content:string}) {
 try {
  const message=JSON.parse(content);
  const draft=message?.action==="finish"?message.result:message;
  if(draft?.schema_version===1 && typeof draft.hypothesis==="string" &&
     Array.isArray(draft.observations) && Array.isArray(draft.conditions) &&
     Array.isArray(draft.unresolved) && typeof draft.recommendation?.action==="string"){
   const refs=(values:unknown)=>Array.isArray(values)?values.filter(Number.isInteger).join("、"):"";
   return <div className="stack">
    <small>研究草稿 · {String(draft.judgment)}</small><p>{draft.hypothesis}</p>
    {draft.observations.length>0 && <ul>{draft.observations.map((observation:{text?:unknown;source_indices?:unknown},i:number)=><li key={i}>
      {typeof observation?.text==="string"?observation.text:""} <small>引用 {refs(observation?.source_indices)}</small>
    </li>)}</ul>}
    {draft.conditions.length>0 && <p>适用条件 · {draft.conditions.filter((v:unknown)=>typeof v==="string").join("；")}</p>}
    {draft.unresolved.length>0 && <p>未决事项 · {draft.unresolved.filter((v:unknown)=>typeof v==="string").join("；")}</p>}
    <p>模型行动标签 · <code>{draft.recommendation.action}</code></p>
    {typeof draft.recommendation.rationale==="string" && <p>模型说明 · {draft.recommendation.rationale} <small>{refs(draft.recommendation.source_indices)}</small></p>}
   </div>;
  }
  if(typeof draft?.summary==="string" && Array.isArray(draft.citations)){
   const status=typeof draft.status==="string" && Object.hasOwn(documentStatuses,draft.status)?documentStatuses[draft.status]:null;
   return <>{status && <small>{status}</small>}<p className="document-summary">{draft.summary}</p>
    {draft.citations.length>0 && <small>引用序号 {draft.citations.join("、")}</small>}</>;
  }
 } catch { /* Older records can contain plain text. */ }
 return <pre>{content}</pre>;
}

function InputRecord({url}:{url:string}){
 const [open,setOpen]=useState(false);
 const {navigate}=useWorkbench();
 const read=useRead<InvocationDetail>(open?meteredInvocationURL(url):null,"private");
 return <div><button type="button" onClick={()=>setOpen(!open)}>{open?"收起实际输入":"查看调用输入"}</button>
  {open && read.loading && <p role="status">正在读取调用记录…</p>}
  {open && read.data && <><InvocationRecord record={read.data}/>
   <button type="button" onClick={()=>navigate("context",{invocation:url.split("/").at(-1)??""})}>在上下文检查器中查看</button></>}
  {open && read.error && <p role="alert">{read.error}</p>}</div>;
}
type Conversation={id:ID;state:string;revision:number;manifest_id:ID;manifest_version:number;
 document_feedback?:{mode:string;catalog_snapshot_id:ID;expires_at:string};
 messages:{seq:ID;role:string;content:string}[];invocations:{id:ID;provider:string;model:string;state:string;context_digest:string}[]};

export function DocumentConversation({profiles,materials}:{profiles:Profile[];materials:Material[]}) {
 const {api,project,role,page,params,navigate,privateReadEpoch}=useWorkbench();
 const root="/projects/"+project;
 const id=params.get("conversation");
 const detail=useRead<Conversation>(id && /^\d+$/.test(id)?root+"/conversations/"+id:null,"private");
 const data=detail.data;
 const catalog=useRead<{items:Manifest[]}>(project && !id?root+"/agent-manifests?limit=100":null);
 const recent=useRead<{items:{id:ID;state:string}[]}>(project?root+"/conversations?limit=100":null,"private");
 const [source,setSource]=useState("");
 const [createMode,setCreateMode]=useState("fixed");
 const [catalogSnapshot,setCatalogSnapshot]=useState("");
 const [sourceMode,setSourceMode]=useState(params.get("snapshot")?"snapshot":"material");
 const [snapshot,setSnapshot]=useState(params.get("snapshot")??"");
 const pin=useRead<{id:ID;digest:string;contract_version?:number;no_sources?:boolean;sources?:{name:string;edition?:string;content?:string}[];fixed_sources?:{name:string;role:string;representation:string;content?:string}[]}>(sourceMode==="snapshot" && /^\d+$/.test(snapshot)?root+"/fixed-context-snapshots/"+snapshot:null,"private");
 const [profile,setProfile]=useState("material-analysis");
 const [manifest,setManifest]=useState("");
 const [version,setVersion]=useState("1");
 const selectedManifestID=data?.manifest_id??(!id && /^\d+$/.test(manifest)?manifest:"");
 const selectedManifest=useRead<Manifest>(selectedManifestID?root+"/agent-manifests/"+selectedManifestID:null,"private");
 const assembly=useRead<AssemblyView>(selectedManifestID?root+"/agent-manifests/"+selectedManifestID+"/assembly":null);
 const [content,setContent]=useState("");
 const [error,setError]=useState("");
 const [busy,setBusy]=useState(false);
 const [notice,setNotice]=useState("");
 const [history,setHistory]=useState<{conversation:string;scope:string;choice:HistoryChoice}|null>(null);
 const requestedProgressive=!id && createMode===progressiveMode;
 const progressive=data?.document_feedback?.mode===progressiveMode ? data.document_feedback : null;
 const ready=requestedProgressive
  ? pin.data?.contract_version===2 && /^[1-9]\d*$/.test(catalogSnapshot) &&
    selectedManifest.data?.contracts?.result_schema_ref?.key==="document-feedback" &&
    selectedManifest.data.version===Number(version)
  : sourceMode==="snapshot"?Boolean(pin.data):Boolean(source);
 const historyScope=`${id}/${privateReadEpoch}`;
 const historyChoice=history?.scope===historyScope && history.choice.grant===params.get("historyGrant") ? history.choice : null;
 const historyStale=Boolean(history && history.conversation===id && !historyChoice);
 const allowHistory=Boolean(id && data?.state==="open" && selectedManifest.data?.contract_version===2 &&
  historyProfiles.has(selectedManifest.data.contracts?.result_schema_ref?.key??"") && (role==="owner"||role==="editor"));
 const pending=data?.invocations?.some(i=>["running","accepted","sending","pending"].includes(i.state));
 const reload=detail.reload;
 useEffect(()=>{if(!pending)return; const timer=window.setInterval(reload,750);return ()=>window.clearInterval(timer);},[pending,reload]);
 async function perform(f:()=>Promise<void>){
  if(busy)return;setBusy(true);setError("");
  try {await f();}catch(e){setError(e instanceof Error?e.message:"请求失败");}finally{setBusy(false);}
 }
 async function send(){
  if(!ready || !content.trim() || historyStale || progressive)return;
  const request_key=crypto.randomUUID();
  const binding=sourceMode==="snapshot"?{context_snapshot_id:BigInt(snapshot)}:{refs:[{kind:"material",id:BigInt(source)}]};
  if(id && data){
   const historical=allowHistory && sourceMode==="snapshot" && historyChoice ? historyPayload(historyChoice) : {};
   await api.post(root+"/conversations/"+id+"/messages",{request_key,revision:data.revision,content,...binding,...historical});
   setHistory(null);reload();
  }else{
   const feedback=requestedProgressive ? {document_feedback:{mode:progressiveMode,catalog_snapshot_id:BigInt(catalogSnapshot)}} : {};
   const v=await api.post<{id:ID}>(root+"/conversations",{request_key,manifest:{id:BigInt(manifest),version:Number(version)},message:content,...binding,...feedback});
   navigate(page,{conversation:String(v.id)});
  }
  setContent("");
 }
 return <Panel title="固定来源文档会话">
  {!id && <div className="stack">
   <p role="status">尚未开始</p>
   {!!recent.data?.items.length && <details><summary>我的会话</summary><ul>{recent.data.items.map(c=><li key={String(c.id)}><button onClick={()=>navigate(page,{conversation:String(c.id)})}>会话 #{c.id} · {invocationStatus(c.state)}</button></li>)}</ul></details>}
   <label>新建方式<select value={createMode} onChange={e=>{
    const next=e.target.value;setCreateMode(next);setNotice("");
    if(next===progressiveMode)setSourceMode("snapshot");
   }}><option value="fixed">固定来源</option><option value={progressiveMode}>渐进资料读取 · 逐次确认</option></select></label>
   {!!catalog.data?.items.length && <label>使用已发布清单<select value={catalog.data.items.some(m=>String(m.id)===manifest)?manifest:""} onChange={e=>{const m=catalog.data?.items.find(x=>String(x.id)===e.target.value);if(m){setManifest(String(m.id));setVersion(String(m.version));}}}><option value="">选择实例</option>{catalog.data.items.map(m=><option key={String(m.id)} value={String(m.id)}>{m.profile} v{m.version} · #{m.id}</option>)}</select></label>}
   {role==="owner" && <div className="grid2"><label>实例配置<select value={profile} onChange={e=>setProfile(e.target.value)}>{profiles.map(p=><option key={p.profile} value={p.profile}>{p.profile} v{p.version}</option>)}</select></label>
   <button disabled={busy||!profiles.length} onClick={()=>perform(async()=>{
    const chosen=profiles.find(p=>p.profile===profile);if(!chosen)return;
    const feedback=requestedProgressive ? {contract_version:2,result_profile:"document-feedback"} : {};
    const v=await api.post<Manifest>(root+"/agent-manifests",{request_key:crypto.randomUUID(),profile,version:chosen.version,...feedback});
    setManifest(String(v.id));setVersion(String(v.version));setNotice(v.digest);catalog.reload();
   })}>发布固定实例清单</button></div>}
   <div className="grid2"><label>实例清单 ID<input inputMode="numeric" value={manifest} onChange={e=>setManifest(e.target.value)}/></label>
    <label>清单版本<input type="number" min={1} value={version} onChange={e=>setVersion(e.target.value)}/></label></div>
   {notice && <p>清单摘要 <code>{notice}</code></p>}
   {requestedProgressive && <>
    <label>补读目录快照 ID<input inputMode="numeric" value={catalogSnapshot} onChange={e=>setCatalogSnapshot(e.target.value)}/></label>
    <p>选择支持 document-feedback 的已发布清单、授权目录和初始 v2 快照。可使用已保存的空快照从目录开始。</p>
    {selectedManifest.data && selectedManifest.data.contracts?.result_schema_ref?.key!=="document-feedback" &&
     <p role="alert">所选清单不支持 document-feedback。</p>}
   </>}
   {selectedManifest.data && <details><summary>固定清单装配与就绪度</summary>
    {assembly.error && <p role="alert" aria-live="polite">{assembly.error}</p>}
    {assembly.loading && !assembly.data && <p role="status">正在检查固定清单装配…</p>}
    {assembly.data && <><p><strong>重建：</strong>{assembly.data.reconstruction} · <strong>当前配置：</strong>{assembly.data.configuration}{assembly.data.reason?` · ${assembly.data.reason}`:""}</p>
     <p className="muted">运行时另行检查当前成员授权和实际输入容量。</p>
     <dl className="record-list"><dt>Profile</dt><dd>{assembly.data.manifest.effective?.config?.goal?`${assembly.data.manifest.profile} · ${assembly.data.manifest.effective.config.goal}`:assembly.data.manifest.profile}</dd>
      <dt>Provider / 模型</dt><dd>{assembly.data.manifest.effective?.config?.provider??assembly.data.manifest.effective?.provider??"未记录"} / {assembly.data.manifest.effective?.config?.model??assembly.data.manifest.effective?.model??"未记录"}</dd>
      <dt>固定提示词</dt><dd>{assembly.data.manifest.contracts?.profile_ref ? pinLabel(assembly.data.manifest.contracts.profile_ref) : assembly.data.manifest.effective?.system ? "已固定在清单快照" : "未记录"}</dd>
      <dt>Policy / Provider 协议</dt><dd>{pinLabel(assembly.data.manifest.contracts?.policy_ref)} / {pinLabel(assembly.data.manifest.contracts?.provider_protocol_ref)}</dd>
      <dt>结果契约</dt><dd>{pinLabel(assembly.data.manifest.contracts?.result_schema_ref)}</dd>
      <dt>预算</dt><dd>{assembly.data.manifest.effective?.config?.budget??assembly.data.manifest.effective?.budget??"未记录"}</dd>
      {assembly.data.manifest.capacity_sha256 && <><dt>部署计量摘要</dt><dd><code>{assembly.data.manifest.capacity_sha256}</code></dd></>}
      <dt>装配摘要</dt><dd><code>{assembly.data.manifest.effective?.assembly?.sha256??assembly.data.manifest.digest}</code></dd></dl>
      {assembly.data.manifest.effective?.assembly?.components?.length ? <div className="table-wrap"><table><thead><tr>{["组件", "版本", "来源", "SHA-256"].map(x=><th key={x}>{x}</th>)}</tr></thead><tbody>{assembly.data.manifest.effective.assembly.components.map(c=><tr key={`${c.kind}:${c.key}@${c.version}`}><th scope="row">{c.kind}:{c.key}</th><td>{c.version}</td><td>{c.source}</td><td><code>{c.sha256}</code></td></tr>)}</tbody></table></div>:<p className="muted">{assembly.data.manifest.effective?.assembly ? "该清单没有外部组件依赖。" : "该清单使用旧版装配格式，未记录固定组件列表。"}</p>}
    </>}
   </details>}
  </div>}
  {data && <div className="stack"><p>会话 #{data.id} · {invocationStatus(data.state)} · 清单 #{data.manifest_id} v{data.manifest_version}</p>
   {selectedManifest.data?.effective?.config?.goal && <p>当前任务 · {selectedManifest.data.effective.config.goal}</p>}
   {progressive && <h3>渐进资料读取</h3>}
   {progressive ? <details><summary>原始会话记录</summary><ol>{data.messages.map(m=><li key={String(m.seq)}>
    {m.role==="user"?"用户与程序输入":"模型原始结果"} · #{m.seq}<pre>{m.content}</pre>
   </li>)}</ol></details> : <ol>{data.messages?.map(m=><li key={String(m.seq)}><strong>{m.role==="user"?"提问":"模型草稿"}</strong>{m.role==="assistant"?<DocumentDraft content={m.content}/>:<pre>{m.content}</pre>}</li>)}</ol>}
   {progressive && data.messages.at(-1)?.role==="assistant" && <DocumentDraft content={data.messages.at(-1)!.content}/>}
   {data.invocations?.map(i=>{
    const url=root+"/invocations/"+i.id;
    return <div className="stack" key={String(i.id)}>
     <details><summary>模型调用 #{i.id} · {invocationStatus(i.state)}</summary><p>{i.provider} / {i.model}</p><code>{i.context_digest}</code><InputRecord url={url}/></details>
     {progressive && <ProgressiveTurn key={i.state} url={url} current={i.id===data.invocations.at(-1)?.id}
      settings={progressive} conversation={data.id} revision={data.revision} onChanged={reload}
      readonly={data.state!=="open" || busy || (role!=="owner" && role!=="editor")}/>}
    </div>;
   })}
  </div>}
  {!progressive && <form className="stack" onSubmit={e=>{e.preventDefault();void perform(send);}}>
   <label>来源方式<select value={sourceMode} disabled={requestedProgressive} onChange={e=>{setHistory(null);setSourceMode(e.target.value);}}><option value="material">固定材料全文</option><option value="snapshot">固定摘录快照</option></select></label>
   {sourceMode==="snapshot"?<><label>固定摘录快照 ID<input inputMode="numeric" value={snapshot} onChange={e=>setSnapshot(e.target.value)} required/></label>
    {pin.data && <details><summary>本轮已固定 {(pin.data.fixed_sources??pin.data.sources??[]).length} 条摘录</summary>{(pin.data.fixed_sources??pin.data.sources??[]).map((x,i)=><p key={i}>{x.name} · {"representation" in x?x.representation:x.edition}<br/>{x.content}</p>)}</details>}
    {pin.error && <p role="alert">{pin.error}</p>}</>:<label>本轮固定材料<select value={source} onChange={e=>setSource(e.target.value)} required><option value="">选择材料</option>{materials.map(m=><option key={String(m.id)} value={String(m.id)}>{m.name}</option>)}</select></label>}
   {allowHistory && id && sourceMode==="snapshot" && <HistorySelection key={id} project={project} destination={id}
    selection={historyChoice} setSelection={choice=>setHistory(choice?{conversation:id,scope:historyScope,choice}:null)}
    busy={busy || Boolean(pending)} perform={perform} conversations={recent.data?.items??[]}/>}
   {historyStale && <div role="status">访问状态已变化，请重新选择历史资料。 <button type="button" onClick={()=>setHistory(null)}>清除旧选择</button></div>}
   <label>文档问题<textarea required value={content} onChange={e=>setContent(e.target.value)}/></label>
   <button disabled={busy||role==="viewer"||!ready||!content.trim()||historyStale||(!id && !/^\d+$/.test(manifest))|| (!!id && (!data||data.state==="closed"||pending))}>{id?"追加文档问题":"开始文档会话"}</button>
  </form>}
  {data && <div className="row"><button disabled={busy||data.state==="closed"||role==="viewer"} onClick={()=>perform(async()=>{
   await api.post(root+"/conversations/"+id+"/actions",{request_key:crypto.randomUUID(),action:"stop",expected_revision:data.revision});reload();
  })}>结束文档会话</button><button onClick={()=>navigate(page,{})}>新建会话</button></div>}
  {(error||detail.error||catalog.error||recent.error||selectedManifest.error) && <p role="alert">{error||detail.error||catalog.error||recent.error||selectedManifest.error}</p>}
 </Panel>;
}
