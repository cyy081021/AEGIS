import assert from "node:assert/strict";
import path from "node:path";
import {createInterface} from "node:readline";
import {chromium} from "playwright";

const lines = createInterface({input:process.stdin});
const f = JSON.parse((await lines[Symbol.asyncIterator]().next()).value);
const options = process.platform === "win32" ? {executablePath:"C:/Program Files/Google/Chrome/Application/chrome.exe"} : {};
const browser = await chromium.launch(options);
const errors = [];
async function login(actor) {
  const page = await browser.newPage({viewport:{width:1440,height:960},locale:"zh-CN"});
  page.setDefaultTimeout(14000);
  page.on("pageerror",e=>errors.push(e.message));
  await page.goto(f.origin);
  await page.getByLabel("访问令牌").fill(f.keys[actor]);
  await page.getByRole("button",{name:"连接",exact:true}).click();
  await page.getByRole("navigation").waitFor();
  return page;
}
const route = (page,view,params) => page.goto(f.origin+"/#/"+view+"?"+new URLSearchParams(params));
const section = (page,title) => page.getByRole("region",{name:title});
const button = (scope,name) => scope.getByRole("button",{name,exact:true});
const read = (page,url) => page.evaluate(async target=>{
  const r=await fetch(target,{cache:"no-store"});
  return {status:r.status,data:await r.json()};
},url);
const capture = (page,label) => page.screenshot({path:path.join(f.out,label),animations:"disabled",fullPage:true});

