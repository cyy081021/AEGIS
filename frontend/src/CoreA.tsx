import { useState } from "react";
import documentCheck from "../../docs/core/contracts/document-check.v1.json";
import { Badge, JsonView, Pager, Panel, useRead, useWorkbench, type RowPage } from "./shared";
import { WorkflowAnalysis, WorkflowInputs, WorkflowSourcePins, type InputSlots } from "./TypedWorkflow";

type Identifier = number | string;
type Definition = { id: Identifier; key: string; latest_version: number; revision: number };
type FixedDefinition = {contract_version?: number; profile_ref?: string; input_slots?: InputSlots};
type Choice = {choice:string; case:string; step:string; port:string; attempt:number};
type Run = { id: Identifier; actor: string; state: string; revision: number; definition_version: number; contract_version?: number;
  block_reason?: string; choice_decisions?: Choice[] };
type WorkflowInvocation = {contract_version:number;run_state:string;run_revision:number;context_snapshot_id:Identifier;invocation?:{id:Identifier;conversation_id:Identifier;state:string}|null};
type ReviewPin = {review_id: string; finding_id: string; finding_revision: number};
type Step = { needs?: {step:string;port:string}[] | Record<string, unknown>; step_key: string; kind: string; state: string;
  revision: number; attempt: number; attempt_count: number; output_types?: Record<string,string>;
  decisions?: {id:string;actor:string;decision:string;rationale:string;review_id?:string}[];
  checkpoint?: {outputs?: {evidence_proposal?: {sources?: {review_candidates?: ReviewPin[]}};context_binding?:{sha256?:string;source_count?:number}}}; block_reason?: string };
type Material = { id: Identifier; name: string; body: string };
const runReasons:Record<string,string> = {
    outcome_unknown:"前次工作结果待对账", integrity_mismatch:"校验结果与固定来源不一致",
    job_failed:"工作单元失败，可重试", membership_changed:"启动人的项目权限已变更",
    review_returned:"具名复核已退回", predicate_invalid:"选路判据无效", input_rejected:"模型输入被拒绝",
    invalid_output:"模型结果未通过结构校验", unknown:"调用结果未知", revoked:"授权已失效"
};
const stepState: Record<string, string> = {waiting_review:"等待人工确认", skipped:"未选中，已跳过"};
type Receipt = { retrieval_policy_version?: number; id: string; state: string; selected_count: number; tokenizer_ref: string; budget: { input_tokens: number; window: number; measurement: string } };
type Item = { group_size?: number; rank_reason?: string; ordinal: number; source_ref: { kind: string; id: string; version?: number; sha256?: string }; representation: string; content?: string; omission_reason?: string; hit_reason: string; rank: number; range_start?: number; range_end?: number };

