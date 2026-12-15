import { renderToStaticMarkup } from "react-dom/server";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  artifactPreviewWindow, decodeArtifactPage, FixedArtifactPreview, fixedArtifactPreviewMax,
  FixedArtifactRangeResult, matchesPreviewDigest, useFixedArtifactRange,
} from "./FixedArtifactPreview";

const { useRead } = vi.hoisted(() => ({ useRead: vi.fn() }));
vi.mock("./shared", async (importOriginal) => ({
  ...await importOriginal<typeof import("./shared")>(),
  useRead,
  useWorkbench: () => ({ project: "7", role: "editor" }),
}));

const artifact = { id: "9007199254740993", version: 2, sha256: "a".repeat(64) };
const data = {
  project_id: 7, integrity_basis: "registered_sha256",
  artifact_id: artifact.id, version: 2, offset: 0, end: 8, byte_length: 8,
  representation: "original", source_representation: "original", sha256: artifact.sha256,
  excerpt_sha256: artifact.sha256, content_base64: btoa("<b>x</b>"),
};

const render = () => renderToStaticMarkup(<FixedArtifactPreview artifact={artifact} />);
const encode = (text: string) => new TextEncoder().encode(text);
const base64 = (bytes: Uint8Array) => btoa(String.fromCharCode(...bytes));
const stride = Number(artifactPreviewWindow(1n).start);
const firstPageOf = (content: string) => {
  const bytes = encode(content);
  const first = bytes.subarray(0, fixedArtifactPreviewMax);
  return { ...data, end: first.length, byte_length: bytes.length, representation: "excerpt", content_base64: base64(first) };
};

function ExactRange({ offset, limit }: { offset: string; limit: string }) {
  const params = new URLSearchParams({ artifact: artifact.id, version: String(artifact.version), offset, limit });
  const range = useFixedArtifactRange(params);
  return <FixedArtifactRangeResult range={range} allowLocalVerification />;
}

describe("fixed artifact preview", () => {
  it("checks the returned bytes, including same-length substitutions", async () => {
    const digest = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad";
    expect(await matchesPreviewDigest(crypto.subtle, encode("abc"), digest)).toBe(true);
    expect(await matchesPreviewDigest(crypto.subtle, encode("abd"), digest)).toBe(false);
  });

  beforeEach(() => {
    useRead.mockReset().mockReturnValue({ data, loading: false, error: "" });
  });

  it("reads the original version privately and escapes the verified response", () => {
    const html = render();
    expect(useRead).toHaveBeenCalledWith(
      "/projects/7/artifacts/9007199254740993/versions/2/range?offset=0&limit=16384", "private",
    );
    expect(html).toContain("&lt;b&gt;x&lt;/b&gt;");
    expect(html).toContain("/v1/projects/7/artifacts/9007199254740993/versions/2/content");
    expect(html).not.toContain("打开本机摘要校验");
  });

  it.each([
    { project_id: 8 }, { artifact_id: "8" }, { version: 3 }, { integrity_basis: "legacy_read_time_sha256" },
    { sha256: "b".repeat(64) }, { offset: 1 }, { end: 7 }, { byte_length: 10 },
    { representation: "excerpt" }, { excerpt_sha256: "b".repeat(64) }, { content_base64: "Pg==" },
    { content_base64: "////////////" }, { content_base64: "%%%%%%%%%%%%" },
  ])(
    "rejects a response with mismatched fixed fields %o",
    (mismatch) => {
      useRead.mockReturnValue({ data: { ...data, ...mismatch }, loading: false, error: "" });
      const html = render();
      expect(html).toContain("返回的内容与请求的固定制品不符");
      expect(html).not.toContain("&lt;b&gt;x&lt;/b&gt;");
      expect(html).not.toContain("下载固定原件");
    },
  );

  it("does not request bytes for a material without a valid fixed digest", () => {
    useRead.mockReturnValue({ data: null, loading: false, error: "" });
    const html = renderToStaticMarkup(<FixedArtifactPreview artifact={{ ...artifact, sha256: "" }} />);
    expect(useRead).toHaveBeenCalledWith(null, "private");
    expect(html).toContain("制品、版本、摘要或字节范围无效");
    expect(html).not.toContain("下载固定原件");
  });

  it("hides any old body while private authorization is being rechecked", () => {
    useRead.mockReturnValue({ data, loading: true, error: "正在重新核验私有资料的访问权限" });
    const html = render();
    expect(html).toContain("正在重新核验私有资料的访问权限");
    expect(html).not.toContain("&lt;b&gt;x&lt;/b&gt;");
    expect(html).not.toContain("下载固定原件");
  });

  it("offers paging after displaying a character that starts just before the page boundary", () => {
    const prefix = "a".repeat(stride - 1);
    useRead.mockReturnValue({ data: firstPageOf(prefix + "汉" + "b".repeat(10)), loading: false, error: "" });
    const html = render();
    expect(html).toContain(prefix + "汉");
    expect(html).not.toContain("汉b");
    expect(html).toContain("第 1 / 2 页");
    expect(html).toContain(">下一页</button>");
    expect(html).toContain("跨页字符保留在其起始页");
  });

  it("keeps a complete source at the transport limit on one page", () => {
    const content = "a".repeat(fixedArtifactPreviewMax - 3) + "汉";
    const all = encode(content);
    useRead.mockReturnValue({
      data: { ...data, end: all.length, byte_length: all.length, content_base64: base64(all) },
      loading: false,
      error: "",
    });
    const html = render();
    expect(html).toContain(content);
    expect(html).not.toContain("下一页");
  });

  it("preserves the exact requested bytes in the workbench, even through a character", () => {
    const content = encode("汉");
    useRead.mockReturnValue({
      data: { ...data, offset: 1, end: 3, byte_length: 3, representation: "excerpt", content_base64: base64(content.subarray(1)) },
      loading: false,
      error: "",
    });
    const html = renderToStaticMarkup(<ExactRange offset="1" limit="2" />);
    expect(useRead).toHaveBeenCalledWith("/projects/7/artifacts/9007199254740993/versions/2/range?offset=1&limit=2", "private");
    expect(html).toContain("字节 [1, 3) / 3");
    expect(html).toContain("不能完整解码为 UTF-8");
    expect(html).toContain("下载固定原件");
    expect(html).toContain("打开本机摘要校验");
    expect(html).not.toContain("下一页");
  });

  it("offers the fixed download for non-text data", () => {
    useRead.mockReturnValue({ data: { ...data, content_base64: btoa(String.fromCharCode(0) + "abcdefg") }, loading: false, error: "" });
    const html = render();
    expect(html).toContain("不能完整解码为 UTF-8");
    expect(html).toContain("下载固定原件");
  });
});

