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
} & ({ kind: "body" } | { kind: "artifact"; artifact: string; version: string });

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

export const textIssues: Record<string, string> = {
  commission_input_too_large: "所选正文或附件超过当前单份读取上限。请核对资料的字节数和版本。",
  commission_input_empty: "所选附件为空。请选择有内容的版本。",
  commission_input_not_text: "所选附件含非 UTF-8 内容或空字节。请改选可读的纯文本版本。原件未更改。",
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
    const group = groups.get(choice.material) ?? [];
    group.push(choice.kind === "body"
      ? { kind: "body" }
      : { kind: "artifact", artifact_id: BigInt(choice.artifact), version: BigInt(choice.version) });
    groups.set(choice.material, group);
  }
  return Array.from(groups, ([id, inputs]) => ({ material_id: BigInt(id), inputs }));
}
