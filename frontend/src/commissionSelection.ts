type ID = string | number;
type AttachmentVersion = { version: ID; filename?: string; sha256: string; byte_length: number };
export type AttachmentCheck = AttachmentVersion & { artifact_id: ID; material_id: ID; issue: string };
export type Attachment = {
  same_as_body?: boolean;
  artifact_id: ID;
  name: string;
  filename: string;
  latest_version: ID;
  versions: AttachmentVersion[];
};
export type MaterialView = {
  material_id: ID;
  contains_commission_brief?: boolean;
  name: string;
  body_bytes: number;
  body_sha256: string;
  attachments: Attachment[];
};

// Only explicit selections live here. Search results and pagination never
// decide which inputs the user has authorised.
export type SelectedInput = {
  key: string;
  material: string;
  commissionBrief?: boolean;
  label: string;
  bytes: number;
  sha256: string;
} & ({ kind: "body" } | { kind: "artifact"; artifact: string; version: string } |
  { kind: "source_archive"; artifact: string; version: string });

export function groupCommissionMaterials(items: MaterialView[]) {
  const ordinary: MaterialView[] = [];
  const related: MaterialView[] = [];
  for (const item of items) {
    (item.contains_commission_brief === true ? related : ordinary).push(item);
  }
  return { ordinary, related };
}

export function selectBody(item: MaterialView): SelectedInput {
  return {
    kind: "body", key: item.material_id + "/body", material: String(item.material_id),
    label: item.name + " · 正文", bytes: item.body_bytes, sha256: item.body_sha256,
    commissionBrief: item.contains_commission_brief === true,
  };
}

export function attachmentName(attachment: Attachment, version: ID) {
  const match = attachment.versions.find((v) => String(v.version) === String(version));
  // Older servers returned just one filename without a version. Do not label
  // an old edition with a different file's name.
  const filename = match?.filename || (attachment.versions.length === 1 ? attachment.filename : "");
  return filename && attachment.name !== filename ? attachment.name + "（" + filename + "）" : attachment.name;
}

export function selectAttachment(material: MaterialView, item: Attachment, version: ID): SelectedInput {
  const fixed = item.versions.find((v) => String(v.version) === String(version));
  if (!fixed) throw new Error("所选附件版本不在清单中，请重新选择。");
  return {
    kind: "artifact", key: material.material_id + "/" + item.artifact_id, material: String(material.material_id),
    artifact: String(item.artifact_id), version: String(fixed.version), bytes: fixed.byte_length, sha256: fixed.sha256,
    label: material.name + " · " + attachmentName(item, fixed.version),
    commissionBrief: material.contains_commission_brief === true,
  };
}

// A source archive is one explicit attachment version. Unlike an ordinary
// attachment, its bytes are validated as a ZIP only by the server at submit;
// it is never sent whole to the model.
export function selectSourceArchiveAttachment(material: MaterialView, item: Attachment, version: ID): SelectedInput {
  const fixed = item.versions.find((v) => String(v.version) === String(version));
  if (!fixed) throw new Error("所选附件版本不在清单中，请重新选择。");
  return {
    kind: "source_archive", key: material.material_id + "/" + item.artifact_id, material: String(material.material_id),
    artifact: String(item.artifact_id), version: String(fixed.version), bytes: fixed.byte_length, sha256: fixed.sha256,
    label: material.name + " · " + attachmentName(item, fixed.version),
    commissionBrief: material.contains_commission_brief === true,
  };
}

export function probeUrlIssue(value: string): string {
  const target = value.trim();
  if (!target) return "请填写动态验证目标的 HTTP(S) URL。";
  try {
    const parsed = new URL(target);
    if ((parsed.protocol !== "http:" && parsed.protocol !== "https:") || !parsed.hostname ||
        parsed.username || parsed.password) {
      return "动态验证目标需为有效的 http/https URL，且不能包含用户名或密码。";
    }
  } catch {
    return "动态验证目标需为有效的 http/https URL，且不能包含用户名或密码。";
  }
  return "";
}

