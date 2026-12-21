import { useState } from "react";
import { Badge, PageHeader, Panel, useRead, useWorkbench } from "./shared";
import { ResearchReceiptDetails, RunDiagnosticPanel } from "./ResearchRunDiagnostics";
import { useResearchRecord } from "./useResearchRecord";
import { ResearchReviewBrief, ResearchRunDiscovery } from "./ResearchReviewReads";
import { ResearchBlackboardPanel } from "./ResearchBlackboard";
import {
  artifactRangePath, fixedArtifactPreviewMax, FixedArtifactRangeResult, useFixedArtifactRange,
  validArtifactPreviewLimit,
} from "./FixedArtifactPreview";

export { artifactRangePath } from "./FixedArtifactPreview";

type ID = string | number;
type Finding = { id: ID; status: string; goal_id: ID; goal_version: ID; conclusion_id: ID; conclusion_version: ID; archived: boolean };

const decimal = /^[1-9]\d*$/;
const rangeOptions = ["1024", "4096", String(fixedArtifactPreviewMax)];

function ArtifactPreview() {
  const { project, params, navigate } = useWorkbench();
  const [artifact, setArtifact] = useState(params.get("artifact") ?? "");
  const [version, setVersion] = useState(params.get("version") ?? "1");
  const [offset, setOffset] = useState(params.get("offset") ?? "0");
  const [limit, setLimit] = useState(params.get("limit") ?? "4096");
  const range = useFixedArtifactRange(params);

  return <Panel title="固定版本制品">
    <form className="research-workbench-fields" onSubmit={e => {
      e.preventDefault();
      const next = new URLSearchParams(params);
      for (const [key, value] of Object.entries({ artifact, version, offset, limit }))
        next.set(key, value);
      const nextPath = artifactRangePath(project, next);
      if (nextPath && nextPath === range.path) range.reload();
      else if (nextPath) navigate("research-workbench", Object.fromEntries(next));
    }}>
      <label>制品编号<input required inputMode="numeric" pattern="[1-9][0-9]*" value={artifact} onChange={e => setArtifact(e.target.value)} /></label>
      <label>固定版本<input required inputMode="numeric" pattern="[1-9][0-9]*" value={version} onChange={e => setVersion(e.target.value)} /></label>
      <label>起始字节<input required inputMode="numeric" pattern="0|[1-9][0-9]*" value={offset} onChange={e => setOffset(e.target.value)} /></label>
      <label>读取上限<select value={limit} onChange={e => setLimit(e.target.value)}>
        <option value="1024">1 KiB</option><option value="4096">4 KiB</option><option value={fixedArtifactPreviewMax}>16 KiB</option>
        {validArtifactPreviewLimit(limit) && !rangeOptions.includes(limit) && <option value={limit}>{limit} 字节</option>}
      </select></label>
      <button>读取固定字节</button>
    </form>
    <FixedArtifactRangeResult range={range} allowLocalVerification />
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
  const record = useResearchRecord(run);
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
        {record.allowed && decimal.test(run) && <ResearchBlackboardPanel key={project + "/" + run} runID={run} />}
        {record.allowed && <RunDiagnosticPanel key={project + "/" + run} surface="research-workbench" record={record} />}
        <ResearchReviewBrief key={actor + "/" + project + "/" + run} record={record} />
        {decimal.test(execution) && <ResearchReceiptDetails key={project + "/" + execution} id={execution} />}
      </div>
      <div className="stack">
        <ArtifactPreview key={project + "/" + ["artifact", "version", "offset", "limit"].map(x => params.get(x)).join("/")} />
        <FindingReview key={project + "/" + params.get("finding")} />
      </div>
    </div>
  </main>;
}
