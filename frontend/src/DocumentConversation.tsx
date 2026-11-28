import {useEffect,useState} from "react";
import {Panel,useRead,useWorkbench} from "./shared";

import {CapacityView, ProviderDispatchView, ResearchActionReviewView, type CapacityDetail, type ProviderDispatch} from "./InvocationCapacity";

type ID=number|string;
type Profile={profile:string;version:number};
type Material={id:ID;name:string};
type Manifest={id:ID;version:number;digest:string;profile:string};
type InvocationDetail=CapacityDetail & {input_sha256:string;context_snapshot_id?:ID;context_snapshot_digest?:string;input_evidence:string;effective_messages:{role:string;content:string}[]|null;provider_dispatch?:ProviderDispatch;source_refs?:{citation_index?:number;role?:string;version?:ID;output?:{execution_id:ID;role:string;ordinal:number}}[]};

const documentStatuses:Record<string,string>={complete:"完整回答",partial:"部分回答",insufficient_sources:"资料不足",conflicting_sources:"资料冲突"};
const invocationStates:Record<string,string>={running:"运行中",accepted:"已接收",sending:"派发中",pending:"等待中",completed:"已完成",failed:"失败",cancelled:"已取消",expired:"已过期",unknown:"未知"};
const stateLabel=(state?:string)=>state?invocationStates[state]??state:"未知";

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
 const {navigate,project}=useWorkbench();
 const read=useRead<InvocationDetail>(open?url:null,"private");
 return <div><button type="button" onClick={()=>setOpen(!open)}>{open?"收起实际输入":"查看调用输入"}</button>
  {open && read.data && <><p>输入 SHA-256 <code>{read.data.input_sha256}</code></p>
  <p>调用证据 · {({"prepared":"已准备","dispatch_checkpoint":"已登记派发","response_recorded":"已记录模型响应","expired":"已过期","unknown":"未知"} as Record<string,string>)[read.data.input_evidence]??read.data.input_evidence??"未知"}</p>
  <ResearchActionReviewView review={read.data.action_review}/>
  {read.data.context_snapshot_id && <p>固定来源快照 #{read.data.context_snapshot_id} · <code>{read.data.context_snapshot_digest}</code></p>}
  {read.data.capacity_status && <><CapacityView record={read.data} project={project}/><button type="button" onClick={()=>navigate("context",{invocation:url.split("/").at(-1)??""})}>在上下文检查器中查看</button></>}
  {read.data.source_refs?.filter(ref=>ref.output).map(ref=><p key={ref.citation_index}>
    引用 {ref.citation_index} · 执行 #{ref.output?.execution_id} · {ref.output?.role}[{ref.output?.ordinal}] · 制品版本 {ref.version}
  </p>)}
  {read.data.effective_messages===null && <p role="alert">调用记录中的消息未能解析。</p>}
  <ProviderDispatchView dispatch={read.data.provider_dispatch}/>
  {read.data.effective_messages?.map((m,i)=><details key={i}><summary>{m.role}</summary><pre>{m.content}</pre></details>)}</>}
  {open && read.error && <p role="alert">{read.error}</p>}</div>;
}
type Conversation={id:ID;state:string;revision:number;manifest_id:ID;manifest_version:number;
 messages:{seq:ID;role:string;content:string}[];invocations:{id:ID;provider:string;model:string;state:string;context_digest:string}[]};

