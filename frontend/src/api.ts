import { parse, stringify } from "./codec";
const messages: Record<number, string> = {
  400: "请求参数无效",
  401: "身份已失效，请重新连接",
  403: "当前身份没有权限",
  404: "当前范围内未找到记录",
  405: "请求方式不受支持",
  409: "记录状态已变化，请刷新",
  429: "资源容量已满",
  500: "服务处理失败",
  503: "服务暂时不可用",
};
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    public reason?: string,
  ) {
    super((messages[status] ?? "读取失败") + (reason ? " · " + reason : ""));
  }
}
export class ApiClient {
  constructor(
    private onDenied: (status: number, path: string) => void = () => {},
  ) {}
  private async request<T>(
    path: string,
    method: string,
    body?: unknown,
    signal?: AbortSignal,
  ): Promise<T> {
    if (!path.startsWith("/") || path.startsWith("//"))
      throw new Error("无效 API 路径");
    const response = await fetch("/v1" + path, {
      method,
      signal,
      cache: "no-store",
      credentials: "same-origin",
      headers: {
        "Content-Type":
          body instanceof Blob
            ? "application/octet-stream"
            : "application/json",
        "X-AEGIS-Workbench": "1",
      },
      body:
        body instanceof Blob
          ? body
          : body === undefined
            ? undefined
            : stringify(body),
    });
    if (!response.ok) {
      signal?.throwIfAborted();
      if (response.status === 401 || response.status === 403)
        this.onDenied(response.status, path);
      const problem: { code?: string; reason?: string } = await response
        .json()
        .catch(() => ({}));
      throw new ApiError(response.status, problem.code ?? "unavailable", problem.reason);
    }
    return response.status === 204
      ? (undefined as T)
      : parse<T>(await response.text());
  }
  get<T>(path: string, signal?: AbortSignal) {
    return this.request<T>(path, "GET", undefined, signal);
  }
  post<T>(path: string, body?: unknown) {
    return this.request<T>(path, "POST", body);
  }
  put<T>(path: string, body: unknown) {
    return this.request<T>(path, "PUT", body);
  }
  delete<T>(path: string, body: unknown) {
    return this.request<T>(path, "DELETE", body);
  }
}
export async function session(method: "POST" | "DELETE", token?: string) {
  const r = await fetch("/workbench/session", {
    method,
    headers: { "X-AEGIS-Workbench": "1", "Content-Type": "text/plain" },
    body: token,
    cache: "no-store",
  });
  if (!r.ok) throw new ApiError(r.status, "session");
  return method === "POST" ? ((await r.json()).actor as string) : "";
}
