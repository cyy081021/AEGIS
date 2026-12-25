import { CorePanel } from "../CoreA";
import { ProfessionalConfigImport } from "./ProfessionalConfigImport";
import { RedTeamFactorySeed } from "./RedTeamFactorySeed";
import { SemanticInspector } from "../SemanticInspector";
import { DocumentConversation } from "../DocumentConversation";
import { InvocationInspector } from "../InvocationCapacity";
import { ResearchReceiptDetails, ResearchRunDiagnostics } from "../ResearchRunDiagnostics";
import {
  CapabilityStatus,
  type HealthResponse,
} from "../CapabilityManagement";
import { CapabilityReleaseWorkbench, SkillReleaseWorkbench } from "../ReleaseWorkbench";
import {
  useEffect,
  useMemo,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import {
  Badge,
  Empty,
  JsonView,
  PageHeader,
  Pager,
  Panel,
  useRead,
  useWorkbench,
} from "../shared";

type ID = string | number;
type Page<T> = { items: T[]; next_after?: ID | null };
type Material = { id: ID; name: string; body?: string };
type Artifact = {
  id: ID;
  material_id: ID;
  name: string;
  filename: string;
  version: number;
  sha256: string;
  byte_length: number;
  created_at?: string;
};
type Job = {
  id: ID;
  material_id: ID;
  state: string;
  attempt: number;
  revision: number;
  result?: string;
};
type ProfileConfig = {
  system: string;
  provider: string;
  capability: string;
  role: string;
  domain: string;
  goal: string;
  model: string;
  template: string;
  context: string;
  budget: number;
  workflow: string;
  parameters?: Record<string, unknown>;
  components?: Record<string, { key: string; version: number }>;
};
type Profile = {
  profile: string;
  version: number;
  builtin: boolean;
  config: ProfileConfig;
};
type Ref = { kind: string; id: ID; version?: number };
type SessionRow = {
  id: ID;
  actor: string;
  work_unit_id: ID;
  state: string;
  revision: number;
  created_at: string;
};
type SessionDetail = SessionRow & {
  work_unit_state: string;
  reason?: string;
  snapshot: {
    profile: string;
    version: number;
    provider: string;
    model: string;
    capability: string;
    digest: string;
    sources: Ref[];
  };
  invocation: {
    provider: string;
    model_identity: string;
    state: string;
    prompt_sha256?: string;
    started_at?: string;
    finished_at?: string;
  };
  tool_execution: {
    capability: string;
    state: string;
    input_digest?: string;
    output?: unknown;
    started_at?: string;
    finished_at?: string;
  };
};
type SessionDisclosureSource = {
  ref: Ref;
  delivery: string;
  prepared_delivery?: string;
  label?: string;
  sha256?: string;
  hash_scope?: string;
  byte_length?: number;
  omission_reason?: string;
  provenance?: Record<string, unknown>;
};
type SessionContext = {
  session_id: ID;
  profile?: string;
  profile_version?: number;
  provider?: string;
  model?: string;
  capability?: string;
  budget_bytes?: number;
  snapshot_sha256?: string;
  data_sha256?: string;
  invocation_state?: string;
  effective_messages_sha256?: string;
  delivery: string;
  delivery_note: string;
  sources: SessionDisclosureSource[];
  summary_generated: boolean;
  summary_status: string;
};
type ExecutionRow = {
  id: ID;
  artifact_id: ID;
  artifact_version: number;
  state: string;
  submitted_at: string;
};
type ExecutionDetail = {
  id: ID;
  actor: string;
  artifact_id: ID;
  artifact_version: number;
  state: string;
  reason?: string;
  exit_code?: number;
  stdout?: string;
  stderr?: string;
  submitted_at?: string;
  finished_at?: string;
  environment?: {
    adapter?: string;
    tool?: string;
    tool_version?: string;
    digest?: string;
    runtime_os?: string;
    arch?: string;
    cpu_count?: number;
    slots?: number;
    conditions?: Record<string, unknown>;
    current_health?: string;
  };
};
type Capability = {
  key: string;
  version: number;
  description: string;
  source: string;
  implementation: string;
  dependencies: string[];
  permissions: string[];
  enabled: boolean;
  integrity_sha256: string;
};
type Grant = {
  actor: string;
  key: string;
  enabled: boolean;
  generation: number;
  changed_by: string;
  changed_at: string;
};
type DeploymentProvider = {provider:string;model:string;protocol:string;status:string};
type Workflow = {
  id: ID;
  key: string;
  version: number;
  domain: string;
  title: string;
  implementation: string;
  verification: string;
  mode: string;
  availability: string;
  profile: { profile: string; version: number } | null;
  input_schema: unknown;
  output_schema: unknown;
};
type PlannedWorkflow = {
  key: string;
  phase: "v0.5" | "v0.7";
  domain: string;
  title: string;
  implementation: "preview";
  verification: "unverified";
  mode: "descriptor_only";
  availability: "unavailable";
  profile: null;
  input_schema: unknown;
  output_schema: unknown;
  description: string;
};
const plannedWorkflows: PlannedWorkflow[] = [
  {
    key: "evidence-contrast-review",
    phase: "v0.5",
    domain: "evidence-governance",
    title: "证据对照复核（前端规划）",
    implementation: "preview",
    verification: "unverified",
    mode: "descriptor_only",
    availability: "unavailable",
    profile: null,
    description:
      "规划：把已选结论、证据集合版本与人工复核结果并列展示；此条目没有服务端启动请求。",
    input_schema: {
      finding_id: "stable ID",
      finding_revision: "fixed revision",
      evidence_set_version: "fixed version",
    },
    output_schema: {
      comparison: "review draft",
      source_refs: "versioned refs",
      human_acceptance: "not generated",
    },
  },
  {
    key: "software-document-change-archive",
    phase: "v0.7",
    domain: "software-documentation",
    title: "软件文档变更归档（前端规划）",
    implementation: "preview",
    verification: "unverified",
    mode: "descriptor_only",
    availability: "unavailable",
    profile: null,
    description:
      "规划：关联已登记版本的组件文档、变更记录和证据引用；此条目没有服务端启动请求。",
    input_schema: {
      component: "stable key",
      document_versions: "explicit version refs",
      change_record: "existing record ref",
    },
    output_schema: {
      change_summary: "draft",
      source_refs: "versioned refs",
      approval: "not generated",
    },
  },
];
type NoticeProps = { children: ReactNode; tone?: "info" | "error" | "success" };

const q = (value: ID) => encodeURIComponent(String(value));
const projectPath = (project: string, path: string) =>
  `/projects/${q(project)}/${path}`;
const asPage = <T,>(value: Page<T> | T[] | null): Page<T> =>
  Array.isArray(value) ? { items: value } : (value ?? { items: [] });
const titleStatus = (value: string) =>
  ({
    succeeded: "已完成",
    running: "进行中",
    queued: "排队中",
    failed: "失败",
    blocked: "已阻塞",
    cancelled: "已取消",
    cancel_requested: "正在取消",
    revoked: "授权已撤销",
    timed_out: "已超时",
    tool_error: "工具失败",
    model_error: "模型失败",
    interrupted: "中断（结果不确定）",
    refused: "模型拒绝",
    invalid_output: "输出无效",
  })[value] ?? value;
function Notice({ children, tone = "info" }: NoticeProps) {
  return <div className={`notice ${tone}`}>{children}</div>;
}
function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="field">
      <span>{label}</span>
      {children}
    </label>
  );
}
function Button({
  children,
  onClick,
  primary = false,
  disabled = false,
}: {
  children: ReactNode;
  onClick: () => void;
  primary?: boolean;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      className={primary ? "btn primary" : "btn"}
      onClick={onClick}
      disabled={disabled}
    >
      {children}
    </button>
  );
}
function CardList<T>({
  items,
  render,
  keyOf,
}: {
  items: T[];
  render: (item: T) => ReactNode;
  keyOf: (item: T) => string;
}) {
  return items.length ? (
    <div className="record-list">
      {items.map((item) => (
        <div className="record" key={keyOf(item)}>
          {render(item)}
        </div>
      ))}
    </div>
  ) : (
    <Empty>暂无记录。</Empty>
  );
}
function usePaged<T>(basePath: string | null, filter: string = "") {
  const [after, setAfter] = useState("");
  const path = useMemo(
    () =>
      basePath
        ? `${basePath}${basePath.includes("?") ? "&" : "?"}limit=50${filter ? `&${filter}` : ""}${after ? `&after=${q(after)}` : ""}`
        : null,
    [basePath, filter, after],
  );
  const result = useRead<Page<T> | T[]>(path);
  const page = asPage(result.data);
  return { ...result, page, after, setAfter };
}
function PageError({ error }: { error: string }) {
  return error ? (
    <Notice tone="error">{error}。检查项目权限或条件后刷新。</Notice>
  ) : null;
}
function SourceDisclosure({ context }: { context: SessionContext }) {
  const { navigate } = useWorkbench();
  return (
    <section className="stack">
      <p>
        模型输入记录：<Badge>{context.delivery}</Badge>。{context.delivery_note}
      </p>
      <dl className="record-list">
        <dt>资料配置</dt>
        <dd>
          {context.profile ?? "未知"} v{context.profile_version ?? "—"}
        </dd>
        <dt>提供方 / 模型</dt>
        <dd>
          {context.provider ?? "—"} · {context.model ?? "—"}
        </dd>
        <dt>处理能力</dt>
        <dd>{context.capability ?? "—"}</dd>
        <dt>快照预算</dt>
        <dd>
          {context.budget_bytes == null
            ? "未知"
            : `${context.budget_bytes.toLocaleString()} bytes`}
        </dd>
        <dt>快照摘要</dt>
        <dd>
          <code>{context.snapshot_sha256 ?? "未知"}</code>
        </dd>
        <dt>用户层摘要</dt>
        <dd>
          <code>{context.data_sha256 ?? "未知"}</code>
        </dd>
        <dt>有效模型消息摘要</dt>
        <dd>
          <code>{context.effective_messages_sha256 ?? "尚未记录"}</code>
        </dd>
        <dt>模型调用状态</dt>
        <dd>{context.invocation_state ?? "未知"}</dd>
        <dt>来源摘要状态</dt>
        <dd>
          {context.summary_status}
          {context.summary_generated ? "（已生成）" : "（未生成）"}
        </dd>
      </dl>
      <p className="muted">
        call_recorded 仅表示有效消息被本地持久化，不能证明远端模型实际收到。逐源
        actual delivery 为 unknown 时，下方同时显示编译准备状态。
      </p>
      {context.sources.length ? (
        <CardList
          items={context.sources}
          keyOf={(source) =>
            `${source.ref.kind}:${source.ref.id}:${source.ref.version ?? 0}`
          }
          render={(source) => {
            const prepared = source.prepared_delivery ?? source.delivery;
            const fixedRef = `${source.ref.kind} #${source.ref.id}${source.ref.version ? ` v${source.ref.version}` : ""}`;
            return (
              <div className="stack">
                <div>
                  <b>{source.label || fixedRef}</b> · 固定引用{" "}
                  <code>{fixedRef}</code>
                </div>
                <div className="toolbar">
                  <span>
                    实际交付：<Badge>{source.delivery}</Badge>
                  </span>
                  {source.prepared_delivery && (
                    <span>
                      准备交付：<Badge>{source.prepared_delivery}</Badge>
                    </span>
                  )}
                </div>
                <dl className="record-list">
                  <dt>内容哈希</dt>
                  <dd>
                    <code>{source.sha256 ?? "未知"}</code> ·{" "}
                    {source.hash_scope ?? "哈希范围未知"}
                  </dd>
                  <dt>原始字节数</dt>
                  <dd>{source.byte_length ?? "未知"}</dd>
                  <dt>遗漏原因</dt>
                  <dd>{source.omission_reason ?? "无"}</dd>
                </dl>
                {source.provenance && (
                  <details>
                    <summary>来源关系与版本信息</summary>
                    <JsonView value={source.provenance} />
                  </details>
                )}
                {["material", "artifact"].includes(source.ref.kind) && (
                  <Button
                    onClick={() =>
                      navigate("context", {
                        kind: source.ref.kind,
                        id: String(source.ref.id),
                        version: String(source.ref.version ?? ""),
                      })
                    }
                  >
                    打开原始来源
                  </Button>
                )}
                {prepared === "metadata_only" && (
                  <p className="muted">
                    该固定来源仅提供元数据，没有把来源正文放入模型输入。
                  </p>
                )}
              </div>
            );
          }}
        />
      ) : (
        <Empty>此会话未记录来源。</Empty>
      )}
    </section>
  );
}

