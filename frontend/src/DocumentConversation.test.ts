import {createElement} from "react";
import {renderToStaticMarkup} from "react-dom/server";
import {describe,expect,it} from "vitest";
import {DocumentDraft} from "./DocumentConversation";
import {ProviderDispatchView, ResearchActionReviewView, SignedResultUseView, signedDraftVisible} from "./InvocationCapacity";
import {ExperimentEvidenceView, readExperimentEvidence} from "./ExperimentEvidence";

describe("document result display",()=>{
 const summary="证据🙂e\u0301".repeat(110)+"\n保留最后的限定条件。";
 const draft={summary,citations:[1,2]};

 it("renders full Unicode summaries and references in both result shapes",()=>{
  for(const result of [draft,{action:"finish",result:{...draft,status:"conflicting_sources"}}]){
   const html=renderToStaticMarkup(createElement(DocumentDraft,{content:JSON.stringify(result)}));
   expect(html).toContain(summary);
   expect(html).toContain("引用序号 1、2");
  }
 });

 it("keeps action records and old text readable",()=>{
  const action={action:"read",handles:["h2"]};
  expect(renderToStaticMarkup(createElement(DocumentDraft,{content:JSON.stringify(action)}))).toContain("h2");
  expect(renderToStaticMarkup(createElement(DocumentDraft,{content:"最初的档案文本。"}))).toContain("最初的档案文本。");
 });

 it("shows the original action separately from the explanation without offering execution",()=>{
  const html=renderToStaticMarkup(createElement(ResearchActionReviewView,{review:{
   status:"pending",model_action:"request_evidence",
   rationale:"Request the pinned boundary input and captured stdout from compare_boundary.",
   source_indices:[3,4,1],
  }}));
  expect(html).toContain("研究行动待人工复核");
  expect(html).toContain("<code>request_evidence</code>");
  expect(html).toContain("from compare_boundary");
  expect(html).toContain("3、4、1");
  expect(html).not.toContain("<button");
 });

 it("labels business insufficiency without an empty citation row",()=>{
  const result={status:"insufficient_sources",summary:"现有资料不足以回答。",citations:[]};
  const content=JSON.stringify({action:"finish",result});
  const html=renderToStaticMarkup(createElement(DocumentDraft,{content}));
  expect(html).toContain("<small>资料不足</small>");
  expect(html).not.toContain("引用序号");
 });

 it("shows provider-reported zero usage and keeps the request body collapsed by default",()=>{
  const html=renderToStaticMarkup(createElement(ProviderDispatchView,{dispatch:{
   deployment:{provider:"openai",model:"gpt-6.2-sol",protocol:"openai-chat-completions-json-object@1",reasoning_effort:"low",max_input_bytes:4096,provider_max_generation_tokens:512,timeout_seconds:20},
   request_sha256:"a".repeat(64),request_body_utf8:"{\"prompt\":\"private sample\"}",
   receipt:{stage:"response_recorded",usage_status:"reported",credential_redacted:true,usage:{input_tokens:0,cache_hit_input_tokens:0,output_tokens:null}}
  }}));
  expect(html).toContain("缓存命中输入</dt><dd>0 tokens</dd>");
  expect(html).toContain("输出</dt><dd>未报告</dd>");
  expect(html).toContain("凭证字段已脱敏");
  expect(html).toContain("<details><summary>查看派发请求体</summary>");
  expect(html).not.toContain("<details open>");
 });

 it("separates signed HTTP receipt from verification and authoritative publication",()=>{
  const record={output_receipt:{receipt:"complete",storage:"inline",bytes_seen:24,reason:"",model_finish:"stop",
   signed_http:{http_status:200,body_status:"complete",body_bytes:24,bytes_seen:24}}};
  const html=renderToStaticMarkup(createElement(SignedResultUseView,{record}));
  expect(html).toContain("HTTP 200");
  expect(html).toContain("响应正文状态</dt><dd>complete</dd>");
  expect(html).toContain("发布判定</dt><dd>待判定</dd>");
 });

 it("keeps signed drafts hidden until publication while preserving ordinary drafts",()=>{
  expect(signedDraftVisible({output_receipt:{receipt:"complete",storage:"inline",bytes_seen:3,reason:"",model_finish:"stop",
   signed_http:{body_status:"complete",body_bytes:3,bytes_seen:3}}})).toBe(false);
  expect(signedDraftVisible({signed_result_use:{contract_version:1,decision:"not_published"}})).toBe(false);
  expect(signedDraftVisible({signed_result_use:{contract_version:1,decision:"published"}})).toBe(true);
  expect(signedDraftVisible({})).toBe(true);
 });
});

