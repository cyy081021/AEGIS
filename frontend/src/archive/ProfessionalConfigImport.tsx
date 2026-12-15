import { useId, useState, type FormEvent } from "react";
import { ProfessionalLibrary } from "./ProfessionalLibrary";
import {
  applyProfessionalProfile,
  professionalProfiles,
  validateNewProfileName,
} from "./professional-config";

type SavedProfile = {
  profile: string;
  version: number;
  builtin: boolean;
  config: Record<string, unknown>;
};

type Props = {
  profiles: SavedProfile[];
  onCreate: (
    profile: string,
    config: Record<string, unknown>,
  ) => Promise<void>;
};

export function ProfessionalConfigImport({ profiles, onCreate }: Props) {
  const fieldId = useId();
  const [baseId, setBaseId] = useState(() => {
    const item = profiles.find((candidate) => !candidate.builtin) ?? profiles[0];
    return item ? `${item.profile}@${item.version}` : "";
  });
  const [professionalKey, setProfessionalKey] = useState(
    "research-source-mechanism",
  );
  const [newName, setNewName] = useState("research-source-mechanism");
  const [preview, setPreview] = useState("");
  const [previewSource, setPreviewSource] = useState("");
  const [notice, setNotice] = useState("");
  const [noticeTone, setNoticeTone] = useState<"info" | "error" | "success">(
    "info",
  );
  const [busy, setBusy] = useState(false);

  const base = profiles.find(
    (item) => `${item.profile}@${item.version}` === baseId,
  );
  const selectedProfessional = professionalProfiles.find(
    (item) => item.key === professionalKey,
  );
  const existingNames = profiles.map((item) => item.profile);
  const nameError = validateNewProfileName(newName, existingNames);
  const previewIsCurrent =
    Boolean(base && preview) && previewSource === `${baseId}\n${professionalKey}`;

  function invalidatePreview(message: string) {
    if (preview) {
      setPreviewSource("");
      setNotice(message);
      setNoticeTone("info");
    }
  }

  function buildPreview() {
    if (!base || !selectedProfessional) {
      setNotice("请先选择基础配置和专业配置。");
      setNoticeTone("error");
      return;
    }
    try {
      const result = applyProfessionalProfile(base.config, professionalKey);
      setPreview(JSON.stringify(result, null, 2));
      setPreviewSource(`${baseId}\n${professionalKey}`);
      setNewName(professionalKey);
      setNotice("预览已生成。请检查并按需编辑后再保存。");
      setNoticeTone("success");
    } catch (error) {
      setPreviewSource("");
      setNotice(
        error instanceof Error ? error.message : "无法应用所选专业配置。",
      );
      setNoticeTone("error");
    }
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || !previewIsCurrent) {
      setNotice("请先为当前选择生成预览，再保存。");
      setNoticeTone("error");
      return;
    }
    const validation = validateNewProfileName(newName, existingNames);
    if (validation) {
      setNotice(validation);
      setNoticeTone("error");
      return;
    }
    let config: Record<string, unknown>;
    try {
      const parsed: unknown = JSON.parse(preview);
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
        throw new Error("配置必须是 JSON 对象。");
      }
      config = parsed as Record<string, unknown>;
    } catch (error) {
      setNotice(error instanceof Error ? error.message : "预览 JSON 无效。");
      setNoticeTone("error");
      return;
    }
    setBusy(true);
    setNotice("");
    try {
      await onCreate(newName, config);
      setPreview("");
      setPreviewSource("");
      setNotice("配置已保存；尚未启动模型或工具。");
      setNoticeTone("success");
    } catch (error) {
      setNotice(error instanceof Error ? error.message : "保存失败，请重试。");
      setNoticeTone("error");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="stack" aria-label="导入专业配置">
      <p>
        从已有配置新建专业档案，保留模型、预算和运行设置。保存配置不会加载源码或启动任务。
      </p>
      <ProfessionalLibrary />
      <div className="grid2">
        <label className="field">
          <span id={`${fieldId}-base-label`}>基础配置</span>
          <select
            aria-labelledby={`${fieldId}-base-label`}
            value={baseId}
            disabled={busy}
            onChange={(event) => {
              const next = event.target.value;
              if (next !== baseId) {
                invalidatePreview("基础配置已更改；旧预览已失效，请重新生成。");
                setBaseId(next);
              }
            }}
          >
            <option value="">选择基础配置</option>
            {profiles.map((item) => (
              <option
                key={`${item.profile}@${item.version}`}
                value={`${item.profile}@${item.version}`}
              >
                {item.profile} v{item.version}{item.builtin ? "（内置，可作为副本基础）" : ""}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span id={`${fieldId}-professional-label`}>专业配置</span>
          <select
            aria-labelledby={`${fieldId}-professional-label`}
            value={professionalKey}
            disabled={busy}
            onChange={(event) => {
              const next = event.target.value;
              if (next !== professionalKey) {
                invalidatePreview("专业配置已更改；旧预览已失效，请重新生成。");
                setProfessionalKey(next);
                setNewName(next);
              }
            }}
          >
            {professionalProfiles.map((item) => (
              <option key={item.key} value={item.key}>
                {item.label}
              </option>
            ))}
          </select>
        </label>
      </div>
      {selectedProfessional && <p>{selectedProfessional.description}</p>}
      <div className="toolbar">
        <button
          type="button"
          className="btn"
          disabled={busy || !base || !selectedProfessional}
          onClick={buildPreview}
        >
          {preview ? "重新生成预览并覆盖编辑" : "生成可编辑预览"}
        </button>
      </div>
      {preview && (
        <form className="stack" onSubmit={save}>
          {!previewIsCurrent && (
            <p className="notice info" role="status">
              预览与当前选择不匹配，需重新生成后才能保存。
            </p>
          )}
          <label className="field">
            <span id={`${fieldId}-name-label`}>新配置名称</span>
            <input
              aria-labelledby={`${fieldId}-name-label`}
              value={newName}
              disabled={busy}
              maxLength={100}
              onChange={(event) => setNewName(event.target.value)}
              aria-invalid={Boolean(nameError)}
            />
          </label>
          {nameError && <p className="notice error">{nameError}</p>}
          <label className="field">
            <span id={`${fieldId}-preview-label`}>配置 JSON 预览（可编辑）</span>
            <textarea
              aria-labelledby={`${fieldId}-preview-label`}
              value={preview}
              disabled={busy}
              rows={18}
              spellCheck={false}
              onChange={(event) => setPreview(event.target.value)}
            />
          </label>
          <button
            className="btn primary"
            disabled={busy || !previewIsCurrent || Boolean(nameError)}
          >
            {busy ? "正在保存…" : "保存为新配置"}
          </button>
        </form>
      )}
      {notice && (
        <p className={`notice ${noticeTone}`} role="status" aria-live="polite">
          {notice}
        </p>
      )}
    </section>
  );
}
