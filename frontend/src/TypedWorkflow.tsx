import { useState } from "react";
import { Badge, JsonView, useRead, useWorkbench } from "./shared";

type Identifier = number | string | bigint;

export type InputSlots = Record<string, { type_ref: string; role: string; min: number; max: number }>;

type SourceSnapshot = {
  digest: string;
  fixed_sources?: {
    name: string; kind: string; id: Identifier; version: number; role: string;
    original_sha256: string; range?: { start: number; end: number };
  }[];
};

export function WorkflowSourcePins({ id, digest }: { id: string; digest?: string }) {
  const { project } = useWorkbench();
  const read = useRead<SourceSnapshot>(/^[1-9]\d*$/.test(id) ? `/projects/${project}/fixed-context-snapshots/${id}` : null, "private");
  const snapshot = read.data;
  if (read.error) return <p role="alert" className="notice error">{read.error}</p>;
  if (!snapshot?.fixed_sources?.length) return null;
  if (digest && snapshot.digest !== digest) return <p role="alert" className="notice error">原快照摘要不匹配。</p>;
  return <details>
    <summary>{digest ? "本次分析的固定来源" : "查看所选快照来源"}</summary>
    <p>快照 #{id} · {snapshot.fixed_sources.length} 项</p>
    <ol>{snapshot.fixed_sources.map(source => <li key={JSON.stringify([source.kind, String(source.id), source.role, source.range])}>
      {source.name} · {source.role} · {source.kind} #{String(source.id)} v{source.version}
      {source.range && ` · 字节 [${source.range.start}, ${source.range.end})`}
      <div><code>{source.original_sha256}</code></div>
    </li>)}</ol>
  </details>;
}

export function WorkflowInputs({ slots, values, update }: {
  slots: InputSlots;
  values: Record<string, string>;
  update: (name: string, value: string) => void;
}) {
  return <fieldset>
    <legend>固定输入槽</legend>
    <p>输入快照中的来源序号，从 1 开始。使用逗号分隔同一槽的多个来源。</p>
    {Object.entries(slots).map(([name, slot]) => <label key={name}>
      {name} · {slot.role} · {slot.type_ref} · {slot.min}–{slot.max} 项
      <input value={values[name] ?? ""} onChange={e => update(name, e.target.value)} />
    </label>)}
  </fieldset>;
}

type PrivateStep = {
  invocation_id: Identifier;
  attempt: number;
  state: string;
  assistant_message_seq?: Identifier;
  archive_checkpoint_outputs?: {archive?: {result_ref?: { snapshot_id: Identifier; context_sha256: string }}};
};

type FixedInputMember = {
  ordinal: number;
  kind: string;
  id: Identifier;
  version: number;
  representation: string;
  original_sha256: string;
  range?: { start: number; end: number };
  excerpt_sha256?: string;
};

type FixedInputs = {
  contract_version: 4;
  run_id: Identifier;
  context_snapshot_id: Identifier;
  snapshot_digest: string;
  run_revision: Identifier;
  original_integrity: string;
  input_slots: Record<string, {type_ref: string; role: string; members: FixedInputMember[]}>;
  analysis: {
    step_key?: string;
    step_revision?: Identifier;
    step_state?: string;
    stage: string;
    invocation_state?: string;
    result_committed: boolean;
    reason?: string;
  };
};

const analysisStage: Record<string, string> = {
  awaiting_confirmation: "等待具名确认",
  awaiting_activation: "等待发起者显式激活",
  invocation_pending: "调用已接纳，等待结果",
  invocation_unknown: "调用结果未知，等待对账",
  result_committed: "结果已提交",
  unavailable: "当前无法继续分析",
};

const analysisReason: Record<string, string> = {
  invocation_terminal: "关联调用已结束，未提交可用结果",
  invocation_access_revoked: "当前授权无法读取原调用",
  attempt_invalidated: "原分析尝试已失效",
  run_not_active: "运行已停止或不可激活",
  no_analysis_step: "当前定义没有模型分析步骤",
};

function BoundInputs({ fixed }: {fixed: FixedInputs}) {
  return <details>
    <summary>运行固定输入</summary>
    <p>快照 #{String(fixed.context_snapshot_id)} · 摘要 <code>{fixed.snapshot_digest}</code></p>
    <p>固定来源元数据已读取。{fixed.original_integrity === "not_rechecked"
      ? "本次读取未重新校验原件。"
      : "本次读取的原件完整性状态未得到确认。"}</p>
    {Object.entries(fixed.input_slots).map(([name, slot]) => <section key={name} aria-label={`固定输入槽 ${name}`}>
      <h4>{name} · {slot.role} · {slot.type_ref}</h4>
      <ol>{slot.members.map(member => <li key={member.ordinal}>
        来源 {member.ordinal} · {member.kind} #{String(member.id)} v{member.version} · {member.representation}
        {member.range && ` · 字节 [${member.range.start}, ${member.range.end})`}
        <div>原件 SHA-256 <code>{member.original_sha256}</code></div>
        {member.excerpt_sha256 && <div>摘录 SHA-256 <code>{member.excerpt_sha256}</code></div>}
      </li>)}</ol>
    </section>)}
  </details>;
}

