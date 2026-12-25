import { createRoot } from "react-dom/client";
import {
  useState,
  useEffect,
  useCallback,
  useMemo,
  useRef,
  Component,
  type ReactNode,
} from "react";
import {
  Shield,
  ArrowRight,
  ArrowUpRight,
  ChevronDown,
  ChevronRight,
  LogOut,
  Menu,
  PanelLeftClose,
  Radio,
  Layers3,
  LockKeyhole,
} from "lucide-react";
import { ApiClient, ApiError, session } from "./api";
import { sections, pages, projectPages } from "./navigation";
import { WorkbenchContext, Empty, type Project, type RowPage } from "./shared";
import { useFeed, forgetCursor, forgetAllCursors } from "./events";
import { Dashboard, Workspace, Timeline, System, Benchmarks } from "./overview";
import ResearchPages from "./research";
import ArchivePages from "./archive";
import ResearchWorkbench from "./ResearchWorkbench";
import ResearchCommission from "./ResearchCommission";
import { CommissionDraftScope } from "./CommissionDraft";
import "./style.css";

function route() {
  const [path, query = ""] = location.hash
    .slice(1)
    .replace(/^\//, "")
    .split("?");
  return { page: path || "dashboard", params: new URLSearchParams(query) };
}
function go(page: string, params: Record<string, string> = {}) {
  const query = new URLSearchParams(params).toString();
  location.hash = "/" + page + (query ? "?" + query : "");
}
function Logo() {
  return (
    <div className="brand">
      <span className="shield">
        <Shield size={32} strokeWidth={1.6} />
        <i />
      </span>
      <div>
        <strong>AEGIS</strong>
        <small>Research Workbench</small>
      </div>
    </div>
  );
}
function Login({
  success,
  initial,
}: {
  success: (actor: string) => void;
  initial: string;
}) {
  const [key, set] = useState(""),
    [error, setError] = useState(initial),
    [busy, working] = useState(false);
  return (
    <main className="login">
      <div className="login-art">
        <Logo />
        <div className="orbital">
          <span />
          <i />
          <b />
          <Shield size={76} strokeWidth={1} />
        </div>
        <div>
          <p className="eyebrow">RESEARCH WORKBENCH</p>
          <h1>研究工作台</h1>
          <p>项目档案、证据复核与运行记录</p>
        </div>
      </div>
      <div className="login-form">
        <div className="symbol">
          <LockKeyhole size={24} />
        </div>
        <h2>连接工作台</h2>
        <p>使用本机 AEGIS 身份访问已授权的项目。</p>
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            working(true);
            setError("");
            try {
              const a = await session("POST", key.trim());
              set("");
              success(a);
            } catch (e) {
              setError((e as Error).message);
            } finally {
              working(false);
            }
          }}
        >
          <label>
            访问令牌
            <input
              type="password"
              autoComplete="off"
              value={key}
              onChange={(e) => set(e.target.value)}
              required
              autoFocus
            />
          </label>
          {error && (
            <p role="alert" className="notice error">
              {error}
            </p>
          )}
          <button className="primary" disabled={busy || !key.trim()}>
            {busy ? "验证中…" : "连接"}
            <ArrowRight size={16} />
          </button>
        </form>
      </div>
    </main>
  );
}
class PageBoundary extends Component<
  { children: ReactNode },
  { failed: boolean }
> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    return this.state.failed ? (
      <div className="notice error" role="alert">
        页面读取异常。
        <button onClick={() => this.setState({ failed: false })}>重试</button>
      </div>
    ) : (
      this.props.children
    );
  }
}
function Application() {
  const [r, setRoute] = useState(route),
    [actor, identify] = useState<string | null>(null),
    [loginError, loginNote] = useState("");
  const [projects, setProjects] = useState<Project[]>([]),
    [scopeError, setScopeError] = useState(""),
    [ready, setReady] = useState(false);
  const [epoch, bump] = useState(0),
    [menu, showMenu] = useState(false);
  const readGeneration = useRef(0);
  const readAbort = useRef<AbortController | null>(null);
  const pollTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const invalidateProjectRead = useCallback(() => {
    readGeneration.current += 1;
    readAbort.current?.abort();
    readAbort.current = null;
    if (pollTimer.current !== null) {
      clearTimeout(pollTimer.current);
      pollTimer.current = null;
    }
  }, []);
  const knownRoles = useRef(new Map<string, string>());
  const update = useCallback(() => bump((n) => n + 1), []);
  const clear = useCallback(() => {
    invalidateProjectRead();
    knownRoles.current.clear();
    setProjects([]);
    setReady(false);
    identify("");
    setScopeError("");
    forgetAllCursors();
  }, [invalidateProjectRead]);
  const api = useMemo(
    () =>
      new ApiClient((status) => {
        if (status === 401) clear();
      }),
    [clear],
  );
  useEffect(() => {
    const fn = () => {
      setRoute(route());
      showMenu(false);
    };
    window.addEventListener("hashchange", fn);
    return () => window.removeEventListener("hashchange", fn);
  }, []);
  useEffect(() => {
    const ac = new AbortController();
    api
      .get<{ actor: string }>("/identity", ac.signal)
      .then((x) => identify(x.actor))
      .catch((e) => {
        if (!ac.signal.aborted) {
          if (!(e instanceof ApiError && e.status === 401))
            loginNote("无法连接服务，请检查本机后端。");
          identify("");
        }
      });
    return () => ac.abort();
  }, [api]);
  const list = useCallback(async () => {
    if (!actor) return;
    readAbort.current?.abort();
    const ac = new AbortController();
    readAbort.current = ac;
    const generation = ++readGeneration.current;
    try {
      const who = await api.get<{ actor: string }>("/identity", ac.signal);
      if (ac.signal.aborted || generation !== readGeneration.current) return;
      if (who.actor !== actor) {
        clear();
        identify(who.actor);
        return;
      }
      const result: Project[] = [];
      let after = "";
      do {
        const data = await api.get<RowPage<Project>>(
          "/projects?limit=100" + (after ? "&after=" + after : ""),
          ac.signal,
        );
        if (ac.signal.aborted || generation !== readGeneration.current) return;
        result.push(...data.items);
        after = data.next_after == null ? "" : String(data.next_after);
      } while (after && !ac.signal.aborted && generation === readGeneration.current);
      if (!ac.signal.aborted && generation === readGeneration.current) {
        const nextRoles = new Map(result.map((p) => [String(p.id), p.my_role]));
        for (const [id, role] of knownRoles.current)
          if (nextRoles.get(id) !== role) forgetCursor(actor, id);
        knownRoles.current = nextRoles;
        setProjects(result);
        setReady(true);
        setScopeError("");
      }
    } catch (e) {
      if (!ac.signal.aborted && generation === readGeneration.current) {
        setScopeError((e as Error).message);
      }
    } finally {
      if (readAbort.current === ac) {
        readAbort.current = null;
      }
    }
  }, [api, actor, clear]);
  useEffect(() => {
    if (!actor) return;
    let active = true;
    const scheduleNext = () => {
      if (!active) return;
      if (pollTimer.current !== null) clearTimeout(pollTimer.current);
      pollTimer.current = setTimeout(() => {
        pollTimer.current = null;
        void runCycle();
      }, 8000);
    };
    const runCycle = async () => {
      await list();
      scheduleNext();
    };
    void runCycle();
    return () => {
      active = false;
      invalidateProjectRead();
    };
  }, [actor, list, invalidateProjectRead]);
  const wanted = r.params.get("project");
  const current =
    projects.find((p) => String(p.id) === wanted) ??
    (!wanted ? projects[0] : undefined);
  const project = current ? String(current.id) : "";
  const revoked = useCallback(() => {
    if (!project || !actor) return;
    forgetCursor(actor, project);
    setProjects((prev) => prev.filter((p) => String(p.id) !== project));
    go("workspace");
    void list();
  }, [project, actor, list]);
  const feed = useFeed(api, actor ?? "", project, update, revoked);
  const navigate = useCallback(
    (page: string, params: Record<string, string> = {}) =>
      go(page, { ...(project ? { project } : {}), ...params }),
    [project],
  );
  const choice = (id: string, page = "dashboard") => go(page, { project: id });
  const logout = async () => {
    try {
      await session("DELETE");
      clear();
      go("dashboard");
    } catch {
      setScopeError("断开连接失败，请重试");
    }
  };
  if (actor === null)
    return (
      <div className="splash">
        <Logo />
      </div>
    );
  if (!actor)
    return (
      <Login
        initial={loginError}
        success={(a) => {
          identify(a);
          loginNote("");
        }}
      />
    );
  const meta = pages.find((p) => p.id === r.page);
  const group = sections.find((s) =>
    s.items.some((i) => i.id === r.page),
  )?.group;
  const ctx = {
    api,
    actor,
    project,
    role: current?.my_role ?? "",
    page: r.page,
    params: r.params,
    epoch,
    privateReadEpoch: feed.privateReadEpoch,
    refresh: update,
    navigate,
  };
  const render = () => {
    if (!meta)
      return (
        <Empty>
          找不到这个页面。
          <button onClick={() => navigate("dashboard")}>返回总览</button>
        </Empty>
      );
    if (!ready && !scopeError) return <Empty>正在读取项目权限…</Empty>;
    if (projectPages.has(r.page) && !current)
      return (
        <Empty>
          当前身份尚未选择可访问项目。
          <button onClick={() => go("workspace")}>打开项目空间</button>
        </Empty>
      );
    switch (r.page) {
      case "dashboard":
        return (
          <Dashboard
            current={current}
            feed={feed.rows}
            projects={projects}
            choose={choice}
          />
        );
      case "workspace":
        return <Workspace projects={projects} choose={choice} reload={list} />;
      case "research-workbench":
        return <ResearchWorkbench />;
      case "research-commission":
        return <ResearchCommission />;
      case "events":
        return <Timeline status={feed.status} />;
      case "system":
        return <System actor={actor} />;
      case "benchmark":
        return <Benchmarks />;
      case "assets":
      case "exploration":
      case "findings":
      case "reviews":
      case "materials":
        return <ResearchPages />;
      default:
        return <ArchivePages />;
    }
  };
  return (
    <WorkbenchContext.Provider value={ctx}>
      <div className="app">
        <a
          href="#content"
          className="skip"
          onClick={(e) => {
            e.preventDefault();
            document.getElementById("content")?.focus();
          }}
        >
          跳至正文
        </a>
        {menu && (
          <button
            className="scrim"
            aria-label="关闭导航"
            onClick={() => showMenu(false)}
          />
        )}
        <aside className={"rail " + (menu ? "opened" : "")}>
          <Logo />
          <button
            className="rail-close"
            aria-label="收起导航"
            onClick={() => showMenu(false)}
          >
            <PanelLeftClose size={18} />
          </button>
          <nav aria-label="工作台导航">
            {sections.map((section) => (
              <section key={section.group}>
                <h2>{section.group}</h2>
                {section.items.map((item) => (
                  <button
                    key={item.id}
                    className={
                      "nav-item " + (r.page === item.id ? "selected" : "")
                    }
                    aria-current={r.page === item.id ? "page" : undefined}
                    onClick={() => navigate(item.id)}
                  >
                    <item.icon size={16} />
                    <span>{item.zh}</span>
                    {r.page === item.id && <i />}
                  </button>
                ))}
              </section>
            ))}
          </nav>
          <div className="rail-foot">
            <Layers3 size={16} />
            <span>Workbench Preview</span>
            <small>0.6</small>
          </div>
        </aside>
        <div className="body">
          <header className="topbar">
            <button
              className="mobile-toggle"
              onClick={() => showMenu(true)}
              aria-label="打开导航"
            >
              <Menu size={19} />
            </button>
            <div className="crumb">
              工作台
              <ChevronRight size={13} />
              {group}
              <ChevronRight size={13} />
              <strong>{meta?.zh ?? "页面"}</strong>
            </div>
            <div className="top-actions">
              <span className="project-select">
                <Layers3 size={14} />
                <select
                  aria-label="当前项目"
                  value={project}
                  onChange={(e) => choice(e.target.value, r.page)}
                >
                  <option value="" disabled>
                    选择项目
                  </option>
                  {projects.map((p) => (
                    <option key={String(p.id)} value={String(p.id)}>
                      {p.name}
                    </option>
                  ))}
                </select>
                <ChevronDown size={13} />
              </span>
              <span className="avatar" title={actor}>
                {actor.slice(0, 1).toUpperCase()}
              </span>
              <span className="actor-name">{actor}</span>
              <button
                aria-label="断开连接"
                title="断开连接"
                onClick={() => void logout()}
              >
                <LogOut size={15} />
              </button>
            </div>
          </header>
          <main id="content" tabIndex={-1}>
            <div className="page-kicker">
              <span className="line" /> {meta?.en.toUpperCase() ?? "WORKBENCH"}
              <span className="feed-state">
                <Radio size={13} />
                {feed.status}
              </span>
            </div>
            {scopeError && (
              <p className="notice error" role="alert">
                {scopeError}
                <button onClick={() => void list()}>重新连接</button>
              </p>
            )}
            {wanted && !current && ready && (
              <p className="notice">
                此项目当前不可见。
                <button onClick={() => go("workspace")}>
                  选择可见项目 <ArrowUpRight size={13} />
                </button>
              </p>
            )}
            <CommissionDraftScope key={JSON.stringify([actor, project, current?.my_role])}>
              <PageBoundary key={JSON.stringify([r.page, r.params.get("id")])}>
                {render()}
              </PageBoundary>
            </CommissionDraftScope>
          </main>
        </div>
      </div>
    </WorkbenchContext.Provider>
  );
}
createRoot(document.getElementById("root")!).render(<Application />);
