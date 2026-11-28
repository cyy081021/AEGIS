import assert from "node:assert/strict";
import path from "node:path";
import { createInterface } from "node:readline";
import { chromium } from "playwright";

const input = createInterface({ input: process.stdin });
const fixture = JSON.parse((await input[Symbol.asyncIterator]().next()).value);
const opts = process.platform === "win32"
  ? { executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe" } : {};
const browser = await chromium.launch(opts);
const pages = [];
const errors = [];

async function login(actor) {
  const page = await browser.newPage({ viewport: { width: 1440, height: 960 }, locale: "zh-CN" });
  pages.push(page);
  page.setDefaultTimeout(14000);
  page.on("pageerror", error => errors.push(error.message));
  await page.goto(fixture.origin);
  await page.getByLabel("访问令牌").fill(fixture.keys[actor]);
  await page.getByRole("button", { name: "连接", exact: true }).click();
  await page.getByRole("navigation").waitFor();
  return page;
}

async function open(page, view) {
  await page.goto(fixture.origin + "/#/" + view + "?project=" + fixture.project);
}

const region = (page, name) => page.getByRole("region", { name });
const button = (scope, name) => scope.getByRole("button", { name, exact: true });

try {
  const owner = await login("owner");
  await open(owner, "capabilities");
  const releases = region(owner, "能力版本发布与历史");
  await button(releases, "words v1").click();
  await releases.getByText("尚未授权", { exact: true }).waitFor();
  await button(releases, "documentation-guide v1").click();
  await releases.getByLabel("变更原因").fill("浏览器验收，暂时停用文档资料");
  await button(releases, "停用版本").click();
  await releases.getByText("版本已更新为 disabled。", { exact: true }).waitFor();
  await owner.screenshot({ path: path.join(fixture.out, "capability-release-disabled.png"), fullPage: true, animations: "disabled" });
  const skills = region(owner, "签名技能发布与信任记录");
  await button(skills, "ordinary-document-guide v2.0.0").click();
  await skills.getByText(/Read the title, edition and applicable date/).waitFor();
  await owner.screenshot({ path: path.join(fixture.out, "historical-signed-skill.png"), fullPage: true, animations: "disabled" });

  await open(owner, "agent");
  const conversation = region(owner, "固定来源文档会话");
  await conversation.getByLabel("使用已发布清单").selectOption(String(fixture.b07_manifest));
  await conversation.getByText("固定清单装配与就绪度", { exact: true }).click();
  await conversation.getByText("capability-release:documentation-guide", { exact: true }).waitFor();
  await conversation.getByText(/blocked.*capability_release_inactive/).waitFor();
  await owner.screenshot({ path: path.join(fixture.out, "assembly-blocked-rebuilt.png"), fullPage: true, animations: "disabled" });

  const viewer = await login("viewer");
  await open(viewer, "capabilities");
  const readonly = region(viewer, "能力版本发布与历史");
  await button(readonly, "documentation-guide v1").click();
  await readonly.getByRole("heading", { name: "documentation-guide v1", exact: true }).waitFor();
  assert.equal(await button(readonly, "启用版本").count(), 0);
  await readonly.getByText("此版本无执行绑定", { exact: true }).waitFor();
  assert.deepEqual(errors, []);
  console.log("PASS Chromium capability state change, historical signed Skill, blocked Manifest reconstruction, and viewer read-only controls");
} catch (error) {
  const page = pages.at(-1);
  if (page && await page.getByRole("navigation").isVisible()) {
    await page.screenshot({ path: path.join(fixture.out, "browser-failure.png"), fullPage: true, animations: "disabled" });
  }
  throw error;
} finally {
  await browser.close();
  input.close();
}
