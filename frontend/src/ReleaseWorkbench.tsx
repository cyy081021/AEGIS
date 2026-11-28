import { useState } from "react";
import { Badge, Empty, Panel, useRead, useWorkbench } from "./shared";

type ID = string | number;
type CapabilityRelease = {
  id: ID; key: string; version: number; description: string;
  requires?: { kind: string; key: string; version: number }[];
  conflicts?: { kind: string; key: string; version: number }[];
  sha256: string; source: string; state: string; revision: number; reason?: string;
  published_by?: string; published_at?: string; verification?: string;
  execution_binding?: string; resolved?: { kind: string; key: string; version: number; sha256?: string; source?: string }[];
};
type SkillRelease = {
  id: ID; logical_id: string; version: string; media_type: string;
  artifact_id: ID; artifact_version: number; sha256: string; byte_length: number;
  key_id: string; state: string; imported_by: string; imported_at: string; revision: number;
};
type SkillReleaseDetail = {
  release: SkillRelease;
  content_base64: string;
  key_state: string;
  available_for_use: boolean;
  historical: boolean;
  verification: string;
};
type SkillKey = { key_id: string; state: string; expires_at?: string; created_by: string; created_at: string; revision: number };
type SkillEvent = { id: ID; release_id?: ID; key_id?: string; actor: string; action: string; reason: string; recorded_at: string };

const root = (project: string) => `/projects/${encodeURIComponent(project)}`;
const fmt = (value?: string | null) => value ? new Date(value).toLocaleString() : "—";
const decodeBase64Text = (value: string) => new TextDecoder().decode(Uint8Array.from(atob(value), c => c.charCodeAt(0)));

export function CapabilityReleaseWorkbench() {
  const { project, api, role, refresh } = useWorkbench();
  const [selected, setSelected] = useState("");
  const [reason, setReason] = useState("");
  const [after, setAfter] = useState("");
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const releases = useRead<{ items: CapabilityRelease[]; next_after?: ID | null }>(project ? `${root(project)}/capability-releases?${after ? `after=${encodeURIComponent(after)}&` : ""}limit=100` : null);
  const detail = useRead<{ release: CapabilityRelease; authorization: string; events: { revision: number; state: string; reason: string; actor: string; recorded_at: string }[] }>(
    project && selected ? `${root(project)}/capability-releases/${encodeURIComponent(selected.split("@")[0])}/versions/${encodeURIComponent(selected.split("@")[1] ?? "")}` : null,
  );
  async function change(state: "enabled" | "disabled" | "withdrawn") {
    const release = detail.data?.release;
    if (!project || !release || !reason.trim() || busy) return;
    setBusy(true); setError(""); setMessage("");
    try {
      await api.put(`${root(project)}/capability-releases/${encodeURIComponent(release.key)}/versions/${release.version}/state`, { revision: release.revision, state, reason: reason.trim() });
      setMessage(`版本已更新为 ${state}。`); setReason(""); refresh();
    } catch (e) { setError(e instanceof Error ? e.message : "更新失败。"); }
    finally { setBusy(false); }
  }
  return <Panel title="能力版本发布与历史">
    <p className="muted">版本状态、元数据完整性和运行授权分别显示。启用能力版本不会创建成员的执行授权；授权仍在上方既有授权区域独立管理。</p>
    {releases.error && <p role="alert" aria-live="polite">{releases.error}</p>}
    {releases.loading && !releases.data && <p role="status">正在读取能力版本…</p>}
    {!releases.loading && !releases.data?.items.length && <Empty>当前项目没有能力发布版本。</Empty>}
    {!!releases.data?.items.length && <div className="table-wrap"><table><thead><tr>{["版本", "状态", "来源", "校验", "执行绑定", "摘要"].map(x=><th key={x}>{x}</th>)}</tr></thead><tbody>
      {releases.data.items.map(r=><tr key={String(r.id)}><th scope="row"><button type="button" className="link-button" onClick={()=>setSelected(`${r.key}@${r.version}`)}>{r.key} v{r.version}</button></th><td><Badge>{r.state}</Badge></td><td>{r.source}</td><td>{r.verification}</td><td>{r.execution_binding || "无"}</td><td><code>{r.sha256}</code></td></tr>)}
    </tbody></table></div>}
    {releases.data?.next_after != null && <button type="button" onClick={()=>setAfter(String(releases.data?.next_after))}>读取后续版本</button>}
    {detail.error && <p role="alert" aria-live="polite">{detail.error}</p>}
    {detail.data && <section className="stack" aria-label="能力版本详情">
      <h3>{detail.data.release.key} v{detail.data.release.version}</h3>
      <p>{detail.data.release.description}</p>
      <dl className="record-list"><dt>版本状态</dt><dd>{detail.data.release.state} · 修订 {detail.data.release.revision}</dd><dt>独立执行授权</dt><dd>{detail.data.authorization === "granted" ? "已有授权（独立记录）" : detail.data.authorization === "not_granted" ? "尚未授权" : "此版本无执行绑定"}</dd><dt>发布者 / 时间</dt><dd>{detail.data.release.published_by} · {fmt(detail.data.release.published_at)}</dd><dt>原因</dt><dd>{detail.data.release.reason || "—"}</dd><dt>依赖</dt><dd>{detail.data.release.requires?.map(x=>`${x.kind}:${x.key}@${x.version}`).join("、") || "无"}</dd><dt>冲突</dt><dd>{detail.data.release.conflicts?.map(x=>`${x.kind}:${x.key}@${x.version}`).join("、") || "无"}</dd></dl>
      <details><summary>版本历史（{detail.data.events?.length ?? 0} 条）</summary>{detail.data.events?.length ? detail.data.events.map((e,i)=><p key={`${e.revision}-${i}`}>修订 {e.revision} · {e.state} · {e.actor} · {fmt(e.recorded_at)} · {e.reason}</p>) : <p>没有历史事件。</p>}</details>
      {role === "owner" && detail.data.release.state !== "withdrawn" && <form className="stack" onSubmit={e=>e.preventDefault()}><label>变更原因<textarea maxLength={240} required value={reason} onChange={e=>setReason(e.target.value)} /></label><div className="toolbar"><button type="button" disabled={busy || !reason.trim() || detail.data.release.state === "enabled"} onClick={()=>void change("enabled")}>启用版本</button><button type="button" disabled={busy || !reason.trim() || detail.data.release.state !== "enabled"} onClick={()=>void change("disabled")}>停用版本</button><button type="button" disabled={busy || !reason.trim()} onClick={()=>void change("withdrawn")}>撤回版本</button></div></form>}
    </section>}
    {message && <p role="status" aria-live="polite">{message}</p>}{error && <p role="alert" aria-live="polite">{error}</p>}
  </Panel>;
}

