"""Collect Selector engineering preflight or a separately authorized Flash quality run."""
import argparse
from collections import defaultdict
from decimal import Decimal
import json
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import time

from acceptance import database, service
from agent_local_model import local_server
from core_a3_encoder_fixture import encoder
from core_c1_joint import recording_relay
from core_c1_tokenizer import tokenized, write_contract
from core_c31 import freeze, from_hits, manifest, project, request
from context_selection import selection_manifest
from core_c3_flash import MODEL, call, encode, persist
from core_c3_packets import read, write
from core_c3_retrieval import seed_index
from core_c3_run import sha, wait
from document_feedback_flash_a import classify
from document_feedback_flash_bc import counting
from http_fixture import Client, must
from research_acceptance import environment

ROOT=Path(__file__).resolve().parents[1]
DIR=ROOT/"integration/fixtures"
PROTOCOL=DIR/"context_selection_holdout/PROTOCOL_SEAL.json"
INPUT_MAX=3648
ALLOWANCE=512
OUTPUT_MAX=700
FINAL_LIMIT=720
BOUNDED_PASSAGE_PROBE_LIMIT=216
PEAK_IN=Decimal("0.30")
PEAK_OUT=Decimal("1.20")
APPROVED_CAP="0.34"
GENERATION_CAP=160


def verified_protocol():
    contract=read(PROTOCOL)
    for name,digest in contract["files"].items():
        assert sha((ROOT/name).read_bytes())==digest,name
    return contract


def target_limit(phase, question):
    if phase=="holdout" and question["scenario"]=="bounded-passage":
        return BOUNDED_PASSAGE_PROBE_LIMIT
    return FINAL_LIMIT


def source_fixture(phase):
    if phase=="history":
        folder=DIR/"core_c_final_holdout"
        known=read(folder/"PUBLIC_SEAL.json")
        for name,digest in known["files"].items():
            assert sha((folder/name).read_bytes())==digest
        return read(folder/"documents.json"),read(folder/"questions.json")
    bundle=read(DIR/"context_selection_holdout/public.json")
    return bundle["documents"],bundle["questions"]


def charge(inputs,outputs):
    return (inputs*PEAK_IN+outputs*PEAK_OUT)/1_000_000


class MeasuredReplies:
    def __init__(self,args,counter,key):
        self.args,self.count,self.key=args,counter,key
        self.current=None
        self.sent=0
        self.failure=None

    def __call__(self,payload):
        case=self.current
        assert case and self.failure is None
        assert payload["response_format"]["json_schema"]["name"]=="context_selection"
        assert payload["temperature"]==0 and payload["max_tokens"]==OUTPUT_MAX and not payload["stream"]
        expect=self.count(payload["messages"])
        bounded=expect["tokens"]+ALLOWANCE
        if self.args.mode=="prepare":
            write(self.args.out/"meter"/f"{case}.json",dict(prompt_tokens_local=expect["tokens"],
                  template_sha256=expect["template_sha256"],reserved_prompt_tokens=bounded,
                  output_reserve=OUTPUT_MAX,within_flash_ceiling=bounded<=INPUT_MAX))
            plan=dict(contract="context-selection@1",selected=[],coverage=dict(status="uncertain",covered=[],
                        missing=["Preparation control only"],conflicts=[]),read_requests=[],decision="selection_ready")
            return encode(dict(model="aegis-synthetic",choices=[
                dict(finish_reason="stop",message=dict(content=json.dumps(plan)))]))
        if not 0<expect["tokens"] or bounded>INPUT_MAX or self.sent>=GENERATION_CAP:
            self.failure="input_or_call_limit"
            return b'{"error":"selection metering stopped"}'
        msg=payload["messages"]
        body=dict(model=MODEL,messages=msg,temperature=0,stream=False,max_tokens=OUTPUT_MAX,
                  thinking={"type":"disabled"},response_format={"type":"json_object"})
        path=self.args.out/"remote"/case
        path.parent.mkdir(parents=True,exist_ok=True)
        intent=dict(id=case,sent=body,digest=sha(encode(body)),reserved_prompt_tokens=bounded,
                    template_sha256=expect["template_sha256"])
        with path.with_suffix(".intent.json").open("xb") as f:
            f.write(encode(intent)+b"\n")
            f.flush()
            os.fsync(f.fileno())
        self.sent+=1
        response=call(self.key,"/chat/completions",body)
        if response.get("outcome") == "transport_unknown":
            receipt=dict(intent=intent,response=response,state="transport_unknown")
            persist(path.with_suffix(".receipt.json"),receipt)
            self.failure="transport_unknown"
            return (502, encode({"error":{"code":"transport_unknown"}}),
                    {"X-AEGIS-Provider-Outcome":"transport_unknown"})
        if response.get("outcome") == "input_rejected":
            receipt=dict(intent=intent,response=response,state="input_rejected")
            persist(path.with_suffix(".receipt.json"),receipt)
            self.failure="input_rejected"
            return (400, encode({"error":{"code":"input_rejected"}}), {})
        state,_=classify(response)
        receipt=dict(intent=intent,response=response,state=state)
        persist(path.with_suffix(".receipt.json"),receipt)
        if state not in ("model_response","refused","length"):
            self.failure=state
            return b'{"error":"selection transport stopped"}'
        value=response["response"]
        usage=value.get("usage") or {}
        ip,op=usage.get("prompt_tokens"),usage.get("completion_tokens")
        if type(ip) is not int or type(op) is not int or not 0<ip<=bounded or not 0<=op<=OUTPUT_MAX:
            self.failure="unverified_provider_usage"
            return b'{"error":"selection metering stopped"}'
        bridged=dict(value,model="aegis-synthetic")
        bridged.pop("usage",None)
        return encode(bridged)


