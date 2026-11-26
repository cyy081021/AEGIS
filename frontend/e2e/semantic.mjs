import {chromium} from "playwright";
import {createInterface} from "node:readline";
import path from "node:path";
import assert from "node:assert/strict";
const input=createInterface({input:process.stdin});
const f=JSON.parse((await input[Symbol.asyncIterator]().next()).value);
const browser=await chromium.launch(process.platform==="win32"?{executablePath:"C:/Program Files/Google/Chrome/Application/chrome.exe"}:{});
const page=await browser.newPage({viewport:{width:1440,height:1000},locale:"zh-CN"});
const errors=[];
page.on("pageerror",e=>errors.push(e.message));
const click=name=>page.getByRole("button",{name,exact:true}).click();
try {
 await page.goto(f.origin);
 await page.getByLabel("访问令牌").fill(f.keys.owner);await click("连接");
 await page.getByRole("navigation").waitFor();
 await page.goto(f.origin+"/#/context?project="+f.project);
 await page.getByText("登记或更新材料索引",{exact:true}).click();
 await page.getByLabel("索引材料").selectOption(String(f.material));await page.getByLabel("手册族").fill("Atlas");
 await page.getByLabel("资料版次").fill("1.2");await page.getByLabel("正文语言").fill("en");await click("更新索引");
 await page.getByText(/^已登记/).waitFor();
 await page.getByLabel("检索策略").selectOption("g8");
 await page.getByLabel("文档检索问题").fill("Atlas 1.2 stores release notes as plain text.");await click("准备多语言来源");
 const hit=page.locator("summary").filter({hasText:"已选入"});await hit.first().click();
 await page.getByText("原文字节",{exact:false}).first().waitFor();
 await page.reload();await hit.first().waitFor();await hit.first().click();
 assert.deepEqual(errors,[]);
 await page.screenshot({path:path.join(f.out,"prepared-search.png")});
 console.log("PASS indexed real text, prepared and reopened ranked provenance");
} catch(e){
 console.error((await page.locator("#content").innerText().catch(()=>"")).slice(0,2400));throw e;
} finally {await browser.close();input.close();process.stdin.destroy();}
