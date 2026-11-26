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
 await page.goto(f.origin+"/#/agent?project="+f.project);
 await click("发布固定实例清单");
 await page.getByText("清单摘要",{exact:false}).waitFor();
 for (let i=0;i<3;i++){
  await page.getByLabel("本轮固定材料").selectOption(String(f.material));
  await page.getByLabel("文档问题").fill(["What format do these notes use?","Which document supplies that fact?","Summarize our previous question."][i]);
  await click(i?"追加文档问题":"开始文档会话");
  await page.waitForFunction(n=>document.querySelectorAll("summary").length>=n && Array.from(document.querySelectorAll("summary")).filter(x=>x.textContent.includes("succeeded")).length>=n,i+1);
 }
 await page.reload();await page.getByText("模型草稿",{exact:true}).first().waitFor();assert.equal(await page.getByText("模型草稿",{exact:true}).count(),3);
 await click("结束文档会话");await page.getByText(/会话 #.*closed/).first().waitFor();
 assert.deepEqual(errors,[]);
 await page.screenshot({path:path.join(f.out,"restored-conversation.png")});
 console.log("PASS three turns, three draft messages, refresh and explicit stop");
} catch(e){
 console.error((await page.locator("#content").innerText().catch(()=>"")).slice(0,2400));throw e;
} finally {await browser.close();input.close();process.stdin.destroy();}
