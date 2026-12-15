import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import {
  commissionRequest, editCommissionDraft, localCheckNeedsReview,
  type CommissionDraft, type LocalCheckOption,
} from "./CommissionDraft";
import ResearchCommission from "./ResearchCommission";
import { WorkbenchContext } from "./shared";
import { ApiClient } from "./api";

const form = vi.hoisted(() => ({ draft: null as CommissionDraft | null, presets: {} as object }));
vi.mock("./CommissionDraft", async (original) => ({
  ...await original<typeof import("./CommissionDraft")>(),
  useCommissionDraft: () => ({ draft: form.draft, save: vi.fn() }),
}));
vi.mock("./shared", async (original) => ({
  ...await original<typeof import("./shared")>(),
  useRead: () => ({ data: form.presets, loading: false, error: "", reload: vi.fn() }),
}));
vi.mock("./CommissionHistory", () => ({ CommissionHistory: () => null }));
vi.mock("./CommissionMaterials", () => ({ CommissionMaterials: () => null, useAttachmentIssue: () => "" }));

const option: LocalCheckOption = {
  ref: "opaque:ref/original", label: "示例校对", input_hint: "从列表选择一项匹配资料。",
  program_sha256: "a".repeat(64),
};
const manifest = { id: "3", version: 2, digest: "manifest-digest" };
const configuration = JSON.stringify(["3", "2", "manifest-digest", false, "", ""]);
const draft: CommissionDraft = {
  goal: " 核对数据 ", scope: " 选定资料 ", manifest: "3",
  selection: [{ kind: "artifact", key: "1/2", material: "1", artifact: "2", version: "4", label: "样本", sha256: "digest", bytes: 10 }],
  includeOriginals: false, costBudget: "", calls: "4", executions: "2", wall: "300",
  busy: false, unconfirmed: "", error: "",
};
const checked = editCommissionDraft(draft, { localCheck: { ...option, configuration } });

function render(current: CommissionDraft, available?: LocalCheckOption, model: Record<string, string> = {}) {
  form.draft = current;
  form.presets = {
    ready: true, local_check: available, manifests: [{ ...manifest, ...model }],
    database_ceilings: Object.fromEntries(["message_runes", "invocation_sources", "fixed_sources", "provider_request_bytes"]
      .map((key) => [key, { expected: 100, actual: 100, recognized: true, enforced: true }])),
    limits: { goal_runes: 100, scope_runes: 100, inputs: 5, max_model_calls: 8, max_executions: 8, wall_seconds: 600 },
  };
  return renderToStaticMarkup(<WorkbenchContext.Provider value={{
    api: new ApiClient(), actor: "editor", project: "1", role: "editor", page: "research-commission",
    params: new URLSearchParams(), epoch: 0, privateReadEpoch: 1, refresh: vi.fn(), navigate: vi.fn(),
  }}><ResearchCommission /></WorkbenchContext.Provider>);
}

describe("optional local data checking on a commission", () => {
  it("shows the verified deployment mode without inferring it from a cloud model name", () => {
    for (const [provider, model] of [["minimax", "MiniMax-M4"], ["deepseek", "deepseek-flash"]]) {
      const pin = { provider, model };
      expect(render(draft, undefined, { ...pin, reasoning_mode: "max" })).toContain(model + " · 推理 Max");
      expect(render(draft, undefined, pin)).not.toContain("推理 Max");
      const stale = render(draft, undefined, { ...pin, reasoning_mode: "max", blocker: "deployment_changed" });
      expect(stale).not.toContain("推理 Max");
      expect(stale).toContain("部署已变更");
      expect(stale).toMatch(/<option[^>]*disabled=""/);
    }
    expect(render(draft, undefined, {
      provider: "deepseek", model: "deepseek-flash", reasoning_mode: "disabled",
    })).toContain("deepseek-flash · 推理关闭");
  });

  it("offers the server label and input hint unchecked and posts the exact ref only after opt-in", () => {
    const view = render(draft, option);
    expect(view).toContain("允许本机数据校对 · 示例校对");
    expect(view).toContain(option.input_hint);
    expect(view).toMatch(/<input type="checkbox"\/?>/);
    expect(render(draft)).not.toContain("允许本机数据校对");
    expect(commissionRequest(draft, "request")).not.toHaveProperty("local_check_ref");
    expect(commissionRequest(checked, "request")).toHaveProperty("local_check_ref", option.ref);
  });

  it.each([{ goal: "新目标" }, { scope: "新范围" }, { selection: [] }, { manifest: "4" }])(
    "requires fresh opt-in when the consent context changes %o", (patch) => {
      expect(editCommissionDraft(checked, patch).localCheck).toBeUndefined();
    },
  );

  it("blocks new submissions when authorization disappears or the program or configuration changes", () => {
    const replaced = { ...option, program_sha256: "b".repeat(64), label: "另一个程序" };
    for (const available of [undefined, replaced]) {
      const view = render(checked, available);
      expect(view).toContain("允许本机数据校对 · 示例校对");
      expect(view).not.toContain("另一个程序");
      expect(view).toContain("请撤下原选择");
      expect(view).toMatch(/<button class="primary" disabled="">发起研究委托/);
    }
    expect(localCheckNeedsReview(checked, option, "new configuration")).toBe(true);
    const invalidated = { ...checked, localCheck: { ...checked.localCheck!, invalidated: true } };
    expect(localCheckNeedsReview(invalidated, option, configuration)).toBe(true);
    const cleared = editCommissionDraft(checked, { localCheck: undefined });
    expect(render(cleared, replaced)).not.toMatch(/<button class="primary" disabled="">发起研究委托/);
  });

  it("validates the two-call floor and sends blank limits as server defaults", () => {
    const view = render({ ...checked, calls: "1" }, option);
    expect(view).toContain("至少需要 2 次模型调用和 1 次执行");
    expect(view).toMatch(/<button class="primary" disabled="">发起研究委托/);
    const defaults = { ...checked, calls: "", executions: "" };
    expect(render(defaults, option)).not.toMatch(/<button class="primary" disabled="">发起研究委托/);
    expect(commissionRequest(defaults, "request").budget).toEqual({ wall_seconds: 300 });
    expect(render({ ...defaults, localCheck: undefined }, option)).toMatch(/<button class="primary" disabled="">发起研究委托/);
  });

  it("retries the unchanged request after an authorization change and resets consent on abandon", () => {
    const original = commissionRequest(checked, "original-key");
    const unconfirmed = editCommissionDraft(checked, { unconfirmed: "original-key", error: "未确认" });
    expect(render(unconfirmed)).toMatch(/<button class="primary">用原请求重试/);
    expect(commissionRequest(unconfirmed, unconfirmed.unconfirmed)).toEqual(original);
    const abandoned = editCommissionDraft(unconfirmed, { unconfirmed: "", includeOriginals: false });
    const next = commissionRequest(abandoned, "new-key");
    expect(next.request_key).toBe("new-key");
    expect(next).not.toHaveProperty("local_check_ref");
  });
});
