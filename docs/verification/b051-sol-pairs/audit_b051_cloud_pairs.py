"""Recompute the frozen B05.1 cloud matches without a Provider connection."""
from decimal import Decimal
from hashlib import sha256
from pathlib import Path
import json
import re
import shutil
import sys

from jsonschema import Draft202012Validator

project, batch, output = [Path(a) for a in sys.argv[1:]]
output.mkdir(parents=True,exist_ok=True)
def read(p): return json.loads(p.read_text(encoding="utf-8"))
def digest(value): return sha256(value.encode()).hexdigest()

protocol=read(batch/"protocol.json")
schema=Draft202012Validator(read(project/"internal/agentruntime/counter_comparison_v1.schema.json"))
totals={}
requests=[]
rates={"cache_hit_input_tokens":Decimal("0.10"),"cache_write_input_tokens":Decimal("2.50"),
       "uncached_input_tokens":Decimal("2.00"),"output_tokens":Decimal("10.00")}
cost=Decimal(0)
for c in protocol["cases"]:
    path=batch/("live-"+c["id"]+".json")
    if not path.is_file():
        requests.append({"case":c["id"],"prompt_version":c["version"],"classification":"not_dispatched"})
        continue
    row=read(path)
    prior=read(batch/("preflight-"+c["id"]+".json"))
    assert row["request_body_utf8"]==prior["request_body_utf8"]
    assert digest(row["request_body_utf8"])==row["request_sha256"]==c["request_sha256"]
    assert digest(row["provider_response_utf8"])==row["response_sha256"]
    assert row["tool_dispatches"]==0
    unversioned=c["id"].rsplit("-v",1)[0]
    old=read(project/"docs/verification/b05-sol-observations"/(unversioned+".json"))
    body=json.loads(row["request_body_utf8"])
    old_body=json.loads(old["request_body_utf8"])
    assert body["messages"][1:]==old_body["messages"][1:]
    assert {k:v for k,v in body.items() if k!="messages"}=={k:v for k,v in old_body.items() if k!="messages"}
    receipt=row.get("receipt") or {}
    measure={"case":c["id"],"prompt_version":c["version"],"prior_v1_result":old["classification"],
             "http_status":receipt.get("http_status"),"stage":receipt.get("stage"),
             "classification":row["classification"],"finish_reason":row["model_finish"],
             "request_sha256":row["request_sha256"],"response_sha256":row["response_sha256"],
             "actual_tool_dispatches":0,"usage":receipt.get("usage"),"est_usd":None}
    if receipt.get("http_status")==200:
        envelope=json.loads(row["provider_response_utf8"])
        measure["actual_model"]=envelope.get("model")
        assistant=envelope["choices"][0]["message"]
        try:
            value=json.loads(assistant.get("content") or "")
        except ValueError:
            measure["schema_errors"]=[{"field":"","validator":"json_decode"}]
        else:
            measure["schema_errors"]=[{"field":".".join(map(str,e.path)),"validator":e.validator}
                                      for e in schema.iter_errors(value)]
            if row["classification"]=="succeeded": assert not measure["schema_errors"]
            measure["raw_judgment"]=value.get("judgment")
            measure["observations_are_objects"]=all(isinstance(o,dict) for o in value.get("observations",[]))
            rec=value.get("recommendation") or {}
            measure["raw_action"]=rec.get("action")
            measure["rationale_code_points"]=len(rec.get("rationale") or "")
    usage=measure["usage"]
    if usage is not None:
        for k,v in usage.items():
            if type(v) is int:totals[k]=totals.get(k,0)+v
        if all(type(usage.get(k)) is int for k in rates):
            price=sum(Decimal(usage[k])*r for k,r in rates.items())/1_000_000
            cost+=price
            measure["est_usd"]=str(price)
    requests.append(measure)
    raw=path.read_bytes()
    assert re.search(rb"(?:sk-[A-Za-z0-9_-]{20,}|Bearer\s+[A-Za-z0-9_-]{20,})",raw) is None
    shutil.copyfile(path, output/(c["id"]+".json"))
    print(c["id"],measure["classification"],measure.get("raw_judgment"),measure.get("raw_action"),
          measure.get("schema_errors"),measure.get("rationale_code_points"))
result={"baseline":protocol["baseline"],"cases":requests,"usage":totals,
        "cost_estimated_usd_same_historical_a03_rate":str(cost),"invoice_usd":None,"tool_executions":0}
(output/"recomputed.json").write_bytes((json.dumps(result,ensure_ascii=False,indent=2)+"\n").encode())
print("PASS matched exact messages, Provider results and usage totals",cost)
