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

export function WorkflowAnalysis({ url, ready, attempt, runRevision, stepRevision, knownSnapshot }: {
  url: string;
  ready: boolean;
  attempt: number;
  runRevision: number;
  stepRevision: number;
  knownSnapshot: string;
}) {
  const { api, refresh, navigate } = useWorkbench();
  const recorded = useRead<PrivateStep>(attempt > 0 ? url : null, "private");
  const [snapshot, setSnapshot] = useState(knownSnapshot);
  const [manifest, setManifest] = useState("");
  const [manifestVersion, setManifestVersion] = useState(1);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function activate() {
    setError("");
    setBusy(true);
    try {
      await api.post(url, {
        request_key: crypto.randomUUID(), expected_run_revision: runRevision, expected_step_revision: stepRevision,
        context_snapshot_id: BigInt(snapshot), manifest: { id: BigInt(manifest), version: manifestVersion },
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
  return <section className="notice" aria-label="流程内模型分析">
    {ready && <form onSubmit={e => { e.preventDefault(); void activate(); }}>
      <div className="toolbar">
        <label>运行绑定的快照编号<input inputMode="numeric" value={snapshot} onChange={e => setSnapshot(e.target.value)} /></label>
        <label>Manifest 编号<input inputMode="numeric" value={manifest} onChange={e => setManifest(e.target.value)} /></label>
        <label>Manifest 版本<input type="number" min="1" value={manifestVersion} onChange={e => setManifestVersion(Number(e.target.value))} /></label>
      </div>
      <label>分析问题<textarea required value={message} onChange={e => setMessage(e.target.value)} /></label>
      <button disabled={busy || !/^[1-9]\d*$/.test(snapshot) || !/^[1-9]\d*$/.test(manifest)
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
  </section>;
}