it("shows the reserved working view and links only its pinned original",()=>{
 const payload={contract:"research-working-state@1",experiment_evidence:{contract:"experiment-evidence@1",runs:[{
  action:{kind:"accepted_action",id:"8/1",revision:4},purpose:"对照输入",state:"unknown",exit_code:null,members:[
   {direction:"input",role:"program",ordinal:0,coverage:"reference_only",byte_length:15,
    locator:{id:"27",version:3,original_sha256:"a".repeat(64)}},
   {direction:"output",role:"stdout",ordinal:0,coverage:"unavailable",gap:"outcome_unknown"},
  ],
 }]}};
 const messages=[{role:"system",content:"policy"},{role:"user",content:JSON.stringify(payload)},
  {role:"user",content:"fixed source"},{role:"user",content:"current question"}];
 const html=renderToStaticMarkup(createElement(ExperimentEvidenceView,{messages,sourceCount:1,project:"8"}));
 expect(html).toContain("仅提供原件定位");
 expect(html).toContain("/v1/projects/8/artifacts/27/versions/3/content");
 expect(html).toContain("执行结果未知");
 expect(readExperimentEvidence(messages,0)).toBeNull();
});

it("distinguishes prepared bytes from a response and binds capture links to the same execution",()=>{
 const payload={contract:"research-working-state@1",experiment_evidence:{contract:"experiment-evidence@1",runs:[{
  action:{kind:"accepted_action",id:"8/2",revision:7},purpose:"核对本地解析结果",state:"succeeded",execution_id:"41",exit_code:0,members:[
   {direction:"output",role:"stdout",ordinal:0,coverage:"full_text",byte_length:9,current_citation:1},
   {direction:"output",role:"stderr",ordinal:0,coverage:"full_text",byte_length:6,current_citation:2,
    capture_truncated:true,gap:"capture_truncated"},
   {direction:"output",role:"empty",ordinal:1,coverage:"empty_verified",byte_length:0},
   {direction:"output",role:"missing",ordinal:2,coverage:"unavailable",gap:"not_recorded"},
  ],
 }]}};
 const messages=[{role:"user",content:JSON.stringify(payload)},{role:"user",content:"first"},
  {role:"user",content:"second"},{role:"user",content:"current question"}];
 const original={id:"9007199254741999",version:3,original_sha256:"a".repeat(64),kind:"execution_output",
  citation_index:1,range:{start:0,end:9},output:{execution_id:"41",role:"stdout",ordinal:0}};
 const wrong={...original,id:"28",citation_index:2,range:{start:0,end:6},output:{execution_id:"42",role:"stderr",ordinal:0}};
 const render=(inputEvidence:string,sourceRefs=[original,wrong])=>renderToStaticMarkup(createElement(ExperimentEvidenceView,
  {messages,sourceCount:2,project:"8",sourceRefs,inputEvidence}));
 const html=render("prepared");
 expect(html).toContain("输入已组装，尚无派发记录");
 expect(html).toContain("/v1/projects/8/artifacts/9007199254741999/versions/3/content");
 expect(html).toContain("输入范围 [0, 9)");
 expect(html).not.toContain("/v1/projects/8/artifacts/28/");
 expect(html).toContain("引用与本次账本来源不符");
 expect(html).toContain("已保留采集前缀");
 expect(html).toContain("已核实为空");
 expect(html).toContain("没有采集记录");
 expect(render("dispatch_checkpoint")).toContain("接收情况未确认");
 expect(render("response_recorded")).toContain("本次调用已记录响应");
 expect(render("response_recorded",[original,original])).not.toContain("/versions/3/content");
});