let currentPage;
try {
  const page = await login("owner");
  currentPage=page;
  const task = {project:f.project,conversation:f.destination,snapshot:f.snapshot};
  await route(page,"agent",task);
  await page.getByText("跨会话历史资料",{exact:true}).click();
  const history=section(page,"历史授权与来源选择");
  await history.getByRole("combobox",{name:/^源会话/}).selectOption(String(f.source));
  await history.getByLabel("授权截至助手消息").selectOption("4");
  await button(history,"授权所选历史前缀").click();
  await history.getByText(/历史授权 #\d+ 已建立/).waitFor();
  await history.getByText(f.new_goal,{exact:true}).waitFor();
  await history.getByText(f.old_goal,{exact:true}).waitFor();
  const grant=new URLSearchParams(page.url().split("?").at(-1)).get("historyGrant");
  assert.match(grant,/^[1-9]\d*$/);
  await history.getByLabel("历史模型调用").selectOption(String(f.past1));
  const old=history.getByRole("listitem").filter({hasText:/历史引用 #1 · inventory[\s\S]* · v1 · /});
  await old.getByText("预览历史原文",{exact:true}).click();
  await old.getByText(new RegExp(f.source_v1_excerpt)).waitFor();
  assert.equal(await old.getByText(/Private heading/).count(),0);
  await old.getByLabel("指定原件字节范围").check();
  await old.getByLabel("开始字节",{exact:true}).fill(String(f.range_start));
  await old.getByLabel("结束字节（不含）").fill(String(f.range_end));
  await button(old,"选入此历史来源").click();
  await button(history,"选入原件定位").click();
  await history.getByLabel("历史模型调用").selectOption(String(f.past2));
  await button(history,"选入此历史来源").click();
  await capture(page,"history-selection.png");

  await page.getByLabel("文档问题").fill("Compare the two explicitly chosen historical inventory excerpts.");
  const sent=page.waitForResponse(r=>r.request().method()==="POST" && r.url().endsWith(`/conversations/${f.destination}/messages`));
  await button(page,"追加文档问题").click();
  const submitted=await sent;
  assert.equal(submitted.status(),202);
  const payload=submitted.request().postDataJSON();
  assert.equal(payload.history_grant_id,Number(grant));
  assert.equal(payload.context_snapshot_id,f.snapshot);
  assert.equal(payload.history_sources.contract,"history-source-selection@1");
  assert.deepEqual(payload.history_sources.sources.map(s=>[s.invocation_id,s.citation,s.version]),[[f.past1,1,1],[f.past1,2,1],[f.past2,1,2]]);
  const invocation=(await submitted.json()).invocation_id;
  await page.getByText(`模型调用 #${invocation} · 结果已接纳`,{exact:true}).waitFor();
  const ledgerURL=`/v1/projects/${f.project}/invocations/${invocation}`;
  const ledger=await read(page,ledgerURL);
  assert.equal(ledger.status,200);
  assert.deepEqual(ledger.data.source_refs.map(ref=>ref.citation_index),[1,2,3]);
  assert.deepEqual(ledger.data.source_refs.map(ref=>ref.historical_origin?.invocation_id ?? null),[null,f.past1,f.past2]);
  assert.deepEqual(ledger.data.source_refs[1].range,{start:f.range_start,end:f.range_end});
  const effective=JSON.stringify(ledger.data.effective_messages);
  assert(effective.includes("reference_only"));
  assert(!effective.includes(f.old_goal) && !effective.includes("Old uncertainty:") && !effective.includes("Private heading"));
  await route(page,"context",{project:f.project,invocation});
  await page.getByText("当前任务来源（1）",{exact:true}).click();
  await page.getByText("已送达历史资料（2）",{exact:true}).click();
  await page.getByText(new RegExp(`历史会话 #${f.source} · 调用 #${f.past1} · 原引用 #1`)).waitFor();
  await page.getByText("实际输入消息",{exact:true}).click();
  await capture(page,"invocation-provenance.png");

  await route(page,"agent",{...task,historyGrant:grant});
  await page.getByText("跨会话历史资料",{exact:true}).click();
  const revoked=page.waitForResponse(r=>r.request().method()==="DELETE" && r.url().endsWith(`/history-grants/${grant}`));
  await button(history,"撤销此历史授权").click();
  assert.equal((await revoked).status(),200);
  await history.getByText(f.old_goal,{exact:true}).waitFor({state:"detached"});
  assert([403,404].includes((await read(page,ledgerURL)).status));
  console.log("PASS A07 UI grant, UTF-8 range, second version, locator, exact delivery and revocation over actual PostgreSQL");

  const editor=await login("editor");
  currentPage=editor;
  await route(editor,"executions",{project:f.research_project});
  await editor.getByLabel("固定验证运行编号").fill(String(f.research_run));
  await button(editor,"查看固定验证").click();
  await editor.getByText("缺少证据",{exact:true}).waitFor();
  await editor.getByText("暂无已接纳的操作。",{exact:true}).waitFor();
  await capture(editor,"research-needs-evidence.png");
  await button(editor,`Invocation #${f.research_invocation}`).click();
  await section(editor,"研究行动复核").getByText("request_evidence",{exact:true}).waitFor();
  await section(editor,"研究行动复核").getByText(/compare_boundary/).waitFor();
  await section(editor,"正式结果").getByText(/结果已接纳/).waitFor();
  await section(editor,"Provider 派发记录").getByText("2048 tokens",{exact:true}).waitFor();
  await section(editor,"Provider 派发记录").getByText("12 tokens",{exact:true}).waitFor();
  await capture(editor,"research-action-review.png");
  await route(editor,"executions",{project:f.research_project,researchRun:f.research_run});
  await button(editor,"查看能力状态与授权").click();
  await editor.getByText("openai / gpt-6.2-sol",{exact:true}).waitFor();
  await route(editor,"context",{project:f.receipt_project,invocation:f.receipt_invocation});
  await editor.getByText("当前任务来源（5）",{exact:true}).click();
  await button(editor,`执行 #${f.receipt_execution} · stderr[0]`).click();
  await editor.getByRole("heading",{name:`研究执行收据 #${f.receipt_execution}`}).waitFor();
  const stderr=editor.getByRole("listitem").filter({hasText:/stderr\[0\].*52 字节/});
  const artifactURL=await stderr.getByRole("link",{name:"下载固定原件"}).getAttribute("href");
  const original=await editor.request.get(f.origin+artifactURL);
  assert.equal(original.status(),200);
  assert.equal(await original.text(),f.receipt_stderr);
  const link=button(section(editor,"执行观察出处"),`Observation #${f.receipt_observation} v1`);
  await link.waitFor();
  await capture(editor,"research-execution-provenance.png");
  await link.click();
  await editor.waitForURL(url=>url.hash.includes(`#/exploration?project=${f.receipt_project}&id=${f.receipt_observation}`));
  assert.deepEqual(errors,[]);
  console.log("PASS fixed research needs-evidence state, raw action review, accepted draft, capacity, fixture usage and capability link");
  console.log("PASS Invocation-to-Execution-to-Observation links, with exact downloaded stderr bytes");
} catch (error) {
  if (currentPage) {
    await capture(currentPage,"b06-browser-failure.png").catch(()=>{});
    console.error("Browser location",currentPage.url(),"visible text",(await currentPage.locator("body").innerText().catch(()=>"")).slice(-4500));
  }
  throw error;
} finally {
  await browser.close();
  lines.close();
  process.stdin.destroy();
}
