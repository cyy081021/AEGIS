import { useState } from "react";
import { Badge, PageHeader, Panel, useRead, useWorkbench } from "./shared";
import { ResearchReceiptDetails, ResearchRunDiagnostics } from "./ResearchRunDiagnostics";
import { ResearchReviewBrief, ResearchRunDiscovery, workbenchPreviewMax } from "./ResearchReviewReads";

type ID = string | number;
type Range = {
  artifact_id: ID;
  version: ID;
  offset: ID;
  end: ID;
  byte_length: ID;
  representation: string;
  source_representation: string;
  sha256: string;
  excerpt_sha256: string;
  content_base64: string;
};
type Finding = { id: ID; status: string; goal_id: ID; goal_version: ID; conclusion_id: ID; conclusion_version: ID; archived: boolean };

const decimal = /^[1-9]\d*$/;
const offsetPattern = /^(0|[1-9]\d*)$/;
const rangeOptions = ["1024", "4096", String(workbenchPreviewMax)];
const validLimit = (value: string) => decimal.test(value) && Number(value) <= workbenchPreviewMax;

export function artifactRangePath(project: string, state: URLSearchParams) {
  const id = state.get("artifact") ?? "";
  const version = state.get("version") ?? "";
  const offset = state.get("offset") ?? "0";
  const limit = state.get("limit") ?? "4096";
  if (!decimal.test(project) || !decimal.test(id) || !decimal.test(version) ||
      !offsetPattern.test(offset) || !validLimit(limit)) return null;
  return "/projects/" + project + "/artifacts/" + id + "/versions/" + version +
    "/range?" + new URLSearchParams({ offset, limit }).toString();
}

function preview(base64: string) {
  try {
    const bytes = Uint8Array.from(atob(base64), c => c.charCodeAt(0));
    const text = new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    return text.includes("\0") ? null : text;
  } catch {
    return null;
  }
}

function ArtifactPreview() {
  const { project, params, navigate, role } = useWorkbench();
  const [artifact, setArtifact] = useState(params.get("artifact") ?? "");
  const [version, setVersion] = useState(params.get("version") ?? "1");
  const [offset, setOffset] = useState(params.get("offset") ?? "0");
  const [limit, setLimit] = useState(params.get("limit") ?? "4096");
  const path = artifactRangePath(project, params);
  const range = useRead<Range>(path, "private");
  const data = range.data;
  const text = data ? preview(data.content_base64) : null;

  return <Panel title="固定版本制品">
    <form className="research-workbench-fields" onSubmit={e => {
      e.preventDefault();
      const next = new URLSearchParams(params);
      for (const [key, value] of Object.entries({ artifact, version, offset, limit }))
        next.set(key, value);
      if (artifactRangePath(project, next) === path && path) range.reload();
      else if (artifactRangePath(project, next)) navigate("research-workbench", Object.fromEntries(next));
    }}>
      <label>制品编号<input required inputMode="numeric" pattern="[1-9][0-9]*" value={artifact} onChange={e => setArtifact(e.target.value)} /></label>
      <label>固定版本<input required inputMode="numeric" pattern="[1-9][0-9]*" value={version} onChange={e => setVersion(e.target.value)} /></label>
      <label>起始字节<input required inputMode="numeric" pattern="0|[1-9][0-9]*" value={offset} onChange={e => setOffset(e.target.value)} /></label>
      <label>读取上限<select value={limit} onChange={e => setLimit(e.target.value)}>
        <option value="1024">1 KiB</option><option value="4096">4 KiB</option><option value="16384">16 KiB</option>
        {validLimit(limit) && !rangeOptions.includes(limit) && <option value={limit}>{limit} 字节</option>}
      </select></label>
      <button>读取固定字节</button>
    </form>
    {range.loading && <p role="status">正在核验并读取固定版本…</p>}
    {range.error && <p role="alert">{range.error}</p>}
    {!path && params.has("artifact") && <p role="alert">制品、版本或字节范围无效。</p>}
    {data && <section className="stack" aria-label="核验后的制品字节">
      <p><Badge>{data.representation === "original" ? "完整内容" : "有界片段"}</Badge>{" "}
        制品 #{data.artifact_id} v{data.version} · 字节 [{data.offset}, {data.end}) / {data.byte_length} · {data.source_representation}</p>
      <dl className="research-workbench-digests">
        <dt>原件 SHA-256</dt><dd><code>{data.sha256}</code></dd>
        <dt>本次字节 SHA-256</dt><dd><code>{data.excerpt_sha256}</code></dd>
      </dl>
      {text === null ? <p>当前字节范围不能完整解码为 UTF-8，可下载原件。</p> :
        text.length ? <pre className="research-body" tabIndex={0}>{text}</pre> : <p>当前字节范围为空。</p>}
      <a href={"/v1/projects/" + project + "/artifacts/" + data.artifact_id + "/versions/" + data.version + "/content"} download>
        下载固定原件
      </a>
      {(role === "owner" || role === "editor") && <button type="button" onClick={() => navigate("executions", {
        artifact: String(data.artifact_id), version: String(data.version), expected: data.sha256,
      })}>打开本机摘要校验</button>}
    </section>}
  </Panel>;
}

