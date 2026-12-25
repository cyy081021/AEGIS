import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { selectedMaterials, selectedSourceArchive, type SelectedInput } from "./commissionSelection";

export type LocalCheckOption = {
  ref: string;
  label: string;
  input_hint: string;
  program_sha256: string;
};

// Only client-entered fields and version pins. This is never a run record
// and never stores an original document, a credential or a server response.
export type CommissionObjectMode = "materials" | "source_archive";
export type RedTeamMissionMode = "" | "vuln_research" | "specialized_audit" | "comprehensive_redteam";
export type TeamWorkersDraft = {
  docsLogic: string;
  sourceStatic: string;
  dynamicHttp: string;
  verifier?: string;
  staticMicro?: string;
  dynamicMicro?: string;
};

export type CommissionDraft = {
  goal: string;
  scope: string;
  objectMode?: CommissionObjectMode;
  workerManifest?: string;
  teamMode?: boolean;
  parallelMode?: boolean;
  maxConcurrent?: string;
  missionMode?: RedTeamMissionMode;
  requireVerifier?: boolean;
  probeUrl?: string;
  teamWorkers?: TeamWorkersDraft;
  selection: SelectedInput[];
  includeOriginals: boolean;
  localCheck?: Pick<LocalCheckOption, "ref" | "label" | "program_sha256"> & {
    configuration: string;
    invalidated?: boolean;
  };
  manifest: string;
  costBudget: string;
  calls: string;
  executions: string;
  wall: string;
  busy: boolean;
  unconfirmed: string;
  error: string;
};

export function editCommissionDraft(draft: CommissionDraft, patch: Partial<CommissionDraft>): CommissionDraft {
  const changedScope = (patch.goal !== undefined && patch.goal !== draft.goal) ||
    (patch.scope !== undefined && patch.scope !== draft.scope) ||
    (patch.selection !== undefined && patch.selection !== draft.selection) ||
    (patch.manifest !== undefined && patch.manifest !== draft.manifest) ||
    (patch.objectMode !== undefined && patch.objectMode !== draft.objectMode) ||
    (patch.workerManifest !== undefined && patch.workerManifest !== draft.workerManifest) ||
    (patch.teamMode !== undefined && patch.teamMode !== draft.teamMode) ||
    (patch.probeUrl !== undefined && patch.probeUrl !== draft.probeUrl) ||
    (patch.teamWorkers !== undefined && patch.teamWorkers !== draft.teamWorkers) ||
    (patch.unconfirmed === "" && Boolean(draft.unconfirmed));
  return { ...draft, error: "", ...patch, ...(changedScope ? { localCheck: undefined } : {}) };
}

export function localCheckNeedsReview(draft: CommissionDraft, option: LocalCheckOption | undefined, configuration: string) {
  const check = draft.localCheck;
  return Boolean(check && (check.invalidated || !option || check.ref !== option.ref ||
    check.program_sha256 !== option.program_sha256 || check.configuration !== configuration));
}

export function commissionRequest(draft: CommissionDraft, key: string) {
  const source = draft.objectMode === "source_archive";
  const archive = selectedSourceArchive(draft.selection);
  const teamFallback = draft.teamWorkers?.docsLogic || draft.teamWorkers?.sourceStatic || draft.teamWorkers?.dynamicHttp;
  const sourceWorkerManifest = source && draft.teamMode && teamFallback ? teamFallback : draft.workerManifest;
  const maxConc = draft.maxConcurrent && /^[1-4]$/.test(draft.maxConcurrent) ? Number(draft.maxConcurrent) : undefined;
  const mission = source && draft.teamMode && draft.missionMode
    ? { mode: draft.missionMode, require_verifier: Boolean(draft.requireVerifier) }
    : undefined;
  return {
    request_key: key,
    goal: draft.goal.trim(),
    authorization_scope: draft.scope.trim(),
    materials: source ? [] : selectedMaterials(draft.selection),
    ...(source && archive ? { source_archive: archive } : {}),
    ...(source && sourceWorkerManifest ? { specialist_manifest_id: BigInt(sourceWorkerManifest) } : {}),
    ...(source && draft.teamMode ? {
      team_mode: true, probe_url: (draft.probeUrl ?? "").trim(),
      ...(draft.parallelMode ? { parallel_mode: true, ...(maxConc ? { max_concurrent: maxConc } : {}) } : {}),
      ...(mission ? { mission } : {}),
      ...(draft.teamWorkers ? {
        team_workers: {
          docs_logic: draft.teamWorkers.docsLogic ? BigInt(draft.teamWorkers.docsLogic) : undefined,
          source_static: draft.teamWorkers.sourceStatic ? BigInt(draft.teamWorkers.sourceStatic) : undefined,
          dynamic_http: draft.teamWorkers.dynamicHttp ? BigInt(draft.teamWorkers.dynamicHttp) : undefined,
          verifier: draft.teamWorkers.verifier ? BigInt(draft.teamWorkers.verifier) : undefined,
          static_micro: draft.teamWorkers.staticMicro ? BigInt(draft.teamWorkers.staticMicro) : undefined,
          dynamic_micro: draft.teamWorkers.dynamicMicro ? BigInt(draft.teamWorkers.dynamicMicro) : undefined,
        },
      } : {}),
    } : {}),
    ...(!source && draft.includeOriginals ? { include_originals: true } : {}),
    ...(!source && draft.localCheck ? { local_check_ref: draft.localCheck.ref } : {}),
    manifest_id: draft.manifest ? BigInt(draft.manifest) : undefined,
    cost_budget: draft.costBudget === "" ? undefined : draft.costBudget,
    budget: {
      ...(draft.calls === "" ? {} : { max_model_calls: Number(draft.calls) }),
      ...(draft.executions === "" ? {} : { max_executions: Number(draft.executions) }),
      wall_seconds: Number(draft.wall),
    },
  };
}

const DraftContext = createContext<{
  draft: CommissionDraft | null;
  save: (draft: CommissionDraft | null) => void;
} | null>(null);

// The parent keys this scope by identity, project and role. A route change
// can keep an edit, while logout or a scope change unmounts it completely.
export function CommissionDraftScope({ children }: { children: ReactNode }) {
  const [draft, save] = useState<CommissionDraft | null>(null);
  const editing = draft !== null;
  useEffect(() => {
    if (!editing) return;
    const warn = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = true;
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [editing]);
  return <DraftContext.Provider value={{ draft, save }}>{children}</DraftContext.Provider>;
}

export function useCommissionDraft() {
  const state = useContext(DraftContext);
  if (!state) throw new Error("缺少研究委托编辑区");
  return state;
}
