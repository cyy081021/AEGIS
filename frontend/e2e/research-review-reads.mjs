import { chromium } from "playwright";
import { strict as assert } from "node:assert";
import { createInterface } from "node:readline";
import path from "node:path";

const input = createInterface({ input: process.stdin });
const lines = input[Symbol.asyncIterator]();
const f = JSON.parse((await lines.next()).value);
const browser = await chromium.launch(process.platform === "win32"
  ? { executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe", headless: true }
  : { headless: true });
const url = f.origin + "/#/research-workbench?project=" + f.project;
const root = "/v1/projects/" + f.project + "/research-checks";
const errorCodes = [];

async function open(token, hashTail = "") {
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
  const page = await context.newPage();
  page.on("pageerror", err => errorCodes.push(err.message));
  await page.goto(url + hashTail);
  await page.getByLabel("访问令牌").fill(token);
  await page.getByRole("button", { name: "连接", exact: true }).click();
  await page.getByRole("heading", { name: "研究运行工作台", exact: true }).waitFor();
  return page;
}

async function read(page, suffix) {
  return page.evaluate(async (endpoint) => {
    const r = await fetch(endpoint, { cache: "no-store" });
    return [r.status, r.headers.get("cache-control"), await r.json()];
  }, root + suffix);
}

try {
  const owner = await open(f.editor);
  const ownList = owner.getByRole("region", { name: "我的研究运行" });
  await ownList.getByRole("button", { name: "查看运行 #" + f.finished, exact: true }).click();
  const brief = owner.getByRole("region", { name: "人工复核草稿" });
  await brief.getByText("待人工复核", { exact: true }).waitFor();
  await brief.getByText(f.statement, { exact: false }).waitFor();
  await brief.getByText("引用的固定来源", { exact: true }).waitFor();
  await brief.getByRole("button", { name: "查看来源调用 #" + f.invocation }).waitFor();
  const [status, cache, response] = await read(owner, "/" + f.finished + "/review-brief");
  assert.equal(status, 200);
  assert.equal(cache, "private, no-store");
  assert.equal(response.draft.model_statements[0].text, f.statement);
  const [pageStatus, pageCache, first] = await read(owner, "?limit=1");
  assert.equal(pageStatus, 200);
  assert.equal(pageCache, "private, no-store");
  assert.deepEqual(first.items.map(row => row.id), [f.finished]);
  assert.equal(first.next_after, f.finished);
  const [, , second] = await read(owner, "?limit=1&after=" + first.next_after);
  assert.deepEqual(second.items.map(row => row.id), [f.incomplete]);
  assert.equal(second.next_after, null);
  const cited = response.draft.sources.find(item => item.kind === "execution_output" && item.range);
  assert(cited && cited.range.end - cited.range.start < 16384);
  await brief.getByRole("button", { name: "从引用范围起点预览" }).click();
  const excerpt = owner.getByRole("region", { name: "核验后的制品字节" });
  await excerpt.getByText(cited.excerpt_sha256, { exact: true }).first().waitFor();
  await excerpt.getByText(new RegExp("\\[" + cited.range.start + ", " + cited.range.end + "\\)")).waitFor();
  await owner.screenshot({ path: path.join(f.out, "review-brief.png"), animations: "disabled" });

  await ownList.getByRole("button", { name: "查看运行 #" + f.incomplete, exact: true }).click();
  await brief.getByText("该运行当前没有可供复核的草稿。", { exact: false }).waitFor();
  assert.equal(await brief.getByText(f.statement, { exact: false }).count(), 0);

  const peer = await open(f.other, "&researchRun=" + f.finished);
  await peer.getByText("当前成员代次没有可见运行。", { exact: true }).waitFor();
  assert.equal((await read(peer, "/" + f.finished + "/review-brief"))[0], 404);
  assert.equal(await peer.getByText(f.statement, { exact: false }).count(), 0);
  const viewer = await open(f.viewer, "&researchRun=" + f.finished);
  await viewer.getByText("需要项目编辑权限才能读取自己的研究运行。", { exact: true }).waitFor();
  assert.equal((await read(viewer, "?limit=20"))[0], 403);

  await ownList.getByRole("button", { name: "查看运行 #" + f.finished, exact: true }).click();
  await brief.getByText(f.statement, { exact: false }).waitFor();
  console.log("FIXTURE STALE");
  assert.deepEqual(JSON.parse((await lines.next()).value), { ok: true });
  await brief.getByRole("button", { name: "重新核验草稿" }).click();
  await brief.getByRole("alert").filter({ hasText: "review_draft_mismatch" }).waitFor();
  assert.equal(await brief.getByText(f.statement, { exact: false }).count(), 0);

  assert.deepEqual(errorCodes, []);
  console.log("PASS real browser private list, citations, null draft, other editor, viewer and stale 409");
} finally {
  input.close();
  await browser.close();
}
