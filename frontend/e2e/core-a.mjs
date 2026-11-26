import { chromium } from "playwright";
import assert from "node:assert/strict";
import { createInterface } from "node:readline";
import path from "node:path";
const lines = createInterface({ input: process.stdin });
const fixture = JSON.parse((await lines[Symbol.asyncIterator]().next()).value);
const options = process.platform === "win32" ? {executablePath:"C:/Program Files/Google/Chrome/Application/chrome.exe"} : {};
const browser = await chromium.launch({...options,headless:true});
const page = await browser.newPage({viewport:{width:1440,height:1000},locale:"zh-CN"});
const errors=[];
page.on("pageerror",e=>errors.push(String(e)));
const capture = name => page.screenshot({path:path.join(fixture.out,name),animations:"disabled"});
const click = name => page.getByRole("button",{name,exact:true}).click();
async function status(text) {
  await page.waitForFunction(expected => Array.from(document.querySelectorAll(".panel p")).some(p => p.textContent.includes(expected)),text,{timeout:30000});
}
try {
  await page.goto(fixture.origin);
  await page.getByLabel("访问令牌").fill(fixture.keys.owner);
  await click("连接");
  await page.getByRole("navigation").waitFor();
  const url = slug => fixture.origin+"/#/"+slug+"?project="+fixture.project;
  await page.goto(url("workflows"));
  await click("发布文档核对定义");
  await page.getByLabel("已发布定义").selectOption({label:"ordinary-document-check"});
  await page.getByLabel("固定来源材料").selectOption(String(fixture.material));
  await click("启动固定版本");
  await status("waiting_review");
  await click("刷新步骤状态");
  await page.getByRole("button",{name:"通过文档门禁"}).waitFor();
  await page.getByLabel("附上具名复核").selectOption(String(fixture.review));
  await capture("workflow-review.png");
  await page.getByLabel("操作或复核理由").fill("已逐项核对发行说明和来源摘录。");
  await click("通过文档门禁");
  await status("succeeded");
  await page.reload();
  await status("succeeded");
  await page.getByText(new RegExp("复核 #" + fixture.review + "$")).first().waitFor();
  await capture("workflow-restored.png");
  await page.goto(url("context"));
  await page.getByLabel("检索问题", {exact:true}).fill("Atlas");
  await page.getByLabel("固定来源材料").selectOption([String(fixture.material)]);
  await click("准备并保存快照");
  await status("prepared");
  await page.getByText("查看来源摘录",{exact:true}).first().click();
  await page.getByText("Atlas 1.2 stores release notes as plain text.",{exact:true}).first().waitFor();
  await page.getByText("相同正文的 2 个材料来源",{exact:true}).click();
  await page.getByText("Archive mirror · material #"+fixture.alias,{exact:false}).waitFor();
  await page.getByText("排序依据",{exact:true}).first().click();
  await capture("prepared-context.png");
  await page.reload();
  await status("prepared");
  assert.deepEqual(errors,[]);
  console.log("PASS browser published a version, ran a pinned document, recorded a named gate, reopened the completed run and prepared source snapshot");
} catch(e) {
  console.error((await page.locator("#content").innerText().catch(()=>"")).slice(0,3000));
  await capture("core-browser-failure.png");
  throw e;
} finally {
  await browser.close(); lines.close(); process.stdin.destroy();
}
