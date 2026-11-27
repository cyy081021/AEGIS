"""Preflight or execute one sealed ordinary-document Selector batch."""
import argparse
from contextlib import ExitStack
from decimal import Decimal
import json
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import time

from acceptance import database
from agent_local_model import local_server
from context_selection import begin
from context_selection_eval import ALLOWANCE, INPUT_MAX, OUTPUT_MAX, baseline, charge
from core_a3_encoder_fixture import encoder
from core_c1_joint import recording_relay
from core_c1_tokenizer import write_contract
from core_c31 import manifest, project, request
from core_c3_flash import MODEL, call, encode, persist
from core_c3_packets import read, write
from core_c3_retrieval import seed_index
from core_c3_run import sha, wait
from core_r1_faults import Service
from document_feedback_flash_a import classify
from document_feedback_flash_bc import counting
from http_fixture import Client, must
from research_acceptance import environment

ROOT = Path(__file__).resolve().parents[1]
FIXTURE = ROOT/"integration/fixtures/context_selection_tradeoff"
VERIFICATION = ROOT/"docs/verification/context-selector/tradeoff"
SEAL = FIXTURE/"SEAL.json"
PROTOCOL = "deepseek-chat-completions-json-object@1"
MODEL_REVISION = "DeepSeek-V4.1-Flash-1017"
CAP = 40
MAX_COST = "0.08"
DEADLINE_SECONDS = 1800


def batch_spec():
    return dict(model=MODEL, model_revision=MODEL_REVISION, protocol=PROTOCOL,
                max_calls=CAP, max_input_tokens=INPUT_MAX, local_input_allowance=ALLOWANCE,
                max_output_tokens=OUTPUT_MAX, temperature=0, thinking="disabled",
                usd_ceiling=MAX_COST, new_dispatch_deadline_s=DEADLINE_SECONDS)


def verify():
    seal = read(SEAL)
    assert seal["protocol"] == "selector-tradeoff@1" and seal["batch"] == batch_spec()
    for path, digest in seal["files"].items():
        assert sha((ROOT/path).read_bytes()) == digest, path
    assert charge(CAP*INPUT_MAX, CAP*OUTPUT_MAX) <= Decimal(MAX_COST)
    return seal


def selection_profile(api, p):
    cfg = must(api, "owner", "GET", p+"/agent-configs/document-review")["config"]
    cfg.update(provider="local", model="aegis-synthetic", budget=64000,
               goal="Select the fixed ordinary-document sources needed for the question.",
               system="Use only the eligible document passages in the supplied pool.")
    must(api, "owner", "POST", p+"/agent-configs", dict(profile="tradeoff-selector", config=cfg), 201)
    return must(api,"owner","POST",p+"/agent-manifests", dict(profile="tradeoff-selector",version=1,
                request_key="tradeoff-manifest",contract_version=2,result_profile="context-selection",
                provider_protocol=PROTOCOL),201)


class Replies:
    def __init__(self, out, count, key, planned):
        self.out, self.count, self.key, self.planned = out, count, key, planned
        self.qid, self.failure = None, None
        self.measurements = {}
        self.sent = 0
        self.started = time.monotonic()

    def __call__(self, payload):
        try:
            return self.reply(payload)
        except Exception as error:
            self.failure = str(error) if isinstance(error, AssertionError) else type(error).__name__
            self.failure = self.failure or "reply_assertion"
            return encode(dict(error="The evaluation bridge stopped."))

    def reply(self, payload):
        assert self.qid and self.qid not in self.measurements and not self.failure, "duplicate or unbound dispatch"
        assert payload["response_format"] == {"type":"json_object"}, "unexpected application protocol"
        assert payload["max_tokens"] == OUTPUT_MAX and payload["temperature"] == 0 and payload["stream"] is False
        upstream = dict(payload,model=MODEL,thinking={"type":"disabled"})
        counted = self.count(upstream["messages"])
        bounded = counted["tokens"]+ALLOWANCE
        row = dict(input_tokens=counted["tokens"], reserved_prompt_tokens=bounded,
                   template_sha256=counted["template_sha256"], output_cap=OUTPUT_MAX,
                   upstream_request_sha256=sha(encode(upstream)))
        self.measurements[self.qid] = row
        assert 0 < counted["tokens"] and bounded <= INPUT_MAX, "Flash input ceiling"
        if not self.key:
            projection = json.loads(payload["messages"][-1]["content"])
            picks = [r["span_handle"] for r in projection["presented_spans"][:1]]
            plan = dict(contract="context-selection@1",type="json_object",decision="selection_ready",
                        read_requests=[],selected=[dict(span_handle=h,priority=1,bundle="",covers=["preflight control"],
                        role="background") for h in picks],
                        coverage=dict(status="uncertain",covered=[],missing=["Deterministic preflight"],conflicts=[]))
            return encode(dict(model=payload["model"],choices=[dict(finish_reason="stop",
                               message=dict(content=json.dumps(plan)))]))
        assert self.planned[self.qid] == row, "request differs from sealed preflight"
        assert self.sent < CAP and time.monotonic()-self.started < DEADLINE_SECONDS, "batch ceiling or deadline"
        dest = self.out/"remote"
        dest.mkdir(exist_ok=True)
        intent = dict(id=self.qid,sent=upstream,digest=row["upstream_request_sha256"],
                      reserved_prompt_tokens=bounded)
        with (dest/f"{self.qid}.intent.json").open("xb") as file:
            file.write(encode(intent)+b"\n")
            file.flush()
            os.fsync(file.fileno())
        self.sent += 1
        response = call(self.key,"/chat/completions",upstream)
        status,_ = classify(response)
        persist(dest/f"{self.qid}.receipt.json",dict(intent=intent,response=response,state=status))
        assert status in ("model_response","refused","length"), "unverified provider result: "+status
        official = response["response"]
        usage = official.get("usage") or {}
        ip,op = usage.get("prompt_tokens"),usage.get("completion_tokens")
        assert type(ip) is int and type(op) is int and 0 < ip <= bounded and 0 <= op <= OUTPUT_MAX, "unverified provider usage"
        bridged = dict(official,model=payload["model"])
        bridged.pop("usage",None)  # Official template accounting and the local capacity receipt are separate.
        return encode(bridged)


