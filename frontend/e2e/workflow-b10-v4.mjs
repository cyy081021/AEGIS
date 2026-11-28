import { chromium } from "playwright";
import assert from "node:assert/strict";
import { createInterface } from "node:readline";
import path from "node:path";
import { writeFile } from "node:fs/promises";

const lines = createInterface({ input: process.stdin });
const config = JSON.parse((await lines[Symbol.asyncIterator]().next()).value);
const options = process.platform === "win32"
  ? { executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe" }
  : {};
const browser = await chromium.launch({ ...options, headless: true });
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 }, locale: "zh-CN" });
const errors = [];
page.on("pageerror", e => errors.push(String(e)));
const root = "/v1/projects/" + config.project;
const stepUrl = "/steps/analyze/invocation";
const button = name => page.getByRole("button", { name, exact: true });
const screenshot = name => page.screenshot({ path: path.join(config.out, name), animations: "disabled" });

async function sign(role) {
  await page.getByLabel("访问令牌").fill(config.keys[role]);
  await button("连接").click();
  await page.getByRole("navigation").waitFor();
}
async function openRun(run) {
  const params = new URLSearchParams({ project: config.project });
  if (run) params.set("run", run);
  await page.goto(config.origin + "/#/workflows?" + params);
  await page.getByRole("heading", { name: "工作流目录", exact: true }).waitFor();
}
async function read(suffix) {
  return page.evaluate(async url => {
    const response = await fetch(url, { cache: "no-store" });
    return { status: response.status, body: await response.json() };
  }, root + suffix);
}
async function waitFor(probe, description) {
  const deadline = Date.now() + 20000;
  do {
    const value = await probe();
    if (value) return value;
    await page.waitForTimeout(150);
  } while (Date.now() < deadline);
  throw new Error("Timed out waiting for " + description);
}
async function waitState(suffix, state, stepKey) {
  await waitFor(async () => {
    const {status, body} = await read(suffix);
    return status === 200 && (stepKey ? body.items.find(s => s.step_key === stepKey)?.state : body.state) === state;
  }, (stepKey ?? suffix) + " to reach " + state);
}

try {
  await page.goto(config.origin);
  await sign("editor");
  await openRun();
  const definitions = page.getByLabel("已发布定义");
  await definitions.locator("option").filter({ hasText: config.definition_key }).waitFor({ state: "attached" });
  await definitions.selectOption({ label: config.definition_key });
  await page.getByLabel("固定上下文快照编号").fill(config.snapshot);
  await page.getByText("查看所选快照来源", { exact: true }).click();
  await page.getByText(/Inventory manual · reference · material #/).waitFor();
  await page.getByLabel(/^reference ·/).fill("1");
  await page.getByLabel(/^observed ·/).fill("2");
  await button("启动 V4 类型化工作流").click();
  await page.getByText(/运行 #\d+ · 定义 v1 · Workflow v4/).waitFor();
  const runId = new URLSearchParams(page.url().split("?")[1]).get("run");
  assert(runId);
  const runPath = "/workflow-runs/" + runId;
  await waitState(runPath, "waiting_review");

  await button("断开连接").click();
  await sign("owner");
  await openRun(runId);
  await page.getByLabel("操作或复核理由").fill("Checked the two fixed inventory records.");
  await button("通过文档门禁").click();
  await waitState(runPath + "/steps", "ready", "analyze");

  await button("断开连接").click();
  await sign("editor");
  await openRun(runId);
  await page.getByLabel("运行绑定的快照编号").fill(config.snapshot);
  await page.getByLabel("Manifest 编号").fill(config.manifest);
  await page.getByLabel("Manifest 版本").fill(String(config.manifest_version));
  await page.getByLabel("分析问题").fill("second Compare the two fixed inventory records and cite them.");
  await button("激活模型分析").click();
  await waitState(runPath, "succeeded");
  await waitFor(async () => {
    const {status, body} = await read(runPath + stepUrl);
    return status === 200 && body.archive_checkpoint_outputs?.archive;
  }, "the committed private archive");
  await page.reload();
  await page.getByText(/选路 .*：differs/).waitFor();
  await page.getByText(/未选中，已跳过/).first().waitFor();
  const privateRead = await read(runPath + stepUrl);
  assert.equal(privateRead.status, 200);
  assert(privateRead.body.archive_checkpoint_outputs?.archive, JSON.stringify(privateRead.body));
  const result = privateRead.body.archive_checkpoint_outputs.archive;
  assert.equal(privateRead.body.state, "succeeded");
  assert.equal(privateRead.body.assistant_message_seq, result.result_ref.message_seq);
  assert.equal(String(privateRead.body.invocation_id), result.result_ref.invocation_id);
  assert.deepEqual(result.citations, [1, 2]);
  await page.getByText("后继步骤消费及结果出处", { exact: true }).click();
  await page.getByText(/Record B reports the observed sample/).first().waitFor();
  await page.getByText("本次分析的固定来源", { exact: true }).click();
  await page.getByText(/mismatch · observed · artifact #/).waitFor();
  await screenshot("workflow-v4.png");
  await button("查看 Invocation #" + privateRead.body.invocation_id).click();
  await page.getByText("模型调用 #" + privateRead.body.invocation_id, { exact: true }).waitFor();
  await screenshot("workflow-v4-inspector.png");

  await button("断开连接").click();
  await sign("viewer");
  await openRun(runId);
  await page.getByText(/运行 #\d+ · 定义 v1 · Workflow v4/).waitFor();
  const publicRun = await read(runPath);
  const publicSteps = await read(runPath + "/steps");
  const hidden = await read(runPath + stepUrl);
  assert.equal(publicRun.status, 200);
  assert.equal(publicRun.body.state, "succeeded");
  assert.equal(publicSteps.status, 200);
  assert.equal(hidden.status, 403);
  for (const step of publicSteps.body.items) {
    assert(!JSON.stringify(step).includes('"invocation_id"'));
    assert(!JSON.stringify(step).includes('"result_ref"'));
  }
  const deniedWrite = await page.evaluate(async ({ url, payload }) => (await fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-AEGIS-Workbench": "1" },
    body: JSON.stringify(payload),
  })).status, { url: root + "/workflow-runs", payload: { contract_version: 4, definition_id: config.definition_id,
    version: 1, request_key: "b10-viewer-denied", context_snapshot_id: config.snapshot,
    input_bindings: { reference: [1], observed: [2] } } });
  assert.equal(deniedWrite, 403);
  assert.equal(await button("激活模型分析").count(), 0);
  assert.equal(await page.getByText("后继步骤消费及结果出处", { exact: true }).count(), 0);
  await writeFile(path.join(config.out, "browser-v4.json"), JSON.stringify({
    run: publicRun.body, steps: publicSteps.body.items, actor_result: privateRead.body,
    viewer_private_status: hidden.status, viewer_write_status: deniedWrite,
  }, null, 2) + "\n");
  assert.deepEqual(errors, []);
  console.log("PASS browser v4 fixed sources, named gate, explicit activation, valid attempt, archive consumption and service-side access");
} catch (err) {
  await screenshot("workflow-v4-failure.png").catch(() => {});
  console.error(page.url(), (await page.locator("#content").innerText().catch(() => "")).slice(0, 1800));
  throw err;
} finally {
  await browser.close();
  lines.close();
  process.stdin.destroy();
}