function FindingReview() {
  const { project, params, navigate } = useWorkbench();
  const id = params.get("finding") ?? "";
  const [input, setInput] = useState(id);
  const finding = useRead<Finding>(decimal.test(id) ? "/projects/" + project + "/findings/" + id : null, "private");
  return <Panel title="发现与独立复核">
    <form className="toolbar" onSubmit={e => {
      e.preventDefault();
      if (!decimal.test(input)) return;
      if (input === id) finding.reload();
      else {
        const next = new URLSearchParams(params);
        next.set("finding", input);
        navigate("research-workbench", Object.fromEntries(next));
      }
    }}>
      <label>发现编号<input required inputMode="numeric" pattern="[1-9][0-9]*" value={input} onChange={e => setInput(e.target.value)} /></label>
      <button>读取发现</button>
    </form>
    {finding.loading && <p role="status">正在读取发现…</p>}
    {finding.error && <p role="alert">{finding.error}</p>}
    {finding.data && <div className="stack">
      <p>发现 #{finding.data.id} · <Badge>{finding.data.archived ? "已归档" : finding.data.status}</Badge></p>
      <p>目标 #{finding.data.goal_id} v{finding.data.goal_version} · 结论 #{finding.data.conclusion_id} v{finding.data.conclusion_version}</p>
      <div className="toolbar">
        <button type="button" onClick={() => navigate("findings", { id })}>查看发现及证据</button>
        <button type="button" onClick={() => navigate("reviews", { id })}>打开独立复核</button>
      </div>
    </div>}
    {!id && <button type="button" onClick={() => navigate("findings")}>浏览项目发现</button>}
  </Panel>;
}

export default function ResearchWorkbench() {
  const { actor, project, params, navigate, role } = useWorkbench();
  const run = params.get("researchRun") ?? "";
  const execution = params.get("id") ?? "";
  return <main className="research-page research-workbench">
    <PageHeader title="研究运行工作台"
      subtitle="查看研究决策、固定证据和已有复核。"
      action={<div className="toolbar">
        <button type="button" onClick={() => navigate("materials")}>选择项目材料</button>
        <button type="button" onClick={() => navigate("tasks")}>项目任务</button>
      </div>} />
    <div className="research-workbench-columns">
      <div className="stack">
        <ResearchRunDiscovery key={actor + "/" + project + "/" + role} />
        {(role === "editor" || role === "owner") &&
          <ResearchRunDiagnostics key={project + "/" + run} surface="research-workbench" />}
        <ResearchReviewBrief key={actor + "/" + project + "/" + run} run={run} />
        {decimal.test(execution) && <ResearchReceiptDetails key={project + "/" + execution} id={execution} />}
      </div>
      <div className="stack">
        <ArtifactPreview key={project + "/" + ["artifact", "version", "offset", "limit"].map(x => params.get(x)).join("/")} />
        <FindingReview key={project + "/" + params.get("finding")} />
      </div>
    </div>
  </main>;
}
