import assert from "node:assert/strict";
import path from "node:path";
import {createInterface} from "node:readline";
import {chromium} from "playwright";

const lines=createInterface({input:process.stdin});
const iterator=lines[Symbol.asyncIterator]();
const next=async()=>JSON.parse((await iterator.next()).value);
const f=await next();
const options=process.platform==="win32"?{executablePath:"C:/Program Files/Google/Chrome/Application/chrome.exe"}:{};
const browser=await chromium.launch(options);
const errors=[];
const page=await browser.newPage({viewport:{width:1440,height:960},locale:"zh-CN"});
page.setDefaultTimeout(14000);
page.on("pageerror",e=>errors.push(e.message));
const click=(scope,name)=>scope.getByRole("button",{name,exact:true}).click();
const read=async url=>page.evaluate(async u=>{const r=await fetch(u,{cache:"no-store"});return {status:r.status,data:await r.json()};},url);
const api=async url=>{const r=await read(url);assert.equal(r.status,200,url);return r.data;};
const fixture=async name=>{console.log("FIXTURE "+name);assert((await next()).ok,name);};
const measurement=async(stage,data)=>{
  console.log(`A091_MEASURE_${stage} `+JSON.stringify(data));
  assert((await next()).ok,`measurement ${stage} acknowledgement`);
};
const route=async params=>page.goto(f.origin+"/#/agent?"+new URLSearchParams(params));
const out=label=>page.screenshot({path:path.join(f.out,label),animations:"disabled",fullPage:true});
const conversation=id=>`/v1/projects/${f.project}/conversations/${id}`;
const ledger=id=>`/v1/projects/${f.project}/invocations/${id}`;
const waitLedger=async(id,state)=>{
  await page.waitForFunction(async({url,wanted})=>{
    const r=await fetch(url,{cache:"no-store"});if(!r.ok)return false;
    const d=await r.json();return d.state===wanted;
  },{url:ledger(id),wanted:state});
  return api(ledger(id));
};
const proposal=()=>page.locator('[data-progressive-proposal]');
const receipt=()=>page.locator('[data-progressive-receipt]');
const currentSourceContents=record=>record.effective_messages.flatMap(message=>{
  if(message.role!=="user")return [];
  try{const value=JSON.parse(message.content);return value?.source_scope==="current"?[value.content]:[];}
  catch{return [];}
});

async function login(actor="editor"){
  await page.goto(f.origin);
  await page.getByLabel("访问令牌").fill(f.keys[actor]);
  await click(page,"连接");
  await page.getByRole("navigation").waitFor();
}
async function openConversation(id){await route({project:f.project,conversation:String(id)});await page.getByText("渐进资料读取",{exact:true}).waitFor();}
async function begin(goal,snapshot,catalog){
  await route({project:f.project});
  await page.getByLabel("新建方式").selectOption("confirmed-ranges@1");
  await page.getByLabel("固定摘录快照 ID").fill(String(snapshot));
  await page.getByLabel("补读目录快照 ID").fill(String(catalog));
  await page.getByLabel("实例清单 ID").fill(String(f.manifest.id));
  await page.getByLabel("清单版本").fill(String(f.manifest.version));
  await page.getByLabel("文档问题").fill(goal);
  const started=page.waitForResponse(r=>r.request().method()==="POST"&&r.url().endsWith("/conversations"));
  await click(page,"开始文档会话");
  const response=await started;assert.equal(response.status(),201);
  const body=await response.json();
  const id=body.id;
  await page.waitForURL(url=>url.hash.includes(`conversation=${id}`));
  await page.getByText("渐进资料读取",{exact:true}).waitFor();
  return id;
}
async function waitProposal(expectedId){
  const box=proposal();await box.waitFor();
  const id=await box.getAttribute("data-invocation");
  if(expectedId!==undefined)assert.equal(id,String(expectedId));
  await box.getByText("模型原始补读提议",{exact:true}).waitFor();
  return {box,id:Number(id)};
}
async function setRange(box,range){
  await box.getByLabel("选择 h1").check();
  await box.getByLabel("起始字节 h1").fill(String(range.start));
  await box.getByLabel("结束字节 h1").fill(String(range.end));
  await click(box,"预览所选范围");
  const preview=box.getByRole("region",{name:"所选范围预览"});
  await preview.waitFor();
  await preview.locator(`[data-progressive-preview="h1"]`).waitFor();
  if(range.expected_text!==undefined)assert.equal(await preview.locator("pre").last().textContent(),range.expected_text);
  return preview;
}
async function revision(cid){return (await api(conversation(cid))).revision;}

