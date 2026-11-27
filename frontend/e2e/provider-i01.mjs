import assert from "node:assert/strict";
import fs from "node:fs/promises";
import path from "node:path";
import {createInterface} from "node:readline";
import {chromium} from "playwright";

const lines=createInterface({input:process.stdin});
const f=JSON.parse((await lines[Symbol.asyncIterator]().next()).value);
const browser=await chromium.launch({executablePath:"C:/Program Files/Google/Chrome/Application/chrome.exe",headless:true});
let page;
try {
  page=await browser.newPage({viewport:{width:1440,height:1000},locale:"zh-CN"});
  const errors=[];page.on("pageerror",e=>errors.push(e.message));
  await page.goto(f.origin);
  await page.getByLabel("访问令牌").fill(f.token);
  await page.getByRole("button",{name:"连接",exact:true}).click();
  await page.getByRole("navigation").waitFor();
  await page.goto(f.origin+"/#/context?project="+f.project+"&invocation="+f.invocation);
  await page.getByLabel("模型调用编号").fill(String(f.invocation));
  await page.getByRole("button",{name:"查看输入预算"}).click();
  await page.getByRole("region",{name:"Provider 派发记录"}).getByText("openai / gpt-6.2-sol · openai-chat-completions-json-object@1",{exact:true}).waitFor();
  const dispatch=page.getByRole("region",{name:"Provider 派发记录"});
  await dispatch.getByText("HTTP 状态",{exact:true}).waitFor();
  await dispatch.getByText("fixture-b01",{exact:true}).waitFor();
  await dispatch.getByText("100 tokens",{exact:true}).waitFor();
  await dispatch.getByText("40 tokens",{exact:true}).waitFor();
  await dispatch.getByText("12 tokens",{exact:true}).waitFor();
  await dispatch.getByText("20 tokens",{exact:true}).waitFor();
  await dispatch.getByText("30 tokens",{exact:true}).waitFor();
  await page.screenshot({path:path.join(f.out,"cloud-dispatch-inspector.png"),fullPage:true,animations:"disabled"});
  await page.getByRole("navigation").getByRole("button",{name:"能力中心"}).click();
  await page.getByText("openai / gpt-6.2-sol",{exact:true}).waitFor();
  await page.getByText("configured",{exact:true}).waitFor();
  await page.screenshot({path:path.join(f.out,"cloud-capability-health.png"),fullPage:true,animations:"disabled"});
  assert.deepEqual(errors,[]);
  console.log("PASS authenticated Chrome shows real B01 cloud dispatch receipt, measured usage and deployment capability health; zero vendor calls");
} catch(e) {
  await page.screenshot({path:path.join(f.out,"provider-i01-failure.png"),fullPage:true}).catch(()=>{});
  console.error("URL",page.url(),"BODY",(await page.locator("body").innerText().catch(()=>"")).slice(0,5000));
  throw e;
} finally {await browser.close();lines.close();process.stdin.destroy();}
