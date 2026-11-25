import { useState, type FormEvent } from "react";
import { Download, Upload } from "lucide-react";
import { Panel, useWorkbench } from "./shared";

interface Uploaded {
  id: string | number;
  version: number;
  sha256: string;
  byte_length: number;
}
export function ArtifactTransfer({
  material,
  artifact,
  version,
}: {
  material: string;
  artifact: string;
  version: string;
}) {
  const { api, project, role, navigate, refresh } = useWorkbench();
  const [file, select] = useState<File | null>(null);
  const [busy, working] = useState(false),
    [error, fail] = useState("");
  const selected = Boolean(artifact && version),
    prefix = "/projects/" + project;
  const canWrite = role === "editor" || role === "owner";
  async function upload(e: FormEvent) {
    e.preventDefault();
    if (!file || busy || !canWrite || (!selected && !material)) return;
    working(true);
    fail("");
    try {
      const q = new URLSearchParams({ filename: file.name });
      if (selected) q.set("expected_revision", version);
      else {
        q.set("material_id", material);
        q.set("name", file.name);
      }
      const endpoint = selected
        ? "/artifacts/" + artifact + "/streams"
        : "/artifact-streams";
      const result = await api.post<Uploaded>(
        prefix + endpoint + "?" + q,
        file,
      );
      select(null);
      refresh();
      navigate("materials", {
        artifact: String(result.id),
        version: String(result.version),
      });
    } catch (e) {
      fail((e as Error).message);
    } finally {
      working(false);
    }
  }
  return (
    <Panel title="制品文件">
      <p className="muted">
        {selected
          ? "已选制品 #" + artifact + " · v" + version
          : material
            ? "所属材料 #" + material
            : "请选择材料以登记文件，或选择制品版本下载原件。"}
      </p>
      {selected && (
        <a
          className="download-link"
          download={"artifact-" + artifact + "-v" + version}
          href={
            "/v1" +
            prefix +
            "/artifacts/" +
            artifact +
            "/versions/" +
            version +
            "/content"
          }
        >
          <Download size={15} />
          下载固定版本原件
        </a>
      )}
      {canWrite && (material || selected) && (
        <form onSubmit={upload} className="toolbar">
          <label>
            本地制品文件
            <input
              type="file"
              onChange={(e) => select(e.target.files?.[0] ?? null)}
            />
          </label>
          <button disabled={!file || busy}>
            <Upload size={15} />
            {busy ? "上传中…" : selected ? "增加文件版本" : "上传制品文件"}
          </button>
        </form>
      )}
      {error && <p role="alert">{error}</p>}
    </Panel>
  );
}
