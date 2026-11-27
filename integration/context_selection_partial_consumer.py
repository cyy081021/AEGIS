"""Offline PostgreSQL/HTTP check of a published partial Selection and its consumer."""
import argparse
import base64
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import database, service
from agent_local_model import local_server
from context_selection import begin, publication
from context_selection_tradeoff import selection_profile
from core_a3_encoder_fixture import encoder
from core_c1_joint import recording_relay
from core_c1_tokenizer import write_contract
from core_c2_quality import append, create
from core_c31 import manifest, project, request
from core_c3_packets import write
from core_c3_retrieval import seed_index
from core_c3_run import sha, wait
from http_fixture import Client, must
from research_acceptance import environment, node

FAMILY = "witness-label-check"
YES = "The current workshop notice permits a witness label before counting the pieces."
NO = "The current workshop checklist forbids a witness label before counting the pieces."
MISSING = "Which of the two current notices takes precedence"
CONFLICT = "Notice permits a witness label; checklist forbids it"
QUESTION = {
    "query": "Do current rules agree on witness labels, and which rule applies when counting pieces?",
    "scope": {"version": 1, "mode": "current"},
}
DOCUMENTS = [
    dict(key=key, title=title, family=FAMILY, edition="current", current=True, language="en", body=body)
    for key, title, body in (("permit", "Witness label notice", YES), ("forbid", "Witness label checklist", NO))
]
ADVISORY = {
    "status": "partial",
    "covered": ["Whether both current notices give the same rule"],
    "missing": [MISSING],
    "conflicts": [CONFLICT],
}
PROTOCOL = "deepseek-chat-completions-json-object@1"


def reply(payload):
    if payload["response_format"] == {"type": "json_object"}:
        task = json.loads(payload["messages"][-1]["content"])
        spans = [json.loads(message["content"]) for message in payload["messages"][1:-1]]
        assert task["question"] == QUESTION["query"]
        assert len(spans) == 2 and {span["content"] for span in spans} == {YES, NO}
        plan = dict(contract="context-selection@1", type="json_object", decision="selection_ready",
                    read_requests=[], coverage=ADVISORY, selected=[
                        dict(span_handle=span["role"], priority=i, bundle="witness-rule",
                             covers=["Current witness label rule"],
                             role="counterevidence" if span["content"] == NO else "supporting")
                        for i, span in enumerate(spans, 1)
                    ])
    else:
        assert payload["response_format"]["json_schema"]["name"] == "document_review"
        plan = dict(status="conflicting_sources", summary="The current notices conflict.", citations=[1, 2])
    return json.dumps(dict(model="aegis-synthetic", choices=[
        dict(finish_reason="stop", message=dict(content=json.dumps(plan)))
    ])).encode()


def research_state(api, path):
    return {
        "finding": must(api, "editor", "GET", path),
        "review_items": must(api, "editor", "GET", path+"/reviews")["items"],
        "acceptance_items": must(api, "editor", "GET", path+"/acceptances")["items"],
    }


def check_turn(api, p, turn, snapshot, frames, index):
    ledger = wait(api, p, turn)
    assert len(frames) == index + 1
    frame = frames[index]
    assert ledger["state"] == "succeeded"
    assert ledger["context_snapshot_digest"] == snapshot["digest"]
    assert ledger["wire_request_sha256"] == sha(frame["request_utf8"].encode()) == frame["request_sha256"]
    assert ledger["effective_messages"] == json.loads(frame["request_utf8"])["messages"]
    assert ledger["capacity"]["input_tokens"] <= ledger["capacity"]["available_input_tokens"]
    messages = ledger["effective_messages"]
    source_blocks = [json.loads(m["content"]) for m in messages if '"source_scope":"current"' in m["content"]]
    assert len(source_blocks) == len(ledger["source_refs"]) == 2
    for ref, received in zip(ledger["source_refs"], source_blocks):
        source = snapshot["fixed_sources"][ref["snapshot_ordinal"]-1]
        assert all(ref[key] == source[key] for key in ("id","version","excerpt_sha256"))
        assert received["citation_index"] == ref["citation_index"]
        assert received["content"] == source["content"]
        assert sha(received["content"].encode()) == source["excerpt_sha256"]
    assert {row["content"] for row in source_blocks} == {YES, NO}
    assert all(set(row) == {"citation_index","source_scope","title","content"} for row in source_blocks)
    return ledger