try{
  await login();
  // Measure the legacy whole-document read through the same browser and service.
  await measurement("BEGIN",{label:"direct-full",task:f.task,mode:"confirmed-ranges@1"});
  const direct=await begin(f.task,f.direct_full_snapshot_id,f.catalog_snapshot_id);
  await page.waitForFunction(async ({project,id})=>{
    const r=await fetch(`/v1/projects/${project}/conversations/${id}`,{cache:"no-store"});
    if(!r.ok)return false;const d=await r.json();return d.invocations?.length>0&&d.invocations.at(-1).state==="succeeded";
  },{project:f.project,id:direct});
  const directRecord=await api(conversation(direct));
  const directInvocation=Number(directRecord.invocations.at(-1).id);
  const directLedger=await waitLedger(directInvocation,"succeeded");
  await measurement("END",{label:"direct-full",conversation:direct,invocation:directInvocation,task:f.task,mode:"confirmed-ranges@1",ledger:directLedger});

  await measurement("BEGIN",{label:"progressive-preview",task:f.task,mode:"confirmed-ranges@1"});
  const cid=await begin(f.task,f.initial_snapshot_id,f.catalog_snapshot_id);
  const current=await waitProposal();
  const firstProposalLedger=await waitLedger(current.id,"succeeded");
  await measurement("END",{label:"progressive-preview",conversation:cid,invocation:current.id,task:f.task,mode:"confirmed-ranges@1",ledger:firstProposalLedger});
  assert.equal(await current.box.getAttribute("data-invocation"),String(current.id));
  const baseRevision=await revision(cid);
  const beforeCancel=await api(conversation(cid));
  const cancelPreview=await setRange(current.box,{...f.first_range,expected_text:f.first_text});
  const cancelPosts=[];
  const trackCancelPost=request=>{if(request.method()==="POST"&&request.url().endsWith(`/conversations/${cid}/document-feedback/advance`))cancelPosts.push(request.url());};
  page.on("request",trackCancelPost);
  await click(current.box,"取消本次选择");
  await current.box.waitFor({state:"visible"});
  await cancelPreview.waitFor({state:"detached"});
  const afterCancel=await api(conversation(cid));
  page.off("request",trackCancelPost);
  assert.equal(afterCancel.revision,beforeCancel.revision,"cancel must not mutate the conversation");
  assert.deepEqual(afterCancel.invocations.map(x=>x.id),beforeCancel.invocations.map(x=>x.id));
  assert.deepEqual(cancelPosts,[],"cancel must not submit an advance request");
  assert.equal(await current.box.getAttribute("data-invocation"),String(current.id));

  await measurement("BEGIN",{label:"progressive-read-1",conversation:cid,invocation:current.id,task:f.task,mode:"confirmed-ranges@1"});
  const dialog1=await setRange(current.box,{...f.first_range,expected_text:f.first_text});
  const confirm1=page.waitForResponse(r=>r.request().method()==="POST"&&r.url().endsWith(`/conversations/${cid}/document-feedback/advance`));
  await click(dialog1,"确认并继续");
  const response1=await confirm1;assert.equal(response1.status(),202);
  const request1=response1.request().postDataJSON();
  const accepted1=await response1.json();
  await page.locator(`[data-progressive-receipt][data-invocation="${accepted1.invocation_id}"][data-content-state="response_recorded"]`).waitFor();
  const firstLedger=await waitLedger(accepted1.invocation_id,"succeeded");
  await measurement("END",{label:"progressive-read-1",conversation:cid,invocation:accepted1.invocation_id,task:f.task,mode:"confirmed-ranges@1",ledger:firstLedger,confirmation:{request:request1,response:accepted1}});
  const callsAfterFirst=(await api(conversation(cid))).invocations.map(x=>x.id);
  const replay=await page.evaluate(async({url,body})=>{
    const r=await fetch(url,{method:"POST",headers:{"Content-Type":"application/json","X-AEGIS-Workbench":"1"},body:JSON.stringify(body)});
    return {status:r.status,data:await r.json()};
  },{url:`/v1/projects/${f.project}/conversations/${cid}/document-feedback/advance`,body:request1});
  assert.equal(replay.status,202);
  assert.equal(replay.data.invocation_id,accepted1.invocation_id);
  assert.deepEqual((await api(conversation(cid))).invocations.map(x=>x.id),callsAfterFirst,"duplicate confirmation must not create a second invocation");
  assert(currentSourceContents(firstLedger).includes(f.first_text));

  // Open the persisted invocation in the context inspector and expand the exact delivered source message.
  await page.goto(f.origin+"/#/context?"+new URLSearchParams({project:String(f.project),invocation:String(accepted1.invocation_id)}));
  await page.getByText("实际输入消息",{exact:true}).click();
  const sourceIndex=firstLedger.effective_messages.findIndex(message=>currentSourceContents({effective_messages:[message]}).includes(f.first_text));
  assert(sourceIndex>=0,"confirmed excerpt is absent from effective messages");
  const sourceMessage=firstLedger.effective_messages[sourceIndex];
  await page.getByText(`消息 ${sourceIndex+1} · ${sourceMessage.role}`,{exact:true}).click();
  await page.getByText(sourceMessage.content,{exact:true}).waitFor();
  await page.goto(f.origin+"/#/agent?"+new URLSearchParams({project:String(f.project),conversation:String(cid)}));
  await page.getByText("渐进资料读取",{exact:true}).waitFor();

  const nextProposal=await waitProposal();
  const staleBody={...request1,revision:baseRevision,request_key:`stale-${request1.request_key}`};
  const stale=await page.evaluate(async({url,body})=>{const r=await fetch(url,{method:"POST",headers:{"Content-Type":"application/json","X-AEGIS-Workbench":"1"},body:JSON.stringify(body)});return {status:r.status,data:await r.json()};},
    {url:`/v1/projects/${f.project}/conversations/${cid}/document-feedback/advance`,body:staleBody});
  assert([400,409].includes(stale.status),"stale proposal was accepted");
  assert.deepEqual((await api(conversation(cid))).invocations.map(x=>x.id),callsAfterFirst);

  await fixture("A091_RESTART");
  await openConversation(cid);
  await page.getByRole("button",{name:"重新连接",exact:true}).waitFor({state:"hidden"});
  const persisted=await api(conversation(cid));
  assert(persisted.invocations.some(x=>String(x.id)===String(nextProposal.id)),"proposal not recoverable after restart");
  const resumed=await waitProposal(nextProposal.id);
  await measurement("BEGIN",{label:"progressive-read-2",conversation:cid,invocation:resumed.id,task:f.task,mode:"confirmed-ranges@1"});
  const dialogAfterRestart=await setRange(resumed.box,{...f.second_range,expected_text:f.second_text});
  const confirm2=page.waitForResponse(r=>r.request().method()==="POST"&&r.url().endsWith(`/conversations/${cid}/document-feedback/advance`));
  await click(dialogAfterRestart,"确认并继续");
  const response2=await confirm2;assert.equal(response2.status(),202);
  const request2=response2.request().postDataJSON();
  const accepted2=await response2.json();
  await page.locator(`[data-progressive-receipt][data-invocation="${accepted2.invocation_id}"][data-content-state="response_recorded"]`).waitFor();
  const secondLedger=await waitLedger(accepted2.invocation_id,"succeeded");
  await measurement("END",{label:"progressive-read-2",conversation:cid,invocation:accepted2.invocation_id,task:f.task,mode:"confirmed-ranges@1",ledger:secondLedger,confirmation:{request:request2,response:accepted2}});
  const secondSources=currentSourceContents(secondLedger);
  assert(secondSources.includes(f.second_text));
  assert(secondSources.includes(f.first_text));
  assert(!secondSources.join("").includes(f.excluded_text));
  assert.equal(await page.locator('[data-progressive-receipt][data-content-state="response_recorded"]').count(),2);
  await out("progressive-a091-two-confirmed-reads.png");

  // A separate oversized, user-confirmed range must be rejected before dispatch.
  const cap=await begin(f.capacity_goal,f.capacity_initial_snapshot_id,f.capacity_catalog_snapshot_id);
  const capProposal=await waitProposal();
  const capDialog=await setRange(capProposal.box,f.capacity_range);
  const beforeCapacity=(await api(conversation(cap))).invocations.length;
  const capSubmit=page.waitForResponse(r=>r.request().method()==="POST"&&r.url().endsWith(`/conversations/${cap}/document-feedback/advance`));
  await click(capDialog,"确认并继续");
  const capResponse=await capSubmit;assert.equal(capResponse.status(),202);
  const capAccepted=await capResponse.json();
  await page.locator(`[data-progressive-receipt][data-invocation="${capAccepted.invocation_id}"][data-content-state="prepared"]`).waitFor();
  const capRecord=await waitLedger(capAccepted.invocation_id,"input_rejected");
  assert.equal(capRecord.state,"input_rejected");
  assert.equal(capRecord.capacity_status,"budget_exceeded");
  assert.equal(capRecord.wire_request_sha256,undefined);
  assert.equal(capRecord.id,capAccepted.invocation_id);
  assert(beforeCapacity>=1);
  await page.goto(f.origin+"/#/context?"+new URLSearchParams({project:String(f.project),invocation:String(capAccepted.invocation_id)}));
  await page.getByText("已装配的输入消息",{exact:true}).click();
  await page.getByText("消息 1 · system",{exact:true}).click();
  await page.locator("details pre").first().waitFor();
  await out("progressive-a091-capacity-rejected.png");

  // The request is prepared in the browser before the server-side deadline moves into the past.
  const expiredCid=await begin(f.task,f.initial_snapshot_id,f.catalog_snapshot_id);
  const expiredProposal=await waitProposal();
  const expiredPreview=await setRange(expiredProposal.box,{...f.first_range,expected_text:f.first_text});
  const beforeExpiry=await api(conversation(expiredCid));
  await fixture("A091_EXPIRE "+expiredCid);
  const expiredSubmit=page.waitForResponse(r=>r.request().method()==="POST"&&r.url().endsWith(`/conversations/${expiredCid}/document-feedback/advance`));
  await click(expiredPreview,"确认并继续");
  const expiredResponse=await expiredSubmit;assert.equal(expiredResponse.status(),409,"server accepted an expired proposal");
  await page.getByText(/提议已过期/).waitFor();
  const afterExpiry=await api(conversation(expiredCid));
  assert.deepEqual(afterExpiry.invocations.map(x=>x.id),beforeExpiry.invocations.map(x=>x.id),"expired proposal must not append an invocation");

  // Revocation is exercised against a pending confirmed proposal and must not dispatch.
  const revokeCid=await begin(f.revoke_goal,f.initial_snapshot_id,f.catalog_snapshot_id);
  const revokeProposal=await waitProposal();
  const revokeDialog=await setRange(revokeProposal.box,{...f.first_range,expected_text:f.first_text});
  const beforeRevoke=await api(conversation(revokeCid));
  const revokeTurn=await api(ledger(revokeProposal.id));
  const revokeProjection=JSON.parse(revokeTurn.effective_messages.at(-1).content);
  const revokeCandidate=revokeProjection.candidates.find(candidate=>candidate.handle==="h1");
  assert(revokeCandidate,"h1 candidate missing from revoked proposal");
  const fallbackConfirmation={request_key:crypto.randomUUID(),revision:beforeRevoke.revision,confirm_read:{
    proposal_invocation_id:revokeProposal.id,
    ranges:[{handle:"h1",version:revokeCandidate.source.version,original_sha256:revokeCandidate.source.original_sha256,...f.first_range}],
  }};
  const owner=await browser.newPage({viewport:{width:1440,height:960},locale:"zh-CN"});
  await owner.goto(f.origin);await owner.getByLabel("访问令牌").fill(f.keys.owner);await click(owner,"连接");await owner.getByRole("navigation").waitFor();
  const memberPath=`/v1/projects/${f.project}/members`;
  const revocation=await owner.evaluate(async({url,body})=>{const r=await fetch(url,{method:"PUT",headers:{"Content-Type":"application/json","X-AEGIS-Workbench":"1"},body:JSON.stringify(body)});return r.status;},{url:memberPath,body:{member:"editor",role:"viewer"}});
  assert([200,204].includes(revocation));
  let revokedStatus;
  const submitButton=revokeDialog.getByRole("button",{name:"确认并继续",exact:true});
  if(await submitButton.count() && await submitButton.isEnabled()){
    const revSubmit=page.waitForResponse(r=>r.request().method()==="POST"&&r.url().endsWith(`/conversations/${revokeCid}/document-feedback/advance`));
    await click(revokeDialog,"确认并继续");
    revokedStatus=(await revSubmit).status();
  }else{
    const fallback=await page.evaluate(async({url,body})=>{
      const r=await fetch(url,{method:"POST",credentials:"same-origin",headers:{"Content-Type":"application/json","X-AEGIS-Workbench":"1"},body:JSON.stringify(body)});
      return r.status;
    },{url:`/v1/projects/${f.project}/conversations/${revokeCid}/document-feedback/advance`,body:fallbackConfirmation});
    revokedStatus=fallback;
  }
  assert([403,404].includes(revokedStatus),"revoked confirmation was not denied");
  await page.reload();
  await page.locator('[aria-label="所选范围预览"]').waitFor({state:"detached"});
  assert.equal(await page.locator('[aria-label="所选范围预览"]').count(),0,"revoked access left a body preview on screen");
  console.log(`FIXTURE A091_COUNT ${revokeCid} ${beforeRevoke.invocations.length}`);
  assert((await next()).ok,"revocation invocation-count check");
  const restored=await owner.evaluate(async({url,body})=>{const r=await fetch(url,{method:"PUT",headers:{"Content-Type":"application/json","X-AEGIS-Workbench":"1"},body:JSON.stringify(body)});return r.status;},{url:memberPath,body:{member:"editor",role:"editor"}});
  assert([200,204].includes(restored));
  await owner.close();
  assert.deepEqual(errors,[]);
  console.log("PASS A091 UI cancellation, two confirmed reads, duplicate idempotency, stale proposal, restart, revocation and capacity rejection");
}catch(error){
  await out("progressive-a091-failure.png").catch(()=>{});
  console.error("Browser location",page.url(),"visible text",(await page.locator("body").innerText().catch(()=>"")).slice(-4000));
  throw error;
}finally{
  await browser.close();lines.close();process.stdin.destroy();
}
