import { useState } from "react";
import { Badge, Empty, Panel, useRead, useWorkbench } from "./shared";

export type CapabilityHealth = {
  key: string;
  state?: string;
  checked_at?: string;
  local_provider?: string;
  installation_status?: string;
  configuration_status?: string;
  connection_status?: string;
  health_status?: string;
  probe_stage?: string;
  resource_status?: string;
  verification_scope?: "deterministic_fixture" | "mock_only" | string;
};
export type HealthResponse = {
  capabilities?: CapabilityHealth[];
};
type Digest = {
  uri: string;
  mime_type: string;
  text: string;
  sha256: string;
  protocol: string;
};
type GrantHistoryItem = {
  id: string | number;
  key: string;
  actor: string;
  enabled: boolean;
  generation: number;
  changed_by: string;
  recorded_at: string;
  grant_state: "active" | "revoked" | "superseded" | "disabled" | string;
};
type GrantHistory = {
  items: GrantHistoryItem[];
  next_after?: string | number | null;
};

function StatusRows({
  compact = false,
  suppliedHealth,
}: {
  compact?: boolean;
  suppliedHealth?: { data: HealthResponse | null; error: string; loading: boolean };
}) {
  const { project } = useWorkbench();
  const liveHealth = useRead<HealthResponse>(
    suppliedHealth
      ? null
      : project
        ? `/projects/${encodeURIComponent(project)}/agent-capabilities/health`
        : null,
  );
  const health = suppliedHealth ?? liveHealth;
  const rows = health.data?.capabilities ?? [];
  return (
    <Panel title="当前项目能力状态">
      <p className="muted">
        状态字段分别反映安装、配置、连接与健康；来源标记及状态不代表专业验收。
      </p>
      {health.error ? (
        <p role="alert" aria-live="polite">{health.error}</p>
      ) : health.loading && !health.data ? (
        <p role="status">正在读取能力状态…</p>
      ) : rows.length ? (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                {(compact
                  ? ["能力", "安装", "配置", "连接", "健康", "证据范围"]
                  : ["能力", "安装", "配置", "连接", "健康", "探测阶段", "资源", "Provider", "证据范围", "检查时间"]
                ).map((label) => <th key={label}>{label}</th>)}
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <tr key={row.key}>
                  <th scope="row">{row.key}</th>
                  <td>{row.installation_status ?? "—"}</td>
                  <td>{row.configuration_status ?? "—"}</td>
                  <td>{row.connection_status ?? "—"}</td>
                  <td><Badge>{row.health_status ?? row.state ?? "unchecked"}</Badge></td>
                  {!compact && <>
                    <td>{row.probe_stage ?? "—"}</td>
                    <td>{row.resource_status ?? "—"}</td>
                    <td>{row.local_provider ?? "—"}</td>
                  </>}
                  <td>{row.verification_scope ?? "—"}</td>
                  {!compact && <td>{row.checked_at ?? "—"}</td>}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <Empty>当前项目没有可见的能力状态。</Empty>
      )}
    </Panel>
  );
}

function DigestDisclosure() {
  const { project } = useWorkbench();
  const [requested, setRequested] = useState(false);
  const digest = useRead<Digest>(
    requested && project
      ? `/projects/${encodeURIComponent(project)}/agent-capabilities/digest@1/skill`
      : null,
  );
  return (
    <Panel title="Digest">
      <p>技能 Digest 仅在你选择加载后读取。</p>
      {!requested ? (
        <button className="btn" onClick={() => setRequested(true)}>加载 Digest</button>
      ) : digest.error ? (
        <p role="alert" aria-live="polite">{digest.error}</p>
      ) : digest.loading && !digest.data ? (
        <p role="status">正在读取 Digest…</p>
      ) : digest.data ? (
        <>
          <dl className="record-list">
            <dt>URI</dt><dd>{digest.data.uri}</dd>
            <dt>MIME 类型</dt><dd>{digest.data.mime_type}</dd>
            <dt>协议</dt><dd>{digest.data.protocol}</dd>
            <dt>SHA-256</dt><dd><code>{digest.data.sha256}</code></dd>
          </dl>
          <pre className="json">{digest.data.text}</pre>
        </>
      ) : null}
    </Panel>
  );
}

function GrantHistory() {
  const { project } = useWorkbench();
  const history = useRead<GrantHistory>(
    project
      ? `/projects/${encodeURIComponent(project)}/agent-capabilities/grant-history?sort=-id&limit=20`
      : null,
    "private",
  );
  return (
    <Panel title="授权变更历史（只读）">
      <p className="muted">显示当前身份有权查看的最近 20 条记录。</p>
      {history.error ? (
        <p role="alert" aria-live="polite">{history.error}</p>
      ) : history.loading && !history.data ? (
        <p role="status">正在读取授权历史…</p>
      ) : history.data?.items.length ? (
        <div className="table-wrap">
          <table>
            <thead><tr>{["记录", "能力", "成员", "状态", "代次", "变更者", "记录时间"].map((x) => <th key={x}>{x}</th>)}</tr></thead>
            <tbody>
              {history.data.items.map((item) => (
                <tr key={item.id}>
                  <td>#{item.id}</td><td>{item.key}</td><td>{item.actor}</td>
                  <td><Badge>{item.grant_state}</Badge></td><td>{item.generation}</td>
                  <td>{item.changed_by}</td><td>{item.recorded_at}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <Empty>没有当前可见的授权变更记录。</Empty>
      )}
    </Panel>
  );
}

export function CapabilityStatus({
  compact = false,
  suppliedHealth,
}: {
  compact?: boolean;
  suppliedHealth?: { data: HealthResponse | null; error: string; loading: boolean };
}) {
  const { project } = useWorkbench();
  return (
    <>
      <StatusRows compact={compact} suppliedHealth={suppliedHealth} />
      {!compact && <>
        <DigestDisclosure key={project} />
        <GrantHistory />
      </>}
    </>
  );
}
