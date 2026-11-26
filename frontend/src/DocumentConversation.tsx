import {useEffect,useState} from "react";
import {Panel,useRead,useWorkbench} from "./shared";

type ID=number|string;
type Profile={profile:string;version:number};
type Material={id:ID;name:string};
type Manifest={id:ID;version:number;digest:string;profile:string};
type InvocationDetail={input_sha256:string;effective_messages:{role:string;content:string}[];source_refs:unknown[]};

function Draft({content}:{content:string}) {
 try {
  const draft=JSON.parse(content);
  if(typeof draft.summary==="string" && Array.isArray(draft.citations)){
   return <><p>{draft.summary}</p><small>引用序号 {draft.citations.join("、")}</small></>;
  }
 } catch { /* Older records can contain plain text. */ }
 return <pre>{content}</pre>;
}

function InputRecord({url}:{url:string}){
 const [open,setOpen]=useState(false);
 const read=useRead<InvocationDetail>(open?url:null);
 return <div><button type="button" onClick={()=>setOpen(!open)}>{open?"收起实际输入":"查看实际输入"}</button>
  {open && read.data && <><p>输入 SHA-256 <code>{read.data.input_sha256}</code></p>
  {read.data.effective_messages.map((m,i)=><details key={i}><summary>{m.role}</summary><pre>{m.content}</pre></details>)}</>}
  {open && read.error && <p role="alert">{read.error}</p>}</div>;
}
type Conversation={id:ID;state:string;revision:number;manifest_id:ID;manifest_version:number;
 messages:{seq:ID;role:string;content:string}[];invocations:{id:ID;provider:string;model:string;state:string;context_digest:string}[]};

export function DocumentConversation({profiles,materials}:{profiles:Profile[];materials:Material[]}) {
 const {api,project,role,page,params,navigate}=useWorkbench();
 const root="/projects/"+project;
 const id=params.get("conversation");
 const detail=useRead<Conversation>(id && /^\d+$/.test(id)?root+"/conversations/"+id:null);
 const data=detail.data;
 const catalog=useRead<{items:Manifest[]}>(project && !id?root+"/agent-manifests?limit=100":null);
 const recent=useRead<{items:{id:ID;state:string}[]}>(project && !id?root+"/conversations?limit=100":null);
 const [source,setSource]=useState("");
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
  if(!source || !content.trim())return;
  const request_key=crypto.randomUUID(), refs=[{kind:"material",id:BigInt(source)}];
  if(id && data){
   await api.post(root+"/conversations/"+id+"/messages",{request_key,revision:data.revision,content,refs});reload();
  }else{
   const v=await api.post<{id:ID}>(root+"/conversations",{request_key,manifest:{id:BigInt(manifest),version:Number(version)},message:content,refs});
   navigate(page,{conversation:String(v.id)});
  }
  setContent("");
 }
 return <Panel title="固定来源文档会话">
  {!id && <div className="stack">
   {!!recent.data?.items.length && <details><summary>我的会话</summary><ul>{recent.data.items.map(c=><li key={String(c.id)}><button onClick={()=>navigate(page,{conversation:String(c.id)})}>会话 #{c.id} · {c.state}</button></li>)}</ul></details>}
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
  {data && <div className="stack"><p>会话 #{data.id} · {data.state} · 清单 #{data.manifest_id} v{data.manifest_version}</p>
   <ol>{data.messages?.map(m=><li key={String(m.seq)}><strong>{m.role==="user"?"提问":"模型草稿"}</strong>{m.role==="assistant"?<Draft content={m.content}/>:<pre>{m.content}</pre>}</li>)}</ol>
   {data.invocations?.map(i=><details key={String(i.id)}><summary>模型调用 #{i.id} · {i.state}</summary><p>{i.provider} / {i.model}</p><code>{i.context_digest}</code><InputRecord url={root+"/invocations/"+i.id}/></details>)}
  </div>}
  <form className="stack" onSubmit={e=>{e.preventDefault();void perform(send);}}>
   <label>本轮固定材料<select value={source} onChange={e=>setSource(e.target.value)} required><option value="">选择材料</option>{materials.map(m=><option key={String(m.id)} value={String(m.id)}>{m.name}</option>)}</select></label>
   <label>文档问题<textarea required value={content} onChange={e=>setContent(e.target.value)}/></label>
   <button disabled={busy||role==="viewer"||!source||!content.trim()||(!id && !/^\d+$/.test(manifest))|| (!!id && (!data||data.state==="closed"||pending))}>{id?"追加文档问题":"开始文档会话"}</button>
  </form>
  {data && <div className="row"><button disabled={busy||data.state==="closed"||role==="viewer"} onClick={()=>perform(async()=>{
   await api.post(root+"/conversations/"+id+"/actions",{request_key:crypto.randomUUID(),action:"stop",expected_revision:data.revision});reload();
  })}>结束文档会话</button><button onClick={()=>navigate(page,{})}>新建会话</button></div>}
  {(error||detail.error||catalog.error||recent.error) && <p role="alert">{error||detail.error||catalog.error||recent.error}</p>}
 </Panel>;
}