describe("UTF-8 page windows", () => {
  it.each(["é", "汉", "😀"])("displays a split %s exactly once at every break", (char) => {
    const size = encode(char).length;
    for (let split = 1; split < size; split++) {
      const prefix = "x".repeat(stride - split);
      const all = encode(prefix + char + "y".repeat(10));
      const first = artifactPreviewWindow(0n);
      const second = artifactPreviewWindow(1n);
      const page = ({ start, end, offset }: ReturnType<typeof artifactPreviewWindow>) => {
        const bytes = all.subarray(Number(offset), Number(offset) + fixedArtifactPreviewMax);
        return decodeArtifactPage(bytes, Number(start - offset), Number(end - offset));
      };
      expect(page(first)).toBe(prefix + char);
      expect(page(second)).toBe("y".repeat(10));
    }
  });

  it("keeps displaying the first page when the actual 16 KiB response ends mid-character", () => {
    const prefix = "x".repeat(fixedArtifactPreviewMax - 1);
    const all = encode(prefix + "汉" + "tail");
    const first = artifactPreviewWindow(0n);
    const second = artifactPreviewWindow(1n);
    const page1 = decodeArtifactPage(all.subarray(0, fixedArtifactPreviewMax), 0, Number(first.end));
    const page2 = decodeArtifactPage(
      all.subarray(Number(second.offset)),
      Number(second.start - second.offset),
      Number(second.end - second.offset),
    );
    expect(page1).toBe(prefix.slice(0, Number(first.end)));
    expect(page2).toBe(prefix.slice(Number(first.end)) + "汉tail");
  });

  it("reads with bounded overlap on later pages and preserves an interior BOM", () => {
    const third = artifactPreviewWindow(2n);
    const prefix = "x".repeat(Number(third.start) - 3);
    const text = prefix + "😀" + "\uFEFF" + "tail";
    const bytes = encode(text);
    const pages = [0n, 1n, 2n].map((page) => {
      const { start, end, offset } = artifactPreviewWindow(page);
      const window = bytes.subarray(Number(offset), Number(offset) + fixedArtifactPreviewMax);
      expect(window.length).toBeLessThanOrEqual(fixedArtifactPreviewMax);
      return decodeArtifactPage(window, Number(start - offset), Number(end - offset));
    });
    expect(pages.join("")).toBe(text);
    expect(pages[1]?.endsWith("😀")).toBe(true);
    expect(pages[2]).toBe("\uFEFFtail");
  });

  it("rejects malformed edge bytes instead of consuming them as a character", () => {
    expect(decodeArtifactPage(Uint8Array.of(0x81, 0x41), 0, 2)).toBeNull();
    expect(decodeArtifactPage(Uint8Array.of(0x41, 0x80, 0x42), 1, 3)).toBeNull();
    expect(decodeArtifactPage(Uint8Array.of(0x41, 0xf0, 0x9f), 0, 2)).toBeNull();
    expect(decodeArtifactPage(Uint8Array.of(0x01, 0x41), 0, 2)).toBeNull();
  });
});
