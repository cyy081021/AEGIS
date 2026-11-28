import { chromium } from "playwright";
import assert from "node:assert/strict";
import { createInterface } from "node:readline";
import path from "node:path";

const lines = createInterface({ input: process.stdin });
const f = JSON.parse((await lines[Symbol.asyncIterator]().next()).value);
const options = process.platform === "win32"
  ? { executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe" }
  : {};
const browser = await chromium.launch({ ...options, headless: true });
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 }, locale: "zh-CN" });
const errors = [];
const apiFailures = [];
page.on("pageerror", e => errors.push(String(e)));
page.on("response", async response => {
  if (response.status() >= 400 && response.url().includes("/workflow-runs"))
    apiFailures.push({ status: response.status(), url: response.url(), body: await response.text().catch(() => "") });
});
const sign = async token => {
  await page.getByLabel("访问令牌").fill(token);
  await page.getByRole("button", { name: "连接", exact: true }).click();
  await page.getByRole("navigation").waitFor();
};
const projectPath = "/projects/" + f.project;

try {
  await page.goto(f.origin);
  await sign(f.keys.owner);
  const route = new URLSearchParams({ project: String(f.project) });
  await page.goto(f.origin + "/#/workflows?" + route);
  await page.locator(".page-kicker").waitFor();
  const definition = page.getByLabel("已发布定义");
  await page.waitForFunction(key =>
    Array.from(document.querySelectorAll("select")).some(select => Array.from(select.options).some(o => o.text === key)), f.b09_key);
  await definition.selectOption({ label: f.b09_key });
  await page.getByLabel("固定上下文快照编号").fill(f.b09_snapshot);
  const launch = page.getByRole("button", { name: "启动 V3 固定上下文工作流", exact: true });
  assert(await launch.isVisible(), "V3 launch control should be visible");
  await page.keyboard.press("Tab");
  const focusedLaunch = await page.evaluate(() => document.activeElement?.textContent ?? "");
  assert(focusedLaunch.includes("启动 V3 固定上下文工作流"), "Tab should focus the V3 launch control");
  await page.keyboard.press("Enter");
  await page.getByText("Workflow v3", { exact: false }).waitFor();
  await page.getByText("输入来源快照 #" + f.b09_snapshot, { exact: true }).waitFor();
  const runMatch = page.url().match(/[?&]run=([^&]+)/);
  assert(runMatch, "run id missing from workflow route");
  const runId = decodeURIComponent(runMatch[1]);
  const runPath = projectPath + "/workflow-runs/" + runId;
  await page.waitForFunction(async p => {
    const response = await fetch("/v1" + p);
    return response.ok && (await response.json()).state === "waiting_review";
  }, runPath, { polling: 100, timeout: 15000 });
  const refreshRun = page.getByRole("button", { name: "刷新步骤状态", exact: true });
  await refreshRun.click();
  await page.getByText("固定输入：1 项 · SHA-256 " + f.b09_digest, { exact: true }).waitFor();
  await page.getByText("具名输入门禁：approve · waiting_review", { exact: true }).waitFor();
  await page.getByLabel("操作或复核理由").fill("Reviewed the fixed input provenance.");
  const approve = page.getByRole("button", { name: "通过文档门禁", exact: true });
  await page.keyboard.press("Tab");
  assert(await approve.evaluate(button => button === document.activeElement), "Tab should focus the named gate action");
  await page.keyboard.press("Enter");

  let run;
  for (let i = 120; i > 0; i--) {
    run = await page.evaluate(async p => (await fetch("/v1" + p)).json(), runPath);
    if (run.state === "succeeded") break;
    await page.waitForTimeout(100);
  }
  assert.equal(run.state, "succeeded", JSON.stringify(run));

  const draft = { ...f.b09_draft, expected_revision: run.revision };
  const created = await page.evaluate(async ({ p, body }) => {
    const response = await fetch("/v1" + p + "/invocation", {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-AEGIS-Workbench": "1" },
      body: JSON.stringify(body),
    });
    return { status: response.status, data: await response.json() };
  }, { p: runPath, body: draft });
  assert.equal(created.status, 201, JSON.stringify(created.data));

  let link;
  for (let i = 120; i > 0; i--) {
    link = await page.evaluate(async p => (await fetch("/v1" + p + "/invocation")).json(), runPath);
    if (link.invocation?.state === "succeeded") break;
    await page.waitForTimeout(100);
  }
  assert.equal(link.invocation?.state, "succeeded", JSON.stringify(link));
  const invocationButton = () => page.getByRole("button", { name: new RegExp(`#${link.invocation.id} · succeeded`) });
  await refreshRun.click();
  await invocationButton().waitFor();
  await page.reload();
  await invocationButton().waitFor();
  await invocationButton().click();
  await page.getByRole("heading", { name: "上下文与来源检查", exact: true }).waitFor();
  await page.getByText("模型调用 #" + link.invocation.id, { exact: true }).waitFor();
  await page.screenshot({ path: path.join(f.out, "workflow-invocation.png"), animations: "disabled" });

  await page.getByRole("button", { name: "断开连接" }).click();
  await sign(f.keys.viewer);
  const publicView = await page.evaluate(async p => {
    const response = await fetch("/v1" + p);
    return { status: response.status, data: await response.json() };
  }, runPath);
  assert.equal(publicView.status, 200, "project viewer should read the workflow state");
  assert.equal(publicView.data.state, "succeeded");
  const privateStatus = await page.evaluate(async p => (await fetch("/v1" + p)).status, runPath + "/invocation");
  assert.equal(privateStatus, 404, "non-owner must not discover workflow draft linkage");
  const viewerWrite = await page.evaluate(async ({ p, body }) => {
    return (await fetch("/v1" + p + "/workflow-runs", {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-AEGIS-Workbench": "1" },
      body: JSON.stringify(body),
    })).status;
  }, { p: projectPath, body: { contract_version: 3, definition_id: String(publicView.data.definition_id),
                              version: publicView.data.definition_version, context_snapshot_id: f.b09_snapshot,
                              request_key: "workflow-b10-viewer-denied" } });
  assert.equal(viewerWrite, 403, "the server should reject workflow writes by project viewers");
  await page.getByRole("button", { name: "断开连接" }).click();
  await sign(f.keys.owner);
  const reloadRoute = new URLSearchParams({ project: String(f.project), run: runId });
  await page.goto(f.origin + "/#/workflows?" + reloadRoute);
  await invocationButton().waitFor();
  assert.deepEqual(errors, []);
  await page.screenshot({ path: path.join(f.out, "workflow-v3.png"), animations: "disabled" });
  console.log("PASS Workflow v3 launch, persisted input provenance, named gate, linked Invocation reload, viewer public 200/private 404/write 403");
} catch (error) {
  await page.screenshot({ path: path.join(f.out, "workflow-v3-failure.png") }).catch(() => {});
  console.error("URL", page.url(), "API failures", JSON.stringify(apiFailures), "content",
    (await page.locator("#content").innerText().catch(() => "")).slice(0, 1500));
  throw error;
} finally {
  await browser.close();
  lines.close();
  process.stdin.destroy();
}
