import assert from "node:assert/strict";
import path from "node:path";
import { createInterface } from "node:readline";
import { chromium } from "playwright";

const lines = createInterface({ input: process.stdin });
const fixture = JSON.parse((await lines[Symbol.asyncIterator]().next()).value);
const options = process.platform === "win32"
  ? { executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe" }
  : {};
const browser = await chromium.launch(options);
const page = await browser.newPage({ viewport: { width: 1440, height: 1040 }, locale: "zh-CN" });
const errors = [];
let skillRequests = 0;
page.on("pageerror", error => errors.push(error.message));
page.on("request", request => {
  if (new URL(request.url()).pathname.endsWith("/agent-capabilities/digest@1/skill")) skillRequests++;
});

try {
  await page.goto(fixture.origin);
  await page.getByLabel("访问令牌").fill(fixture.keys.owner);
  await page.getByRole("button", { name: "连接", exact: true }).click();
  const nav = page.getByRole("navigation");
  await nav.getByRole("button", { name: "能力中心", exact: true }).click();
  await page.getByRole("heading", { name: "当前项目能力状态" }).waitFor();
  const status = page.getByRole("row", { name: /digest@1.*embedded.*enabled.*verified.*ready/ }).first();
  await status.getByText("deterministic_fixture", { exact: true }).waitFor();
  await page.getByRole("heading", { name: "授权变更历史（只读）" }).waitFor();
  await page.getByRole("row", { name: /digest@1 editor revoked/ }).waitFor();
  await page.getByRole("row", { name: /digest@1 editor superseded/ }).waitFor();
  assert.equal(skillRequests, 0);
  await page.getByRole("button", { name: "加载 Digest", exact: true }).click();
  await page.getByText("aegis://skills/archive-digest@1", { exact: true }).waitFor();
  await page.getByText("197afa8e109425368aa110d7ae32c174f2c6c09af0e991af8aafa91066287429", { exact: true }).waitFor();
  assert.equal(skillRequests, 1);
  await page.screenshot({ path: path.join(fixture.out, "capability-center.png"), fullPage: true });

  const alternate = new URL(page.url());
  alternate.hash = alternate.hash.split("?")[0] + "?project=" + fixture.large;
  await page.goto(alternate.href);
  await page.getByRole("button", { name: "加载 Digest", exact: true }).waitFor();
  assert.equal(skillRequests, 1, "opening another project must not load its skill");

  await nav.getByRole("button", { name: "系统中心", exact: true }).click();
  await page.getByRole("heading", { name: "当前项目能力状态" }).waitFor();
  await page.getByRole("row", { name: /model.invoke@1.*mock_only/ }).waitFor();
  await page.getByRole("row", { name: /digest@1.*embedded.*verified.*ready/ }).waitFor();
  assert.equal(await page.getByRole("button", { name: "加载 Digest" }).count(), 0);
  assert.deepEqual(errors, []);
  await page.screenshot({ path: path.join(fixture.out, "system-center.png"), fullPage: true });
  console.log("PASS authenticated Chrome capability status, verified skill, project switch, grant history and System Center");
} finally {
  await browser.close();
  lines.close();
  process.stdin.destroy();
}
