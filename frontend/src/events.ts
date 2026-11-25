import { useEffect, useState } from "react";
import { ApiClient, ApiError } from "./api";
import type { RowPage } from "./shared";
export interface AuditEvent {
  id: number | string;
  actor: string;
  action: string;
  object_id: number | string;
  recorded_at: string;
}
const key = (actor: string, project: string) =>
  "aegis.cursor." + actor + "." + project;
export function forgetCursor(actor: string, project: string) {
  sessionStorage.removeItem(key(actor, project));
}
export function mergeEvents(
  old: AuditEvent[],
  rows: AuditEvent[],
): AuditEvent[] {
  const map = new Map([...old, ...rows].map((e) => [String(e.id), e]));
  return [...map.values()]
    .sort((a, b) => (BigInt(a.id) > BigInt(b.id) ? -1 : 1))
    .slice(0, 100);
}
export function useFeed(
  api: ApiClient,
  actor: string,
  project: string,
  changed: () => void,
  revoked: () => void,
) {
  const [feed, set] = useState<{
    scope: string;
    rows: AuditEvent[];
    status: string;
  }>({ scope: "", rows: [], status: "连接中" });
  const scope = key(actor, project);
  useEffect(() => {
    set({ scope, rows: [], status: project ? "连接中" : "未选择项目" });
    if (!project) return;
    const ac = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    let cursor = "";
    let delay = 1500;
    const base = "/projects/" + project + "/events";
    async function tick() {
      try {
        if (cursor === "") {
          const head = await api.get<{ last_event_id: string | number }>(
            base + "/head",
            ac.signal,
          );
          const previous = sessionStorage.getItem(scope);
          const first = await api.get<RowPage<AuditEvent>>(
            base + "?sort=-id&limit=100",
            ac.signal,
          );
          if (ac.signal.aborted) return;
          cursor =
            previous &&
            /^\d+$/.test(previous) &&
            BigInt(previous) <= BigInt(head.last_event_id)
              ? previous
              : String(head.last_event_id);
          set({ scope, rows: first.items, status: "已连接" });
          // Re-read project panels after establishing the cursor. A write can commit
          // between their first read and the head request.
          changed();
        }
        const batch = await api.get<RowPage<AuditEvent>>(
          base + "?limit=50&after=" + cursor,
          ac.signal,
        );
        if (ac.signal.aborted) return;
        if (batch.items.length) {
          cursor = String(batch.items[batch.items.length - 1].id);
          set((f) => ({
            scope,
            rows: mergeEvents(f.scope === scope ? f.rows : [], batch.items),
            status: "已连接",
          }));
          changed();
        } else
          set((f) =>
            f.scope === scope && f.status === "已连接"
              ? f
              : {
                  scope,
                  rows: f.scope === scope ? f.rows : [],
                  status: "已连接",
                },
          );
        sessionStorage.setItem(scope, cursor);
        delay = batch.next_after == null ? 1500 : 0;
      } catch (e) {
        if (ac.signal.aborted) return;
        if (e instanceof ApiError && (e.status === 401 || e.status === 403)) {
          forgetCursor(actor, project);
          revoked();
          return;
        }
        set((f) => ({
          scope,
          rows: f.scope === scope ? f.rows : [],
          status: "重连中",
        }));
        delay = Math.min(Math.max(delay, 1000) * 2, 10000);
      }
      if (!ac.signal.aborted) timer = setTimeout(tick, delay);
    }
    void tick();
    return () => {
      ac.abort();
      clearTimeout(timer);
    };
  }, [api, actor, project, scope, changed, revoked]);
  return feed.scope === scope
    ? feed
    : { scope, rows: [], status: project ? "连接中" : "未选择项目" };
}
