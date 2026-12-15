import { useState, type FormEvent } from "react";
import {
  Activity,
  ArrowRight,
  ArrowUpRight,
  Check,
  ChevronRight,
  Database,
  FileStack,
  Folder,
  FolderPlus,
  Layers3,
  ListChecks,
  Plus,
  RefreshCw,
  ShieldCheck,
  SquareTerminal,
  Waypoints,
} from "lucide-react";
import {
  Badge,
  Empty,
  PageHeader,
  Panel,
  Pager,
  useRead,
  useWorkbench,
  type Project,
  type RowPage,
} from "./shared";
import type { AuditEvent } from "./events";
import { CapabilityStatus } from "./CapabilityManagement";
import { CommissionHistory } from "./CommissionHistory";
import { canReadRuns } from "./useResearchRecord";

const roleName: Record<string, string> = {
  owner: "负责人",
  editor: "编辑者",
  viewer: "只读成员",
};
const titles: Record<string, string> = {
  "project.create": "建立项目",
  "material.create": "登记材料",
  "job.enqueue": "提交工作单元",
  "agent.session.succeeded": "会话完成",
  "artifact.create": "登记制品",
};
function actionName(key: string) {
  return titles[key] ?? key;
}
function clock(date: string) {
  return new Intl.DateTimeFormat("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(new Date(date));
}
function Metric({
  path,
  label,
  Icon,
  page,
}: {
  path: string;
  label: string;
  Icon: typeof Folder;
  page: string;
}) {
  const { project, navigate } = useWorkbench();
  const data = useRead<RowPage<unknown>>(
    project ? "/projects/" + project + "/" + path + "?limit=100" : null,
  );
  const count = data.data
    ? String(data.data.items.length) + (data.data.next_after == null ? "" : "+")
    : "—";
  return (
    <button className="metric" onClick={() => navigate(page)}>
      <span className="metric-icon">
        <Icon size={18} />
      </span>
      <span>{label}</span>
      <strong>{count}</strong>
      <ArrowUpRight className="metric-arrow" size={15} />
      {data.error && <small>{data.error}</small>}
    </button>
  );
}
function ActivityChart({ rows }: { rows: AuditEvent[] }) {
  const [days, set] = useState(1);
  const now = Date.now(),
    windowMs = days * 86400000;
  const buckets = Array.from({ length: 12 }, () => 0);
  for (const row of rows) {
    const i = Math.floor(
      ((Date.parse(row.recorded_at) - now + windowMs) / windowMs) * 12,
    );
    if (i >= 0 && i < 12) buckets[i]++;
  }
  const max = Math.max(4, ...buckets);
  const dots = buckets.map((n, i) => [i * 49 + 8, 112 - (92 * n) / max]);
  const path = dots.map((p, i) => (i ? "L" : "M") + p.join(" ")).join(" ");
  return (
    <Panel
      title="档案活动"
      action={
        <div className="seg">
          {[
            [1, "24 小时"],
            [7, "7 天"],
          ].map(([n, t]) => (
            <button
              key={n}
              aria-pressed={days === n}
              onClick={() => set(Number(n))}
            >
              {t}
            </button>
          ))}
        </div>
      }
    >
      <div className="chart-info">
        <strong>{buckets.reduce((a, b) => a + b, 0)}</strong>
        <span>条审计事件</span>
        <span className="chart-legend">
          <i />
          项目活动
        </span>
      </div>
      <svg
        className="chart"
        viewBox="0 0 555 130"
        preserveAspectRatio="none"
        role="img"
        aria-label={
          "最近 " + days + " 天项目事件分布，各时段数量 " + buckets.join("、")
        }
      >
        <defs>
          <linearGradient id="fill" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" stopColor="#cc663b" stopOpacity=".24" />
            <stop offset="1" stopColor="#cc663b" stopOpacity=".02" />
          </linearGradient>
        </defs>
        {[20, 51, 81, 112].map((y) => (
          <line
            key={y}
            x1="0"
            x2="555"
            y1={y}
            y2={y}
            stroke="#d9ded9"
            strokeDasharray="3 4"
          />
        ))}
        <path d={path + " L547 115 L8 115 Z"} fill="url(#fill)" />
        <path
          d={path}
          stroke="#b95832"
          strokeWidth="2.5"
          fill="none"
          vectorEffect="non-scaling-stroke"
        />
        {dots.map(([x, y], i) => (
          <circle key={i} cx={x} cy={y} r="3" fill="white" stroke="#b95832">
            <title>{buckets[i]} 条事件</title>
          </circle>
        ))}
      </svg>
      <div className="axis">
        <span>{days === 1 ? "24 小时前" : "7 天前"}</span>
        <span>基于最近 100 条项目事件</span>
        <span>现在</span>
      </div>
    </Panel>
  );
}
function EventList({ rows }: { rows: AuditEvent[] }) {
  return rows.length ? (
    <ol className="timeline">
      {rows.map((e) => (
        <li key={e.id} data-event-id={String(e.id)}>
          <i />
          <div>
            <strong>{actionName(e.action)}</strong>
            <small>
              {e.actor} · 对象 #{String(e.object_id)}
            </small>
          </div>
          <time>{clock(e.recorded_at)}</time>
        </li>
      ))}
    </ol>
  ) : (
    <Empty>尚无审计事件</Empty>
  );
}
export function Dashboard({
  current,
  feed,
  projects,
  choose,
}: {
  current?: Project;
  feed: AuditEvent[];
  projects: Project[];
  choose: (id: string, page?: string) => void;
}) {
  const { navigate } = useWorkbench();
  const canCommission = Boolean(current && canReadRuns(current.my_role));
  return (
    <>
      <PageHeader
        title="研究总览"
        subtitle={
          current
            ? "查看项目中的研究记录、材料和审计活动。"
            : "创建或选择项目，开始整理研究档案。"
        }
        action={
          <div className="toolbar">
            {canCommission && <button className="primary" onClick={() => navigate("research-commission")}>
              <Plus size={16} />新建研究委托
            </button>}
            <button className={canCommission ? undefined : "primary"} onClick={() => navigate("workspace", { new: "1" })}>
              <Plus size={16} />新建项目
            </button>
          </div>
        }
      />
      <div className="project-banner">
        <div className="banner-mark">
          <Waypoints size={29} />
        </div>
        <div>
          <small>当前研究项目</small>
          <h2>{current?.name ?? "尚未选择项目"}</h2>
        </div>
        <div className="banner-tail">
          <span>{roleName[current?.my_role ?? ""] ?? "—"}</span>
          <button className="ghost" onClick={() => navigate("workspace")}>
            项目空间 <ArrowUpRight size={15} />
          </button>
        </div>
      </div>
      {canCommission && <CommissionHistory recent />}
      <div className="metrics">
        <Metric
          path="materials"
          label="研究材料"
          Icon={FileStack}
          page="materials"
        />
        <Metric path="jobs" label="工作单元" Icon={ListChecks} page="tasks" />
        <Metric
          path="agent-sessions"
          label="档案会话"
          Icon={SquareTerminal}
          page="agent"
        />
        <Metric
          path="findings"
          label="研究发现"
          Icon={ShieldCheck}
          page="findings"
        />
      </div>
      <div className="dashboard-grid">
        <ActivityChart rows={feed} />
        <Panel
          title="工作区项目"
          action={
            <button className="link-btn" onClick={() => navigate("workspace")}>
              全部
              <ArrowRight size={14} />
            </button>
          }
        >
          {projects.slice(0, 4).map((p) => (
            <button
              className="project-line"
              key={p.id}
              onClick={() => choose(String(p.id), "workspace")}
            >
              <span className="project-glyph">
                <Folder size={17} />
              </span>
              <div>
                <strong>{p.name}</strong>
                <small>
                  PRJ-{String(p.id).padStart(4, "0")} · {roleName[p.my_role]}
                </small>
              </div>
              <ChevronRight size={15} />
            </button>
          ))}
          {!projects.length && <Empty>暂无可见项目</Empty>}
        </Panel>
      </div>
      <Panel
        title="最近事件"
        action={
          <button className="link-btn" onClick={() => navigate("events")}>
            事件时间线
            <ArrowRight size={14} />
          </button>
        }
      >
        <EventList rows={feed.slice(0, 5)} />
      </Panel>
    </>
  );
}
export function Workspace({
  projects,
  choose,
  reload,
}: {
  projects: Project[];
  choose: (id: string, page?: string) => void;
  reload: () => Promise<void>;
}) {
  const { api, params, project, navigate } = useWorkbench();
  const [creating, open] = useState(params.has("new")),
    [name, set] = useState(""),
    [error, fail] = useState(""),
    [busy, working] = useState(false);
  async function create(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    working(true);
    fail("");
    try {
      const v = await api.post<{ id: string | number }>("/projects", {
        name: name.trim(),
      });
      await reload();
      set("");
      open(false);
      choose(String(v.id), "workspace");
    } catch (e) {
      fail((e as Error).message);
    } finally {
      working(false);
    }
  }
  return (
    <>
      <PageHeader
        title="项目空间"
        subtitle="选择项目，查看当前角色和所属研究档案。"
        action={
          <button className="primary" onClick={() => open(true)}>
            <FolderPlus size={16} />
            新建项目
          </button>
        }
      />
      {creating && (
        <Panel title="建立研究项目">
          <form onSubmit={create} className="toolbar">
            <label>
              项目名称
              <input
                value={name}
                onChange={(e) => set(e.target.value)}
                maxLength={200}
                required
                autoFocus
              />
            </label>
            <button className="primary" disabled={busy || !name.trim()}>
              创建项目
            </button>
            <button type="button" onClick={() => open(false)}>
              取消
            </button>
          </form>
          {error && (
            <p role="alert" className="notice error">
              {error}
            </p>
          )}
        </Panel>
      )}
      <div className="project-cards">
        {projects.map((p) => (
          <article
            className={
              "project-card " + (project === String(p.id) ? "current" : "")
            }
            key={p.id}
          >
            <div>
              <span className="project-glyph">
                <Folder size={21} />
              </span>
              <Badge>{roleName[p.my_role]}</Badge>
            </div>
            <small>PRJ-{String(p.id).padStart(4, "0")}</small>
            <h2>{p.name}</h2>
            <button
              className="link-btn"
              onClick={() => choose(String(p.id), "dashboard")}
            >
              打开项目
              <ArrowRight size={15} />
            </button>
          </article>
        ))}
      </div>
      {!projects.length && <Empty>当前身份还没有项目。</Empty>}
      {project && (
        <Panel title="当前项目入口">
          <div className="quick-links">
            {[
              ["materials", "材料与制品"],
              ["assets", "资产图谱"],
              ["findings", "发现与证据"],
              ["reviews", "独立复核"],
            ].map(([id, title]) => (
              <button key={id} onClick={() => navigate(id)}>
                {title}
                <ArrowUpRight size={15} />
              </button>
            ))}
          </div>
        </Panel>
      )}
    </>
  );
}
export function Timeline({ status }: { status: string }) {
  const { project } = useWorkbench();
  const [after, set] = useState(""),
    [action, filter] = useState(""),
    [applied, apply] = useState("");
  const { data, error, loading, reload } = useRead<RowPage<AuditEvent>>(
    "/projects/" +
      project +
      "/events?sort=-id&limit=25" +
      (after ? "&after=" + after : "") +
      (applied ? "&action=" + encodeURIComponent(applied) : ""),
  );
  return (
    <>
      <PageHeader
        title="事件时间线"
        subtitle="按提交顺序查看项目审计。重新连接后从已应用的事件游标继续。"
        action={<Badge tone="green">{status}</Badge>}
      />
      <Panel
        title="项目审计"
        action={
          <button aria-label="刷新事件" onClick={reload}>
            <RefreshCw size={15} />
          </button>
        }
      >
        <form
          className="toolbar"
          onSubmit={(e) => {
            e.preventDefault();
            apply(action.trim());
            set("");
          }}
        >
          <label>
            事件类型
            <input
              placeholder="精确 action"
              value={action}
              onChange={(e) => filter(e.target.value)}
            />
          </label>
          <button>筛选</button>
        </form>
        {error ? (
          <p role="alert">{error}</p>
        ) : loading && !data ? (
          <p>正在读取…</p>
        ) : (
          <EventList rows={data?.items ?? []} />
        )}
        <Pager after={after} next={data?.next_after} onChange={set} />
      </Panel>
    </>
  );
}
type Feature = {
  id: number;
  key: string;
  implementation: string;
  verification: string;
  mode: string;
  availability: string;
};
export function System({ actor }: { actor: string }) {
  const { project } = useWorkbench();
  const s = useRead<{
    service_version: string;
    api_version: string;
    schema_version: number;
    database: string;
    v040_endurance: string;
  }>("/system/status");
  const f = useRead<RowPage<Feature>>("/feature-status");
  return (
    <>
      <PageHeader
        title="系统中心"
        subtitle="本机部署、当前身份与功能可用性。"
      />
      <div className="metrics">
        {[
          [Database, "数据库", s.data?.database],
          [Layers3, "Schema", s.data?.schema_version],
          [ShieldCheck, "身份", actor],
          [Activity, "服务版本", s.data?.service_version],
        ].map(([I, label, value]) => {
          const Icon = I as typeof Database;
          return (
            <div className="metric" key={String(label)}>
              <span className="metric-icon">
                <Icon size={17} />
              </span>
              <span>{String(label)}</span>
              <strong>{String(value ?? "—")}</strong>
            </div>
          );
        })}
      </div>
      <Panel title="已登记功能">
        <p>
          API {s.data?.api_version} · 单机部署 · v0.4.0 长稳延期，人工签收待完成
        </p>
        {(s.error || f.error) && <p role="alert">{s.error || f.error}</p>}
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                {["功能", "实现", "验证", "模式", "实例可用性"].map((h) => (
                  <th key={h}>{h}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {f.data?.items.map((x) => (
                <tr key={x.id}>
                  <td>{x.key}</td>
                  <td>{x.implementation}</td>
                  <td>{x.verification}</td>
                  <td>{x.mode}</td>
                  <td>
                    <Badge>{x.availability}</Badge>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Panel>
      {project && <CapabilityStatus compact />}
    </>
  );
}
interface Measurement {
  route: string;
  concurrency: number;
  round: number;
  count: number;
  p50: number;
  p95: number;
  p99: number;
  rps: number;
}
declare const __QUERY_BENCHMARK__: Measurement[];
export function Benchmarks() {
  const [workers, set] = useState(1),
    [round, cycle] = useState(1);
  return (
    <>
      <PageHeader
        title="基准测试"
        subtitle="公开查询 API 的实测归档。数据来自本机 Go 服务与 PostgreSQL。"
      />
      <Panel
        title="公共查询 API"
        action={
          <Badge tone="green">
            <Check size={12} />
            已测量
          </Badge>
        }
      >
        <div className="toolbar">
          <label>
            并发
            <select value={workers} onChange={(e) => set(+e.target.value)}>
              <option>1</option>
              <option>4</option>
            </select>
          </label>
          <label>
            轮次
            <select value={round} onChange={(e) => cycle(+e.target.value)}>
              {[1, 2, 3].map((n) => (
                <option key={n}>{n}</option>
              ))}
            </select>
          </label>
          <small>每项 24 个请求 · 含鉴权与 JSON 解码</small>
        </div>
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                {["查询", "P50 · ms", "P95 · ms", "P99 · ms", "请求 / 秒"].map(
                  (h) => (
                    <th key={h}>{h}</th>
                  ),
                )}
              </tr>
            </thead>
            <tbody>
              {__QUERY_BENCHMARK__
                .filter((c) => c.concurrency === workers && c.round === round)
                .map((c) => (
                  <tr key={c.route}>
                    <td>{c.route}</td>
                    <td>{c.p50}</td>
                    <td>{c.p95}</td>
                    <td>{c.p99}</td>
                    <td>{c.rps}</td>
                  </tr>
                ))}
            </tbody>
          </table>
        </div>
      </Panel>
    </>
  );
}
