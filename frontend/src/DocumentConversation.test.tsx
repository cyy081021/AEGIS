import {renderToStaticMarkup} from "react-dom/server";
import {describe,expect,it} from "vitest";
import {DocumentDraft} from "./DocumentConversation";

describe("document result display",()=>{
 const summary="证据🙂e\u0301".repeat(110)+"\n保留最后的限定条件。";
 const draft={summary,citations:[1,2]};

 it("renders full Unicode summaries and references in both result shapes",()=>{
  for(const result of [draft,{action:"finish",result:{...draft,status:"conflicting_sources"}}]){
   const html=renderToStaticMarkup(<DocumentDraft content={JSON.stringify(result)}/>);
   expect(html).toContain(summary);
   expect(html).toContain("引用序号 1、2");
  }
 });

 it("keeps action records and old text readable",()=>{
  const action={action:"read",handles:["h2"]};
  expect(renderToStaticMarkup(<DocumentDraft content={JSON.stringify(action)}/>)).toContain("h2");
  expect(renderToStaticMarkup(<DocumentDraft content="最初的档案文本。"/>)).toContain("最初的档案文本。");
 });
});
