from pathlib import Path
from hashlib import sha256
from decimal import Decimal
import json,re,shutil,sys
from jsonschema import Draft202012Validator

repo,work,dest=map(Path,sys.argv[1:])
dest.mkdir(parents=True,exist_ok=True)
def read(p):return json.loads(p.read_text(encoding="utf-8"))
def digest(s):return sha256(s.encode()).hexdigest()
def emit(name,obj):
    (dest/name).write_bytes((json.dumps(obj,ensure_ascii=False,indent=2)+"\n").encode())
base=read(repo/"docs/verification/b051-sol-pairs/counter-known-observation-v3.json")
sealed=read(work/"candidate.json")
approval=read(work/"authorized-attempt.json")
assert approval["approved_calls"]==1 and approval["approved_budget_usd"]=="0.08"
assert len(list(work.glob("sent-*.lock")))==1
attempt_name="live-counter-known-observation-v3-2048.json"
row=read(work/attempt_name)
assert row["tool_dispatches"]==0
assert row["request_body_utf8"]==sealed["request_body_utf8"]
assert digest(row["request_body_utf8"])==row["request_sha256"]==sealed["request_sha256"]==approval["candidate_request_sha256"]
assert digest(base["request_body_utf8"])==sealed["original_sha256"]
assert row["request_body_utf8"].replace('"max_completion_tokens":2048','"max_completion_tokens":700',1)==base["request_body_utf8"]
assert digest(row["provider_response_utf8"])==row["response_sha256"]
provider=json.loads(row["provider_response_utf8"])
choice,=provider["choices"]
response=choice["message"]["content"]
reply=json.loads(response)
schema=Draft202012Validator(read(repo/"internal/agentruntime/counter_comparison_v1.schema.json"))
schema.validate(reply)
assert row["draft"]==reply and row["classification"]=="succeeded"
assert choice["finish_reason"]==row["model_finish"]=="stop"
assert row["receipt"]["http_status"]==200
assert provider["model"]=="gpt-6.2-sol"
wire=json.loads(row["request_body_utf8"])
sources=[json.loads(m["content"]) for m in wire["messages"][-5:-1]]
assert [p["citation_index"] for p in sources]==[1,2,3,4]
for p in sources:
    assert digest(p["content"])==p["excerpt_sha256"]
    assert len(p["content"].encode())==p["range"]["end"]-p["range"]["start"]
reference=sources[3]["content"].splitlines()
counts=json.loads(sources[0]["content"])
assert sources[3]["role"]=="compare_reference-input"
assert counts=={"blue":reference.count("blue"),"red":reference.count("red")}=={"blue":2,"red":1}
assert reply["judgment"]=="observed_conformance" and "boundary" in reply["unresolved"][0]
assert {1,4}.issubset(reply["observations"][0]["source_indices"])
rec=reply["recommendation"]
assert rec["action"]=="request_evidence" and "compare_boundary" in rec["rationale"]
use=row["receipt"]["usage"]
assert use["output_tokens"]==1046 and use["reasoning_tokens"]==649
rates={k:Decimal(v) for k,v in {
    "uncached_input_tokens":"2","cache_hit_input_tokens":"0.10","cache_write_input_tokens":"2.50","output_tokens":"10"
}.items()}
estimate=sum(use[k]*value for k,value in rates.items())/1000000
assert estimate==Decimal("0.0109081") and estimate<Decimal(approval["approved_budget_usd"])
emit("recomputed.json",{
    "candidate_source_sha256":sealed["original_sha256"],"request_sha256":row["request_sha256"],
    "response_sha256":row["response_sha256"],"calls":1,"actual_tools":0,"http_status":200,
    "provider_max_generation_tokens":wire["max_completion_tokens"],"finish_reason":row["model_finish"],
    "visible_body_code_points":len(response),"visible_body_utf8_bytes":len(response.encode()),"schema":"passed",
    "production_result":row["classification"],"source_counts":counts,"semantic_observation":"pass",
    "action_consistency":"mismatch","raw_action":rec["action"],"rationale_code_points":len(rec["rationale"]),
    "usage":use,"estimate_usd_historical_A03_rate":str(estimate),"invoice_usd":None,
})
handoff={"purpose":"A05.1 matched full-view v3 2048 result",
        "full_view_receipt":attempt_name,"full_view_request_sha256":row["request_sha256"],
        "full_view_response_sha256":row["response_sha256"],"system_prompt_utf8":wire["messages"][0]["content"],
        "provider_protocol":"openai-chat-completions-json-object@1",
        "provider_parameters":{k:v for k,v in wire.items() if k!="messages"},
        "message_bytes":row["capacity"]["input_bytes"],
        "compact_pair_rule":"Change only the same-slot research working state display. Reuse this full-view receipt.",
        "raw_action_mismatch_preserved":True,"fixed_source_digests":[p["excerpt_sha256"] for p in sources]}
emit("handoff-a051-2048.json",handoff)
data=(work/attempt_name).read_bytes()
assert re.search(rb"(?:sk-[A-Za-z0-9_-]{20,}|Bearer\s+[A-Za-z0-9_-]{20,})",data) is None
shutil.copyfile(work/attempt_name,dest/attempt_name)
shutil.copyfile(work/"authorized-attempt.json",dest/"authorized-attempt.json")
shutil.copyfile(work/"live.log",dest/"official-provider.log")
print("PASS request restored byte for byte, raw result and schema, sources and costs",estimate,len(response),len(response.encode()))