function SessionPage() {
  const { api, actor, project, role, navigate, params } = useWorkbench();
  const [workUnit, setWorkUnit] = useState("");
  const [workFilter, setWorkFilter] = useState("");
  const [materialID, setMaterialID] = useState("");
  const [artifactID, setArtifactID] = useState("");
  const [artifactVersion, setArtifactVersion] = useState("1");
  const [profileKey, setProfileKey] = useState(
    params.get("profile") ?? "material-analysis",
  );
  const [profileVersion, setProfileVersion] = useState(
    params.get("version") ?? "1",
  );
  const [selected, setSelected] = useState(params.get("id") ?? "");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [report, setReport] = useState<string | null>(null);
  const { data: workData, error: workError } = useRead<Page<Job> | Job[]>(
    projectPath(project, "jobs?limit=50"),
  );
  const jobs = asPage(workData).items;
  const { data: materialData, error: materialError } = useRead<
    Page<Material> | Material[]
  >(projectPath(project, "materials?limit=50"));
  const materials = asPage(materialData).items;
  const { data: artifactData, error: artifactError } = useRead<
    Page<Artifact> | Artifact[]
  >(projectPath(project, "artifacts?limit=50"));
  const artifacts = asPage(artifactData).items;
  const { data: profileData, error: profileError } = useRead<Profile[]>(
    projectPath(project, "agent-configs"),
  );
  const profiles = profileData ?? [];
  const list = usePaged<SessionRow>(
    projectPath(project, "agent-sessions"),
    workFilter ? `work_unit_id=${q(workFilter)}` : "",
  );
  const {
    data: detail,
    reload: reloadDetail,
    error: detailError,
  } = useRead<SessionDetail>(
    selected ? projectPath(project, `agent-sessions/${q(selected)}`) : null,
  );
  const { data: disclosure, error: disclosureError } = useRead<SessionContext>(
    selected
      ? projectPath(project, `agent-sessions/${q(selected)}/context`)
      : null,
  );
  useEffect(() => {
    if (detail?.state !== "running" && detail?.state !== "cancel_requested")
      return;
    const timer = window.setInterval(reloadDetail, 1000);
    return () => window.clearInterval(timer);
  }, [detail?.state, reloadDetail]);
  const canSubmit = role === "owner" || role === "editor";
  const pinnedProfile = useRead<Profile>(
    profileKey
      ? projectPath(
          project,
          `agent-configs/${q(profileKey)}?version=${q(profileVersion)}`,
        )
      : null,
  );
  const profileCapability = pinnedProfile.data?.config.capability ?? "";
  const capabilityCatalog = useRead<{ capabilities: Capability[] }>(
    projectPath(project, "agent-capabilities"),
  );
  const capabilityEnabled =
    capabilityCatalog.data?.capabilities.some(
      (cap) => cap.key === profileCapability && cap.enabled,
    ) ?? false;
  const grantView = useRead<{ grants: Grant[] }>(
    projectPath(project, "agent-capability-grants"),
  );
  const myGrants = grantView.data?.grants ?? [];
  const authorized = (key: string) =>
    myGrants.some((g) => g.actor === actor && g.key === key && g.enabled);
  const canStart =
    canSubmit &&
    !pinnedProfile.error &&
    !!pinnedProfile.data &&
    capabilityEnabled &&
    authorized("model.invoke@1") &&
    authorized(profileCapability);
  async function start(event: FormEvent) {
    event.preventDefault();
    if (!canStart || !workUnit || (!materialID && !artifactID)) {
      setNotice("需要选择工作单元和至少一项来源，并确认角色及模型、工具授权。");
      return;
    }
    setBusy(true);
    setNotice("");
    try {
      const response = await api.post<{ id: ID }>(
        projectPath(project, "agent-sessions"),
        {
          request_key: `archive-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
          work_unit_id: BigInt(workUnit),
          profile: { profile: profileKey, version: Number(profileVersion) },
          refs: [
            ...(materialID
              ? [{ kind: "material", id: BigInt(materialID) }]
              : []),
            ...(artifactID
              ? [
                  {
                    kind: "artifact",
                    id: BigInt(artifactID),
                    version: Number(artifactVersion),
                  },
                ]
              : []),
          ],
          timeout_ms: 30000,
        },
      );
      setSelected(String(response.id));
      navigate("agent", { id: String(response.id) });
      setNotice("档案会话已提交。");
    } catch (e) {
      setNotice(
        e instanceof Error ? e.message : "提交失败；请检查状态和授权后重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  async function cancel() {
    if (!detail) return;
    setBusy(true);
    try {
      await api.post(
        projectPath(project, `agent-sessions/${q(detail.id)}/cancel`),
        { revision: detail.revision },
      );
      reloadDetail();
      setNotice("取消请求已提交；请刷新状态确认终态。");
    } catch (e) {
      setNotice(
        e instanceof Error ? e.message : "取消请求失败，请刷新会话状态。",
      );
    } finally {
      setBusy(false);
    }
  }
  async function loadReport() {
    try {
      const path = projectPath(project, `agent-sessions/${q(selected)}/report`);
      const response = await fetch(`/v1${path}`, {
        cache: "no-store",
        credentials: "same-origin",
        headers: { "X-AEGIS-Workbench": "1" },
      });
      if (!response.ok)
        throw new Error("仅成功会话可读取草稿报告；请确认权限和会话状态。");
      setReport(await response.text());
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "报告下载失败。");
    }
  }
  function downloadReport() {
    if (!report) return;
    const link = document.createElement("a");
    link.href = URL.createObjectURL(
      new Blob([report], { type: "application/json" }),
    );
    link.download = `archive-session-${selected}.json`;
    link.click();
    URL.revokeObjectURL(link.href);
  }
  return (
    <main className="stack">
      <PageHeader
        title="档案会话"
        subtitle="发起既有内置档案工作流。只读来源由你明确选择并固定版本；模型和数据处理能力分别受项目授权控制。"
        action={
          <Button onClick={() => navigate("workflows")}>查看工作流目录</Button>
        }
      />
      <DocumentConversation key={project+":"+actor} profiles={profiles} materials={materials}/>
      <Panel title="发起档案分析草稿">
        <PageError
          error={workError || materialError || artifactError || profileError}
        />
        <form className="stack" onSubmit={start}>
          <div className="grid2">
            <Field label="内置或项目档案配置">
              <select
                value={profileKey}
                onChange={(e) => {
                  const p = profiles.find((x) => x.profile === e.target.value);
                  setProfileKey(e.target.value);
                  if (p) setProfileVersion(String(p.version));
                }}
              >
                <option value="">选择配置</option>
                {profiles.map((p) => (
                  <option value={p.profile} key={p.profile}>
                    {p.profile} · 当前 v{p.version}
                    {p.builtin ? "（内置）" : "（项目）"}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="固定配置版本">
              <input
                type="number"
                min="1"
                required
                value={profileVersion}
                onChange={(e) => setProfileVersion(e.target.value)}
              />
            </Field>
            <Field label="工作单元">
              <select
                required
                value={workUnit}
                onChange={(e) => setWorkUnit(e.target.value)}
              >
                <option value="">选择工作单元</option>
                {jobs.map((j) => (
                  <option key={String(j.id)} value={j.id}>
                    #{j.id} · {titleStatus(j.state)} · 材料 #{j.material_id}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="材料来源（可选）">
              <select
                value={materialID}
                onChange={(e) => setMaterialID(e.target.value)}
              >
                <option value="">（可选）选择材料</option>
                {materials.map((m) => (
                  <option key={String(m.id)} value={m.id}>
                    #{m.id} · {m.name}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="固定制品版本（可选）">
              <select
                value={artifactID}
                onChange={(e) => {
                  const item = artifacts.find(
                    (a) => String(a.id) === e.target.value,
                  );
                  setArtifactID(e.target.value);
                  if (item) setArtifactVersion(String(item.version));
                }}
              >
                <option value="">（可选）选择制品</option>
                {artifacts.map((a) => (
                  <option key={String(a.id)} value={a.id}>
                    #{a.id} · {a.name} · 最新 v{a.version}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="制品版本">
              <input
                type="number"
                min="1"
                value={artifactVersion}
                onChange={(e) => setArtifactVersion(e.target.value)}
                disabled={!artifactID}
              />
            </Field>
          </div>
          <p className="muted">
            输入来源是不可信资料，系统只把所选材料正文及制品版本作为上下文。调用模型需你具备
            model.invoke@1 与 {profileCapability} 授权。
          </p>
          {!canSubmit && (
            <Notice>当前角色只能查看记录；提交需要 editor 或 owner。</Notice>
          )}
          {canSubmit && pinnedProfile.error && (
            <PageError error={pinnedProfile.error} />
          )}
          {canSubmit && grantView.error && (
            <PageError error={grantView.error} />
          )}
          {canSubmit && capabilityCatalog.error && (
            <PageError error={capabilityCatalog.error} />
          )}
          {canSubmit &&
            !canStart &&
            !pinnedProfile.error &&
            !grantView.error &&
            !capabilityCatalog.error && (
              <Notice>
                当前身份尚无完整模型/工具授权，或所选能力未启用。owner
                可在能力中心核实权限。
              </Notice>
            )}
          {notice && (
            <Notice tone={notice.includes("失败") ? "error" : "success"}>
              {notice}
            </Notice>
          )}
          <button
            className="btn primary"
            disabled={
              busy || !canStart || !workUnit || (!materialID && !artifactID)
            }
          >
            {busy ? "正在提交…" : "开始档案分析"}
          </button>
        </form>
      </Panel>
      <Panel
        title="档案会话记录"
        action={
          <Field label="按工作单元筛选">
            <select
              value={workFilter}
              onChange={(e) => {
                setWorkFilter(e.target.value);
                list.setAfter("");
              }}
            >
              <option value="">所有工作单元</option>
              {jobs.map((j) => (
                <option key={String(j.id)} value={j.id}>
                  #{j.id}
                </option>
              ))}
            </select>
          </Field>
        }
      >
        <PageError error={list.error} />
        <CardList
          items={list.page.items}
          keyOf={(x) => String(x.id)}
          render={(s) => (
            <button
              className="record"
              onClick={() => {
                setSelected(String(s.id));
                navigate("agent", { id: String(s.id) });
              }}
            >
              会话 #{s.id} · 工作单元 #{s.work_unit_id} · {titleStatus(s.state)}{" "}
              · {s.actor} · {s.created_at}
            </button>
          )}
        />
        <Pager
          after={list.after}
          next={list.page.next_after}
          onChange={list.setAfter}
        />
        {selected && (
          <Panel
            title={`会话 #${selected}`}
            action={
              <div className="toolbar">
                <Button onClick={reloadDetail}>刷新状态</Button>
                {detail?.state === "running" && (
                  <Button disabled={busy} onClick={() => void cancel()}>
                    请求取消
                  </Button>
                )}
              </div>
            }
          >
            <PageError error={detailError || disclosureError} />
            {detail && (
              <div className="grid2">
                <div>
                  <h3>状态与固定输入</h3>
                  <dl className="record-list">
                    <dt>状态</dt>
                    <dd>
                      <Badge>{titleStatus(detail.state)}</Badge>
                    </dd>
                    <dt>工作单元</dt>
                    <dd>
                      #{detail.work_unit_id} ·{" "}
                      {titleStatus(detail.work_unit_state)}
                    </dd>
                    <dt>配置</dt>
                    <dd>
                      {detail.snapshot.profile} v{detail.snapshot.version}
                    </dd>
                    <dt>提供方 / 模型</dt>
                    <dd>
                      {detail.snapshot.provider} · {detail.snapshot.model}
                    </dd>
                    <dt>数据能力</dt>
                    <dd>{detail.snapshot.capability}</dd>
                    <dt>输入摘要</dt>
                    <dd>
                      <code>{detail.snapshot.digest}</code>
                    </dd>
                    <dt>失败原因</dt>
                    <dd>{detail.reason || "—"}</dd>
                  </dl>
                </div>
                <div>
                  <h3>模型调用</h3>
                  <dl className="record-list">
                    <dt>状态</dt>
                    <dd>{titleStatus(detail.invocation.state)}</dd>
                    <dt>模型身份</dt>
                    <dd>
                      {detail.invocation.provider} ·{" "}
                      {detail.invocation.model_identity}
                    </dd>
                    <dt>有效消息摘要</dt>
                    <dd>
                      <code>
                        {disclosure?.effective_messages_sha256 ||
                          detail.invocation.prompt_sha256 ||
                          "尚未记录"}
                      </code>
                    </dd>
                    <dt>开始 / 结束</dt>
                    <dd>
                      {detail.invocation.started_at || "—"} /{" "}
                      {detail.invocation.finished_at || "—"}
                    </dd>
                  </dl>
                  <h3>工具调用</h3>
                  <dl className="record-list">
                    <dt>能力</dt>
                    <dd>{detail.tool_execution.capability}</dd>
                    <dt>状态</dt>
                    <dd>{titleStatus(detail.tool_execution.state)}</dd>
                    <dt>输入摘要</dt>
                    <dd>
                      <code>{detail.tool_execution.input_digest || "—"}</code>
                    </dd>
                    <dt>开始 / 结束</dt>
                    <dd>
                      {detail.tool_execution.started_at || "—"} /{" "}
                      {detail.tool_execution.finished_at || "—"}
                    </dd>
                  </dl>
                  <details>
                    <summary>只读工具输出指标</summary>
                    <JsonView value={detail.tool_execution.output} />
                  </details>
                </div>
              </div>
            )}
            <h3>来源披露</h3>
            {disclosure && <SourceDisclosure context={disclosure} />}
            {detail?.state === "succeeded" && (
              <div className="toolbar">
                <Button onClick={() => void loadReport()}>
                  读取档案草稿报告
                </Button>
                {report && (
                  <Button primary onClick={downloadReport}>
                    下载 JSON 报告
                  </Button>
                )}
              </div>
            )}
            {report && (
              <p className="muted">
                报告已就绪。文件仅包含草稿、固定版本与来源引用；不代表人工确认或证据验收。
              </p>
            )}
          </Panel>
        )}
      </Panel>
    </main>
  );
}

function ContextPage() {
  const { actor, project, params, navigate } = useWorkbench();
  const kind = params.get("kind") ?? "material";
  const [selectedSession, setSelectedSession] = useState(
    params.get("id") ?? "",
  );
  const sessionMode = kind === "session";
  const mode = kind === "artifact" ? "artifact" : "material";
  const sourcePath = !sessionMode
    ? projectPath(project, mode === "artifact" ? "artifacts" : "materials")
    : null;
  const sourcePage = usePaged<Material | Artifact>(sourcePath);
  const sessionPage = usePaged<SessionRow>(
    sessionMode ? projectPath(project, "agent-sessions") : null,
  );
  const selectedID = params.get("id");
  const version = params.get("version") || "1";
  const detailPath =
    selectedID && !sessionMode
      ? mode === "artifact"
        ? projectPath(
            project,
            `artifacts/${q(selectedID)}/versions/${q(version)}`,
          )
        : projectPath(project, `materials/${q(selectedID)}`)
      : null;
  const detail = useRead<Material | (Artifact & { content_base64?: string })>(
    detailPath,
  );
  const sessionID = selectedSession || (sessionMode ? (selectedID ?? "") : "");
  const sessionContext = useRead<SessionContext>(
    sessionMode && sessionID
      ? projectPath(project, `agent-sessions/${q(sessionID)}/context`)
      : null,
  );
  const selectedSessionRow = sessionPage.page.items.find(
    (item) => String(item.id) === sessionID,
  );
  const sourceText = useMemo(() => {
    if (!detail.data) return "";
    if (mode === "material") return (detail.data as Material).body ?? "";
    const encoded = (detail.data as Artifact & { content_base64?: string })
      .content_base64;
    if (!encoded) return "";
    try {
      return new TextDecoder().decode(
        Uint8Array.from(atob(encoded), (char) => char.charCodeAt(0)),
      );
    } catch {
      return "无法解码该版本内容。";
    }
  }, [detail.data, mode]);
  const switchView = (view: string) => {
    setSelectedSession("");
    navigate("context", { kind: view });
  };
  return (
    <main className="stack">
      <PageHeader
        title="上下文与来源检查"
        subtitle="核对会话输入记录与逐源交付状态，或按需查看材料正文和不可变制品版本。模型来源均按不可信资料处理。"
      />
      <CorePanel view="context"/>
      <InvocationInspector key={project+":"+actor+":"+params.get("invocation")}/>
      <SemanticInspector key={project+":"+actor}/>
      <Panel title="检查视图">
        <div className="toolbar">
          <Button
            primary={!sessionMode && mode === "material"}
            onClick={() => switchView("material")}
          >
            材料
          </Button>
          <Button
            primary={!sessionMode && mode === "artifact"}
            onClick={() => switchView("artifact")}
          >
            制品历史
          </Button>
          <Button primary={sessionMode} onClick={() => switchView("session")}>
            会话输入 / 来源披露
          </Button>
        </div>
      </Panel>
      {sessionMode ? (
        <>
          <Panel title="选择档案会话">
            <PageError error={sessionPage.error} />
            <CardList
              items={sessionPage.page.items}
              keyOf={(item) => String(item.id)}
              render={(item) => (
                <button
                  className="record"
                  onClick={() => {
                    setSelectedSession(String(item.id));
                    navigate("context", {
                      kind: "session",
                      id: String(item.id),
                    });
                  }}
                >
                  会话 #{item.id} · 工作单元 #{item.work_unit_id} ·{" "}
                  {titleStatus(item.state)} · {item.created_at}
                </button>
              )}
            />
            <Pager
              after={sessionPage.after}
              next={sessionPage.page.next_after}
              onChange={sessionPage.setAfter}
            />
          </Panel>
          {sessionID && (
            <Panel title={`会话输入与来源披露 #${sessionID}`}>
              <PageError error={sessionContext.error} />
              {selectedSessionRow && (
                <dl className="record-list">
                  <dt>会话状态</dt>
                  <dd>
                    <Badge>{titleStatus(selectedSessionRow.state)}</Badge>
                  </dd>
                  <dt>工作单元</dt>
                  <dd>#{selectedSessionRow.work_unit_id}</dd>
                  <dt>提交身份</dt>
                  <dd>{selectedSessionRow.actor}</dd>
                </dl>
              )}
              {sessionContext.data && (
                <SourceDisclosure context={sessionContext.data} />
              )}
            </Panel>
          )}
        </>
      ) : (
        <>
          <Panel title={mode === "material" ? "材料目录" : "制品历史目录"}>
            <PageError error={sourcePage.error} />
            <CardList
              items={sourcePage.page.items}
              keyOf={(item) => String(item.id)}
              render={(item) =>
                mode === "material" ? (
                  <div>
                    <b>材料 #{item.id}</b> · {(item as Material).name}
                    <Button
                      onClick={() =>
                        navigate("context", {
                          kind: "material",
                          id: String(item.id),
                        })
                      }
                    >
                      打开详情正文
                    </Button>
                  </div>
                ) : (
                  <div>
                    <b>制品 #{item.id}</b> · {(item as Artifact).name} ·{" "}
                    {(item as Artifact).filename}
                    <p>
                      材料 #{(item as Artifact).material_id} · 最新 v
                      {(item as Artifact).version} ·{" "}
                      {(item as Artifact).byte_length} B
                    </p>
                    <Button
                      onClick={() =>
                        navigate("context", {
                          kind: "artifact",
                          id: String(item.id),
                          version: String((item as Artifact).version),
                        })
                      }
                    >
                      打开固定版本
                    </Button>
                  </div>
                )
              }
            />
            <Pager
              after={sourcePage.after}
              next={sourcePage.page.next_after}
              onChange={sourcePage.setAfter}
            />
          </Panel>
          {selectedID && (
            <Panel
              title={
                mode === "material"
                  ? `材料正文 #${selectedID}`
                  : `制品 #${selectedID} v${version}`
              }
            >
              <PageError error={detail.error} />
              {detail.data && (
                <>
                  <dl className="record-list">
                    <dt>来源类型</dt>
                    <dd>{mode}</dd>
                    <dt>固定引用</dt>
                    <dd>
                      #{selectedID}
                      {mode === "artifact" ? ` v${version}` : ""}
                    </dd>
                    <dt>来源名称</dt>
                    <dd>
                      {mode === "material"
                        ? (detail.data as Material).name
                        : (detail.data as Artifact).name}
                    </dd>
                    {mode === "artifact" && (
                      <>
                        <dt>文件</dt>
                        <dd>{(detail.data as Artifact).filename}</dd>
                        <dt>SHA-256</dt>
                        <dd>
                          <code>{(detail.data as Artifact).sha256}</code>
                        </dd>
                        <dt>大小</dt>
                        <dd>{(detail.data as Artifact).byte_length} B</dd>
                      </>
                    )}
                  </dl>
                  <h3>正文</h3>
                  <pre className="source-text">
                    {sourceText || "该来源没有可预览的文本正文。"}
                  </pre>
                </>
              )}
            </Panel>
          )}
        </>
      )}
    </main>
  );
}

function PromptPage() {
  const { api, project, role, params, navigate } = useWorkbench();
  const [selected, setSelected] = useState(params.get("id") ?? "");
  const [from, setFrom] = useState(params.get("from") ?? "");
  const [to, setTo] = useState(params.get("to") ?? "");
  const [historyAfter, setHistoryAfter] = useState("");
  const [edit, setEdit] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const {
    data: profileData,
    error: listError,
    reload,
  } = useRead<Profile[]>(projectPath(project, "agent-configs"));
  const profiles = profileData ?? [];
  const current = useRead<Profile>(
    selected
      ? projectPath(
          project,
          `agent-configs/${q(selected)}${params.get("version") ? `?version=${q(params.get("version")!)}` : ""}`,
        )
      : null,
  );
  const history = useRead<{
    items: Array<{
      version: number;
      config: ProfileConfig;
      created_by: string;
      created_at: string;
    }>;
  }>(
    selected
      ? projectPath(
          project,
          `agent-configs/${q(selected)}/history?limit=50${historyAfter ? `&after=${q(historyAfter)}` : ""}`,
        )
      : null,
  );
  const diff = useRead<{
    from: number;
    to: number;
    changes: Record<string, { from: unknown; to: unknown }>;
  }>(
    selected && from && to
      ? projectPath(
          project,
          `agent-configs/${q(selected)}/diff?from=${q(from)}&to=${q(to)}`,
        )
      : null,
  );
  async function save(event: FormEvent) {
    event.preventDefault();
    if (!current.data) return;
    let config: ProfileConfig;
    try {
      config = JSON.parse(edit) as ProfileConfig;
    } catch {
      setNotice("配置 JSON 格式无效。");
      return;
    }
    setBusy(true);
    try {
      await api.put(projectPath(project, `agent-configs/${q(selected)}`), {
        revision: current.data.version,
        config,
      });
      setNotice("新版本已追加；历史版本仍保留。");
      setEdit("");
      reload();
    } catch (e) {
      setNotice(
        e instanceof Error ? e.message : "保存失败。请刷新版本后重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <main className="stack">
      <PageHeader
        title="提示词工作室"
        subtitle="检查配置版本、提示词层、提供方和版本差异。完整提示词仅在明确选择单个配置后呈现。"
      />
      <Panel title="配置列表">
        <PageError error={listError} />
        <CardList
          items={profiles}
          keyOf={(p) => p.profile}
          render={(p) => (
            <button
              className="record"
              onClick={() => {
                setSelected(p.profile);
                navigate("prompt", { id: p.profile });
              }}
            >
              {p.profile} · 当前 v{p.version} ·{" "}
              {p.builtin ? "内置只读" : "项目配置"}
            </button>
          )}
        />
      </Panel>
      {role === "owner" && (
        <Panel title="Agent Factory 标准红队组件目录">
          <RedTeamFactorySeed />
        </Panel>
      )}
      {role === "owner" && profiles.length > 0 && (
        <Panel title="导入专业配置">
          <ProfessionalConfigImport
            key={project}
            profiles={profiles}
            onCreate={async (profile, config) => {
              await api.post(projectPath(project, "agent-configs"), { profile, config });
              reload();
            }}
          />
        </Panel>
      )}
      {selected && (
        <Panel title={`${selected} 配置详情`}>
          <PageError error={current.error} />
          {current.data && (
            <>
              <div className="grid2">
                <div>
                  <h3>配置元数据</h3>
                  <dl className="record-list">
                    <dt>类型</dt>
                    <dd>{current.data.builtin ? "内置只读" : "项目自定义"}</dd>
                    <dt>当前/所选版本</dt>
                    <dd>v{current.data.version}</dd>
                    <dt>提供方</dt>
                    <dd>{current.data.config.provider}</dd>
                    <dt>模型</dt>
                    <dd>{current.data.config.model}</dd>
                    <dt>能力</dt>
                    <dd>{current.data.config.capability}</dd>
                    <dt>预算</dt>
                    <dd>{current.data.config.budget.toLocaleString()}</dd>
                    <dt>工作流</dt>
                    <dd>{current.data.config.workflow}</dd>
                    <dt>领域</dt>
                    <dd>{current.data.config.domain}</dd>
                  </dl>
                </div>
                <div>
                  <h3>提示词层</h3>
                  <Field label="系统指令">
                    <pre className="source-text">
                      {current.data.config.system || "（空）"}
                    </pre>
                  </Field>
                  <Field label="模板">
                    <pre className="source-text">
                      {current.data.config.template || "（空）"}
                    </pre>
                  </Field>
                  <Field label="上下文说明">
                    <pre className="source-text">
                      {current.data.config.context || "（空）"}
                    </pre>
                  </Field>
                  <p>
                    角色：{current.data.config.role || "—"} · 目标：
                    {current.data.config.goal || "—"}
                  </p>
                </div>
              </div>
              <h3>追加历史</h3>
              <PageError error={history.error} />
              <CardList
                items={history.data?.items ?? []}
                keyOf={(item) => String(item.version)}
                render={(entry) => (
                  <div className="toolbar">
                    <span>
                      v{entry.version} · {entry.created_by} · {entry.created_at}
                    </span>
                    <Button
                      onClick={() =>
                        navigate("prompt", {
                          id: selected,
                          version: String(entry.version),
                        })
                      }
                    >
                      查看此版本
                    </Button>
                    <Button
                      onClick={() => {
                        setFrom(String(Math.max(1, entry.version - 1)));
                        setTo(String(entry.version));
                      }}
                    >
                      与前版比较
                    </Button>
                  </div>
                )}
              />
              <Pager
                after={historyAfter}
                next={
                  history.data?.items.length === 50
                    ? history.data.items[history.data.items.length - 1]?.version
                    : null
                }
                onChange={setHistoryAfter}
              />
              <div className="grid2">
                <Field label="比较起始版本">
                  <input
                    type="number"
                    min="1"
                    value={from}
                    onChange={(e) => setFrom(e.target.value)}
                  />
                </Field>
                <Field label="比较目标版本">
                  <input
                    type="number"
                    min="1"
                    value={to}
                    onChange={(e) => setTo(e.target.value)}
                  />
                </Field>
              </div>
              {diff.error && <PageError error={diff.error} />}{" "}
              {from && to && diff.data && (
                <CardList
                  items={Object.entries(diff.data.changes)}
                  keyOf={([key]) => key}
                  render={([key, value]) => (
                    <div>
                      <b>{key}</b>
                      <p>旧值：{JSON.stringify(value.from) ?? "—"}</p>
                      <p>新值：{JSON.stringify(value.to) ?? "—"}</p>
                    </div>
                  )}
                />
              )}
              {role === "owner" && !current.data.builtin && (
                <form className="stack" onSubmit={save}>
                  <Field label="追加配置版本 JSON">
                    <textarea
                      rows={12}
                      value={
                        edit || JSON.stringify(current.data.config, null, 2)
                      }
                      onChange={(e) => setEdit(e.target.value)}
                    />
                  </Field>
                  <button className="btn primary" disabled={busy}>
                    {busy ? "保存中…" : "保存为新版本"}
                  </button>
                </form>
              )}
              {notice && <Notice>{notice}</Notice>}
            </>
          )}
        </Panel>
      )}
    </main>
  );
}

function CapabilityPage() {
  const { project, params } = useWorkbench();
  const [search, setSearch] = useState(
    params.get("kind") ?? params.get("id") ?? "",
  );
  const catalog = useRead<{ capabilities: Capability[] }>(
    projectPath(project, "agent-capabilities"),
  );
  const grants = useRead<{ grants: Grant[] }>(
    projectPath(project, "agent-capability-grants"),
  );
  const health = useRead<HealthResponse & { deployment_providers?:DeploymentProvider[] }>(
    projectPath(project, "agent-capabilities/health"),
  );
  const rows = (catalog.data?.capabilities ?? []).filter((item) =>
    `${item.key} ${item.description}`
      .toLowerCase()
      .includes(search.toLowerCase()),
  );
  const healthByKey = new Map(
    (health.data?.capabilities ?? []).map((item) => [item.key, item]),
  );
  return (
    <main className="stack">
      <PageHeader
        title="能力中心"
        subtitle="注册信息、运行健康和项目成员授权是不同信息。此目录不授予权限；owner 使用既有管理界面维护授权。"
      />
      <CapabilityStatus suppliedHealth={health} />
      <Panel title="注册能力">
        <Field label="查找能力">
          <input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="按名称或说明筛选"
          />
        </Field>
        <PageError error={catalog.error || grants.error || health.error} />
        <CardList
          items={rows}
          keyOf={(item) => item.key}
          render={(item) => {
            const h = healthByKey.get(item.key);
            const matching = (grants.data?.grants ?? []).filter(
              (g) => g.key === item.key,
            );
            return (
              <>
                <div className="toolbar">
                  <b>{item.key}</b>
                  <Badge tone={item.enabled ? "success" : "warning"}>
                    {item.enabled ? "已登记启用" : "已停用"}
                  </Badge>
                  <Badge>{h ? `健康：${h.state}` : "健康状态未知"}</Badge>
                </div>
                <p>{item.description}</p>
                <p className="muted">
                  实现：{item.implementation} · 来源：{item.source} · 依赖：
                  {item.dependencies.join("、") || "无"}
                </p>
                <p className="muted">
                  权限标签：{item.permissions.join("、") || "无"} · SHA-256：
                  {item.integrity_sha256}
                </p>
                <details>
                  <summary>授权记录</summary>
                  {matching.length ? (
                    matching.map((g) => (
                      <p key={`${g.actor}-${g.key}`}>
                        {g.actor} · {g.enabled ? "已授权" : "未授权"} · 代次{" "}
                        {g.generation} · {g.changed_at}
                      </p>
                    ))
                  ) : (
                    <p>没有当前可见的授权记录；非 owner 只查看自己的记录。</p>
                  )}
                </details>
              </>
            );
          }}
        />
      </Panel>
      <Panel title="部署 Provider">
        {health.data?.deployment_providers?.length ? (
          <CardList items={health.data.deployment_providers} keyOf={(item)=>item.provider} render={(item)=>(
            <><div className="toolbar"><b>{item.provider} / {item.model}</b><Badge>{item.status||"状态未知"}</Badge></div><p className="muted">协议：{item.protocol||"未知"}</p></>
          )}/>
        ) : <p className="muted">部署 Provider 状态未知或未提供。</p>}
      </Panel>
      <CapabilityReleaseWorkbench key={project} />
      <SkillReleaseWorkbench key={project} />
    </main>
  );
}

function ExecutionPage() {
  const { project, role, params } = useWorkbench();
  const routed = params.get("id") ?? "";
  const [selection, setSelection] = useState({ route: routed, id: routed });
  const selected=selection.route===routed ? selection.id : routed;
  const setSelected=(id:string)=>setSelection({route:routed,id});
  const [after, setAfter] = useState("");
  const [filter, setFilter] = useState("");
  const artifactParam = params.get("artifact") ?? "";
  const versionParam = params.get("version") ?? "";
  const digestParam = params.get("expected") ?? "";
  const [artifactID, setArtifactID] = useState(/^[1-9]\d*$/.test(artifactParam) ? artifactParam : "");
  const [version, setVersion] = useState(/^[1-9]\d*$/.test(versionParam) ? versionParam : "1");
  const [expected, setExpected] = useState(/^[0-9a-f]{64}$/.test(digestParam) ? digestParam : "");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const { api } = useWorkbench();
  const environment = useRead<{
    adapter: string;
    tool: string;
    tool_version: string;
    digest: string;
    runtime_os: string;
    arch: string;
    cpu_count: number;
    slots: number;
    conditions: Record<string, unknown>;
    current_health: string;
  }>(projectPath(project, "execution-environment"));
  const artifacts = useRead<Page<Artifact> | Artifact[]>(
    `${projectPath(project, "artifacts")}?limit=100`,
  );
  const artifactRows = asPage(artifacts.data).items;
  const listPath = useMemo(
    () =>
      `${projectPath(project, "executions")}?limit=50${filter ? `&state=${q(filter)}` : ""}${after ? `&after=${q(after)}` : ""}`,
    [project, filter, after],
  );
  const list = useRead<Page<ExecutionRow> | ExecutionRow[]>(listPath);
  const page = asPage(list.data);
  const detail = useRead<ExecutionDetail>(
    selected ? projectPath(project, `executions/${q(selected)}`) : null,
  );
  const canSubmit = role === "owner" || role === "editor";
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (
      !canSubmit ||
      !artifactID ||
      environment.data?.current_health !== "ready"
    ) {
      setNotice("请核对项目角色、制品和本机环境状态。");
      return;
    }
    setBusy(true);
    setNotice("");
    try {
      const result = await api.post<{ id: ID }>(
        projectPath(project, "executions"),
        {
          request_key: `checksum-${Date.now()}`,
          artifact_id: BigInt(artifactID),
          artifact_version: Number(version),
          ...(expected ? { expected_sha256: expected } : {}),
          pace_ms: 0,
          timeout_ms: 30000,
        },
      );
      setSelected(String(result.id));
      setNotice("校验请求已接纳；刷新详情查看执行结果。");
    } catch (e) {
      setNotice(
        e instanceof Error ? e.message : "请求失败；确认独立执行授权后重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <main className="stack">
      <PageHeader
        title="执行中心"
        subtitle="查看固定验证的运行、收据和证据出处，或提交已有授权的制品校验。"
      />
      <ResearchRunDiagnostics key={project+":"+params.get("researchRun")}/>
      {selected && selected===routed && params.get("receipt")==="research" && <ResearchReceiptDetails key={project+":"+selected} id={selected}/>}
      <Panel title="本机环境">
        <PageError error={environment.error} />
        {environment.data && (
          <dl className="record-list">
            <dt>状态</dt>
            <dd>
              <Badge>{environment.data.current_health}</Badge>
            </dd>
            <dt>固定工具</dt>
            <dd>
              {environment.data.adapter} · {environment.data.tool} v
              {environment.data.tool_version}
            </dd>
            <dt>工具摘要</dt>
            <dd>
              <code>{environment.data.digest}</code>
            </dd>
            <dt>运行平台</dt>
            <dd>
              {environment.data.runtime_os} / {environment.data.arch}
            </dd>
            <dt>CPU / 并发槽</dt>
            <dd>
              {environment.data.cpu_count} / {environment.data.slots}
            </dd>
          </dl>
        )}
      </Panel>
      <Panel title="请求固定制品校验">
        <PageError error={artifacts.error} />
        <form className="stack" onSubmit={submit}>
          <div className="grid2">
            <Field label="制品">
              <select
                required
                value={artifactID}
                onChange={(e) => {
                  const found = artifactRows.find(
                    (a) => String(a.id) === e.target.value,
                  );
                  setArtifactID(e.target.value);
                  if (found) setVersion(String(found.version));
                }}
              >
                <option value="">选择制品</option>
                {artifactRows.map((a) => (
                  <option key={String(a.id)} value={a.id}>
                    #{a.id} · {a.name} · 最新 v{a.version}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="固定版本">
              <input
                type="number"
                required
                min="1"
                value={version}
                onChange={(e) => setVersion(e.target.value)}
              />
            </Field>
            <Field label="期望摘要（可选）">
              <input
                value={expected}
                onChange={(e) => setExpected(e.target.value)}
                placeholder="64 位小写 SHA-256"
              />
            </Field>
          </div>
          {!canSubmit && <Notice>只读角色不能提交执行。</Notice>}
          <p className="muted">
            服务端在接收请求时检查独立执行授权。当前接口仅支持设置授权，页面无法预读个人授权状态。
          </p>
          {notice && <Notice>{notice}</Notice>}
          <button
            className="btn primary"
            disabled={
              !canSubmit ||
              !artifactID ||
              environment.data?.current_health !== "ready" ||
              busy
            }
          >
            请求校验
          </button>
        </form>
      </Panel>
      <Panel
        title="执行记录"
        action={
          <Field label="状态筛选">
            <select
              value={filter}
              onChange={(e) => {
                setFilter(e.target.value);
                setAfter("");
              }}
            >
              <option value="">所有状态</option>
              {[
                "queued",
                "running",
                "succeeded",
                "failed",
                "cancelled",
                "revoked",
                "timed_out",
                "interrupted",
              ].map((s) => (
                <option key={s} value={s}>
                  {titleStatus(s)}
                </option>
              ))}
            </select>
          </Field>
        }
      >
        <PageError error={list.error} />
        <CardList
          items={page.items}
          keyOf={(x) => String(x.id)}
          render={(item) => (
            <button
              className="record"
              onClick={() => setSelected(String(item.id))}
            >
              执行 #{item.id} · 制品 #{item.artifact_id} v
              {item.artifact_version} · {titleStatus(item.state)} ·{" "}
              {item.submitted_at}
            </button>
          )}
        />
        <Pager after={after} next={page.next_after} onChange={setAfter} />
        {selected && (
          <div>
            <h3>执行详情 #{selected}</h3>
            <Button onClick={detail.reload}>刷新详情</Button>
            <PageError error={detail.error} />
            {detail.data && (
              <dl className="record-list">
                <dt>状态</dt>
                <dd>
                  <Badge>{titleStatus(detail.data.state)}</Badge>
                </dd>
                <dt>制品版本</dt>
                <dd>
                  #{detail.data.artifact_id} v{detail.data.artifact_version}
                </dd>
                <dt>原因</dt>
                <dd>{detail.data.reason || "—"}</dd>
                <dt>退出码</dt>
                <dd>{detail.data.exit_code ?? "—"}</dd>
                <dt>标准输出</dt>
                <dd>
                  <pre className="source-text">{detail.data.stdout || "—"}</pre>
                </dd>
                <dt>错误输出</dt>
                <dd>
                  <pre className="source-text">{detail.data.stderr || "—"}</pre>
                </dd>
                <dt>环境</dt>
                <dd>
                  {detail.data.environment?.tool} ·{" "}
                  {detail.data.environment?.tool_version} ·{" "}
                  {detail.data.environment?.runtime_os}/
                  {detail.data.environment?.arch}
                </dd>
              </dl>
            )}
          </div>
        )}
      </Panel>
    </main>
  );
}

function WorkflowPage() {
  const { navigate, params } = useWorkbench();
  const [after, setAfter] = useState("");
  const [filter, setFilter] = useState("");
  const path = `/workflow-catalog?limit=50${filter ? `&domain=${q(filter)}` : ""}${after ? `&after=${q(after)}` : ""}`;
  const result = useRead<Page<Workflow> | Workflow[]>(path);
  const page = asPage(result.data);
  const detail = useRead<Workflow>(
    params.get("id") && params.get("version")
      ? `/workflow-catalog/${q(params.get("id")!)}/versions/${q(params.get("version")!)}`
      : null,
  );
  return (
    <main className="stack">
      <PageHeader
        title="工作流目录"
        subtitle="按固定版本运行文档核对，或查看内置档案预设和规划目录。"
      />
      <CorePanel view="workflow"/>
      <Panel
        title="服务端目录：内置预设与现有预览"
        action={
          <Field label="领域">
            <select
              value={filter}
              onChange={(e) => {
                setFilter(e.target.value);
                setAfter("");
              }}
            >
              <option value="">全部领域</option>
              {[
                "general-archives",
                "evidence-governance",
                "software-documentation",
                "domain-archives",
              ].map((x) => (
                <option key={x}>{x}</option>
              ))}
            </select>
          </Field>
        }
      >
        <PageError error={result.error} />
        <CardList
          items={page.items}
          keyOf={(w) => `${w.id}:${w.version}`}
          render={(w) => (
            <div className="stack" data-workflow-availability={w.availability}>
              <div className="toolbar">
                <b>{w.title}</b>
                <span>
                  {w.key} v{w.version}
                </span>
                <Badge
                  tone={w.availability === "available" ? "success" : "warning"}
                >
                  {w.availability}
                </Badge>
              </div>
              <div className="toolbar">
                <Badge>{w.implementation}</Badge>
                <Badge>{w.verification}</Badge>
                <Badge>{w.mode}</Badge>
                <Badge>{w.domain}</Badge>
              </div>
              <p>
                输入：
                {w.profile
                  ? `内置预设 ${w.profile.profile} v${w.profile.version}`
                  : "无（仅描述性预览）"}{" "}
                · 输出：
                {w.implementation === "implemented"
                  ? "档案分析草稿"
                  : "仅展示 Schema"}
              </p>
              <details>
                <summary>查看输入/输出形状</summary>
                <h4>输入</h4>
                <JsonView value={w.input_schema} />
                <h4>输出</h4>
                <JsonView value={w.output_schema} />
              </details>
              {w.profile &&
                w.implementation === "implemented" &&
                w.availability === "available" && (
                  <Button
                    primary
                    onClick={() =>
                      navigate("agent", {
                        profile: w.profile!.profile,
                        version: String(w.profile!.version),
                      })
                    }
                  >
                    在档案会话中选择此预设
                  </Button>
                )}
            </div>
          )}
        />
        <Pager after={after} next={page.next_after} onChange={setAfter} />
      </Panel>
      {detail.data && (
        <Panel
          title={`${detail.data.title} v${detail.data.version} 的固定目录详情`}
        >
          <PageError error={detail.error} />
          <p>
            {detail.data.domain} · {detail.data.implementation} ·{" "}
            {detail.data.verification} · {detail.data.availability}
          </p>
          <details>
            <summary>查看固定版本输入/输出形状</summary>
            <JsonView
              value={{
                input: detail.data.input_schema,
                output: detail.data.output_schema,
              }}
            />
          </details>
        </Panel>
      )}
      <Panel title="前端路线图：描述性占位，无启动服务">
        <p className="muted">
          以下内容仅为本阶段界面规划，不来自后端目录，也不会提交给启动 API。
        </p>
        <CardList
          items={plannedWorkflows}
          keyOf={(w) => w.key}
          render={(w) => (
            <div className="stack" data-workflow-availability={w.availability}>
              <div className="toolbar">
                <b>{w.title}</b>
                <Badge>{w.phase}</Badge>
                <Badge>
                  {w.implementation} · {w.availability}
                </Badge>
                <Badge>{w.domain}</Badge>
              </div>
              <p>{w.description}</p>
              <details>
                <summary>查看规划的输入/输出形状</summary>
                <h4>输入</h4>
                <JsonView value={w.input_schema} />
                <h4>输出</h4>
                <JsonView value={w.output_schema} />
              </details>
            </div>
          )}
        />
      </Panel>
    </main>
  );
}

function TaskPage() {
  const { api, project, role, params } = useWorkbench();
  const [after, setAfter] = useState("");
  const [filter, setFilter] = useState("");
  const [materialID, setMaterialID] = useState("");
  const [selected, setSelected] = useState(params.get("id") ?? "");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const listPath = `${projectPath(project, "jobs")}?limit=50${filter ? `&state=${q(filter)}` : ""}${after ? `&after=${q(after)}` : ""}`;
  const list = useRead<Page<Job> | Job[]>(listPath);
  const page = asPage(list.data);
  const materials = useRead<Page<Material> | Material[]>(
    `${projectPath(project, "materials")}?limit=100`,
  );
  const detail = useRead<Job>(
    selected ? projectPath(project, `jobs/${q(selected)}`) : null,
  );
  const canWrite = role === "editor" || role === "owner";
  async function create(event: FormEvent) {
    event.preventDefault();
    if (!canWrite || !materialID) return;
    setBusy(true);
    try {
      const response = await api.post<{ id: ID }>(
        projectPath(project, "jobs"),
        { material_id: BigInt(materialID) },
      );
      setSelected(String(response.id));
      setAfter("");
      setNotice(`已为材料 #${materialID} 创建工作单元 #${response.id}。`);
      list.reload();
    } catch (e) {
      setNotice(
        e instanceof Error ? e.message : "创建失败。请刷新材料和权限后重试。",
      );
    } finally {
      setBusy(false);
    }
  }
  async function transition(action: "cancel" | "block" | "resume" | "retry") {
    if (!detail.data) return;
    setBusy(true);
    try {
      await api.post(
        projectPath(project, `jobs/${q(detail.data.id)}/${action}`),
        { revision: detail.data.revision },
      );
      setNotice(`已提交“${action}”；请刷新工作单元状态。`);
      detail.reload();
      list.reload();
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "状态已变化，刷新后重试。");
    } finally {
      setBusy(false);
    }
  }
  return (
    <main className="stack">
      <PageHeader
        title="任务中心"
        subtitle="工作单元通过明确选择的项目材料创建。调度使用既有模拟流程，不代表专业审查或执行结果。"
      />
      <Panel title="按材料创建工作单元">
        <PageError error={materials.error} />
        <form className="toolbar" onSubmit={create}>
          <Field label="材料">
            <select
              required
              value={materialID}
              onChange={(e) => setMaterialID(e.target.value)}
            >
              <option value="">选择材料</option>
              {asPage(materials.data).items.map((m) => (
                <option key={String(m.id)} value={m.id}>
                  #{m.id} · {m.name}
                </option>
              ))}
            </select>
          </Field>
          <button
            className="btn primary"
            disabled={!canWrite || busy || !materialID}
          >
            创建任务
          </button>
        </form>
        {!canWrite && <Notice>只读角色不能创建工作单元。</Notice>}
        {notice && <Notice>{notice}</Notice>}
      </Panel>
      <Panel
        title="工作单元"
        action={
          <Field label="状态筛选">
            <select
              value={filter}
              onChange={(e) => {
                setFilter(e.target.value);
                setAfter("");
              }}
            >
              <option value="">全部状态</option>
              {[
                "queued",
                "running",
                "succeeded",
                "failed",
                "cancelled",
                "blocked",
              ].map((x) => (
                <option key={x} value={x}>
                  {titleStatus(x)}
                </option>
              ))}
            </select>
          </Field>
        }
      >
        <PageError error={list.error} />
        <CardList
          items={page.items}
          keyOf={(j) => String(j.id)}
          render={(j) => (
            <button
              className="record"
              onClick={() => setSelected(String(j.id))}
            >
              工作单元 #{j.id} · 材料 #{j.material_id} · {titleStatus(j.state)}{" "}
              · attempt {j.attempt} · revision {j.revision}
            </button>
          )}
        />
        <Pager after={after} next={page.next_after} onChange={setAfter} />
        {selected && (
          <div>
            <h3>工作单元详情 #{selected}</h3>
            <Button onClick={detail.reload}>刷新详情</Button>
            <PageError error={detail.error} />
            {detail.data && (
              <>
                <dl className="record-list">
                  <dt>状态</dt>
                  <dd>
                    <Badge>{titleStatus(detail.data.state)}</Badge>
                  </dd>
                  <dt>材料</dt>
                  <dd>#{detail.data.material_id}</dd>
                  <dt>尝试次数</dt>
                  <dd>{detail.data.attempt}</dd>
                  <dt>revision</dt>
                  <dd>{detail.data.revision}</dd>
                  <dt>模拟结果</dt>
                  <dd>
                    <code>{detail.data.result || "—"}</code>
                  </dd>
                </dl>
                <div className="toolbar">
                  {detail.data.state === "queued" && (
                    <Button
                      disabled={busy}
                      onClick={() => void transition("cancel")}
                    >
                      取消
                    </Button>
                  )}
                  {detail.data.state === "running" && (
                    <Button
                      disabled={busy}
                      onClick={() => void transition("block")}
                    >
                      阻塞
                    </Button>
                  )}
                  {detail.data.state === "blocked" && (
                    <Button
                      disabled={busy}
                      onClick={() => void transition("resume")}
                    >
                      恢复
                    </Button>
                  )}
                  {["failed", "cancelled"].includes(detail.data.state) && (
                    <Button
                      disabled={busy}
                      onClick={() => void transition("retry")}
                    >
                      重试
                    </Button>
                  )}
                </div>
              </>
            )}
          </div>
        )}
      </Panel>
    </main>
  );
}

export default function ArchivePages() {
  const { page, project, params } = useWorkbench();
  switch (page) {
    case "agent":
      return <SessionPage />;
    case "prompt":
      return <PromptPage />;
    case "context":
      return <ContextPage />;
    case "capabilities":
      return <CapabilityPage />;
    case "executions":
      return <ExecutionPage key={project+":"+params.get("artifact")+":"+params.get("version")+":"+params.get("expected")} />;
    case "workflows":
      return <WorkflowPage />;
    case "tasks":
      return <TaskPage />;
    default:
      return <Empty>未知档案页。</Empty>;
  }
}
