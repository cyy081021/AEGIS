import { chromium } from "playwright";
import { strict as assert } from "node:assert";
import { createInterface } from "node:readline";
import path from "node:path";

const stdin = createInterface({ input: process.stdin });
const fields = await stdin[Symbol.asyncIterator]().next();
stdin.close();
const f = JSON.parse(fields.value);
const browser = await chromium.launch(process.platform === "win32"
  ? { executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe", headless: true }
  : { headless: true });
const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
const page = await context.newPage();
const browserErrors = [];
page.on("pageerror", error => browserErrors.push(error.message));

async function signIn(target, token) {
  await target.goto(f.origin);
  await target.getByLabel("访问令牌").fill(token);
  await target.getByRole("button", { name: "连接", exact: true }).click();
  await target.getByRole("navigation").waitFor();
}

async function go(target, route, params) {
  await target.goto(f.origin + "/#/" + route + "?" + new URLSearchParams({ project: String(f.project), ...params }));
}

try {
  await signIn(page, f.editor);
  await go(page, "research-workbench", { id: f.execution });
  await page.getByRole("heading", { name: "研究运行工作台", exact: true }).waitFor();
  const receipt = page.getByRole("region", { name: "研究执行收据 #" + f.execution });
  await receipt.getByText(/b-counter.*succeeded/).waitFor();
  await receipt.getByRole("button", { name: "Observation #" + f.observation + " v1" }).waitFor();
  const stdout = receipt.locator("li").filter({ hasText: /^stdout\[/ });
  await stdout.getByRole("button", { name: "预览固定字节" }).click();
  await page.locator(".research-workbench pre").filter({ hasText: /"blue":2.*"red":1/ }).waitFor();
  assert.equal(await page.getByRole("link", { name: "下载固定原件", exact: true }).last()
    .getAttribute("href"), "/v1/projects/" + f.project + "/artifacts/" + f.stdout + "/versions/1/content");
  await receipt.locator("li").filter({ hasText: /^stderr\[/ })
    .getByRole("button", { name: "预览固定字节" }).click();
  await page.getByText("当前字节范围为空。", { exact: true }).waitFor();

  await page.getByLabel("制品编号").fill(String(f.source));
  await page.getByRole("button", { name: "读取固定字节" }).click();
  await page.getByText("Widget manual v1", { exact: false }).waitFor();
  await page.getByLabel("发现编号").fill(String(f.finding));
  await page.getByRole("button", { name: "读取发现" }).click();
  await page.getByRole("button", { name: "打开独立复核" }).waitFor();
  await page.screenshot({ path: path.join(f.out, "research-workbench-desktop.png"), animations: "disabled" });

  await page.setViewportSize({ width: 390, height: 900 });
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
  await page.screenshot({ path: path.join(f.out, "research-workbench-mobile.png"), animations: "disabled" });

  await page.getByRole("button", { name: "打开独立复核" }).click();
  await page.getByRole("heading", { name: "人工复核与验收", exact: true }).waitFor();
  assert.equal(new URLSearchParams(new URL(page.url()).hash.split("?")[1]).get("id"), String(f.finding));

  const outside = await browser.newContext();
  const outsider = await outside.newPage();
  await signIn(outsider, f.outside);
  const denial = await outsider.evaluate(async (p) => {
    const r = await fetch(p);
    return { code: r.status, text: await r.text() };
  }, "/v1/projects/" + f.project + "/artifacts/" + f.source + "/versions/1/range?offset=0&limit=4096");
  assert.equal(denial.code, 403);
  assert(!denial.text.includes("Widget manual"));
  await outside.close();

  assert.deepEqual(browserErrors, []);
  console.log("PASS fixed source, actual program output and empty stderr, review handoff, access denial, responsive browser");
} finally {
  await browser.close();
}