export function SkillReleaseWorkbench() {
  const { project } = useWorkbench();
  const [selected, setSelected] = useState("");
  const [after, setAfter] = useState("");
  const releases = useRead<SkillRelease[]>(project ? `${root(project)}/skill-releases?${after ? `after=${encodeURIComponent(after)}&` : ""}limit=100` : null);
  const keys = useRead<SkillKey[]>(project ? `${root(project)}/skill-trust-keys` : null);
  const events = useRead<SkillEvent[]>(project ? `${root(project)}/skill-releases/events?${after ? `after=${encodeURIComponent(after)}&` : ""}limit=100` : null);
  const detail = useRead<SkillReleaseDetail>(project && selected ? `${root(project)}/skill-releases/${selected}?history=1` : null);
  return <Panel title="签名技能发布与信任记录">
    <p className="muted">技能发布的签名、固定制品摘要和信任钥匙是供应链验证信息，不代表执行授权。撤回的历史版本仍显示在目录和事件记录中；详情读取遵循服务端可用性规则。</p>
    {releases.error && <p role="alert" aria-live="polite">{releases.error}</p>}{keys.error && <p role="alert" aria-live="polite">{keys.error}</p>}{events.error && <p role="alert" aria-live="polite">{events.error}</p>}
    {releases.loading && !releases.data && <p role="status">正在读取技能版本…</p>}
    {!releases.loading && !releases.data?.length && <Empty>当前项目没有技能发布版本。</Empty>}
    {!!releases.data?.length && <div className="table-wrap"><table><thead><tr>{["技能", "状态", "信任钥匙", "制品版本", "摘要", "导入者 / 时间"].map(x=><th key={x}>{x}</th>)}</tr></thead><tbody>{releases.data.map(r=><tr key={String(r.id)}><th scope="row"><button type="button" className="link-button" onClick={()=>setSelected(String(r.id))}>{r.logical_id} v{r.version}</button></th><td><Badge>{r.state}</Badge></td><td>{r.key_id}</td><td>#{r.artifact_id} v{r.artifact_version}</td><td><code>{r.sha256}</code></td><td>{r.imported_by} · {fmt(r.imported_at)}</td></tr>)}</tbody></table></div>}
    {releases.data?.length && <div className="toolbar"><label>继续读取历史（after ID） <input inputMode="numeric" value={after} onChange={e=>setAfter(e.target.value)} placeholder="0" /></label></div>}
    {detail.error && <p role="alert" aria-live="polite">{detail.error}</p>}
    {detail.data && <details open>
      <summary>技能版本详情 #{detail.data.release.id}</summary>
      <p role="status"><strong>当前可用状态：</strong>{detail.data.available_for_use ? "可用" : "不可用"} · 信任钥匙状态：{detail.data.key_state} · 历史读取：{detail.data.historical ? "是" : "否"}</p>
      <p className="muted">签名及固定制品验证：{detail.data.verification}。可用状态仅反映发布和信任钥匙状态，不表示成员已获执行授权或本版本适用于任何用途。</p>
      <dl className="record-list">
        <dt>媒体类型</dt><dd>{detail.data.release.media_type}</dd>
        <dt>字节数</dt><dd>{detail.data.release.byte_length}</dd>
        <dt>制品摘要</dt><dd><code>{detail.data.release.sha256}</code></dd>
        <dt>内容</dt><dd><pre className="json">{decodeBase64Text(detail.data.content_base64)}</pre></dd>
      </dl>
    </details>}
    <details><summary>信任钥匙（{keys.data?.length ?? 0}）</summary>{keys.data?.length ? <div className="table-wrap"><table><thead><tr>{["Key ID", "状态", "有效期", "创建者"].map(x=><th key={x}>{x}</th>)}</tr></thead><tbody>{keys.data.map(k=><tr key={k.key_id}><th scope="row">{k.key_id}</th><td><Badge>{k.state}</Badge></td><td>{fmt(k.expires_at)}</td><td>{k.created_by} · {fmt(k.created_at)}</td></tr>)}</tbody></table></div> : <p>没有可见的信任钥匙。</p>}</details>
    <details><summary>技能信任与发布事件（{events.data?.length ?? 0}）</summary>{events.data?.length ? events.data.map(e=><p key={String(e.id)}>#{e.id} · {e.action} · {e.release_id ? `技能 #${e.release_id}` : `钥匙 ${e.key_id ?? ""}`} · {e.actor} · {fmt(e.recorded_at)} · {e.reason}</p>) : <p>没有可见的事件记录。</p>}</details>
  </Panel>;
}
