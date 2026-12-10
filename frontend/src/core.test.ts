import { describe, it, expect, vi } from "vitest";
import { ApiClient } from "./api";
import { parse, stringify } from "./codec";
import { mergeEvents } from "./events";
import { pages } from "./navigation";
describe("public client contracts", () => {
  it("round-trips a PostgreSQL bigint without precision loss", () => {
    expect(parse<{ id: string }>('{"id":9007199254740993}').id).toBe(
      "9007199254740993",
    );
    expect(stringify({ id: 9007199254740993n })).toBe(
      '{"id":9007199254740993}',
    );
  });
  it("deduplicates replayed event IDs and retains the most recent 100", () => {
    const rows = Array.from({ length: 105 }, (_, i) => ({
      id: String(9007199254740993n + BigInt(i)),
      action: "x",
      actor: "a",
      object_id: 1,
      recorded_at: "",
    }));
    const result = mergeEvents(rows, rows.slice(50));
    expect(result).toHaveLength(100);
    expect(result[0].id).toBe(rows[104].id);
    expect(result[99].id).toBe(rows[5].id);
  });
  it("exposes 19 distinct deep-linkable destinations", () => {
    const ids = new Set(pages.map((p) => p.id));
    expect(ids.size).toBe(19);
    expect(ids.has("research-commission")).toBe(true);
  });
  it("does not invalidate a new session from the reply to an aborted read", async () => {
    let resolve!: (response: Response) => void;
    const promise = new Promise<Response>(done => { resolve = done; });
    vi.stubGlobal("fetch", vi.fn(() => promise));
    try {
      const denied = vi.fn();
      const controller = new AbortController();
      const old = new ApiClient(denied).get("/projects/1/workflow-runs/2/fixed-inputs", controller.signal);
      controller.abort();
      resolve(new Response('{"code":"unauthenticated"}', {status:401}));
      await expect(old).rejects.toMatchObject({name:"AbortError"});
      expect(denied).not.toHaveBeenCalled();
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
