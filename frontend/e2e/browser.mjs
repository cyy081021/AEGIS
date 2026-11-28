import { chromium } from "playwright";
import { strict as assert } from "node:assert";
import { createInterface } from "node:readline";
import fs from "node:fs/promises";
import path from "node:path";
import os from "node:os";
const lines = createInterface({ input: process.stdin })[Symbol.asyncIterator]();
const input = async () => JSON.parse((await lines.next()).value);
const f = await input();
const fixture = async (name) => {
  console.log("FIXTURE " + name);
  assert((await input()).ok);
};
const options =
  process.platform === "win32"
    ? {
        executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe",
      }
    : {};
const browser = await chromium.launch({ ...options, headless: true });
const ctx = await browser.newContext({
  viewport: { width: 1440, height: 1000 },
  locale: "zh-CN",
  acceptDownloads: true,
});
const page = await ctx.newPage();
page.setDefaultTimeout(10000);
const errors = [];
page.on("pageerror", (e) => errors.push(e.message));
const route = async (slug, project = f.project, params = {}) => {
  const q = new URLSearchParams({ project: String(project), ...params });
  await page.goto(f.origin + "/#/" + slug + "?" + q);
  await page.locator(".page-kicker").waitFor();
};
const click = (name) => page.getByRole("button", { name, exact: true }).click();
const read = async (suffix) =>
  page.evaluate(async (p) => {
    const r = await fetch("/v1" + p);
    return { status: r.status, data: await r.json() };
  }, suffix);
const api = async (suffix) => {
  const r = await read(suffix);
  assert.equal(r.status, 200, suffix);
  return r.data;
};
const p = "/projects/" + f.project;
const sign = async (key) => {
  await page.getByLabel("访问令牌").fill(key);
  await click("连接");
  await page.getByRole("navigation").waitFor();
};
const capture = (name) =>
  page.screenshot({ path: path.join(f.out, name), animations: "disabled" });
