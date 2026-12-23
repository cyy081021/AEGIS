import { useEffect, useRef } from "react";
import { useRead, useWorkbench } from "./shared";
import type { BudgetView } from "./CommissionResources";
import type { Brief } from "./ResearchReviewReads";

type ID = string | number;
const idPattern = /^[1-9]\d*$/;
export const canReadRuns = (role: string) => role === "editor" || role === "owner";

export function researchReadPaths(project: string, after: string, run: string) {
  const root = idPattern.test(project) ? "/projects/" + project + "/research-checks" : null;
  const detail = root && idPattern.test(run) ? root + "/" + run : null;
  return {
    list: root && (!after || idPattern.test(after)) ? root + "?" +
      new URLSearchParams(after ? { limit: "20", after } : { limit: "20" }).toString() : null,
    detail,
    brief: detail && detail + "/review-brief",
  };
}

export type Binding = { kind: string; role: string; id: ID; version: ID; sha256: string };
const active = new Set([
  "pending_model",
  "awaiting_model",
  "pending_work",
  "awaiting_work",
  "awaiting_workflow",
  "awaiting_execution",
  "cancelling",
]);

type Run = {
  id: ID;
  budget_view?: BudgetView;
  state: string;
  reason?: string;
  goal_label: string;
  revision: ID;
  deadline?: string;
  conversation_id?: ID;
  current_snapshot_id?: ID;
  plan: {
    context_presentation?: string;
    goal_id?: ID;
    goal_version?: ID;
    manifest_id?: ID;
    manifest_version?: ID;
    definition_id?: ID;
    definition_version?: ID;
    initial_snapshot_id?: ID;
    max_model_calls: number;
    max_executions: number;
    wall_seconds?: number;
    cost_budget?: string;
    tools?: {
      control: string; tool: string; version?: string; inputs?: Binding[];
      material_query?: { contract: string; archive: Binding };
    }[];
    specialists?: { name: string; manifest_id?: ID; manifest_version?: ID }[];
    corpus?: { name: string; artifact: Binding }[];
  };
  invocations: {
    id: ID;
    state: string;
    suggested_action?: string;
    rationale?: string;
    unresolved?: string[];
    judgment?: string;
    hypothesis?: string;
    source_indices?: number[];
    conditions?: string[];
  }[];
  actions: {
    ordinal: number;
    invocation_id: ID;
    capability: string;
    capability_version: string;
    control: string;
    state: string;
    admission?: string;
    execution_id?: ID;
    failure_category?: string;
    observation?: { observation_id: ID; artifact_version: number; label: string };
  }[];
};

export function matchingReview(run: Pick<Run, "id" | "revision" | "state"> | null, brief: Brief | null) {
  return run && brief?.contract_version === 1 &&
    String(brief.run.id) === String(run.id) &&
    String(brief.run.revision) === String(run.revision) &&
    brief.run.state === run.state ? brief : null;
}

export function isOlderReview(run: Pick<Run, "id" | "revision">, brief: Brief | null) {
  return brief?.contract_version === 1 && String(brief.run.id) === String(run.id) &&
    idPattern.test(String(run.revision)) && idPattern.test(String(brief.run.revision)) &&
    BigInt(brief.run.revision) < BigInt(run.revision);
}

// A review and a run are separate authorized reads. Neither the commission
// nor the workbench should offer the old report alongside a newer revision.
export function useResearchRecord(runID: string, withReview = true) {
  const { project, role } = useWorkbench();
  const allowed = canReadRuns(role);
  const { detail: base, brief: briefPath } = researchReadPaths(project, "", runID);
  const detail = useRead<Run>(allowed ? base : null, "private");
  const brief = useRead<Brief>(allowed && withReview ? briefPath : null, "private");
  const run = detail.data && String(detail.data.id) === runID ? detail.data : null;
  const snapshot = allowed && !brief.error && !detail.error ? matchingReview(run, brief.data) : null;
  const pending = Boolean(run && active.has(run.state));
  const reloadDetail = detail.reload;
  const reloadBrief = brief.reload;

  useEffect(() => {
    // A fixed interval can cancel each slow response before it arrives.
    if (!pending || detail.loading) return;
    const timer = window.setTimeout(() => {
      reloadDetail();
      if (withReview && !brief.loading) reloadBrief();
    }, withReview ? 2000 : 1000);
    return () => window.clearTimeout(timer);
  }, [pending, detail.loading, brief.loading, reloadDetail, reloadBrief, withReview]);

  // On a terminal run, wait for both reads. Reload only a proven older
  // revision, once. Leave failures and persistent mismatches visible.
  const refreshed = useRef("");
  useEffect(() => {
    if (!run || pending || snapshot) {
      refreshed.current = "";
      return;
    }
    if (!withReview || detail.loading || brief.loading || detail.error || brief.error ||
        !isOlderReview(run, brief.data)) return;
    const key = base + "/" + run.revision;
    if (refreshed.current === key) return;
    refreshed.current = key;
    reloadBrief();
  }, [base, withReview, pending, run, snapshot, detail.loading, detail.error, brief.loading, brief.error, brief.data, reloadBrief]);

  return { base, detail, brief, run, snapshot, pending, allowed };
}

export type ResearchRecord = ReturnType<typeof useResearchRecord>;
