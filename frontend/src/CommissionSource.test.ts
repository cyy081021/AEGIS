import { describe, expect, it } from "vitest";
import { parse, stringify } from "./codec";
import { commissionRequest, editCommissionDraft, type CommissionDraft } from "./CommissionDraft";

const archive = {
  kind: "source_archive" as const, key: "7/11", material: "7", artifact: "11", version: "2",
  label: "源码快照", sha256: "a".repeat(64), bytes: 1234,
};

function draft(): CommissionDraft {
  return {
    goal: " 审阅固定源码快照 ", scope: " 只读分析 ", objectMode: "source_archive", workerManifest: "4",
    selection: [archive], includeOriginals: true, manifest: "3", costBudget: "5.00",
    calls: "6", executions: "3", wall: "300", busy: false, unconfirmed: "", error: "",
    localCheck: { ref: "old-check", label: "旧校对", program_sha256: "b".repeat(64), configuration: "old" },
  };
}

describe("source archive commission request", () => {
  it("sends one archive selector and a distinct worker manifest, never the whole ZIP as material", () => {
    const request = commissionRequest(draft(), "source-request");
    expect(parse(stringify(request))).toMatchObject({
      request_key: "source-request",
      goal: "审阅固定源码快照",
      authorization_scope: "只读分析",
      materials: [],
      source_archive: { material_id: 7, artifact_id: 11, version: 2 },
      specialist_manifest_id: 4,
      manifest_id: 3,
      budget: { max_model_calls: 6, max_executions: 3, wall_seconds: 300 },
    });
    expect(request).not.toHaveProperty("include_originals");
    expect(request).not.toHaveProperty("local_check_ref");
  });

  it("drops a prior local-check opt-in when the object mode or worker changes", () => {
    expect(editCommissionDraft(draft(), { objectMode: "materials" }).localCheck).toBeUndefined();
    expect(editCommissionDraft(draft(), { workerManifest: "5" }).localCheck).toBeUndefined();
  });

  it("sends the explicit team flag and probe URL only in team mode", () => {
    const team = { ...draft(), teamMode: true, probeUrl: "  http://127.0.0.1:8080/status  " };
    const request = commissionRequest(team, "team-request");
    expect(parse(stringify(request))).toMatchObject({
      team_mode: true,
      probe_url: "http://127.0.0.1:8080/status",
    });
    const single = commissionRequest({ ...team, teamMode: false }, "single-request");
    expect(single).not.toHaveProperty("team_mode");
    expect(single).not.toHaveProperty("probe_url");
  });

  it("can send one manifest per team role while keeping the fallback mode untouched", () => {
    const team = {
      ...draft(), teamMode: true, probeUrl: "http://127.0.0.1:8080/status",
      teamWorkers: { docsLogic: "5", sourceStatic: "6", dynamicHttp: "7" },
    };
    const request = commissionRequest(team, "team-roles");
    expect(parse(stringify(request))).toMatchObject({
      specialist_manifest_id: 5,
      team_workers: { docs_logic: 5, source_static: 6, dynamic_http: 7 },
    });
    const staleFallback = commissionRequest({ ...team, workerManifest: "3" }, "team-roles");
    expect(staleFallback.specialist_manifest_id).toBe(BigInt(5));
    const fallback = commissionRequest({ ...team, teamWorkers: undefined }, "team-fallback");
    expect(fallback).not.toHaveProperty("team_workers");
  });

  it("serializes mission profile, parallel mode, verifier and micro-workers when enabled", () => {
    const redteam: CommissionDraft = {
      ...draft(),
      teamMode: true,
      parallelMode: true,
      maxConcurrent: "4",
      missionMode: "comprehensive_redteam",
      requireVerifier: true,
      probeUrl: "http://127.0.0.1:18080/wp-json/",
      teamWorkers: {
        docsLogic: "5",
        sourceStatic: "6",
        dynamicHttp: "7",
        verifier: "8",
        staticMicro: "9",
        dynamicMicro: "10",
      },
    };
    const request = commissionRequest(redteam, "team-redteam");
    expect(parse(stringify(request))).toMatchObject({
      team_mode: true,
      parallel_mode: true,
      max_concurrent: 4,
      mission: { mode: "comprehensive_redteam", require_verifier: true },
      team_workers: {
        docs_logic: 5,
        source_static: 6,
        dynamic_http: 7,
        verifier: 8,
        static_micro: 9,
        dynamic_micro: 10,
      },
    });
  });

  it("keeps the ordinary material request shape when source mode is not selected", () => {
    const ordinary = {
      ...draft(), objectMode: "materials" as const, workerManifest: "", selection: [{
        kind: "body" as const, key: "1/body", material: "1",
        label: "手册", bytes: 20, sha256: "c".repeat(64),
      }], includeOriginals: false, localCheck: undefined,
    };
    const request = commissionRequest(ordinary, "ordinary-request");
    expect(request).not.toHaveProperty("source_archive");
    expect(request).not.toHaveProperty("specialist_manifest_id");
    expect(parse(stringify(request.materials))).toEqual([{ material_id: 1, inputs: [{ kind: "body" }] }]);
  });
});
