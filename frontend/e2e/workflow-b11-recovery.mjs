import assert from "node:assert/strict";
import { writeFile } from "node:fs/promises";
import path from "node:path";
import { createInterface } from "node:readline";
import { chromium } from "playwright";

const lines = createInterface({ input: process.stdin });
const records = lines[Symbol.asyncIterator]();
async function fixture(command) {
  console.log("FIXTURE " + command);
  return JSON.parse((await records.next()).value);
}
const config = JSON.parse((await records.next()).value);
const windows = process.platform === "win32"
  ? { executablePath: "C:/Program Files/Google/Chrome/Application/chrome.exe" } : {};
const browser = await chromium.launch({ ...windows, headless: true });
const page = await browser.newPage({ locale: "zh-CN", viewport: { width: 1440, height: 1020 } });
page.setDefaultTimeout(20000);
const root = "/v1/projects/" + config.project;
const runPath = id => root + "/workflow-runs/" + id;
const privatePath = id => runPath(id) + "/fixed-inputs";
const invocation = id => runPath(id) + "/steps/analyze/invocation";
const button = name => page.getByRole("button", { name, exact: true });
const activation = button("激活模型分析");
const fixed = page.getByText("运行固定输入", { exact: true });
const stageView = page.locator("[data-analysis-stage]");
const errors = [];
const evidence = { stages: {}, races: [], public_rendering: {} };
page.on("pageerror", err => errors.push(String(err)));

async function sign(actor) {
  await page.getByLabel("访问令牌").fill(config.keys[actor]);
  await button("连接").click();
  await page.getByRole("navigation").waitFor();
}
async function route(run, project = config.project) {
  await page.goto(config.origin + "/#/workflows?" + new URLSearchParams({ project, ...(run ? {run} : {}) }));
  await page.getByRole("heading", { name: "工作流目录", exact: true }).waitFor();
}
async function reply(url) {
  return page.evaluate(async url => {
    const r = await fetch(url, {cache: "no-store"});
    return {status:r.status, cache:r.headers.get("cache-control"), body:await r.json()};
  }, url);
}
async function checkpoint(id, stage) {
  await page.locator('[data-analysis-stage="' + stage + '"]').waitFor();
  const r = await reply(privatePath(id));
  assert.equal(r.status, 200);
  assert.match(r.cache, /\bprivate\b/);
  assert.match(r.cache, /\bno-store\b/);
  assert.equal(r.body.analysis.stage, stage);
  assert.equal(r.body.original_integrity, "not_rechecked");
  const counts = await fixture("COUNTS");
  evidence.stages[stage] ??= { ...r, counts };
  return r.body;
}
function noLeak(value) {
  const protectedKeys = new Set(["context_snapshot_id", "snapshot_id", "snapshot_digest", "input_bindings",
    "fixed_sources", "invocation_id", "conversation_id", "request_body_utf8", "effective_messages_utf8", "result_ref"]);
  if (Array.isArray(value)) value.forEach(noLeak);
  else if (value && typeof value === "object") for (const [k,v] of Object.entries(value)) {
    assert(!protectedKeys.has(k), "private key in public DTO: " + k);
    noLeak(v);
  }
}
async function unchanged(before) {
  assert.deepEqual(await fixture("COUNTS"), before);
}
async function snapshotCompare(binding) {
  const pinned = config.snapshot.fixed_sources;
  assert.equal(binding.context_snapshot_id, String(config.snapshot.id));
  assert.equal(binding.snapshot_digest, config.snapshot.digest);
  for (const [slot, n] of [["reference", 1], ["observed", 2]]) {
    const m = binding.input_slots[slot].members;
    assert.deepEqual(m.map(x => x.ordinal), [n]);
    const original = pinned[n-1];
    assert.deepEqual(m.map(({kind,id,version,representation,range,original_sha256,excerpt_sha256}) =>
      ({kind,id:String(id),version,representation,range,original_sha256,excerpt_sha256})), [{
      kind:original.kind,id:String(original.id),version:original.version,representation:original.representation,
      range:original.range,original_sha256:original.original_sha256,excerpt_sha256:original.excerpt_sha256,
    }]);
    assert(binding.input_slots[slot].type_ref);
  }
}
async function screenshot(name) {
  await page.screenshot({path:path.join(config.out, name + ".png"), animations:"disabled"});
}
async function activate(message, id) {
  await page.getByLabel("Manifest 编号").fill(String(config.manifest.id));
  await page.getByLabel("Manifest 版本").fill(String(config.manifest.version));
  await page.getByLabel("分析问题").fill(message);
  const committed = page.waitForResponse(r => new URL(r.url()).pathname === invocation(id) && r.request().method() === "POST");
  await activation.click();
  assert.equal((await committed).status(), 201);
}
async function holdPrivate(id) {
  const {promise: arrived, resolve: received, reject: failed} = Promise.withResolvers();
  const {promise: gate, resolve: release} = Promise.withResolvers();
  const {promise: done, resolve: result} = Promise.withResolvers();
  const timeout = setTimeout(() => failed(new Error("Private read did not reach the controlled response barrier")), 15000);
  await page.route(config.origin + privatePath(id), async r => {
    try {
      const real = await r.fetch({timeout:12000});
      received({status:real.status(), stage:(await real.json()).analysis?.stage});
      await gate;
      try {
        await r.fulfill({response:real});
        result("released");
      } catch {
        result("browser_abort");
      }
    } catch (err) {
      failed(err);
      result("capture_error");
    }
  }, {times:1});
  await button("刷新步骤状态").click();
  const captured = await arrived.finally(() => clearTimeout(timeout));
  assert.equal(captured.status, 200);
  return {captured, release, done};
}
async function race(name, id, change, assertCurrent) {
  const held = await holdPrivate(id);
  try {
    const after = await change();
    await assertCurrent();
    await page.evaluate(stage => {
      window.b11Stale = [];
      const inspect = () => {
        const matched = document.querySelector('[data-analysis-stage="' + stage + '"]');
        if (matched) window.b11Stale.push(matched.textContent);
      };
      window.b11Observer = new MutationObserver(inspect);
      window.b11Observer.observe(document.querySelector("#content"), {childList:true, subtree:true});
    }, held.captured.stage);
    held.release();
    const disposition = await held.done;
    await assertCurrent();
    // Allow React to process the interception completion, then verify transient and final output.
    assert.deepEqual(await page.evaluate(async () => {
      await new Promise(requestAnimationFrame);
      await new Promise(requestAnimationFrame);
      window.b11Observer.disconnect();
      return window.b11Stale;
    }), []);
    evidence.races.push({name, starting_response:held.captured, browser_disposition:disposition,
      stale_rendered:false, authoritative_after:after ?? null});
  } finally {
    held.release();
  }
}
async function absent() {
  assert.equal(await fixed.count(), 0);
  assert.equal(await activation.count(), 0);
  assert.equal(await stageView.count(), 0);
}

