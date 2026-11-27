"""Exercise old and new Selector policy pins on the same isolated schema."""
import argparse
import hashlib
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import database, service
from agent_local_model import local_server
from context_selection import FIX, begin, publication
from context_selection_explicit_provider import PROTOCOL, SETTING, reply
from context_selection_tradeoff import selection_profile
from core_a3_encoder_fixture import encoder
from core_c1_joint import recording_relay
from core_c1_tokenizer import tokenized, write_contract
from core_c31 import manifest, project, request
from core_c3_packets import read, write
from core_c3_retrieval import seed_index
from core_c3_run import wait
from http_fixture import Client, must
from research_acceptance import environment

BASE = "341d01e8ea77afa507198c8a1e11844b07557c77"
OLD_POLICY_SHA = "888d525ea6d43501e14e4163282385c46a055726df05bb039d9e2c6dedb96a79"


def clients(origin, tokens):
    return Client(origin,tokens), Client(origin.replace("/v1/projects","/v2/projects"),tokens)


def select(api, typed, p, q, search, selector, target, key, frames, native):
    start = len(frames)
    _, turn = begin(typed,p,selector,target,q,search,key)
    ledger = wait(api,p,turn)
    assert ledger["state"]=="succeeded",ledger["state"]
    [frame] = frames[start:]
    payload = json.loads(frame["request_utf8"])
    assert payload["messages"]==ledger["effective_messages"]
    assert ledger["selector_wire_request"]==frame["request_utf8"]
    assert payload["response_format"]=={"type":"json_object"}
    _, ids = tokenized(native,payload["messages"])
    assert ledger["capacity"]["input_tokens"]==len(ids)
    result = publication(typed,p,turn,"published")
    return dict(ledger=ledger, payload=payload, result=result, measured_input_tokens=len(ids))


def exercise(args,tmp,dsn,relay,native,embed):
    binary,env,tokens = environment(tmp,dsn)
    env = {k:v for k,v in env.items() if "API_KEY" not in k.upper()}
    cap = write_contract(tmp/"capacity.json",relay[0],args.server,args.model,reserve=700)
    env.update(AEGIS_MODEL_ENDPOINT=relay[0],AEGIS_MODEL_ID="aegis-synthetic",
               AEGIS_MODEL_CAPACITY_FILE=str(cap),AEGIS_EMBEDDING_URL=embed)
    env[SETTING]=PROTOCOL
    relay[2]["mode"]="fixture"
    q = next(q for q in read(FIX/"questions.json") if q["id"]=="en04")
    docs = [row for row in read(FIX/"documents.json") if row["family"]==q["family"]]
    with service(args.historical,env) as origin:
        api,typed=clients(origin,tokens)
        p=project(api,"Versioned common guidance")
        target=manifest(api,p,"version-target","document-review")
        old=selection_profile(api,p)
        seed_index(api,p,docs)
        search=request(typed,p,q,"g8")["response"]
        before=select(api,typed,p,q,search,old,target,"historical-prompt",relay[1],native)
    with service(binary,env) as origin:
        api,typed=clients(origin,tokens)
        route=p+"/agent-manifests"
        assert must(api,"owner","GET",route+"/"+str(old["id"]))==old
        prior=must(api,"editor","GET",p+"/invocations/"+str(before["ledger"]["id"]))
        assert prior==before["ledger"]
        pub_route=p+"/context-selections/"+str(prior["conversation_id"])
        assert must(typed,"editor","GET",pub_route)==before["result"]
        reused=must(api,"owner","POST",route,dict(profile=old["profile"],version=old["version"],
            request_key="reuse-policy",contract_version=2,result_profile="context-selection",provider_protocol=PROTOCOL),201)
        assert reused==old
        reproduced=select(api,typed,p,q,search,reused,target,"reconstructed-prompt",relay[1],native)
        assert reproduced["payload"]==before["payload"] and reproduced["measured_input_tokens"]==before["measured_input_tokens"]
        cfg=must(api,"owner","GET",p+"/agent-configs/"+old["profile"])["config"]
        key="selector-current"
        must(api,"owner","POST",p+"/agent-configs",dict(profile=key,config=cfg),201)
        current=must(api,"owner","POST",route,dict(profile=key,version=1,request_key="new-policy",
            contract_version=2,result_profile="context-selection",provider_protocol=PROTOCOL),201)
        updated=select(api,typed,p,q,search,current,target,"current-prompt",relay[1],native)
    old_system=before["payload"]["messages"][0]["content"]
    current_system=updated["payload"]["messages"][0]["content"]
    assert hashlib.sha256(old_system.split("\n\n",1)[0].encode()).hexdigest()==OLD_POLICY_SHA
    assert "Research decisions require independent human review." in old_system
    assert "Research decisions require independent human review." not in current_system
    assert "context-selection-sufficiency@2" in current_system
    assert "any configured human gate" in current_system
    assert old["contracts"]["policy_ref"]["version"]==3 and old["contracts"]["profile_ref"]["version"]==2
    assert current["contracts"]["policy_ref"]["version"]==4 and current["contracts"]["profile_ref"]["version"]==3
    assert old["contracts"]["result_schema_ref"]==current["contracts"]["result_schema_ref"]
    assert old["contracts"]["provider_protocol_ref"]==current["contracts"]["provider_protocol_ref"]
    assert updated["payload"]["messages"][1:]==before["payload"]["messages"][1:]
    increase=updated["measured_input_tokens"]-before["measured_input_tokens"]
    assert increase>0
    # Only fixture responses were returned; neither tokenizer route ever asks for generation.
    assert len(relay[1])==3 and all(f["mode"]=="fixture" for f in relay[1])
    return dict(baseline=BASE,historical=before,reconstructed=reproduced,current=updated,
                historical_contracts=old["contracts"],current_contracts=current["contracts"],
                input_token_increase=increase, external_calls=0)


def main(args):
    with TemporaryDirectory(prefix="selector-policy-",dir="/tmp") as folder:
        tmp=Path(folder)
        with (database(tmp) as (dsn,_,_),encoder() as embed,
              local_server(args.server.resolve(),args.model.resolve()) as native,
              recording_relay(native,lambda payload: reply(payload,{"case":"strict_ok"})) as relay):
            evidence=exercise(args,tmp,dsn,relay,native,embed)
    write(args.out,evidence)
    print(f"PASS: old prompt and Manifest reused exactly, new policy reached the wire, exact input delta {evidence['input_token_increase']} Tokens.")


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    for key in ("historical","server","model","out"):
        parser.add_argument("--"+key,type=Path,required=True)
    if not __debug__:
        raise SystemExit("Run this verifier without Python optimization.")
    main(parser.parse_args())
