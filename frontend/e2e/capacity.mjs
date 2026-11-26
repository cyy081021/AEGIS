import assert from "node:assert/strict";
import path from "node:path";
import {createInterface} from "node:readline";
import {chromium} from "playwright";

const lines=createInterface({input:process.stdin});
const fixture=JSON.parse((await lines[Symbol.asyncIterator]().next()).value);
const options=process.platform==="win32"?{executablePath:"C:/Program Files/Google/Chrome/Application/chrome.exe"}:{};
const browser=await chromium.launch(options);
try {
  const page=await browser.newPage({viewport:{width:1440,height:1040},locale:"zh-CN"});
  const errors=[];
  page.on("pageerror",e=>errors.push(e.message));
  await page.goto(fixture.origin);
  await page.getByLabel("访问令牌").fill(fixture.keys.owner);
  await page.getByRole("button",{name:"连接",exact:true}).click();
  await page.getByRole("navigation").waitFor();
  await page.goto(fixture.origin+"/#/context?project="+fixture.project);
  await page.getByLabel("模型调用编号").fill(String(fixture.invocation));
  await page.getByRole("button",{name:"查看输入预算"}).click();
  const budget=page.getByRole("region",{name:"调用预算"});
  await budget.getByText("实际输入精确计数",{exact:true}).waitFor();
  assert.equal(await budget.getByText(fixture.input_tokens+" tokens",{exact:true}).count(),2);
  await budget.getByText(/manual.*必要.*已选入/).waitFor();
  await page.getByText(fixture.input_sha256,{exact:true}).waitFor();
  await page.reload();
  await budget.getByText("Provider 报告输入").waitFor();
  await budget.scrollIntoViewIfNeeded();
  await budget.screenshot({path:path.join(fixture.out,"invocation-budget.png")});
  assert.deepEqual(errors,[]);
  console.log("PASS authenticated Context Inspector reads and reloads a real native invocation, exact count, provider usage, retained fixed source and input hash");
} finally {
  await browser.close();lines.close();process.stdin.destroy();
}
