#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FRONTEND="$ROOT/frontend"
cd "$FRONTEND"

# Keep the generated spec out of src, including during concurrent typecheck,
# lint and ordinary npm test runs. The existing test-results directory is ignored.
mkdir -p test-results
scratch=$(mktemp -d "$FRONTEND/test-results/private-read.XXXXXXXX")
trap 'rm -rf -- "$scratch"' EXIT
cat > "$scratch/vite.config.mjs" <<'CONFIG'
import { fileURLToPath } from "node:url";
import base from "../../vite.config.mjs";
export default { ...base, root: fileURLToPath(new URL(".", import.meta.url)),
  test: { ...base.test, include: ["read.test.ts"] } };
CONFIG

cat > "$scratch/read.test.ts" <<'TEST'
import { afterEach, describe, expect, it, vi } from "vitest";

const hooks = vi.hoisted(() => ({
  context: null as unknown,
  slots: [] as unknown[],
  index: 0,
  deps: undefined as unknown[] | undefined,
  pendingEffect: null as null | (() => void | (() => void)),
  pendingDeps: undefined as unknown[] | undefined,
  cleanup: undefined as undefined | (() => void),
}));
vi.mock("react", async (importOriginal) => {
  const actual = await importOriginal<typeof import("react")>();
  return {
    ...actual,
    useContext: () => hooks.context,
    useState: (initial: unknown) => {
      const position = hooks.index++;
      if (!(position in hooks.slots)) hooks.slots[position] = initial;
      return [hooks.slots[position], (next: unknown) => {
        hooks.slots[position] = typeof next === "function"
          ? (next as (prior: unknown) => unknown)(hooks.slots[position])
          : next;
      }];
    },
    useCallback: (callback: unknown) => callback,
    useEffect: (effect: () => void | (() => void), deps: unknown[]) => {
      if (!hooks.deps || deps.length !== hooks.deps.length ||
          deps.some((value, i) => !Object.is(value, hooks.deps?.[i]))) {
        hooks.pendingEffect = effect;
        hooks.pendingDeps = deps;
      }
    },
  };
});

import { ApiClient, ApiError } from "../../src/api";
import { Pager, useRead, type State } from "../../src/shared";

afterEach(() => vi.unstubAllGlobals());

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((yes) => { resolve = yes; });
  return { promise, resolve };
}
const flush = async () => { await Promise.resolve(); await Promise.resolve(); };

describe("ApiClient error behavior", () => {
  it("notifies on denied status and preserves error code and reason", async () => {
    const denied = vi.fn();
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({
      ok: false, status: 403,
      json: async () => ({ code: "forbidden", reason: "membership_revoked" }),
    }));
    await expect(new ApiClient(denied).get("/projects/7/private"))
      .rejects.toMatchObject({ status: 403, code: "forbidden", reason: "membership_revoked" });
    expect(denied).toHaveBeenCalledExactlyOnceWith(403, "/projects/7/private");
  });

  it("falls back for non-JSON errors and rejects malformed paths before fetch", async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: false, status: 502, json: async () => { throw new Error("not JSON"); },
    });
    vi.stubGlobal("fetch", fetchMock);
    await expect(new ApiClient().get("/projects/7"))
      .rejects.toMatchObject({ status: 502, code: "unavailable", reason: undefined });
    await expect(new ApiClient().get("//invalid/path")).rejects.toThrow("无效 API 路径");
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("honors abort after an error response arrives", async () => {
    const controller = new AbortController();
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({
      ok: false, status: 401, json: async () => ({ code: "unauthorized" }),
    }));
    const pending = new ApiClient().get("/private", controller.signal);
    controller.abort();
    await expect(pending).rejects.toMatchObject({ name: "AbortError" });
  });
});

describe("useRead private access revalidation", () => {
  const first = deferred<{ value: string }>();
  const second = deferred<{ value: string }>();
  let signals: AbortSignal[];
  let state: State;

  function render(privateReadEpoch: number | null) {
    hooks.context = { ...state, privateReadEpoch };
    hooks.index = 0;
    hooks.pendingEffect = null;
    const result = useRead<{ value: string }>("/projects/7/private", "private");
    if (hooks.pendingEffect) {
      hooks.cleanup?.();
      const run = hooks.pendingEffect();
      hooks.cleanup = typeof run === "function" ? run : undefined;
      hooks.deps = hooks.pendingDeps;
    }
    return result;
  }

  it("hides a prior result on revoked epoch, ignores its late response, then reads under the new epoch", async () => {
    signals = [];
    hooks.deps = undefined;
    hooks.cleanup = undefined;
    hooks.pendingDeps = undefined;
    hooks.slots = [];
    const get = vi.fn((_path: string, signal: AbortSignal) => {
      signals.push(signal);
      return signals.length === 1 ? first.promise
        : signals.length === 2 ? second.promise : Promise.resolve({ value: "new-epoch-value" });
    });
    state = {
      api: { get } as unknown as ApiClient,
      actor: "owner", project: "7", role: "owner", page: "home",
      params: new URLSearchParams(), epoch: 0, privateReadEpoch: 1,
      refresh: () => {}, navigate: () => {},
    };

    render(1);
    first.resolve({ value: "authorized-old-value" });
    await flush();
    expect(render(1)).toMatchObject({ data: { value: "authorized-old-value" }, loading: false });

    render(1).reload();
    render(1); // A refresh starts an older-epoch read that will settle late.
    expect(get).toHaveBeenCalledTimes(2);

    const gated = render(null);
    expect(gated).toMatchObject({ data: null, loading: true });
    expect(gated.error).toContain("重新核验");
    expect(signals[1].aborted).toBe(true);
    expect(get).toHaveBeenCalledTimes(2);

    const newEpoch = render(2);
    expect(newEpoch).toMatchObject({ data: null, loading: true });
    expect(get).toHaveBeenCalledTimes(3);
    expect(signals[2].aborted).toBe(false);
    await flush();
    expect(render(2)).toMatchObject({ data: { value: "new-epoch-value" }, loading: false });
    // The old request resolves last. A stale update would displace even a
    // successfully rendered new-generation result.
    second.resolve({ value: "late-old-epoch-value" });
    await flush();
    expect(render(2)).toMatchObject({ data: { value: "new-epoch-value" }, loading: false });
  });
});

describe("Pager boundaries", () => {
  it("resets to the first page, preserves a large next cursor, and ignores absent next", () => {
    const onChange = vi.fn();
    const pageOne = Pager({ after: "", next: "9007199254740993", onChange });
    const [back, forward] = pageOne.props.children;
    expect(back.props.disabled).toBe(true);
    expect(forward.props.disabled).toBe(false);
    forward.props.onClick();
    expect(onChange.mock.calls).toEqual([["9007199254740993"]]);

    const last = Pager({ after: "8", next: null, onChange });
    const [backLast, forwardLast] = last.props.children;
    expect(backLast.props.disabled).toBe(false);
    expect(forwardLast.props.disabled).toBe(true);
    forwardLast.props.onClick();
    expect(onChange).toHaveBeenCalledTimes(1);
    backLast.props.onClick();
    expect(onChange).toHaveBeenLastCalledWith("");
  });
});

it("keeps ApiError typed as Error and supplies unknown-status fallback", () => {
  const error = new ApiError(418, "teapot");
  expect(error).toBeInstanceOf(Error);
  expect(error.message).toBe("读取失败");
});
TEST

./node_modules/.bin/vitest run --config "$scratch/vite.config.mjs"