try {
  await page.goto(f.origin);
  await sign(f.keys.owner);
  await page.getByRole("heading", { name: "研究总览", exact: true }).waitFor();
  await page.locator(".timeline li").first().waitFor();
  await page
    .locator(".metric strong")
    .filter({ hasText: "4" })
    .first()
    .waitFor();
  await capture("dashboard.png");
  assert(
    (await ctx.cookies()).find((c) => c.name === "aegis_workbench")?.httpOnly,
  );
  assert.equal(
    await page.evaluate(
      (k) => JSON.stringify([localStorage, sessionStorage]).includes(k),
      f.keys.owner,
    ),
    false,
  );
  await page.reload();
  await page.getByRole("heading", { name: "研究总览", exact: true }).waitFor();
  await click("新建项目");
  await page.getByLabel("项目名称").fill("浏览器验收项目");
  await click("创建项目");
  await page.waitForFunction(
    () =>
      document.querySelector(".project-select select")?.selectedOptions[0]
        ?.text === "浏览器验收项目",
  );
  const created = await page.getByLabel("当前项目", { exact: true }).inputValue();
  await route("materials", created);
  await page.getByLabel("材料名称").fill("浏览器创建的材料");
  await page.getByLabel("材料正文").fill("Self-authored source from Chromium.");
  await click("添加材料");
  await page.getByRole("button", { name: /浏览器创建的材料/ }).click();
  await page
    .getByText("Self-authored source from Chromium.", { exact: true })
    .waitFor();
  const mats = await api("/projects/" + created + "/materials");
  assert.equal(mats.items.length, 1);
  console.log(
    "PASS browser login, HttpOnly session, reload, project creation and material write/read",
  );
  const bytes = Buffer.alloc(1_100_001, 0x6b);
  await page.getByLabel("本地制品文件").setInputFiles({
    name: "atlas-data.bin",
    mimeType: "application/octet-stream",
    buffer: bytes,
  });
  const uploaded = page.waitForResponse(
    (r) =>
      r.request().method() === "POST" && r.url().includes("/artifact-streams?"),
  );
  await click("上传制品文件");
  const uploadedResponse = await uploaded;
  assert.equal(uploadedResponse.status(), 201);
  const original = await uploadedResponse.json();
  assert.equal(original.byte_length, bytes.length);
  const originalLink = page.getByRole("link", { name: "下载固定版本原件" });
  const firstVersion = page.waitForEvent("download");
  await originalLink.click();
  assert.deepEqual(await fs.readFile(await (await firstVersion).path()), bytes);
  await page.getByLabel("本地制品文件").setInputFiles({
    name: "atlas-v2.bin",
    mimeType: "application/octet-stream",
    buffer: Buffer.from("second version"),
  });
  const appended = page.waitForResponse(
    (r) =>
      (r.request().method() === "POST" &&
        r.url().includes("/streams?expected_revision=")) ||
      (r.request().method() === "POST" &&
        r.url().includes("/streams?filename=")),
  );
  await click("增加文件版本");
  assert.equal((await (await appended).json()).version, 2);
  await route("materials", created, {
    artifact: String(original.id),
    version: "1",
  });
  const old = page.waitForEvent("download");
  await originalLink.click();
  assert.deepEqual(await fs.readFile(await (await old).path()), bytes);
  console.log(
    "PASS browser binary upload >1 MiB, immutable append and byte-exact historical download",
  );
  await route("assets", f.project, {
    id: String(f.asset),
    node: String(f.asset),
    version: "1",
  });
  const assetV1Relation = `关系 contains：${f.asset} v1 → ${f.assetDoc} v1`;
  const assetV2Relation = `关系 documents：${f.asset} v2 → ${f.assetDoc} v1`;
  const assetGraph = page.getByRole("img", {
    name: "资产图，中心节点及邻接关系",
    exact: true,
  });
  await page.getByRole("cell", { name: "contains", exact: true }).waitFor();
  await assetGraph
    .locator(`g[role="img"][aria-label="${assetV1Relation}"]`)
    .waitFor({ state: "attached" });
  assert.equal(
    await assetGraph
      .locator(`g[role="img"][aria-label="${assetV1Relation}"]`)
      .count(),
    1,
  );
  assert.equal(
    await assetGraph
      .locator(`g[role="img"][aria-label="${assetV2Relation}"]`)
      .count(),
    0,
  );
  assert.equal(
    await page.getByRole("button", { name: "保存为新版本" }).count(),
    0,
  );
  assert(await page.getByRole("button", { name: "添加固定关系" }).isDisabled());
  await click("下一版本");
  await page.getByRole("cell", { name: "documents", exact: true }).waitFor();
  await assetGraph
    .locator(`g[role="img"][aria-label="${assetV2Relation}"]`)
    .waitFor({ state: "attached" });
  assert.equal(
    await assetGraph
      .locator(`g[role="img"][aria-label="${assetV2Relation}"]`)
      .count(),
    1,
  );
  assert.equal(
    await assetGraph
      .locator(`g[role="img"][aria-label="${assetV1Relation}"]`)
      .count(),
    0,
  );
  await route("exploration", f.project, {
    id: String(f.observation),
    node: String(f.observation),
    version: "1",
  });
  const explorationGraph = page.getByRole("img", {
    name: "探索图，中心节点及邻接关系",
    exact: true,
  });
  await explorationGraph
    .locator(
      `g[role="img"][aria-label="关系 supports：${f.observation} v1 → ${f.conclusion} v1"]`,
    )
    .waitFor({ state: "attached" });
  await page.getByRole("cell", { name: "supports", exact: true }).waitFor();
  console.log(
    "PASS two graph namespaces, historical version navigation and fixed endpoint versions in directed edges",
  );
  await route("workflows");
  await page
    .getByRole("heading", { name: "工作流目录", exact: true })
    .waitFor();
  const presets = page.getByRole("button", { name: /选择此预设|使用此预设/ });
  await presets.first().waitFor();
  assert.equal(await presets.count(), 4);
  const previews = page.locator('[data-workflow-availability="unavailable"]');
  assert.equal(await previews.count(), 4);
  assert.equal(await previews.getByRole("button").count(), 0);
  await presets.first().click();
  await page
    .getByRole("combobox", { name: /^工作单元/ })
    .selectOption(String(f.job));
  await page.getByLabel(/材料来源/).selectOption(String(f.material));
  const started = page.waitForResponse(
    (r) =>
      r.request().method() === "POST" && r.url().endsWith("/agent-sessions"),
  );
  await click("开始档案分析");
  const accepted = await started;
  assert.equal(accepted.status(), 202);
  const sid = (await accepted.json()).id;
  const reportButton = page.getByRole("button", { name: "读取档案草稿报告" });
  await reportButton.waitFor({ timeout: 20000 });
  await reportButton.click();
  const saved = page.waitForEvent("download");
  await click("下载 JSON 报告");
  const file = await saved;
  const report = JSON.parse(await fs.readFile(await file.path(), "utf8"));
  assert.equal(report.kind, "archive_session_draft");
  assert.equal(report.session_id, sid);
  assert.equal(report.source_refs[0].id, f.material);
  assert.equal((await api(p + "/jobs/" + f.job)).state, "queued");
  assert.equal((await api(p + "/findings/" + f.finding)).status, "candidate");
  console.log(
    "PASS real builtin archive workflow, persisted invocation and tool, browser report download; job and finding remain independent",
  );
  const reads = [];
  const observe = (req) => {
    if (req.method() === "GET") reads.push(new URL(req.url()).pathname);
  };
  page.on("request", observe);
  await route("context", f.project, { kind: "session", id: String(sid) });
  await page.getByText("call_recorded", { exact: true }).first().waitFor();
  await page.getByText("raw_content", { exact: true }).first().waitFor();
  page.off("request", observe);
  assert(reads.includes("/v1" + p + "/agent-sessions/" + sid + "/context"));
  assert(!reads.includes("/v1" + p + "/agent-sessions/" + sid));
  await capture("context-inspector.png");
  console.log(
    "PASS standalone context disclosure traces recorded delivery without fetching full historical prompt",
  );
  await route("reviews", f.project, { id: String(f.finding) });
  await page
    .getByLabel("候选发现", { exact: true })
    .selectOption(String(f.finding));
  await page.getByLabel(/证据集合版本/).fill("1");
  await page.getByLabel(/复核状态/).selectOption("confirmed");
  await page
    .getByLabel("复核理由", { exact: true })
    .fill("人工逐项核对发布说明及固定来源。");
  const reviewed = page.waitForResponse(
    (r) => r.request().method() === "POST" && r.url().endsWith("/reviews"),
  );
  await click("记录复核");
  assert.equal((await reviewed).status(), 201);
  const reviews = await api(p + "/findings/" + f.finding + "/reviews");
  await page
    .getByLabel("本候选当前修订的确认复核")
    .selectOption(String(reviews.items[0].id));
  await page
    .getByLabel("验收理由", { exact: true })
    .fill("指定目标与本次具名复核一致。");
  const acceptance = page.waitForResponse(
    (r) => r.request().method() === "POST" && r.url().endsWith("/acceptances"),
  );
  await click("记录验收");
  assert.equal((await acceptance).status(), 201);
  await page.getByText("当前有效", { exact: true }).first().waitFor();
  const judgments = await api(p + "/findings/" + f.finding + "/acceptances");
  assert(
    judgments.items.some(
      (a) =>
        a.current &&
        a.actor === "owner" &&
        a.review_id === reviews.items[0].id &&
        a.goal_id === f.goal &&
        a.goal_version === 1,
    ),
  );
  console.log(
    "PASS independent evidence-set review and goal acceptance through owner UI",
  );
  await route("executions");
  await page
    .getByRole("combobox", { name: "制品", exact: true })
    .selectOption(String(f.artifact));
  const before = (await api(p + "/executions")).items.map((item) => item.id);
  const rejected = page.waitForResponse(
    (r) => r.request().method() === "POST" && r.url().endsWith("/executions"),
  );
  await click("请求校验");
  assert.equal((await rejected).status(), 403);
  await page.getByText("当前身份没有权限", { exact: true }).waitFor();
  assert.deepEqual(
    (await api(p + "/executions")).items.map((item) => item.id),
    before,
  );
  console.log(
    "PASS owner without independent execution grant receives 403 and creates no local execution",
  );
  await route("events");
  await page.locator(".timeline li").first().waitFor();
  let fail = true;
  await page.route(/\/events\?limit=50&after=/, (r) =>
    fail ? r.abort("connectionfailed") : r.continue(),
  );
  await page.locator(".feed-state").filter({ hasText: "重连中" }).waitFor();
  await fixture("EVENT");
  fail = false;
  await page
    .locator(".feed-state")
    .filter({ hasText: "已连接" })
    .waitFor({ timeout: 18000 });
  const head = (await api(p + "/events/head")).last_event_id;
  await page.waitForFunction(
    ({ proj, h }) =>
      sessionStorage.getItem("aegis.cursor.owner." + proj) === String(h),
    { proj: f.project, h: head },
  );
  const rendered = await page
    .locator(".timeline li")
    .evaluateAll((nodes) => nodes.map((n) => n.dataset.eventId));
  assert(rendered.length > 0 && rendered.every(Boolean));
  assert.equal(new Set(rendered).size, rendered.length);
  assert(rendered.includes(String(head)));
  await page.unroute(/\/events\?limit=50&after=/);
  console.log("PASS interrupted polling resumes at persisted project cursor");
  const routes = [
    "workspace",
    "materials",
    "assets",
    "exploration",
    "findings",
    "reviews",
    "tasks",
    "agent",
    "prompt",
    "context",
    "capabilities",
    "executions",
    "workflows",
    "events",
    "benchmark",
    "system",
  ];
  for (const slug of routes) {
    await route(slug);
    await page.locator("#content h1").waitFor();
    assert(
      !(await page.getByText("页面读取异常。", { exact: false }).count()),
      slug,
    );
  }
  await fixture("STATUS_OFFLINE");
  try {
    await page.reload();
    await page
      .getByRole("alert")
      .filter({ hasText: "服务暂时不可用" })
      .waitFor();
  } finally {
    await fixture("STATUS_RESTORE");
  }
  await page.reload();
  await page.getByText("ready", { exact: true }).first().waitFor();
  console.log(
    "PASS system screen displays real backend 503 and recovers after restoring the disposable version table",
  );
  const samples = [];
  for (let round = 0; round < 3; round++) {
    const started = performance.now();
    await route("assets", f.large);
    const nodes = page.locator("button.record").filter({ hasText: /seed-/ });
    await nodes.first().waitFor();
    assert.equal(await nodes.count(), 50);
    const first = await nodes.first().textContent();
    const draw = performance.now() - started;
    const nextStart = performance.now();
    await page
      .getByRole("button", { name: "下一页", exact: true })
      .first()
      .click();
    await page.waitForFunction(
      (t) =>
        ![...document.querySelectorAll("button.record")].some(
          (e) => e.textContent === t,
        ),
      first,
    );
    await nodes.first().waitFor();
    assert.equal(await nodes.count(), 50);
    assert.notEqual(await nodes.first().textContent(), first);
    const nextPageMs = performance.now() - nextStart;
    const adjacentStart = performance.now();
    await route("assets", f.large, {
      node: String(f.largeFirst),
      id: String(f.largeFirst),
      version: "1",
    });
    const graph = page.getByRole("img", { name: /资产图，中心节点及邻接关系/ });
    await graph
      .locator("line[marker-end]")
      .first()
      .waitFor({ state: "attached" });
    const drawn = await graph.locator('g[role="button"]').count();
    assert.equal(drawn, 2);
    samples.push({
      round: round + 1,
      load_ms: draw,
      next_page_ms: nextPageMs,
      adjacency_ms: performance.now() - adjacentStart,
      rows: 50,
      svg_nodes: drawn,
    });
  }
  await fs.writeFile(
    path.join(f.out, "graph-render.json"),
    JSON.stringify(
      {
        browser: browser.version(),
        os: os.platform(),
        graph_nodes: 10000,
        asset_nodes: 5000,
        exploration_nodes: 5000,
        graph_edges: 9998,
        viewport: [1440, 1000],
        method:
          "Browser wall time from navigation or click to 50 rendered node controls, and from opening a fixed-version node to a directed SVG edge with two endpoints. Includes localhost network and rendering waits.",
        samples,
      },
      null,
      2,
    ) + "\n",
  );
  await page
    .getByRole("img", { name: /资产图，中心节点及邻接关系/ })
    .scrollIntoViewIfNeeded();
  await capture("asset-graph.png");
  await route("dashboard");
  await page.setViewportSize({ width: 390, height: 844 });
  await page.locator(".timeline li").first().waitFor();
  await capture("mobile-dashboard.png");
  assert(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth + 1,
    ),
  );
  await page.getByLabel("打开导航").click();
  await page
    .getByRole("navigation")
    .getByRole("button", { name: "系统中心" })
    .click();
  await page.getByRole("heading", { name: "系统中心", exact: true }).waitFor();
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.getByRole("button", { name: "断开连接" }).click();
  await sign(f.keys.viewer);
  await route("materials", f.project, { id: String(f.material) });
  await page
    .getByText("Atlas 1.2 stores release notes as plain text.", { exact: true })
    .waitFor();
  assert.equal((await read("/projects/" + created + "/materials")).status, 403);
  await fixture("REVOKE");
  await page
    .getByText("Atlas 1.2 stores release notes as plain text.", { exact: true })
    .waitFor({ state: "detached", timeout: 15000 });
  assert.equal((await read(p + "/materials")).status, 403);
  assert.equal(
    await page.evaluate(
      (pr) => sessionStorage.getItem("aegis.cursor.viewer." + pr),
      f.project,
    ),
    null,
  );
  console.log(
    "PASS 17 destinations, 10,000-node dataset / 3 browser rounds, responsive navigation, isolation and revocation cleanup",
  );
  assert.deepEqual(errors, []);
  console.log("PASS production browser / Go / PostgreSQL");
} catch (e) {
  await page
    .screenshot({ path: path.join(f.out, "failure.png") })
    .catch(() => {});
  console.error(
    "URL",
    page.url(),
    "view:",
    (
      await page
        .locator("#content")
        .innerText()
        .catch(() => "")
    ).slice(0, 1500),
  );
  throw e;
} finally {
  await browser.close();
  lines.return?.();
  process.stdin.destroy();
}