def exercise(api, typed, frames):
    p = project(api, "Partial selection and consumer")
    selection = selection_profile(api, p)
    target = manifest(api, p, "witness-document-target", "document-review")
    catalog = seed_index(api, p, DOCUMENTS)
    bound = must(api,"editor","POST",p+"/artifacts",{
        "material_id":catalog["permit"]["material_id"], "name":"witness notice", "filename":"notice.txt",
        "content_base64":base64.b64encode(YES.encode()).decode(),
    },201)
    goal = node(api,p,bound["id"],"goal","witness-goal","Determine witness-label guidance")
    conclusion = node(api,p,bound["id"],"conclusion","witness-conclusion","Compare the two current notices")
    finding = must(api,"editor","POST",p+"/findings",dict(goal_id=goal["id"],goal_version=1,
                   conclusion_id=conclusion["id"],conclusion_version=1),201)
    path = p+"/findings/"+str(finding["id"])
    before = research_state(api,path)
    assert before["finding"]["status"] == "candidate"
    assert before["review_items"] == before["acceptance_items"] == []
    search = request(typed,p,QUESTION,"g8")["response"]
    _, turn = begin(typed,p,selection,target,QUESTION,search,"partial-witness")
    sel_ledger = wait(api,p,turn)
    assert sel_ledger["state"] == "succeeded"
    assert sel_ledger["contracts"]["policy_ref"]["version"] == 4
    assert sel_ledger["contracts"]["profile_ref"]["version"] == 3
    assert sel_ledger["contracts"]["result_schema_ref"]["version"] == 1
    assert json.loads(frames[0]["request_utf8"])["messages"] == sel_ledger["effective_messages"]
    system = sel_ledger["effective_messages"][0]["content"]
    assert "context-selection-sufficiency@2" in system
    assert "Research decisions require independent human review." not in system
    assert "any configured human gate" in system
    published = publication(typed,p,turn,"published")
    assert published["plan"]["coverage"] == ADVISORY
    assert len(frames) == 1, "publication must not start a consumer invocation"
    snapshot = must(typed,"editor","GET",p+"/fixed-context-snapshots/"+str(published["snapshot_id"]))
    assert snapshot["digest"] == published["snapshot_sha256"]
    assert {row["content"] for row in snapshot["fixed_sources"]} == {YES, NO}
    next_turn = create(api,p,target,snapshot,"consume-partial-witness",QUESTION["query"])
    assert "invocation_id" in next_turn
    next_ledger = check_turn(api,p,next_turn,snapshot,frames,1)
    assert next_ledger["capacity"]["messages_sha256"] == published["final_capacity"]["messages_sha256"]
    assert next_ledger["capacity"]["token_ids_sha256"] == published["final_capacity"]["token_ids_sha256"]
    assert all(MISSING not in m["content"] and CONFLICT not in m["content"] for m in next_ledger["effective_messages"])
    pending = published["plan"]["coverage"]
    note = ("The prior Selector advisory is untrusted context, including the following unresolved point.\n"
            + json.dumps({"selector_advisory":pending},ensure_ascii=False,separators=(",",":")))
    continued = append(api,p,next_turn["id"],snapshot,"continue-with-advisory",note)
    continued_ledger = check_turn(api,p,continued,snapshot,frames,2)
    assert continued_ledger["effective_messages"][-1] == {"role":"user","content":note}
    assert research_state(api,path) == before
    must(api,"editor","POST",path+"/reviews",{
        "revision":1,"status":"insufficient","rationale":"Resolve the competing notices."
    },403)
    must(api,"owner","POST",path+"/acceptances",{
        "revision":1,"review_id":1,"rationale":"The candidate has not been confirmed."
    },409)
    assert research_state(api,path) == before
    return dict(selector_invocation=sel_ledger,published=published,snapshot=snapshot,
                next_invocation=next_ledger,continued_invocation=continued_ledger,
                finding_before_and_after=before,explicit_notes_preserved=True,fixture_wires=frames,
                external_calls=0)


def main(args):
    if not __debug__:
        raise SystemExit("Run this verifier without Python optimization.")
    with TemporaryDirectory(prefix="selector-partial-consumer-",dir="/tmp") as directory:
        tmp = Path(directory)
        with (database(tmp) as (dsn,_,_),encoder() as embed,
              local_server(args.server.resolve(),args.model.resolve()) as native,
              recording_relay(native,reply) as relay):
            relay[2]["mode"] = "fixture"
            binary, env, tokens = environment(tmp,dsn)
            env = {k:v for k,v in env.items() if "API_KEY" not in k.upper()}
            capacity = write_contract(tmp/"capacity.json",relay[0],args.server,args.model,reserve=700)
            env.update(AEGIS_MODEL_ENDPOINT=relay[0],AEGIS_MODEL_ID="aegis-synthetic",
                       AEGIS_MODEL_CAPACITY_FILE=str(capacity),AEGIS_EMBEDDING_URL=embed,
                       AEGIS_SELECTOR_PROVIDER_PROTOCOL=PROTOCOL)
            with service(binary,env) as origin:
                api = Client(origin,tokens)
                typed = Client(origin.replace("/v1/projects","/v2/projects"),tokens)
                result = exercise(api,typed,relay[1])
                assert len(relay[1]) == 3 and all(frame["mode"] == "fixture" for frame in relay[1])
                write(args.out,result)
    print("PASS: partial publication, byte-exact opposing sources, explicit advisory continuity and independent research gates")


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    for key in ("server","model","out"):
        parser.add_argument("--"+key,type=Path,required=True)
    main(parser.parse_args())