def material_pin(item,record):
    body=record["body"].encode()
    start,end=item["range_start"],item["range_end"]
    piece=body[start:end]
    assert 0<=start<end<=len(body) and item["sha256"]==sha(body)
    assert piece.decode()
    return dict(kind="material",id=str(item["material_id"]),version=1,origin="explicit",
                role=f'span-{item["candidate_rank"]}',representation="original_excerpt",
                original_sha256=sha(body),range=dict(start=start,end=end),excerpt_sha256=sha(piece))


def go_compact(obj):
    return json.dumps(obj,separators=(",",":"),ensure_ascii=False).replace("<","\\u003c").replace(">","\\u003e").replace("&","\\u0026").replace("\u2028","\\u2028").replace("\u2029","\\u2029")


def target_count(native,target,question,pins,records):
    messages=[dict(role="system",content=target["effective"]["system"])]
    for pos,pin in enumerate(pins,1):
        doc=records[int(pin["id"])]
        piece=doc["body"].encode()[pin["range"]["start"]:pin["range"]["end"]].decode()
        messages.append(dict(role="user",content=go_compact(dict(source_scope="current",citation_index=pos,
                              title=doc["title"],content=piece))))
    messages.append(dict(role="user",content=question))
    _, ids=tokenized(native,messages)
    return len(ids)


def baseline(typed,p,search,question,docs,target,native,limit):
    ranked=[item for item in search["items"] if item.get("candidate_rank")]
    all_pins=[material_pin(item,docs[item["material_id"]]) for item in ranked]
    old_pins=from_hits(search["items"])
    result={}
    for key,pins in (("all",all_pins),("g8",old_pins)):
        count=target_count(native,target,question["query"],pins,docs)
        fit=len(pins)<=16 and count<=limit
        result[key]=dict(count=count,fit=fit,presented_pins=pins,
                         snapshot=freeze(typed,p,pins,int(search["id"]) if key=="g8" and pins else None) if fit else None)
    return result


