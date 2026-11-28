type EffectiveMessage = {role: string; content: string};
type RecordRef = {kind: string; id: string; revision: number};
type Source = {id: string; version: number; original_sha256: string};
type Member = {
  direction: "input" | "output"; role: string; ordinal: number;
  coverage: string; gap?: string; current_citation?: number; locator?: Source;
  byte_length?: number; artifact_range?: {start: number; end: number};
};
type Run = {
  action: RecordRef; purpose: string; state: string; execution_id?: string;
  environment?: {id: string; tool_version: string}; exit_code?: number | null;
  members: Member[]; observation_citation?: number; observation_gap?: string;
};
type Evidence = {contract: "experiment-evidence@1"; runs: Run[]};

const coverageLabels: Record<string, string> = {
  full_text: "已送达完整文本", exact_range: "已送达固定范围", preview: "仅送达预览",
  reference_only: "仅提供原件定位", empty_verified: "已核实为空", unavailable: "资料尚不可用",
};
const gapLabels: Record<string, string> = {
  required_content_missing: "必要正文未送达", required_range_missing: "必要范围未送达",
  not_recorded: "没有采集记录", not_run: "实验尚未执行", outcome_unknown: "执行结果未知",
  capture_truncated: "工具采集已截断",
};

// The application reserves this position for the committed research-state view.
export function readExperimentEvidence(messages?: EffectiveMessage[] | null, sourceCount?: number): Evidence | null {
  if (!messages || sourceCount == null || sourceCount < 0) return null;
  const message = messages.at(-sourceCount - 2);
  if (message?.role !== "user" || !message.content.startsWith('{"contract":"research-working-state@1"')) return null;
  try {
    const evidence = JSON.parse(message.content).experiment_evidence;
    if (evidence?.contract === "experiment-evidence@1" && Array.isArray(evidence.runs)) return evidence;
  } catch {
    return null;
  }
  return null;
}

function originalArtifactURL(project: string | undefined, source: Source) {
  if (!project || !/^[1-9]\d*$/.test(project) || !/^[1-9]\d*$/.test(source.id) ||
      !Number.isSafeInteger(source.version) || source.version < 1) return null;
  return `/v1/projects/${project}/artifacts/${source.id}/versions/${source.version}/content`;
}

export function ExperimentEvidenceView({messages, sourceCount, project}: {messages?: EffectiveMessage[] | null; sourceCount?: number; project?: string}) {
  const evidence = readExperimentEvidence(messages, sourceCount);
  if (!evidence) return null;
  return <details>
    <summary>实验上下文与证据交付</summary>
    {!evidence.runs.length && <p>本轮没有已登记的实验交付。</p>}
    {evidence.runs.map(run => <section key={run.action.id + "/" + run.action.revision}>
      <h4>{run.purpose}</h4>
      <p>{run.state}{run.execution_id && <> · 执行 #{run.execution_id}</>}
        {run.environment && <> · 环境 #{run.environment.id} / {run.environment.tool_version}</>}
        {" · "}{run.exit_code == null ? "退出码未知" : `退出码 ${run.exit_code}`}</p>
      {run.observation_citation != null && <p>Observation · 当前引用 #{run.observation_citation}</p>}
      {run.observation_gap && <p>Observation · {gapLabels[run.observation_gap] ?? run.observation_gap}</p>}
      <ul>{run.members.map(member => {
        const href = member.locator ? originalArtifactURL(project, member.locator) : null;
        return <li key={member.direction + "/" + member.role + "/" + member.ordinal}>
        {member.direction === "input" ? "输入" : "输出"} · {member.role}[{member.ordinal}] · {coverageLabels[member.coverage] ?? member.coverage}
        {member.current_citation != null && <> · 当前引用 #{member.current_citation}</>}
        {member.byte_length != null && <> · 原件 {member.byte_length} 字节</>}
        {member.gap && <> · {gapLabels[member.gap] ?? member.gap}</>}
        {member.artifact_range && <> · 字节 [{member.artifact_range.start}, {member.artifact_range.end})</>}
        {member.locator && <div>Artifact #{member.locator.id} v{member.locator.version} · <code>{member.locator.original_sha256}</code>
          {href && <> · <a href={href} download>下载固定版本原件</a></>}
        </div>}
      </li>;
      })}</ul>
    </section>)}
  </details>;
}
