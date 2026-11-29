type EffectiveMessage = {role: string; content: string};
type RecordRef = {kind: string; id: string; revision: number};
type ID = string | number;
type Span = {start: number; end: number};
type Source = {id: ID; version: number; original_sha256: string};
type LedgerSource = Source & {
  kind: string; citation_index?: number; range?: Span;
  output?: {execution_id: ID; role: string; ordinal: number};
  historical_origin?: unknown; signed_reference?: unknown;
};
type Member = {
  direction: "input" | "output"; role: string; ordinal: number;
  coverage: string; gap?: string; current_citation?: number; locator?: Source;
  byte_length?: number; artifact_range?: Span; capture_truncated?: boolean;
};
type Run = {
  action: RecordRef; purpose: string; state: string; execution_id?: string;
  environment?: {id: string; tool_version: string}; exit_code?: number | null;
  members: Member[]; observation_citation?: number; observation_gap?: string;
};
type Evidence = {contract: "experiment-evidence@1"; runs: Run[]};

const coverageLabels: Record<string, string> = {
  full_text: "完整文本", exact_range: "固定范围正文", preview: "有界预览",
  reference_only: "仅提供原件定位", empty_verified: "已核实为空", unavailable: "资料尚不可用",
};
const deliveryLabels: Record<string, string> = {
  prepared: "输入已组装，尚无派发记录",
  dispatch_checkpoint: "已记录派发检查点，接收情况未确认",
  response_recorded: "本次调用已记录响应",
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

function fixedIdentity(source: Source) {
  return (typeof source.id === "string" || Number.isSafeInteger(source.id)) && /^[1-9]\d*$/.test(String(source.id)) &&
    Number.isSafeInteger(source.version) && source.version > 0 && /^[a-f0-9]{64}$/.test(source.original_sha256);
}

function originalArtifactURL(project: string | undefined, source: Source) {
  if (!project || !/^[1-9]\d*$/.test(project) || !fixedIdentity(source)) return null;
  return `/v1/projects/${project}/artifacts/${source.id}/versions/${source.version}/content`;
}

function ledgerMember(run: Run, member: Member, sources: LedgerSource[]) {
  const citation = member.current_citation;
  if (citation == null || !Number.isSafeInteger(citation) || citation < 1) return;
  const matches = sources.filter(source => source.citation_index === citation);
  if (matches.length !== 1) return;
  const source = matches[0];
  if (!fixedIdentity(source) || source.historical_origin != null) return;
  if (member.direction === "input") return source.kind === "artifact" ? source : undefined;
  const output = source.output;
  if (source.kind === "execution_output" && output && run.execution_id &&
      String(output.execution_id) === run.execution_id && output.role === member.role && output.ordinal === member.ordinal) {
    return source;
  }
}

type EvidenceProps = {
  messages?: EffectiveMessage[] | null; sourceCount?: number; project?: string;
  sourceRefs?: LedgerSource[]; inputEvidence?: string;
};

export function ExperimentEvidenceView({messages, sourceCount, project, sourceRefs, inputEvidence}: EvidenceProps) {
  const evidence = readExperimentEvidence(messages, sourceCount);
  if (!evidence) return null;
  return <details>
    <summary>实验上下文与证据交付</summary>
    <p>{deliveryLabels[inputEvidence ?? ""] ?? "本次调用的接收情况未确认"}</p>
    {!evidence.runs.length && <p>本轮没有已登记的实验交付。</p>}
    {evidence.runs.map(run => <section key={run.action.kind + "/" + run.action.id + "/" + run.action.revision}>
      <h4>{run.purpose}</h4>
      <p>{run.state}{run.execution_id && <> · 执行 #{run.execution_id}</>}
        {run.environment && <> · 环境 #{run.environment.id} / {run.environment.tool_version}</>}
        {" · "}{run.exit_code == null ? "退出码未知" : `退出码 ${run.exit_code}`}</p>
      {run.observation_citation != null && <p>Observation · 当前引用 #{run.observation_citation}</p>}
      {run.observation_gap && <p>Observation · {gapLabels[run.observation_gap] ?? run.observation_gap}</p>}
      <ul>{run.members.map(member => {
        const citation = member.current_citation;
        const source = citation != null && sourceRefs ? ledgerMember(run, member, sourceRefs) : undefined;
        const artifact = citation == null ? member.locator : source;
        const href = artifact && source?.signed_reference == null ? originalArtifactURL(project, artifact) : null;
        const coverage = member.capture_truncated && member.coverage === "full_text"
          ? "已保留采集前缀" : coverageLabels[member.coverage] ?? member.coverage;
        return <li key={member.direction + "/" + member.role + "/" + member.ordinal}>
        {member.direction === "input" ? "输入" : "输出"} · {member.role}[{member.ordinal}] · {coverage}
        {citation != null && <> · 当前引用 #{citation}</>}
        {citation != null && sourceRefs && !source && <> · 引用与本次账本来源不符</>}
        {member.byte_length != null && <> · {member.capture_truncated ? "已采集" : "原件"} {member.byte_length} 字节</>}
        {member.gap && <> · {gapLabels[member.gap] ?? member.gap}</>}
        {member.artifact_range && <> · 原件定位 [{member.artifact_range.start}, {member.artifact_range.end})</>}
        {source?.range && <> · 输入范围 [{source.range.start}, {source.range.end})</>}
        {artifact && <div>Artifact #{artifact.id} v{artifact.version} · <code>{artifact.original_sha256}</code>
          {href && <> · <a href={href} download>下载固定版本原件</a></>}
        </div>}
      </li>;
      })}</ul>
    </section>)}
  </details>;
}