function usePage<T>(path: string | null) {
  const [after, setAfter] = useState("");
  const result = useRead<RowPage<T>>(path && path + "?limit=50" + (after ? "&after=" + encodeURIComponent(after) : ""));
  return { rows: result.data?.items ?? [], error: result.error,
    pager: <Pager after={after} next={result.data?.next_after} onChange={setAfter}/> };
}
function useMutation() {
  const { refresh } = useWorkbench();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function submit(fn: () => Promise<void>) {
    if (busy) return;
    setBusy(true); setError("");
    try { await fn(); refresh(); }
    catch (e) { setError(e instanceof Error ? e.message : "请求失败"); }
    finally { setBusy(false); }
  }
  return { busy, submit, error };
}
function Problem({ text }: { text?: string }) {
  return text ? <p role="alert" className="notice error">{text}</p> : null;
}
function Materials({ values, pick, selected, multiple = false }: {
  values: Material[]; pick: (ids: string[]) => void; selected: string[]; multiple?: boolean;
}) {
  return <label>固定来源材料<select multiple={multiple} value={multiple ? selected : selected[0] ?? ""}
    onChange={e => pick(Array.from(e.currentTarget.selectedOptions, x => x.value).filter(Boolean))}>
    {!multiple && <option value="">选择材料</option>}
    {values.map(m => <option key={String(m.id)} value={String(m.id)}>{m.name}</option>)}
  </select></label>;
}
export function CorePanel({ view }: { view: "workflow" | "context" }) {
  const { project, actor } = useWorkbench();
  const status = useRead<RowPage<{key: string}>>("/feature-status?limit=50");
  if (!project || !status.data?.items.some(f => f.key === (view === "context" ? "context-snapshots" : "document-workflow"))) return null;
  return view === "workflow" ? <Workflow key={project + actor}/> : <Inspector key={project + actor}/>;
}
function GateDecision({step, steps, disabled, decide}: {
  step: Step; steps: Step[]; disabled: boolean; decide: (choice: string, review?: string) => void;
}) {
  const [review, setReview] = useState("");
  const pins = (Array.isArray(step.needs) ? step.needs : []).filter(n => n.port === "evidence_proposal").flatMap(n =>
    steps.find(s => s.step_key === n.step)?.checkpoint?.outputs?.evidence_proposal?.sources?.review_candidates ?? []);
  return <span>
    {pins.length > 0 && <label>附上具名复核<select value={review} onChange={e => setReview(e.target.value)}>
      <option value="">仅记录本次门禁决定</option>
      {pins.map(pin => <option key={pin.review_id} value={pin.review_id}>复核 #{pin.review_id} · Finding #{pin.finding_id} v{pin.finding_revision}</option>)}
    </select></label>}
    <button disabled={disabled} onClick={() => decide("accept",review)}>通过文档门禁</button>
    <button disabled={disabled} onClick={() => decide("return",review)}>退回文档</button>
  </span>;
}

function Workflow() {
  const { api, project, role, actor, params, navigate } = useWorkbench();
  const root = "/projects/" + project;
  const definitions = usePage<Definition>(root + "/workflow-definitions");
  const runs = usePage<Run>(root + "/workflow-runs");
  const materials = usePage<Material>(root + "/materials");
  const [definition, select] = useState("");
  const [version, setVersion] = useState(1);
  const [material, setMaterial] = useState<string[]>([]);
  const [snapshotID, setSnapshotID] = useState("");
  const [legacyContract, setLegacyContract] = useState(1);
  const [slotValues, setSlotValues] = useState<Record<string,string>>({});
  const [launched, setLaunched] = useState<{run: string; snapshot: string}>();
  const [reason, setReason] = useState("");
  const action = useMutation();
  const published = definitions.rows.find(d => String(d.id) === definition);
  const fixed = useRead<FixedDefinition>(published && version > 0 ? root + "/workflow-definitions/" + definition + "/versions/" + version : null);
  const contract = fixed.data?.contract_version ?? legacyContract;
  const contextWorkflow = contract === 3 || contract === 4;
  const slots = fixed.data?.input_slots ?? {};
  const bindings = Object.fromEntries(Object.keys(slots).map(name => {
    const value = (slotValues[name] ?? "").trim();
    return [name, value ? value.split(/\s*[,，]\s*/).map(s => /^[1-9]\d*$/.test(s) ? Number(s) : NaN) : []];
  }));
  const members = Object.values(bindings).flat();
  const bindingsValid = Object.entries(slots).every(([name, slot]) =>
    bindings[name].length >= slot.min && bindings[name].length <= slot.max
  ) && members.every(Number.isSafeInteger) && new Set(members).size === members.length;
  const runID = params.get("run");
  const runPath = runID ? root + "/workflow-runs/" + encodeURIComponent(runID) : null;
  const run = useRead<Run>(runPath);
  const steps = useRead<RowPage<Step>>(runPath && runPath + "/steps?limit=50");
  const invocationLink = useRead<WorkflowInvocation>(runPath && run.data?.contract_version === 3 ? runPath + "/invocation" : null, "private");
  const canEdit = role === "owner" || role === "editor";
  const typedRun = run.data?.contract_version === 4;
  const decision = (step: string, choice: string, review?: string) => action.submit(async () => {
    await api.post(runPath + "/steps/" + encodeURIComponent(step) + "/decisions", {
      decision: choice, ...(review ? {review_id:review} : {}), expected_revision: run.data?.revision, request_key: crypto.randomUUID(), rationale: reason.trim() });
  });
  return <Panel title="已发布工作流">
    <div className="toolbar">
      {role === "owner" && <button disabled={action.busy} onClick={() => action.submit(async () => {
        const item = await api.post<Definition & {version:number}>(root + "/workflow-definitions", { ...documentCheck, request_key: crypto.randomUUID() });
        select(String(item.id)); setVersion(item.version);
      })}>发布文档核对定义</button>}
      <label>已发布定义<select value={definition} onChange={e => {select(e.target.value); setVersion(1); setSlotValues({}); setLegacyContract(1);}}>
        <option value="">选择定义</option>{definitions.rows.map(d => <option key={String(d.id)} value={String(d.id)}>{d.key}</option>)}
      </select></label>
      <label>定义版本<input type="number" min="1" max={published?.latest_version} value={version} onChange={e => setVersion(Number(e.target.value))}/></label>
      {fixed.data && fixed.data.contract_version == null && <label>旧服务启动契约<select value={legacyContract}
        onChange={e => setLegacyContract(Number(e.target.value))}>
        <option value={1}>V1 固定材料</option><option value={3}>V3 固定上下文</option>
      </select></label>}
      {contextWorkflow ? <label>固定上下文快照编号<input inputMode="numeric" value={snapshotID} onChange={e=>setSnapshotID(e.target.value)} aria-describedby="workflow-v3-input-help"/></label> : <Materials values={materials.rows} selected={material} pick={setMaterial}/>}
      {contextWorkflow && <small id="workflow-v3-input-help">使用当前身份创建的固定上下文快照。</small>}
      {contract === 4 && <WorkflowInputs slots={slots} values={slotValues}
        update={(name,value) => setSlotValues(prev => ({...prev, [name]:value}))} />}
      {contract === 4 && <WorkflowSourcePins id={snapshotID} />}
      {canEdit && <button disabled={action.busy || !fixed.data || contract === 2 || (contract === 4 && !bindingsValid) ||
        (contextWorkflow ? !/^[1-9][0-9]*$/.test(snapshotID) : !material[0])} onClick={() => action.submit(async () => {
        const payload = contextWorkflow
          ? {contract_version:contract,definition_id:definition,version,context_snapshot_id:snapshotID,request_key:crypto.randomUUID(),
              ...(contract === 4 ? {input_bindings: bindings} : {})}
          : {contract_version:1,definition_id:definition,version,material_id:material[0],request_key:crypto.randomUUID()};
        const item = await api.post<Run>(root + "/workflow-runs", payload);
        if (contract === 4) setLaunched({run:String(item.id), snapshot:snapshotID});
        navigate("workflows",{project,run:String(item.id)});
      })}>{contract === 4 ? "启动 V4 类型化工作流" : contract === 3 ? "启动 V3 固定上下文工作流" : "启动固定版本"}</button>}
    </div>
    {definitions.pager}{materials.pager}
    {fixed.data != null && <details><summary>固定版本定义</summary><JsonView value={fixed.data}/></details>}
    <label>运行实例<select value={runID ?? ""} onChange={e => navigate("workflows",{project,run:e.target.value})}>
      <option value="">选择运行实例</option>{runs.rows.map(r => <option key={String(r.id)} value={String(r.id)}>#{String(r.id)} · v{r.definition_version} · {r.state}</option>)}
    </select></label>{runs.pager}
    {run.data && <><p>运行 #{runID} · 定义 v{run.data.definition_version} {run.data.contract_version && `· Workflow v${run.data.contract_version}`} · <Badge>{stepState[run.data.state] ?? run.data.state}</Badge> {run.data.block_reason && (runReasons[run.data.block_reason] ?? run.data.block_reason)}</p>
      {typedRun && <section aria-label="已提交的选路">
        {run.data.choice_decisions?.map(choice => <p key={choice.choice}>
          选路 {choice.choice}：{choice.case} · {choice.step}.{choice.port} · 尝试 {choice.attempt}
        </p>)}
      </section>}
      {run.data.contract_version === 3 && <section aria-label="V3 输入来源与门禁" className="notice">
        <p>输入来源快照 #{invocationLink.data ? String(invocationLink.data.context_snapshot_id) : (invocationLink.error ? "未读取" : "读取中")}</p>
        {steps.data?.items.filter(s=>s.kind==="context.bind_snapshot@1").map(s=>{
          const binding=s.checkpoint?.outputs?.context_binding;
          return <p key={s.step_key}>固定输入：{binding ? `${binding.source_count ?? "未知"} 项 · SHA-256 ${binding.sha256 ?? "未记录"}` : "绑定步骤尚无检查点"}</p>;
        })}
        {steps.data?.items.filter(s=>s.kind==="human.confirm_inputs@1").map(s=><p key={s.step_key}>具名输入门禁：{s.step_key} · {s.state}</p>)}
        {invocationLink.data?.invocation && <p>关联 Invocation：<button type="button" onClick={()=>navigate("context",{invocation:String(invocationLink.data!.invocation!.id)})}>#{invocationLink.data.invocation.id} · {invocationLink.data.invocation.state}</button></p>}
        {invocationLink.data && !invocationLink.data.invocation && <p>关联 Invocation：尚未创建</p>}
        {invocationLink.error && <Problem text={invocationLink.error}/>}
      </section>}
      <table><thead><tr><th>步骤</th><th>状态</th><th>尝试</th><th>检查点</th></tr></thead><tbody>
        {steps.data?.items.map(s => <tr key={s.step_key}><td>{s.step_key}<small> {s.kind}</small>
          {typedRun && <details><summary>版本化端口</summary><JsonView value={{inputs:s.needs, outputs:s.output_types}}/></details>}
        </td><td>{stepState[s.state] ?? s.state} {s.block_reason && (runReasons[s.block_reason] ?? s.block_reason)}</td>
          <td>{s.attempt_count}</td><td>{s.checkpoint ? <details><summary>查看检查点</summary><JsonView value={s.checkpoint}/></details> : "—"}{s.decisions?.map(d=><p key={d.id}>{d.actor} · {d.decision} · {d.rationale}{d.review_id && ` · 复核 #${d.review_id}`}</p>)}</td></tr>)}
      </tbody></table>
      {typedRun && canEdit && run.data.actor === actor && steps.data?.items.filter(s => s.kind === "model.analyze@1").map(s =>
        <WorkflowAnalysis key={runID + ":" + s.step_key} url={runPath + "/steps/" + encodeURIComponent(s.step_key) + "/invocation"}
          ready={s.state === "ready" && run.data!.state === "running"}
          attempt={s.attempt} runRevision={run.data!.revision} stepRevision={s.revision}
          knownSnapshot={launched && launched.run === runID ? launched.snapshot : ""}/>)}
      {canEdit && <div className="toolbar"><label>操作或复核理由<input value={reason} onChange={e => setReason(e.target.value)}/></label>
        {steps.data?.items.filter(s => s.state === "waiting_review" && role === "owner").map(s =>
          <GateDecision key={runID + ":" + s.step_key} step={s} steps={steps.data!.items}
            disabled={action.busy || !reason.trim()} decide={(choice,review) => decision(s.step_key,choice,review)}/>)}
        {(["cancel","resume","retry"] as const).filter(a => a === "cancel" ? ["queued","running","blocked","waiting_review"].includes(run.data!.state) : !typedRun && (
          a === "resume" ? run.data!.state==="blocked" && !["outcome_unknown","membership_changed"].includes(run.data!.block_reason ?? "") : run.data!.state==="failed" && ["job_failed","retryable_failure"].includes(run.data!.block_reason ?? ""))).map(a => <button key={a} disabled={action.busy || !reason.trim()}
          onClick={() => action.submit(async () => {await api.post(runPath + "/actions",{action:a, expected_revision:run.data?.revision,
            request_key:crypto.randomUUID(), reason:reason.trim()});})}>{{cancel:"取消运行",resume:"恢复运行",retry:"重试运行"}[a]}</button>)}</div>}
      <button onClick={() => {run.reload(); steps.reload(); invocationLink.reload();}}>刷新步骤状态</button>
    </>}
    <Problem text={action.error || definitions.error || runs.error || materials.error || fixed.error || run.error || steps.error}/>
  </Panel>;
}
async function sha256(body: string) {
  const bytes = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(body));
  return Array.from(new Uint8Array(bytes), b => b.toString(16).padStart(2,"0")).join("");
}
function GroupSources({path}: {path: string}) {
  const page = usePage<{name?:string; source_ref:Item["source_ref"]}>(path);
  return <><ul>{page.rows.map(({name,source_ref:r})=><li key={r.kind+r.id}>{name} · {r.kind} #{r.id} {r.version && "v"+r.version}</li>)}</ul>{page.pager}<Problem text={page.error}/></>;
}
function GroupDetails({size,path}: {size:number;path:string}) {
  const [expanded,setExpanded]=useState(false);
  return <details onToggle={e=>setExpanded(e.currentTarget.open)}>
    <summary>相同正文的 {size} 个材料来源</summary>{expanded && <GroupSources path={path}/>}
  </details>;
}
function Inspector() {
  const { api, project, role, params, navigate } = useWorkbench();
  const root = "/projects/" + project;
  const materials = usePage<Material>(root + "/materials");
  const [selected,setSelected] = useState<string[]>([]);
  const [query,setQuery] = useState("");
  const [lookup,setLookup] = useState("");
  const action = useMutation();
  const id = params.get("snapshot") ?? "";
  const path = id && root + "/context-snapshots/" + encodeURIComponent(id);
  const receipt = useRead<Receipt>(path || null);
  const items = usePage<Item>(path ? path + "/items" : null);
  const open = (snapshot: string) => navigate("context",{project,snapshot});
  return <Panel title="准备上下文快照">
    {(role === "owner" || role === "editor") && <div className="toolbar">
      <label>检索问题<input value={query} onChange={e => setQuery(e.target.value)}/></label>
      <Materials values={materials.rows} pick={setSelected} selected={selected} multiple/>
      <button disabled={action.busy || !query.trim()} onClick={() => action.submit(async () => {
        const refs = await Promise.all(selected.map(async materialID => {
          const m = await api.get<Material>(root + "/materials/" + materialID);
          return {kind:"material",id:materialID,sha256:await sha256(m.body)};
        }));
        const result = await api.post<Receipt>(root + "/context-snapshots",{contract_version:1, request_key:crypto.randomUUID(),
          query:query.trim(), source_refs:refs, purpose:"document_check", retrieval_policy_version:3, model_profile_ref:{key:"mock-doc",version:1}});
        open(String(result.id));
      })}>准备并保存快照</button>
    </div>}{materials.pager}
    <div className="toolbar"><label>历史快照编号<input inputMode="numeric" value={lookup} onChange={e=>setLookup(e.target.value)}/></label>
      <button disabled={!/^[1-9][0-9]*$/.test(lookup)} onClick={()=>open(lookup)}>读取快照</button></div>
    {receipt.data && <><p><Badge>prepared</Badge> · 已准备，尚未发送给模型 · 快照 #{id}</p>
      <p>检索策略 v{receipt.data.retrieval_policy_version ?? 1} · 选入 {receipt.data.selected_count} 项 · 输入 {receipt.data.budget.input_tokens} / 窗口 {receipt.data.budget.window} · {receipt.data.tokenizer_ref}</p>
      <table><thead><tr><th>候选来源与固定版本</th><th>选入或遗漏</th><th>实际内容</th></tr></thead><tbody>
      {items.rows.map(it=><tr key={it.ordinal}><td>{it.source_ref.kind} #{it.source_ref.id} {it.source_ref.version && "v"+it.source_ref.version}
        <small> {it.source_ref.sha256}</small>
        {(it.group_size ?? 0)>1 && <GroupDetails key={path+"/"+it.ordinal} size={it.group_size!} path={path+"/items/"+it.ordinal+"/sources"}/>}</td><td>
        第 {it.rank} 位 · {it.hit_reason} · {it.omission_reason || "已选入"}<br/>{it.representation}{it.rank_reason && <details><summary>排序依据</summary>{it.rank_reason}</details>}</td>
        <td>{it.content != null ? <details><summary>查看来源摘录</summary><pre>{it.content}</pre>{it.range_start != null && it.range_end != null && <small>原始 UTF-8 字节区间 [{it.range_start}, {it.range_end})</small>}</details> : "—"}</td></tr>)}
      </tbody></table>{items.pager}</>}
    <Problem text={action.error || materials.error || receipt.error || items.error}/>
  </Panel>;
}