export function DocumentConversation({profiles,materials}:{profiles:Profile[];materials:Material[]}) {
 const {api,project,role,page,params,navigate}=useWorkbench();
 const root="/projects/"+project;
 const id=params.get("conversation");
 const detail=useRead<Conversation>(id && /^\d+$/.test(id)?root+"/conversations/"+id:null,"private");
 const data=detail.data;
 const catalog=useRead<{items:Manifest[]}>(project && !id?root+"/agent-manifests?limit=100":null);
 const recent=useRead<{items:{id:ID;state:string}[]}>(project && !id?root+"/conversations?limit=100":null,"private");
 const [source,setSource]=useState("");
 const [sourceMode,setSourceMode]=useState(params.get("snapshot")?"snapshot":"material");
 const [snapshot,setSnapshot]=useState(params.get("snapshot")??"");
 const pin=useRead<{id:ID;digest:string;sources?:{name:string;edition?:string;content?:string}[];fixed_sources?:{name:string;role:string;representation:string;content?:string}[]}>(sourceMode==="snapshot" && /^\d+$/.test(snapshot)?root+"/fixed-context-snapshots/"+snapshot:null,"private");
 const ready=sourceMode==="snapshot"?Boolean(pin.data):Boolean(source);
 const [profile,setProfile]=useState("material-analysis");
 const [manifest,setManifest]=useState("");
 const [version,setVersion]=useState("1");
 const [content,setContent]=useState("");
 const [error,setError]=useState("");
 const [busy,setBusy]=useState(false);
 const [notice,setNotice]=useState("");
 const pending=data?.invocations?.some(i=>["running","accepted","sending","pending"].includes(i.state));
 const reload=detail.reload;
 useEffect(()=>{if(!pending)return; const timer=window.setInterval(reload,750);return ()=>window.clearInterval(timer);},[pending,reload]);
 async function perform(f:()=>Promise<void>){
  if(busy)return;setBusy(true);setError("");
  try {await f();}catch(e){setError(e instanceof Error?e.message:"请求失败");}finally{setBusy(false);}
 }
 async function send(){
  if(!ready || !content.trim())return;
  const request_key=crypto.randomUUID();
  const binding=sourceMode==="snapshot"?{context_snapshot_id:BigInt(snapshot)}:{refs:[{kind:"material",id:BigInt(source)}]};
  if(id && data){
   await api.post(root+"/conversations/"+id+"/messages",{request_key,revision:data.revision,content,...binding});reload();
  }else{
   const v=await api.post<{id:ID}>(root+"/conversations",{request_key,manifest:{id:BigInt(manifest),version:Number(version)},message:content,...binding});
   navigate(page,{conversation:String(v.id)});
  }
  setContent("");
 }
 return <Panel title="固定来源文档会话">
  {!id && <div className="stack">
   {!!recent.data?.items.length && <details><summary>我的会话</summary><ul>{recent.data.items.map(c=><li key={String(c.id)}><button onClick={()=>navigate(page,{conversation:String(c.id)})}>会话 #{c.id} · {stateLabel(c.state)}</button></li>)}</ul></details>}
   {!!catalog.data?.items.length && <label>使用已发布清单<select value={catalog.data.items.some(m=>String(m.id)===manifest)?manifest:""} onChange={e=>{const m=catalog.data?.items.find(x=>String(x.id)===e.target.value);if(m){setManifest(String(m.id));setVersion(String(m.version));}}}><option value="">选择实例</option>{catalog.data.items.map(m=><option key={String(m.id)} value={String(m.id)}>{m.profile} v{m.version} · #{m.id}</option>)}</select></label>}
   {role==="owner" && <div className="grid2"><label>实例配置<select value={profile} onChange={e=>setProfile(e.target.value)}>{profiles.map(p=><option key={p.profile} value={p.profile}>{p.profile} v{p.version}</option>)}</select></label>
   <button disabled={busy||!profiles.length} onClick={()=>perform(async()=>{
    const chosen=profiles.find(p=>p.profile===profile);if(!chosen)return;
    const v=await api.post<Manifest>(root+"/agent-manifests",{request_key:crypto.randomUUID(),profile,version:chosen.version});
    setManifest(String(v.id));setVersion(String(v.version));setNotice(v.digest);catalog.reload();
   })}>发布固定实例清单</button></div>}
   <div className="grid2"><label>实例清单 ID<input inputMode="numeric" value={manifest} onChange={e=>setManifest(e.target.value)}/></label>
    <label>清单版本<input type="number" min={1} value={version} onChange={e=>setVersion(e.target.value)}/></label></div>
   {notice && <p>清单摘要 <code>{notice}</code></p>}
  </div>}
  {data && <div className="stack"><p>会话 #{data.id} · {stateLabel(data.state)} · 清单 #{data.manifest_id} v{data.manifest_version}</p>
   <ol>{data.messages?.map(m=><li key={String(m.seq)}><strong>{m.role==="user"?"提问":"模型草稿"}</strong>{m.role==="assistant"?<DocumentDraft content={m.content}/>:<pre>{m.content}</pre>}</li>)}</ol>
   {data.invocations?.map(i=><details key={String(i.id)}><summary>模型调用 #{i.id} · {stateLabel(i.state)}</summary><p>{i.provider} / {i.model}</p><code>{i.context_digest}</code><InputRecord url={root+"/invocations/"+i.id}/></details>)}
  </div>}
  <form className="stack" onSubmit={e=>{e.preventDefault();void perform(send);}}>
   <label>来源方式<select value={sourceMode} onChange={e=>setSourceMode(e.target.value)}><option value="material">固定材料全文</option><option value="snapshot">固定摘录快照</option></select></label>
   {sourceMode==="snapshot"?<><label>固定摘录快照 ID<input inputMode="numeric" value={snapshot} onChange={e=>setSnapshot(e.target.value)} required/></label>
    {pin.data && <details><summary>本轮已固定 {(pin.data.fixed_sources??pin.data.sources??[]).length} 条摘录</summary>{(pin.data.fixed_sources??pin.data.sources??[]).map((x,i)=><p key={i}>{x.name} · {"representation" in x?x.representation:x.edition}<br/>{x.content}</p>)}</details>}
    {pin.error && <p role="alert">{pin.error}</p>}</>:<label>本轮固定材料<select value={source} onChange={e=>setSource(e.target.value)} required><option value="">选择材料</option>{materials.map(m=><option key={String(m.id)} value={String(m.id)}>{m.name}</option>)}</select></label>}
   <label>文档问题<textarea required value={content} onChange={e=>setContent(e.target.value)}/></label>
   <button disabled={busy||role==="viewer"||!ready||!content.trim()||(!id && !/^\d+$/.test(manifest))|| (!!id && (!data||data.state==="closed"||pending))}>{id?"追加文档问题":"开始文档会话"}</button>
  </form>
  {data && <div className="row"><button disabled={busy||data.state==="closed"||role==="viewer"} onClick={()=>perform(async()=>{
   await api.post(root+"/conversations/"+id+"/actions",{request_key:crypto.randomUUID(),action:"stop",expected_revision:data.revision});reload();
  })}>结束文档会话</button><button onClick={()=>navigate(page,{})}>新建会话</button></div>}
  {(error||detail.error||catalog.error||recent.error) && <p role="alert">{error||detail.error||catalog.error||recent.error}</p>}
 </Panel>;
}
