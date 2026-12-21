import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { commissionRequest, type CommissionDraft } from "./CommissionDraft";
import ResearchCommission from "./ResearchCommission";
import { WorkbenchContext } from "./shared";
import { ApiClient } from "./api";

const form = vi.hoisted(() => ({
  draft: null as CommissionDraft | null,
  presets: {} as Record<string, unknown>,
  materials: [] as unknown[],
}));
vi.mock("./CommissionDraft", async (original) => ({
  ...await original<typeof import("./CommissionDraft")>(),
  useCommissionDraft: () => ({ draft: form.draft, save: vi.fn() }),
}));
vi.mock("./shared", async (original) => ({
  ...await original<typeof import("./shared")>(),
  useRead: () => ({ data: form.presets, loading: false, error: "", reload: vi.fn() }),
}));
vi.mock("./CommissionHistory", () => ({ CommissionHistory: () => null }));
vi.mock("./CommissionMaterials", async (original) => ({
  ...await original<typeof import("./CommissionMaterials")>(),
  CommissionMaterials: (props: { sourceArchive?: boolean }) => {
    form.materials = [props.sourceArchive ?? false];
    return <div>source-picker</div>;
  },
  useAttachmentIssue: () => "",
}));

const manifest = { id: "3", version: 2, digest: "manifest-digest", result_profile: "research-step",
  provider: "deepseek", model: "deepseek-flash", capability: "words@1" };
const worker = { ...manifest, id: "4", version: 1, digest: "worker-digest", model: "MiniMax-M4" };
const ceilings = Object.fromEntries(["message_runes", "invocation_sources", "fixed_sources", "provider_request_bytes"]
  .map((key) => [key, { expected: 100, actual: 100, recognized: true, enforced: true }]));

function draft(): CommissionDraft {
  return {
    goal: "查看固定源码快照", scope: "只读查询", objectMode: "source_archive", workerManifest: "4",
    selection: [{ kind: "source_archive", key: "7/11", material: "7", artifact: "11", version: "2",
      label: "源码快照", sha256: "a".repeat(64), bytes: 3_000_000 }],
    includeOriginals: true, manifest: "3", costBudget: "", calls: "4", executions: "2", wall: "300",
    busy: false, unconfirmed: "", error: "",
  };
}

function render(current: CommissionDraft) {
  form.draft = current;
  form.presets = {
    ready: true, manifests: [manifest, worker], database_ceilings: ceilings,
    limits: { goal_runes: 100, scope_runes: 100, inputs: 5, max_model_calls: 8, max_executions: 8, wall_seconds: 600 },
  };
  return renderToStaticMarkup(<WorkbenchContext.Provider value={{
    api: new ApiClient(), actor: "editor", project: "1", role: "editor", page: "research-commission",
    params: new URLSearchParams(), epoch: 0, privateReadEpoch: 1, refresh: vi.fn(), navigate: vi.fn(),
  }}><ResearchCommission /></WorkbenchContext.Provider>);
}

describe("source snapshot mode in the ordinary commission form", () => {
  it("shows the two pinned research roles and hides material-only consent controls", () => {
    const view = render(draft());
    expect(form.materials).toEqual([true]);
    expect(view).toContain("完整源码快照（ZIP 附件）");
    expect(view).toContain("源码 Worker 配置");
    expect(view).toContain("完整源码快照模式。");
    expect(view).not.toContain("允许本机数据校对");
    expect(view).not.toContain("把已选");
    expect(view).toMatch(/<button class="primary">发起研究委托/);
  });

  it("sends the source selector and the selected worker only", () => {
    const request = commissionRequest(draft(), "worker-source");
    expect(request.source_archive).toEqual({
      material_id: BigInt(7), artifact_id: BigInt(11), version: BigInt(2),
    });
    expect(request.specialist_manifest_id).toBe(BigInt(4));
    expect(request).not.toHaveProperty("include_originals");
  });

  it("exposes the optional three-worker team and its explicit target URL", () => {
    const withTeam: CommissionDraft = {
      ...draft(), teamMode: true, probeUrl: "http://127.0.0.1:8080/status", calls: "8", executions: "6",
    };
    const view = render(withTeam);
    expect(view).toContain("组建三人协作团队（资料、源码、动态 HTTP）");
    expect(view).toContain("三个角色各自使用的研究配置");
    expect(view).toContain("资料 Worker 配置");
    expect(view).toContain("源码 Worker 配置");
    expect(view).toContain("动态 Worker 配置");
    expect(view).toContain("动态验证目标（HTTP GET URL）");
    expect(view).toContain("只执行固定 GET");
    expect(view).toMatch(/<button class="primary">发起研究委托/);
  });

  it("requires a distinct worker configuration", () => {
    const same = { ...draft(), workerManifest: "3" };
    const view = render(same);
    expect(view).toContain("Worker 研究配置需要与主研究配置不同");
    expect(view).toMatch(/<button class="primary" disabled="">发起研究委托/);
  });

  it("shows prompt_profile_version and blocks incompatible prompts in source mode", () => {
    const incompatible = { ...manifest, id: "5", version: 1, prompt_profile_version: 1 };
    const compatible = { ...worker, id: "4", version: 1, prompt_profile_version: 5 };
    form.draft = { ...draft(), manifest: "5", workerManifest: "4" };
    form.presets = {
      ready: true, manifests: [incompatible, compatible], database_ceilings: ceilings,
      limits: { goal_runes: 100, scope_runes: 100, inputs: 5, max_model_calls: 8, max_executions: 8, wall_seconds: 600 },
    };
    const view = renderToStaticMarkup(<WorkbenchContext.Provider value={{
      api: new ApiClient(), actor: "editor", project: "1", role: "editor", page: "research-commission",
      params: new URLSearchParams(), epoch: 0, privateReadEpoch: 1, refresh: vi.fn(), navigate: vi.fn(),
    }}><ResearchCommission /></WorkbenchContext.Provider>);
    expect(view).toContain("提示 v1");
    expect(view).toContain("提示 v5");
    expect(view).toContain("不兼容源码模式");
    expect(view).toContain("仅普通材料");
    expect(view).toContain("兼容的问题提示契约（2–5 版）");
    expect(view).toMatch(/<button class="primary" disabled="">发起研究委托/);
  });
});