def capture(args, native, api, typed, replies, frames):
    public=read(FIXTURE/"public.json")
    assert len(public["questions"]) == CAP
    for q in public["questions"]:
        qid = q["id"]
        p = project(api, q["project"])
        selector = selection_profile(api,p)
        target = manifest(api,p,"document-target","document-review")
        registry = seed_index(api,p,[d for d in public["documents"] if d["project"]==q["project"]])
        docs = {row["material_id"]:row for row in registry.values()}
        search = request(typed,p,q,"g8")["response"]
        limit = q["selection_limit"]
        controls = baseline(typed,p,search,q,docs,target,native,limit)
        replies.qid = qid
        before = len(frames)
        started = time.monotonic()
        dispatch,turn = begin(typed,p,selector,target,q,search,qid,limit=limit)
        ledger = wait(api,p,turn)
        result = must(typed,"editor","POST",p+"/context-selections/"+str(turn["id"])+"/publish",{})
        snap = must(typed,"editor","GET",p+"/fixed-context-snapshots/"+str(result["snapshot_id"])) if result.get("snapshot_id") else None
        wire = frames[before:]
        persist(args.out/"cases"/f"{qid}.json.gz",dict(id=qid,q=q,request=dispatch,search=search,
                baselines=controls,invocation=ledger,wire=wire,selection=result,snapshot=snap,
                target_system=target["effective"]["system"],final_limit=limit,
                catalog={str(i):dict(key=r["key"],edition=r["edition"],sha=r["sha256"]) for i,r in docs.items()},
                elapsed_ms=(time.monotonic()-started)*1000))
        print(qid,result["status"],flush=True)
        assert not replies.failure,replies.failure
        assert len(wire)==1 and ledger["selector_wire_request"]==wire[0]["request_utf8"],"missing explicit Provider receipt"


def main(args):
    live = args.mode=="flash"
    seal = verify() if live else None
    planned=read(VERIFICATION/"request-plan.json") if live else None
    if live and args.approved_budget != MAX_COST:
        raise SystemExit("Provide the approved sealed US$"+MAX_COST+" batch ceiling.")
    # Set only in the launcher. Tokens are never read from chat or written to evidence.
    key=os.getenv("DEEPSEEK_API_KEY","").strip() if live else ""
    if live and (len(key)<20 or not key.startswith("sk-") or any(c.isspace() for c in key)):
        raise SystemExit("Configure DEEPSEEK_API_KEY outside the repository.")
    args.out.mkdir(parents=True,exist_ok=False)
    with ExitStack() as stack:
        temp=Path(stack.enter_context(TemporaryDirectory(dir="/tmp",prefix="selector-tradeoff-")))
        dsn,sql,_=stack.enter_context(database(temp))
        embed=stack.enter_context(encoder())
        native=stack.enter_context(local_server(args.server.resolve(),args.model.resolve()))
        count=stack.enter_context(counting(args.python,args.tokenizer_dir))
        replies=Replies(args.out,count,key,planned["requests"] if planned else None)
        relay,frames,gate,_=stack.enter_context(recording_relay(native,replies))
        gate["mode"]="fixture"
        binary,env,tokens=environment(temp,dsn)
        env={k:v for k,v in env.items() if "API_KEY" not in k.upper()}
        capacity=read(write_contract(temp/"capacity.json",relay,args.server,args.model,reserve=OUTPUT_MAX))
        capacity.pop("model_path",None)
        if live:
            assert capacity==planned["local_capacity"],"local capacity deployment changed"
        env.update(AEGIS_MODEL_ENDPOINT=relay,AEGIS_MODEL_ID="aegis-synthetic",
                   AEGIS_MODEL_CAPACITY_FILE=str(temp/"capacity.json"),AEGIS_EMBEDDING_URL=embed,
                   AEGIS_SELECTOR_PROVIDER_PROTOCOL=PROTOCOL)
        app=Service(binary,env)
        try:
            url=app.start()
            capture(args,native,Client(url,tokens),Client(url.replace("/v1/projects","/v2/projects"),tokens),
                    replies,frames)
        finally:
            app.kill()
            write(args.out/"request-plan.json",dict(local_capacity=capacity,requests=replies.measurements))
            write(args.out/"run.json",dict(mode=args.mode,planned=CAP,provider_calls=replies.sent,
                                          pg=sql("SHOW server_version"),seal=seal,bridge_failure=replies.failure))


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode",choices=("prepare","flash"))
    for item in ("server","model","tokenizer-dir","out"):
        parser.add_argument("--"+item,type=Path,required=True)
    parser.add_argument("--python",default=sys.executable)
    parser.add_argument("--approved-budget")
    if not __debug__:
        raise SystemExit("Run this verifier without Python optimization.")
    main(parser.parse_args())
