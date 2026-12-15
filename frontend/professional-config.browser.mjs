// UI-only acceptance: a built frontend and intercepted local API responses.
// No real project, credential, model invocation or research tool is used.
import assert from "node:assert/strict";
import { mkdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const baseURL = process.env.AEGIS_CONFIG_UI_URL || "http://127.0.0.1:4187";
const evidence = new URL("./test-results/professional-config/", import.meta.url);
mkdirSync(evidence, { recursive: true });
const pack = JSON.parse(readFileSync(new URL("./src/archive/professional-profiles.json", import.meta.url)));
const config = {
  system: "Existing instructions", role: "reviewer", domain: "general", template: "review@1",
  provider: "configured-provider", model: "configured-model", capability: "words@1",
  goal: "Review supplied source", context: "provided source", budget: 12000, workflow: "review@1",
  parameters: { temperature: 0 }, components: { model: { key: "current-model", version: 2 } }, assembly_version: 1,
};
const initial = [
  { profile: "document-review", version: 1, builtin: true, config },
  { profile: "current-review", version: 3, builtin: false, config },
  { profile: "component-bound", version: 2, builtin: false,
    config: { ...config, components: { role: { key: "bound-role", version: 1 } } } },
];
const writes = [], unknown = [], pageErrors = [];
const profiles = structuredClone(initial);
let denyNextCreate = false;
const browser = await chromium.launch({
  headless: true,
  ...(process.env.AEGIS_CONFIG_UI_BROWSER ? { executablePath: process.env.AEGIS_CONFIG_UI_BROWSER } : {}),
});
let activePage;
try {
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, reducedMotion: "reduce" });
  async function preparePage(role) {
    const page = await context.newPage();
    page.on("pageerror", error => pageErrors.push(error.message));
    await page.route("**/v1/**", async route => {
      const req = route.request(), url = new URL(req.url());
      const respond = (data, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(data) });
      if (url.pathname === "/v1/identity") return respond({ actor: "fixture-owner" });
      if (url.pathname === "/v1/projects") return respond({ items: [{ id: 1, name: "配置导入验证", my_role: role }], next_after: null });
      if (url.pathname.endsWith("/events/head")) return respond({ last_event_id: 0 });
      if (url.pathname.endsWith("/events")) return respond({ items: [], next_after: null });
      const root = "/v1/projects/1/agent-configs";
      if (url.pathname === root && req.method() === "GET") return respond(profiles);
      if (url.pathname === root && req.method() === "POST") {
        assert.equal(role, "owner");
        if (denyNextCreate) { denyNextCreate = false; return respond({ code: "conflict" }, 409); }
        const body = req.postDataJSON();
        assert(!profiles.some(p => p.profile === body.profile), "attempted to overwrite an existing profile");
        writes.push(body);
        const saved = { ...body, version: 1, builtin: false };
        profiles.push(saved);
        return respond(saved, 201);
      }
      if (url.pathname.startsWith(root + "/")) {
        const tail = url.pathname.slice(root.length + 1), key = decodeURIComponent(tail.split("/")[0]);
        const p = profiles.find(row => row.profile === key);
        if (p && tail.endsWith("/history")) return respond({ items: [{ version: p.version, config: p.config, created_by: "fixture-owner", created_at: "2026-12-08" }] });
        if (p && !tail.includes("/")) return respond(p);
      }
      unknown.push(`${req.method()} ${url.pathname}`);
      return respond({ code: "unexpected_test_request" }, 404);
    });
    await page.goto(`${baseURL}/#/prompt?project=1`);
    await page.getByRole("heading", { name: "提示词工作室" }).waitFor();
    return page;
  }
  const page = await preparePage("owner");
  activePage = page;
  // The component uses a named section; resolve it independently of Panel markup.
  const form = page.locator('section[aria-label="导入专业配置"]');
  await form.waitFor();
  assert.equal(await form.getByLabel("专业配置", { exact: true }).inputValue(), "research-source-mechanism");
  await form.getByLabel("基础配置").selectOption("document-review@1");
  await form.getByRole("button", { name: "生成可编辑预览" }).click();
  const preview = form.getByLabel("配置 JSON 预览（可编辑）");
  let value = JSON.parse(await preview.inputValue());
  const sourcePatch = pack.profiles.find(p => p.profile_key_suggestion === "research-source-mechanism").configuration_patch;
  assert.deepEqual(value, { ...config, ...sourcePatch });
  assert.equal(writes.length, 0, "preview must not save or invoke anything");
  const library = form.getByRole("region", { name: "专业配置完整内容库" });
  await library.getByText("2 个角色 · 7 个领域 · 4 个详细方法 · 3 个快捷预设", { exact: true }).waitFor();
  const libraryToggle = library.getByText("查看完整内容库与接入状态", { exact: true });
  await libraryToggle.click();
  const roleLabels = { "role.research-coordinator": "主研究 Agent", "role.professional-worker": "专业 Worker" };
  for (const item of [...pack.roles, ...pack.domains, ...pack.methods]) {
    const toggle = library.getByText(`${item.label ?? roleLabels[item.key]} · v${item.version}`, { exact: true });
    await toggle.click();
    assert.equal(await library.getByText(item.content, { exact: true }).textContent(), item.content);
    await toggle.click();
  }
  const search = library.getByLabel("查找角色、领域或方法");
  await search.fill("闭源与二进制");
  assert.equal(await library.getByText("闭源与二进制 · v1", { exact: true }).count(), 1);
  assert.equal(await library.getByText("Web/API 与业务逻辑 · v1", { exact: true }).count(), 0);
  await search.fill("nonexistent-module-42");
  assert.equal(await library.getByText("本组没有匹配内容。", { exact: true }).count(), 3);
  await search.fill("");
  for (const name of ["Semgrep", "Schemathesis", "REA / Ghidra", "GDB/MI / AFL++", "TShark", "Trivy / AWS Access Analyzer"]) {
    assert.equal(await library.getByText(name, { exact: true }).count(), 1);
  }
  await library.getByText(/安装、任务接入与实际验证状态均未知/).waitFor();
  assert.deepEqual(JSON.parse(await preview.inputValue()), value, "browsing the catalogue must not change the preview");
  assert.equal(writes.length, 0, "browsing must not create configurations or bind tools");
  await page.screenshot({ path: fileURLToPath(new URL("library-desktop.png", evidence)), fullPage: true });
  await page.setViewportSize({ width: 375, height: 812 });
  await library.scrollIntoViewIfNeeded();
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "library overflows at 375px");
  await page.screenshot({ path: fileURLToPath(new URL("library-mobile.png", evidence)), fullPage: true });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await libraryToggle.click();
  await form.getByLabel("新配置名称").fill("current-review");
  assert(await form.getByRole("button", { name: "保存为新配置" }).isDisabled());
  await form.getByLabel("专业配置", { exact: true }).selectOption("research-api-state-identity");
  assert(await form.getByRole("button", { name: "保存为新配置" }).isDisabled());
  assert.deepEqual(JSON.parse(await preview.inputValue()), value, "switching must retain unsaved text");
  await form.getByLabel("专业配置", { exact: true }).selectOption("research-source-mechanism");
  await form.getByRole("button", { name: "重新生成预览并覆盖编辑" }).click();
  await page.screenshot({ path: fileURLToPath(new URL("desktop.png", evidence)), fullPage: true });
  denyNextCreate = true;
  await form.getByRole("button", { name: "保存为新配置" }).click();
  await form.getByText("记录状态已变化，请刷新").waitFor();
  assert.equal(writes.length, 0);
  await form.getByRole("button", { name: "保存为新配置" }).click();
  await form.getByText("配置已保存；尚未启动模型或工具。", { exact: true }).waitFor();
  assert.equal(writes.length, 1);
  assert.deepEqual(writes[0], { profile: "research-source-mechanism", config: { ...config, ...sourcePatch } });
  assert.deepEqual(profiles.find(p => p.profile === "current-review"), initial[1]);
  await page.getByRole("button", { name: /research-source-mechanism · 当前/ }).click();
  await page.getByRole("heading", { name: "research-source-mechanism 配置详情" }).waitFor();
  await page.getByText("configured-model", { exact: true }).waitFor();
  await form.getByLabel("基础配置").selectOption("component-bound@2");
  await form.getByRole("button", { name: "生成可编辑预览" }).click();
  await form.getByText(/由组件版本提供/).waitFor();
  assert.equal(writes.length, 1);
  await page.setViewportSize({ width: 375, height: 812 });
  await form.scrollIntoViewIfNeeded();
  await page.screenshot({ path: fileURLToPath(new URL("mobile.png", evidence)), fullPage: true });
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "horizontal overflow at 375px");
  const viewer = await preparePage("viewer");
  assert.equal(await viewer.locator('section[aria-label="导入专业配置"]').count(), 0);
  assert.deepEqual(pageErrors, []);
  assert.deepEqual(unknown, []);
  console.log("PASS complete read-only 2-role/7-domain/4-method catalogue, verbatim text, search, tool-status boundaries, unchanged preview, source preset save/readback, preserved settings, duplicate name, stale preview, error retry, component conflict, viewer visibility and 375px layout; mock API only.");
} catch (error) {
  if (activePage) {
    console.error("UI failure state:", JSON.stringify({ url: activePage.url(), writes, unknown, pageErrors }));
    console.error((await activePage.locator('section[aria-label="导入专业配置"]').innerText().catch(() => "import panel absent")));
    await activePage.screenshot({ path: fileURLToPath(new URL("failure.png", evidence)), fullPage: true });
  }
  throw error;
} finally { await browser.close(); }