try {
  await page.goto(config.origin);
  await sign("editor");
  await route(config.run);
  const first = await checkpoint(config.run, "awaiting_confirmation");
  await snapshotCompare(first);
  assert.equal(await activation.count(), 0);
  await fixed.click();
  await page.getByText("本次读取未重新校验原件。", {exact:false}).waitFor();
  const before = await fixture("COUNTS");
  await page.reload();
  assert.deepEqual(await checkpoint(config.run, "awaiting_confirmation"), first);
  assert.notEqual((await fixture("RESTART")).pid, config.service_pid);
  await page.reload();
  assert.deepEqual(await checkpoint(config.run, "awaiting_confirmation"), first);
  await unchanged(before);
  evidence.zero_read_writes_before_activation = before;
  await fixed.click();
  await screenshot("waiting-confirmation");

  await race("switch_project", config.run, async () => {
    await page.getByLabel("当前项目").selectOption(config.other);
    await page.waitForURL(url => url.hash.includes("project=" + config.other));
    assert.equal(await page.getByLabel("当前项目").inputValue(), config.other);
  }, absent);
  await route(config.run);
  await checkpoint(config.run, "awaiting_confirmation");

  await race("switch_identity", config.run, async () => {
    await button("断开连接").click();
    await sign("viewer");
    await route(config.run);
    const denial = await reply(privatePath(config.run));
    assert.equal(denial.status, 404);
    noLeak(denial.body);
    return denial.status;
  }, absent);
  await button("断开连接").click();
  await sign("owner");
  await route(config.run);
  await page.getByLabel("操作或复核理由").fill("Checked the two pinned inventory records.");
  await button("通过文档门禁").click();
  await button("断开连接").click();
  await sign("editor");
  await route(config.run);
  const ready = await checkpoint(config.run, "awaiting_activation");
  assert.deepEqual(ready.input_slots, first.input_slots);
  assert.equal(await page.getByLabel("运行绑定的快照编号").count(), 0);
  const beforeRun = await fixture("COUNTS");
  await page.reload();
  await activation.waitFor();
  await unchanged(beforeRun);
  await fixture("PAUSE_REPLY");
  await activate("second Compare both ordinary records; cite the fixed inputs.", config.run);
  await fixture("WAIT_REQUEST");
  const pending = await checkpoint(config.run, "invocation_pending");
  assert(!pending.analysis.result_committed);
  const beforePending = await fixture("COUNTS");
  await page.reload();
  await checkpoint(config.run, "invocation_pending");
  await unchanged(beforePending);
  assert.equal(await activation.count(), 0);
  await screenshot("accepted-awaiting-model");
  await fixture("RELEASE_REPLY");
  const result = await checkpoint(config.run, "result_committed");
  assert(result.analysis.result_committed);
  await page.getByText("后继步骤消费及结果出处", {exact:true}).click();
  await page.getByText(/Record B reports the observed sample/).first().waitFor();
  await page.getByText("本次分析的固定来源", {exact:true}).click();
  await page.getByText(/mismatch · observed · artifact #/).waitFor();
  await screenshot("committed-provenance");
  const privateResult = await reply(invocation(config.run));
  assert.equal(privateResult.status, 200);
  const archive = privateResult.body.archive_checkpoint_outputs.archive;
  assert.deepEqual(archive.citations, [1,2]);
  assert.equal(String(privateResult.body.invocation_id), archive.result_ref.invocation_id);

  await route(config.unknown);
  await activation.waitFor();
  await activate("unknown Compare the two fixed inventory samples.", config.unknown);
  const retained = await checkpoint(config.unknown, "invocation_unknown");
  const beforeUnknown = await fixture("COUNTS");
  evidence.unknown_restart = await fixture("RESTART");
  await page.reload();
  assert.deepEqual(await checkpoint(config.unknown, "invocation_unknown"), retained);
  assert.equal(await activation.count(), 0);
  await unchanged(beforeUnknown);
  await screenshot("outcome-unknown");
  evidence.zero_read_writes_unknown = beforeUnknown;

  await button("断开连接").click();
  await sign("viewer");
  await route(config.run);
  for (const suffix of ["", "/steps?limit=50", "/steps?limit=1"]) {
    const data = await reply(runPath(config.run) + suffix);
    assert.equal(data.status, 200);
    noLeak(data.body);
    evidence.public_rendering[suffix || "run"] = data.body;
  }
  assert(evidence.public_rendering["/steps?limit=50"].items.some(s => s.checkpoint));
  for (const suffix of ["/events?limit=100", "/audit"]) {
    const data = await reply(root+suffix);
    assert.equal(data.status, 200);
    noLeak(data.body);
    const events = Array.isArray(data.body) ? data.body : data.body.items;
    const privateEvents = events.filter(e => e.action === "context.freeze" ||
      /^(coreb\.invocation\.|coreb\.conversation\.)/.test(e.action));
    assert(privateEvents.some(e => e.action.startsWith("context.freeze")));
    assert(privateEvents.some(e => e.action.startsWith("coreb.")));
    assert(privateEvents.every(e => Number(e.object_id) === 0), JSON.stringify(privateEvents));
    assert(events.some(e => e.action === "coreb.manifest.publish" && Number(e.object_id) > 0));
    assert(events.some(e => e.action === "gate.accept" && String(e.object_id) === config.run));
    evidence.public_rendering[suffix] = data.body;
  }
  const denied = await reply(privatePath(config.run));
  assert.equal(denied.status, 404);
  assert.match(denied.cache, /no-store/);
  noLeak(denied.body);
  evidence.public_rendering.viewer_private_error = denied;
  assert.equal((await reply(invocation(config.run))).status, 403);
  const viewerActivation = await page.evaluate(async ({url, manifest, binding}) => {
    const r = await fetch(url, {method:"POST", cache:"no-store",
      headers:{"Content-Type":"application/json","X-AEGIS-Workbench":"1"},
      body:JSON.stringify({request_key:"b11-viewer-write-denied", manifest:{id:manifest.id,version:manifest.version},
        expected_run_revision:binding.run_revision, expected_step_revision:binding.analysis.step_revision,
        message:"Read-only viewer must not activate this fixture."})});
    return {status:r.status, cache:r.headers.get("cache-control"), body:await r.json()};
  }, {url:invocation(config.run), manifest:config.manifest, binding:ready});
  assert([403,404].includes(viewerActivation.status));
  noLeak(viewerActivation.body);
  evidence.public_rendering.viewer_activation_denied = viewerActivation;
  await absent();

  await button("断开连接").click();
  await sign("editor");
  await route(config.unknown);
  await checkpoint(config.unknown, "invocation_unknown");
  await race("independent_grant_revoked", config.unknown, async () => {
    const updated = page.waitForResponse(r => new URL(r.url()).pathname === privatePath(config.unknown));
    await fixture("REVOKE_GRANT");
    assert.equal((await updated).status(), 200);
    const r = await reply(privatePath(config.unknown));
    assert.equal(r.body.analysis.stage, "unavailable");
    assert.equal(r.body.analysis.reason, "invocation_access_revoked");
    return r.body.analysis;
  }, async () => {
    await page.locator('[data-analysis-stage="unavailable"]').waitFor();
    assert.equal(await activation.count(), 0);
    assert.equal(await page.getByRole("button", {name:/查看 Invocation #/}).count(), 0);
  });
  await fixture("REGRANT");

  await route(config.run);
  await fixed.waitFor();
  const prior = (await fixture("MEMBER_EPOCH")).generation;
  const assertUnavailable = async () => {
    await page.getByRole("alert").filter({hasText:"运行固定输入读取失败"}).waitFor();
    await absent();
  };
  await race("member_generation_changed", config.run, async () => {
    await fixture("DOWNGRADE");
    await assertUnavailable();
    const now = (await fixture("MEMBER_EPOCH")).generation;
    assert(now > prior);
    return {before:prior, after:now, private_status:(await reply(privatePath(config.run))).status};
  }, assertUnavailable);

  await fixture("RESTORE_MEMBER");
  await route(config.run);
  await page.reload();
  await assertUnavailable();
  const current = (await fixture("NEW_GENERATION_RUN")).id;
  await route(current);
  await checkpoint(current, "awaiting_confirmation");
  const beforeRegrant = (await fixture("MEMBER_EPOCH")).generation;
  await race("membership_revocation_and_regrant", current, async () => {
    await fixture("REMOVE_MEMBER");
    const denied = await reply(privatePath(current));
    assert.equal(denied.status, 403);
    noLeak(denied.body);
    await fixture("RESTORE_MEMBER");
    const after = (await fixture("MEMBER_EPOCH")).generation;
    assert(after > beforeRegrant);
    if (!page.url().includes("run=" + current)) await route(current);
    return {before:beforeRegrant, after, absent_member_status:denied.status};
  }, assertUnavailable);
  await page.reload();
  await assertUnavailable();
  evidence.stages.permission_unavailable = await reply(privatePath(current));
  assert.equal(evidence.stages.permission_unavailable.status, 404);
  evidence.member_removal_regrant = {before:beforeRegrant, after:(await fixture("MEMBER_EPOCH")).generation,
    old_binding_after_regrant:404};
  assert.equal((await fixture("COUNTS")).sends, 2);
  const browserStorage = await page.evaluate(() =>
    [localStorage,sessionStorage].flatMap(s => Object.keys(s).map(k => [k,s.getItem(k)])));
  assert(!JSON.stringify(browserStorage).includes(first.snapshot_digest));
  assert(browserStorage.every(([key]) => key.startsWith("aegis.cursor.")));
  evidence.storage_keys = browserStorage.map(([key]) => key);
  assert.deepEqual(errors, []);
  await writeFile(path.join(config.out, "recovery-browser.json"), JSON.stringify(evidence, null, 2) + "\n");
  console.log("PASS six-stage Workflow recovery, fixed member integrity labels, obsolete browser responses and public DTO boundaries");
} catch (err) {
  await screenshot("failure").catch(() => {});
  console.error(page.url(), (await page.locator("#content").innerText().catch(() => "")).slice(0, 1800));
  throw err;
} finally {
  await browser.close();
  lines.close();
  process.stdin.destroy();
}