def capture(args,api,typed,native,relay,replies):
    for phase in ("history","holdout"):
        documents,questions=source_fixture(phase)
        grouped=defaultdict(list)
        for q in questions:
            grouped[q["project"]].append(q)
        for group,queries in sorted(grouped.items()):
            p=project(api,f"Selector evaluation {phase} {group}")
            selector=selection_manifest(api,p)
            target=manifest(api,p,"target","document-review")
            catalog=seed_index(api,p,[doc for doc in documents if doc["project"]==group])
            docs={row["material_id"]:row for row in catalog.values()}
            for q in queries:
                case=f'{phase}-{q["id"]}'
                replies.current=case
                limit=target_limit(phase,q)
                search=request(typed,p,q,"g8")["response"]
                controls=baseline(typed,p,search,q,docs,target,native,limit)
                data=dict(request_key=case,message=q["query"],manifest=dict(id=selector["id"],version=1),
                          context_selection=dict(search_id=int(search["id"]),target_manifest_id=target["id"],
                                                 final_input_tokens=limit))
                before=len(relay[1])
                start=time.monotonic()
                turn=must(typed,"editor","POST",p+"/context-selections",data,201)
                ledger=wait(api,p,turn)
                take=relay[1][before:]
                assert len(take)<=1
                if take:
                    assert json.loads(take[0]["request_utf8"])["messages"]==ledger["effective_messages"]
                    assert take[0]["request_sha256"]==ledger["wire_request_sha256"]
                route=p+"/context-selections/"+str(turn["id"])
                result=must(typed,"editor","POST",route+"/publish",{})
                snapshot=(must(typed,"editor","GET",p+"/fixed-context-snapshots/"+str(result["snapshot_id"]))
                          if result.get("snapshot_id") else None)
                catalog_hint={str(i):dict(key=row["key"],edition=row["edition"],sha=row["sha256"]) for i,row in docs.items()}
                persist(args.out/"cases"/f"{case}.json.gz",dict(id=q["id"],phase=phase,mode=args.mode,q=q,
                        search=search,baselines=controls,request=data,invocation=ledger,wire=take,
                        target_system=target["effective"]["system"],final_limit=limit,
                        selection=result,snapshot=snapshot,catalog=catalog_hint,
                        elapsed_ms=(time.monotonic()-start)*1000))
                print(case,result["status"],flush=True)
                if replies.failure:
                    raise RuntimeError("selection stopped at " + replies.failure)


def main(args):
    seal=verified_protocol()
    assert charge(GENERATION_CAP*INPUT_MAX,GENERATION_CAP*OUTPUT_MAX)<=Decimal(APPROVED_CAP)
    args.out.mkdir(parents=True,exist_ok=False)
    key=""
    if args.mode=="flash":
        assert args.approved_limit==APPROVED_CAP
        key=sys.stdin.readline().strip()
        assert key.startswith("sk-") and len(key)>=20 and not any(c.isspace() for c in key)
    with TemporaryDirectory(dir="/tmp",prefix="selection-eval-") as path:
        temp=Path(path)
        with (database(temp) as (dsn,sql,_), encoder() as embedding,
              local_server(args.server.resolve(),args.model.resolve()) as native,
              counting(args.python,args.tokenizer_dir) as counter):
            replies=MeasuredReplies(args,counter,key)
            with recording_relay(native,replies) as relay:
                relay[2]["mode"]="fixture"
                binary,env,tokens=environment(temp,dsn)
                for name in tuple(env):
                    if "API_KEY" in name.upper():
                        env.pop(name)
                cap=write_contract(temp/"capacity.json",relay[0],args.server,args.model,reserve=OUTPUT_MAX)
                env.update(AEGIS_MODEL_ENDPOINT=relay[0],AEGIS_MODEL_ID="aegis-synthetic",
                           AEGIS_MODEL_CAPACITY_FILE=str(cap),AEGIS_EMBEDDING_URL=embedding)
                local_capacity=read(cap)
                local_capacity.pop("model_path",None)
                write(args.out/"environment.json",dict(mode=args.mode,seal=seal,local_capacity=local_capacity,
                      upstream=MODEL if args.mode=="flash" else "offline capture",postgres=sql("SHOW server_version")))
                with service(binary,env) as url:
                    capture(args,Client(url,tokens),Client(url.replace("/v1/projects","/v2/projects"),tokens),
                            native,relay,replies)
    write(args.out/"complete.json",dict(mode=args.mode,upstream_calls=replies.sent))


if __name__=="__main__":
    code=argparse.ArgumentParser(description=__doc__)
    code.add_argument("mode",choices=("prepare","flash"))
    for key in ("server","model","out","tokenizer-dir"):
        code.add_argument("--"+key,type=Path,required=True)
    code.add_argument("--python",default=sys.executable)
    code.add_argument("--approved-limit")
    assert __debug__
    main(code.parse_args())
