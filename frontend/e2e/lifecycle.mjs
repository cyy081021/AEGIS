import assert from "node:assert/strict";
import path from "node:path";
import {createInterface} from "node:readline";
import {chromium} from "playwright";

const lines=createInterface({input:process.stdin});
const f=JSON.parse((await lines[Symbol.asyncIterator]().next()).value);
const options=process.platform==="win32"?{executablePath:"C:/Program Files/Google/Chrome/Application/chrome.exe"}:{};
const browser=await chromium.launch(options);
try {
  const page=await browser.newPage({viewport:{width:1440,height:1060},locale:"zh-CN"});
  const errors=[];
  page.on("pageerror",err=>errors.push(err.message));
  await page.goto(f.origin);
  await page.getByLabel("访问令牌").fill(f.keys.owner);
  await page.getByRole("button",{name:"连接",exact:true}).click();
  await page.getByRole("navigation").waitFor();
  await page.goto(f.origin+"/#/context?project="+f.project+"&invocation="+f.invocation);
  const view=page.getByRole("region",{name:"历史压缩"});
  await view.getByText("原始输入",{exact:true}).waitFor();
  await view.getByText("压缩后输入",{exact:true}).waitFor();
  await page.reload();
  await view.getByText(f.summary_sha,{exact:true}).waitFor();
  const details=view.getByText("父消息与固定出处");
  await details.focus();
  await details.press("Enter");
  await view.getByText(/消息 #1 · 用户记录/).waitFor();
  await view.getByText(/消息 #2 · 模型草稿/).waitFor();
  await view.getByText(/manual · 必要 · 已选入/).waitFor();
  await view.screenshot({path:path.join(f.out,"history-provenance.png")});

  const privacyPath="/v1/projects/"+f.project+"/invocations/"+f.private_id;
  await page.goto(f.origin+"/#/context?project="+f.project+"&invocation="+f.private_id);
  const hash=page.getByText(f.private_sha,{exact:true});
  await hash.first().waitFor();
  await page.context().setOffline(true);
  await hash.first().waitFor({state:"detached",timeout:12000});
  await page.context().setOffline(false);
  await hash.first().waitFor({timeout:20000});

  let resume, revalidate;
  const released=new Promise(resolve=>{resume=resolve;});
  const pending=new Promise(resolve=>{revalidate=resolve;});
  await page.route(url=>url.pathname===privacyPath,async route=>{
    revalidate();
    await released;
    await route.continue().catch(()=>{});
  });
  try {
    const revoke=await page.evaluate(async ({project,destination,grant})=>{
      const res=await fetch("/v1/projects/"+project+"/conversations/"+destination+"/history-grants/"+grant,{
        method:"DELETE",headers:{"X-AEGIS-Workbench":"1"}
      });
      return res.status;
    },{project:f.project,destination:f.destination,grant:f.private_grant});
    assert.equal(revoke,200);
    const timeout=AbortSignal.timeout(15000);
    await Promise.race([pending,new Promise((_,reject)=>timeout.addEventListener("abort",()=>reject(Error("no private revalidation")),{once:true}))]);
    // No denial response has arrived: the audit event alone must hide the old data.
    await hash.first().waitFor({state:"detached",timeout:3000});
    assert.equal(await page.getByText("跨会话授权出处",{exact:true}).count(),0);
    await page.screenshot({path:path.join(f.out,"history-revoked-pending.png")});
  } finally {
    resume();
  }
  await page.getByText("当前身份没有权限",{exact:true}).first().waitFor();
  console.log("PASS private Inspector hides stale bytes on offline, reauthorizes on reconnect and clears on consent event before stalled HTTP 403");
  assert.deepEqual(errors,[]);
  console.log("PASS authorised Context Inspector, reload, keyboard expansion, parent roles and retained fixed-source ranges");
} finally {
  await browser.close();lines.close();process.stdin.destroy();
}