export function WorkflowAnalysis({ runPath, canEdit }: { runPath: string; canEdit: boolean }) {
  const fixed = useRead<FixedInputs>(runPath + "/fixed-inputs", "private");
  return <section className="notice" aria-label="流程内模型分析">
    {fixed.loading && <p role="status">正在核验运行固定输入的读取权限。</p>}
    {!fixed.loading && fixed.error && <p role="alert">运行固定输入读取失败 · {fixed.error}</p>}
    {fixed.data && <AuthorizedAnalysis runPath={runPath} fixed={fixed.data} canEdit={canEdit && !fixed.loading} />}
  </section>;
}

function AuthorizedAnalysis({ runPath, fixed, canEdit }: {runPath: string; fixed: FixedInputs; canEdit: boolean}) {
  const { api, refresh, navigate } = useWorkbench();
  const { analysis } = fixed;
  const url = analysis.step_key ? runPath + "/steps/" + encodeURIComponent(analysis.step_key) + "/invocation" : null;
  const ready = canEdit && analysis.stage === "awaiting_activation" && analysis.step_state === "ready";
  const recorded = useRead<PrivateStep>(
    analysis.invocation_state || analysis.result_committed ? url : null, "private");
  const [manifest, setManifest] = useState("");
  const [manifestVersion, setManifestVersion] = useState(1);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function activate() {
    if (!ready || !url || analysis.step_revision == null || busy) return;
    setError("");
    setBusy(true);
    try {
      await api.post(url, {
        request_key: crypto.randomUUID(), expected_run_revision: fixed.run_revision,
        expected_step_revision: analysis.step_revision, manifest: { id: BigInt(manifest), version: manifestVersion },
        message: message.trim(),
      });
      refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "提交分析失败");
    } finally {
      setBusy(false);
    }
  }
  const receipt = recorded.data;
  const origin = receipt?.archive_checkpoint_outputs?.archive?.result_ref;
  return <>
    <p role="status" data-analysis-stage={analysis.stage}>
      {analysisStage[analysis.stage] ?? "分析状态暂不可解释"}
      {analysis.invocation_state && ` · ${analysis.invocation_state}`}
      {analysis.reason && ` · ${analysisReason[analysis.reason] ?? analysis.reason}`}
    </p>
    <BoundInputs fixed={fixed} />
    {ready && <form onSubmit={e => { e.preventDefault(); void activate(); }}>
      <p>激活时，服务端会再次核验调用授权、固定来源和容量。</p>
      <div className="toolbar">
        <label>Manifest 编号<input inputMode="numeric" value={manifest} onChange={e => setManifest(e.target.value)} /></label>
        <label>Manifest 版本<input type="number" min="1" value={manifestVersion} onChange={e => setManifestVersion(Number(e.target.value))} /></label>
      </div>
      <label>分析问题<textarea required value={message} onChange={e => setMessage(e.target.value)} /></label>
      <button disabled={busy || !/^[1-9]\d*$/.test(manifest)
        || !Number.isSafeInteger(manifestVersion) || manifestVersion < 1 || !message.trim()}>
        {busy ? "正在提交分析" : "激活模型分析"}
      </button>
      {error && <p role="alert" className="notice error">{error}</p>}
    </form>}
    {receipt && <>
      <p>关联 Invocation · 尝试 {receipt.attempt} · <Badge>{receipt.state}</Badge>{" "}
        <button onClick={() => navigate("context", { invocation: String(receipt.invocation_id) })}>
          查看 Invocation #{String(receipt.invocation_id)}
        </button>
      </p>
      {receipt.assistant_message_seq != null && <p>已提交结果 · 消息 #{String(receipt.assistant_message_seq)}</p>}
      {origin && <WorkflowSourcePins id={String(origin.snapshot_id)} digest={origin.context_sha256} />}
      {receipt.archive_checkpoint_outputs != null && <details>
        <summary>后继步骤消费及结果出处</summary>
        <JsonView value={receipt.archive_checkpoint_outputs} />
      </details>}
    </>}
    {recorded.error && <p role="alert">{recorded.error}</p>}
  </>;
}
