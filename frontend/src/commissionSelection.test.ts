import { describe, expect, it } from "vitest";
import { parse, stringify } from "./codec";
import {
  attachmentName, checkedAttachmentIssue, groupCommissionMaterials, inputSizeIssue, probeUrlIssue,
  selectAttachment, selectBody, selectSourceArchiveAttachment, selectedMaterials, selectedSourceArchive, updateSelection,
  type Attachment, type MaterialView,
} from "./commissionSelection";

const artifact: Attachment = {
  artifact_id: "9007199254740995", name: "归档记录", filename: "新版.txt", latest_version: 2,
  versions: [
    { version: 1, sha256: "1".repeat(64), byte_length: 7, filename: "初稿.txt" },
    { version: 2, sha256: "2".repeat(64), byte_length: 70, filename: "新版.txt" },
  ],
};
const source: MaterialView = {
  material_id: "9007199254740993", name: "甲", body_bytes: 123, body_sha256: "a".repeat(64), attachments: [artifact],
};

describe("explicit commissioning selection", () => {
  it("accepts a text check only for the exact material, bytes and edition", () => {
    const chosen = selectAttachment(source, artifact, "1");
    const result = { ...artifact.versions[0], material_id: source.material_id, artifact_id: artifact.artifact_id, issue: "" };
    expect(checkedAttachmentIssue(chosen, result)).toBe("");
    expect(checkedAttachmentIssue(chosen, { ...result, issue: "commission_input_not_text" })).toContain("非 UTF-8");
    expect(checkedAttachmentIssue(chosen, { ...result, issue: "unknown" })).not.toBe("");
    for (const diff of [
      { version: 2 }, { artifact_id: "9007199254740994" }, { material_id: "9007199254740992" },
      { sha256: "a".repeat(64) }, { byte_length: 8 },
    ]) {
      expect(checkedAttachmentIssue(chosen, { ...result, ...diff })).toContain("与所选版本不一致");
    }
  });

  it("groups only the materials identified by the service, even when titles coincide", () => {
    const manual = { ...source, name: "research-commission:same-name" };
    const linked = { ...manual, material_id: 44, contains_commission_brief: true };
    const unlinked = { ...manual, material_id: 45, contains_commission_brief: false };
    expect(groupCommissionMaterials([manual, linked, unlinked])).toEqual({
      ordinary: [manual, unlinked], related: [linked],
    });
    expect(selectBody(manual).commissionBrief).toBe(false);
    expect(selectAttachment(unlinked, artifact, 1).commissionBrief).toBe(false);
  });

  it("keeps explicitly chosen linked materials through regrouping and omits the label from submit data", () => {
    const linked = { ...source, contains_commission_brief: true };
    const body = selectBody(linked);
    const first = selectAttachment(linked, artifact, 1);
    const latest = selectAttachment(linked, artifact, 2);
    const selection = updateSelection(updateSelection([], body.key, body), first.key, first);
    expect(groupCommissionMaterials([]).related).toEqual([]);
    expect(selection.map((item) => item.commissionBrief)).toEqual([true, true]);

    const updated = updateSelection(selection, first.key, latest);
    expect(updated.map((item) => item.commissionBrief)).toEqual([true, true]);
    expect(parse(stringify(selectedMaterials(updated)))).toEqual([{
      material_id: source.material_id,
      inputs: [{ kind: "body" }, { kind: "artifact", artifact_id: artifact.artifact_id, version: 2 }],
    }]);
  });

  it("applies the current reader's byte limit to the exact version, including hidden selections", () => {
    const first = selectAttachment(source, artifact, "1");
    const body = selectBody(source);
    expect(inputSizeIssue([first], 7)).toBe("");
    expect(inputSizeIssue([first], 6)).toContain("初稿.txt） · v1 共 7 字节");
    expect(inputSizeIssue([first, body], 122)).toContain("123 字节");
    expect(inputSizeIssue([body])).toBe("");
    expect(inputSizeIssue([{ ...first, bytes: 0 }], 7)).toContain("为空");
  });

  it("binds label, size, hash and submission to one version without rounding database identifiers", () => {
    const first = selectAttachment(source, artifact, "1");
    const second = selectAttachment(source, artifact, artifact.latest_version);
    const picked = updateSelection([selectBody(source), second], second.key, first);
    expect(picked).toHaveLength(2);
    expect(picked[1]).toMatchObject({
      label: "甲 · 归档记录（初稿.txt）", bytes: 7, sha256: "1".repeat(64), version: "1",
    });
    expect(parse(stringify(selectedMaterials(picked)))).toEqual([
      { material_id: source.material_id, inputs: [{kind: "body"}, {kind: "artifact", artifact_id: artifact.artifact_id, version: 1}] },
    ]);
    expect(stringify(selectedMaterials(picked))).toContain('"artifact_id":9007199254740995');
    expect(() => selectAttachment(source, artifact, 99)).toThrow("所选附件版本不在清单中");
  });

  it("removes a selection without referring to the current search results", () => {
    const first = selectBody(source);
    const second = selectBody({ ...source, material_id: 42, name: "乙" });
    const both = updateSelection([first], second.key, second);
    expect(both).toEqual([first, second]);
    const remaining = updateSelection(both, first.key);
    expect(remaining).toEqual([second]);
    expect(parse(stringify(selectedMaterials(remaining)))).toEqual([{ material_id: 42, inputs: [{ kind: "body" }] }]);
    expect(selectedMaterials(updateSelection(remaining, second.key))).toEqual([]);
  });

  it("keeps a source snapshot separate from ordinary material inputs", () => {
    const archive = selectSourceArchiveAttachment(source, artifact, "2");
    expect(archive).toMatchObject({
      kind: "source_archive", material: source.material_id, artifact: artifact.artifact_id,
      version: "2", bytes: 70, sha256: "2".repeat(64),
    });
    expect(selectedMaterials([archive])).toEqual([]);
    expect(selectedSourceArchive([archive])).toEqual({
      material_id: BigInt(source.material_id), artifact_id: BigInt(artifact.artifact_id), version: BigInt(2),
    });
    // The ordinary text reader's per-item byte cap does not classify a ZIP.
    expect(inputSizeIssue([archive], 7)).toBe("");
    expect(inputSizeIssue([selectAttachment(source, artifact, "2"), archive], 7)).toContain("70 字节");
    expect(parse(stringify(selectedSourceArchive([archive])))).toEqual({
      material_id: source.material_id, artifact_id: artifact.artifact_id, version: 2,
    });
  });

  it("accepts only explicit HTTP(S) probe URLs without credentials", () => {
    expect(probeUrlIssue("http://127.0.0.1:8080/status")).toBe("");
    expect(probeUrlIssue("https://example.test/status?x=1")).toBe("");
    expect(probeUrlIssue("ftp://example.test/status")).not.toBe("");
    expect(probeUrlIssue("http://user:pass@example.test/status")).not.toBe("");
    expect(probeUrlIssue("   ")).not.toBe("");
  });

  it("does not apply a newer filename to a version with no filename", () => {
    const versions = artifact.versions.map((v) => ({...v, filename: undefined}));
    expect(attachmentName({ ...artifact, versions }, 1)).toBe("归档记录");
    expect(attachmentName({ ...artifact, versions: [versions[1]] }, 2)).toBe("归档记录（新版.txt）");
  });
});
