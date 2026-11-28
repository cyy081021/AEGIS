import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useId,
  useState,
  type ReactNode,
} from "react";
import { ChevronLeft, ChevronRight, FolderOpen } from "lucide-react";
import { ApiClient } from "./api";
import { stringify } from "./codec";

export interface Project {
  id: string | number;
  name: string;
  my_role: string;
}
export interface RowPage<T> {
  items: T[];
  next_after: number | string | null;
}
export interface State {
  api: ApiClient;
  actor: string;
  project: string;
  role: string;
  page: string;
  params: URLSearchParams;
  epoch: number;
  privateReadEpoch: number | null;
  refresh: () => void;
  navigate: (page: string, params?: Record<string, string>) => void;
}
export const WorkbenchContext = createContext<State | null>(null);
export function useWorkbench() {
  const s = useContext(WorkbenchContext);
  if (!s) throw new Error("缺少工作台上下文");
  return s;
}
export function useRead<T>(path: string | null, privacy: "project" | "private" = "project") {
  const { api, actor, project, role, epoch, privateReadEpoch } = useWorkbench();
  const visibility = privacy === "private"
    ? privateReadEpoch === null ? null : JSON.stringify([actor, project, role, privateReadEpoch])
    : "";
  const [revision, set] = useState(0);
  const reload = useCallback(() => set((x) => x + 1), []);
  const [result, update] = useState<{
    path: string | null;
    visibility: string | null;
    data: T | null;
    error: string;
    loading: boolean;
  }>({ path: null, visibility: null, data: null, error: "", loading: false });
  useEffect(() => {
    if (!path || visibility === null) return;
    const ac = new AbortController();
    update((prev) =>
      prev.path === path && prev.visibility === visibility
        ? { ...prev, error: "", loading: true }
        : { path, visibility, data: null, error: "", loading: true },
    );
    api
      .get<T>(path, ac.signal)
      .then((data) => {
        if (!ac.signal.aborted)
          update({ path, visibility, data, error: "", loading: false });
      })
      .catch((e) => {
        if (!ac.signal.aborted)
          update({
            path,
            visibility,
            data: null,
            error: e.message || "无法连接服务",
            loading: false,
          });
      });
    return () => ac.abort();
  }, [api, epoch, path, revision, visibility]);
  // Hide the previous authorized response on the render observing a revoked epoch,
  // including while a subsequent fetch is still outstanding or disconnected.
  if (path && visibility === null)
    return {data: null, error: "正在重新核验私有资料的访问权限", loading: true, reload};
  return result.path === path && result.visibility === visibility && path
    ? { ...result, reload }
    : { data: null, error: "", loading: Boolean(path), reload };
}
export function Panel({
  title,
  action,
  children,
}: {
  title?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
}) {
  const titleId = useId();
  return (
    <section className="panel" aria-labelledby={title ? titleId : undefined}>
      {(title || action) && (
        <header className="panel-head">
          {title && <h2 id={titleId}>{title}</h2>}
          {action}
        </header>
      )}
      {children}
    </section>
  );
}
export function PageHeader({
  title,
  subtitle,
  action,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <header className="page-head">
      <div>
        <h1>{title}</h1>
        {subtitle && <p>{subtitle}</p>}
      </div>
      {action}
    </header>
  );
}
export function Badge({
  children,
  tone = "neutral",
}: {
  children: ReactNode;
  tone?: string;
}) {
  return <span className={"badge " + tone}>{children}</span>;
}
export function Empty({ children }: { children?: ReactNode }) {
  return (
    <div className="empty">
      <FolderOpen size={23} />
      <span>{children ?? "暂无记录"}</span>
    </div>
  );
}
export function Pager({
  after,
  next,
  onChange,
}: {
  after: string;
  next: number | string | null | undefined;
  onChange: (s: string) => void;
}) {
  return (
    <div className="pager">
      <button disabled={!after || after === "0"} onClick={() => onChange("")}>
        <ChevronLeft size={14} />
        首页
      </button>
      <button
        disabled={next == null}
        onClick={() => next != null && onChange(String(next))}
      >
        下一页
        <ChevronRight size={14} />
      </button>
    </div>
  );
}
export function JsonView({ value }: { value: unknown }) {
  return (
    <pre className="json">
      {JSON.stringify(
        value,
        (_, v) => (typeof v === "bigint" ? v.toString() : v),
        2,
      ) ?? stringify(value)}
    </pre>
  );
}
