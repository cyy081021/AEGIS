import {useState} from "react";
import {Panel, useRead, useWorkbench} from "./shared";

type Hit = {material_id: string | number; name: string; edition: string; language: string; sha256: string; semantic: number; lexical: number; score: number; selected: boolean; reason: string; content?: string; range_start: number; range_end: number; supporting_material_id?: number|string; passage_similarity?: number};
type Receipt = {id: string; state: string; policy: string; model: string; items: Hit[]; used: number; budget: number; indexed_materials: number; unindexed_materials: number};
const reasons: Record<string,string> = {selected:"已选入", edition_scope:"版次范围不适用", edition_mismatch:"指定版本不匹配", insufficient_relevance:"相关资料不足", weak_support:"相关性不足", budget_exceeded:"预算不足"};

function PinSelection({receipt}:{receipt:Receipt}) {
 const {api,project,role,navigate}=useWorkbench();
 const [selected,setSelected]=useState<string[]>([]);
 const [busy,setBusy]=useState(false);
 const [error,setError]=useState("");
 const available=receipt.items.filter(hit=>hit.selected);
 if(!available.length || role==="viewer")return null;
 async function freeze(){
  setBusy(true);setError("");
  try {
   const sources=available.filter(h=>selected.includes(String(h.material_id))).map(h=>({
    material_id:BigInt(h.material_id),sha256:h.sha256,range_start:h.range_start,range_end:h.range_end
   }));
   const snap=await api.post<{id:string|number}>("/projects/"+project+"/fixed-context-snapshots",{search_id:BigInt(receipt.id),sources});
   navigate("agent",{snapshot:String(snap.id)});
  }catch(e){setError(e instanceof Error?e.message:"固定摘录失败");}finally{setBusy(false);}
 }
 return <fieldset><legend>固定本轮会话来源</legend>{available.map(h=>{
  const id=String(h.material_id);
  return <label key={id}><input type="checkbox" checked={selected.includes(id)} onChange={e=>setSelected(e.target.checked?[...selected,id]:selected.filter(x=>x!==id))}/>
   {h.name} · {h.edition} · 字节 [{h.range_start}, {h.range_end})</label>;
 })}<button type="button" disabled={busy||!selected.length||selected.length>16} onClick={freeze}>固定摘录并打开会话</button>
 {error && <p role="alert">{error}</p>}</fieldset>;
}

export function SemanticInspector() {
 const {api,project,role,page,navigate,params} = useWorkbench();
 const [query,setQuery]=useState("");
 const [edition,setEdition]=useState("");
 const [strategy,setStrategy]=useState("g7");
 const [historical,setHistorical]=useState(false);
 const [busy,setBusy]=useState(false);
 const [error,setError]=useState("");
 const [indexed,setIndexed]=useState("");
 const materials=useRead<{items:{id:number|string;name:string}[]}>(project && role==="owner"?"/projects/"+project+"/materials?limit=100":null);
 const id=params.get("semantic");
 const base="/projects/"+project+"/semantic-searches";
 const saved=useRead<Receipt>(project && id && /^\d+$/.test(id) ? base+"/"+id : null);
 const result=saved.data;
 return <Panel title="多语言检索">
  {role==="owner" && <details><summary>登记或更新材料索引</summary><form className="stack" onSubmit={async e=>{
    e.preventDefault();const f=new FormData(e.currentTarget);setBusy(true);setError("");setIndexed("");
    try{const r=await api.post<{sha256:string}>("/projects/"+project+"/semantic-index",{material_id:BigInt(String(f.get("material"))),family:f.get("family"),edition:f.get("edition"),language:f.get("language"),current:f.has("current")});setIndexed(r.sha256);}
    catch(err){setError(err instanceof Error?err.message:"索引失败");}finally{setBusy(false);}
  }}><label>索引材料<select name="material" required><option value="">选择材料</option>{materials.data?.items.map(m=><option key={String(m.id)} value={String(m.id)}>{m.name}</option>)}</select></label>
  <label>手册族<input name="family" required/></label><label>资料版次<input name="edition" required/></label><label>正文语言<input name="language" required/></label>
  <label><input type="checkbox" name="current" defaultChecked/>登记为当前版</label><button disabled={busy}>更新索引</button>{indexed && <p role="status">已登记 <code>{indexed}</code></p>}</form></details>}
  <form className="stack" onSubmit={async e=>{e.preventDefault();setBusy(true);setError("");
   try {const v=await api.post<Receipt>(base,{query,edition,historical,strategy});navigate(page,{semantic:String(v.id)});}
   catch(err){setError(err instanceof Error?err.message:"检索失败");} finally{setBusy(false);}
  }}>
   <label>文档检索问题<input required maxLength={500} value={query} onChange={e=>setQuery(e.target.value)}/></label>
   <label>检索策略<select value={strategy} onChange={e=>setStrategy(e.target.value)}><option value="g7">G7 · 词法与语义分路召回</option><option value="g8">G8 · 加入双语段落互证</option></select></label>
   <label>指定版次（可选）<input value={edition} onChange={e=>setEdition(e.target.value)}/></label>
   <label><input type="checkbox" disabled={!!edition} checked={historical} onChange={e=>setHistorical(e.target.checked)}/>浏览历史版次</label>
   <button disabled={busy || role==="viewer"}>{busy?"检索中…":"准备多语言来源"}</button>
  </form>
  {(error||saved.error) && <p role="alert">{error||saved.error}</p>}
  {result && <div className="stack"><p>准备记录 #{result.id} · {result.state} · {result.policy} · {result.model}</p>
   <p>已索引 {result.indexed_materials} 份，未索引 {result.unindexed_materials} 份。预算 {result.used}/{result.budget} 个测试计数单位。</p>
   <PinSelection key={String(result.id)} receipt={result}/>
   {result.items.map(h=><details key={String(h.material_id)}><summary>{h.name} · {h.edition} · {reasons[h.reason]??h.reason}</summary>
    <p>材料 #{h.material_id} · {h.language} · 语义 {h.semantic.toFixed(3)} · 词法 {h.lexical.toFixed(3)} · 综合 {h.score.toFixed(3)}</p>
    {h.supporting_material_id && <p>同族同版的双语段落来自材料 #{h.supporting_material_id}，段落相似度 {h.passage_similarity?.toFixed(3)}。</p>}
    <p>SHA-256 <code>{h.sha256}</code></p>{h.selected && <><p>原文字节 [{h.range_start}, {h.range_end})</p><pre>{h.content}</pre></>}
   </details>)}</div>}
 </Panel>;
}