export const textIssues: Record<string, string> = {
  commission_input_too_large: "所选正文或附件超过当前单份读取上限。请核对资料的字节数和版本。",
  commission_input_empty: "所选附件为空。请选择有内容的版本。",
  commission_input_not_text: "所选附件含非 UTF-8 内容或空字节。请改选可读的纯文本版本。原件未更改。",
  source_archive_mixed_inputs: "源码快照需单独使用。请切换研究对象或清空普通材料选择。",
  source_archive_not_found: "所选源码附件版本已不可用，请移除后重新选择。",
  source_archive_invalid: "所选附件未通过 ZIP 源码快照核对，请选择有效的源码归档。",
  source_archive_too_large: "源码快照超过当前 128 MiB 上限，请改用更小的归档或拆分范围。",
  source_archive_options_invalid: "源码快照模式不使用随附原文或本机校对。",
  source_worker_manifest_required: "源码研究还需要一项 Worker 研究配置。",
  source_worker_manifest_same: "Worker 研究配置需要与主研究配置不同。",
  source_archive_budget_insufficient: "源码研究至少需要 3 次模型调用和 1 次执行。",
  source_team_requires_source_archive: "三人协作团队只用于完整源码快照对象。",
  source_team_probe_url_invalid: "动态验证目标需为有效的 http/https URL，且不能包含用户名或密码。",
  source_team_budget_insufficient: "三人协作团队至少需要 8 次模型调用和 2 次执行。",
  source_team_probe_unavailable: "当前部署或项目尚未注册、匹配或授权 http-probe 工具；启用动态 Worker 前需要补齐该工具。",
  source_team_workers_invalid: "团队 Worker 配置编号无效；三个角色都需要可用的研究配置。",
  question_source_prompt_incompatible: "源码研究要求主研究配置和 Worker 配置使用兼容的问题提示契约（2–5 版）。请项目所有者发布匹配的研究配置后再选择。",
  unsupported_question_sources_contract: "当前研究配置不支持源码问题流程，请更换研究配置。",
};

export function checkedAttachmentIssue(input: SelectedInput, check: AttachmentCheck): string {
  if (input.kind !== "artifact" || String(check.material_id) !== input.material ||
      String(check.artifact_id) !== input.artifact || String(check.version) !== input.version ||
      check.sha256 !== input.sha256 || check.byte_length !== input.bytes) {
    return "核对结果与所选版本不一致，请移除后重新选择。";
  }
  if (check.issue === "") return "";
  return textIssues[check.issue] ?? "无法确认此版本可用，请移除后重新选择。";
}

export function inputSizeIssue(inputs: SelectedInput[], limit?: number) {
  for (const input of inputs) {
    if (input.kind === "source_archive") continue;
    const name = input.label + (input.kind === "artifact" ? " · v" + input.version : "");
    if (input.bytes === 0) return name + " 为空，请改选有内容的资料。";
    if (limit !== undefined && input.bytes > limit)
      return name + " 共 " + input.bytes + " 字节，超过当前单份上限 " + limit + " 字节。请改选版本或移除该项。";
  }
  return "";
}

export function updateSelection(inputs: SelectedInput[], key: string, next?: SelectedInput) {
  if (!next) return inputs.filter((entry) => entry.key !== key);
  if (!inputs.some((entry) => entry.key === key)) return [...inputs, next];
  return inputs.map((entry) => entry.key === key ? next : entry);
}

// ApiClient uses lossless-json. Never round a database identifier through Number.
export function selectedMaterials(inputs: SelectedInput[]) {
  type Input = { kind: "body" } | { kind: "artifact"; artifact_id: bigint; version: bigint };
  const groups = new Map<string, Input[]>();
  for (const choice of inputs) {
    if (choice.kind === "source_archive") continue;
    const group = groups.get(choice.material) ?? [];
    group.push(choice.kind === "body"
      ? { kind: "body" }
      : { kind: "artifact", artifact_id: BigInt(choice.artifact), version: BigInt(choice.version) });
    groups.set(choice.material, group);
  }
  return Array.from(groups, ([id, inputs]) => ({ material_id: BigInt(id), inputs }));
}

export function selectedSourceArchive(inputs: SelectedInput[]) {
  const archive = inputs.find((input) => input.kind === "source_archive");
  if (!archive || archive.kind !== "source_archive") return undefined;
  return { material_id: BigInt(archive.material), artifact_id: BigInt(archive.artifact), version: BigInt(archive.version) };
}
