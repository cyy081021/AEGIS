"""A01 replay of the sealed exporter feedback in a 4,096-token deployment."""
import argparse
from collections import Counter
from contextlib import ExitStack
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from acceptance import ROOT, database
from agent_local_model import local_server
from core_c1_joint import pin, recording_relay
from core_c1_tokenizer import tokenized, write_contract
from core_c3_flash import encode, persist
from core_c3_run import sha, wait
from core_r1_faults import Service
from export_field_feedback import deployment, freeze, register, run_feedback
from http_fixture import Client, must
from migration_core_c1 import restored_env
from migration_v4 import blob_backup

ARCHIVE = ROOT/"docs/verification/context-selector/first-export-feedback"
WINDOW, RESERVE, MARGIN = 4096, 700, 64
AVAILABLE = WINDOW-RESERVE-MARGIN
BASE_TOKENS = [736, 2060, 4343]
ALIASES = "history_to_current_citations"


def read(path):
    return json.loads(path.read_bytes())


def turns(timeline):
    return [entry["conversation_turn"] for entry in timeline if "conversation_turn" in entry]


class ArchivedReplies:
    def __init__(self, old):
        self.pending = None
        self.responses = {row["label"]: row["wire"][0]["response_utf8"].encode() for row in old[:2]}

    def __call__(self, payload):
        label, snapshot, question, _ = self.pending
        assert payload["max_tokens"] == RESERVE
        assert payload["messages"][-1] == {"role": "user", "content": question}
        n = len(snapshot["fixed_sources"])
        assert [json.loads(m["content"])["content"] for m in payload["messages"][-n-1:-1]] == [
            row["content"] for row in snapshot["fixed_sources"]]
        if label in self.responses:
            return self.responses[label]
        assert label == "feedback-3"
        return 502, encode({"error": "Offline return-path fixture"}), {"X-AEGIS-Provider-Outcome": "transport_unknown"}


def common_prefix(a, b):
    for i, (x, y) in enumerate(zip(a, b)):
        if x != y:
            return i
    return min(len(a), len(b))


def measure(native, old, working):
    # The R.1 execution store allocates independent display names on every
    # reproduction. Only those names are aligned for a separate counterfactual.
    names={}
    for a,b in zip(old,working,strict=True):
        for before,after in zip(a["invocation"]["source_refs"],b["invocation"]["source_refs"],strict=True):
            assert {k:v for k,v in before.items() if k!="name"}=={k:v for k,v in after.items() if k!="name"}
            if before["kind"]=="execution_output":
                assert before["name"].startswith("stdout-") and after["name"].startswith("stdout-")
                names[after["name"]]=before["name"]
            else:
                assert before["name"]==after["name"]

    def archived_names(messages):
        result=[]
        for m in messages:
            line=dict(m)
            if m["role"]=="user" and m["content"].startswith('{"snapshot_ordinal":'):
                entry=json.loads(m["content"])
                key=entry["name"]
                if key in names:
                    line["content"]=line["content"].replace('"name":"'+key+'"','"name":"'+names[key]+'"',1)
            result.append(line)
        return result

    series = []
    last_a, last_b = None, None
    for i, (a, b) in enumerate(zip(old, working, strict=True)):
        old_ledger, new_ledger = a["invocation"], b["invocation"]
        raw = old_ledger["effective_messages"]
        view = new_ledger["effective_messages"]
        a_prompt, a_ids = tokenized(native, raw)
        b_prompt, b_ids = tokenized(native, view)
        assert len(a_ids) == BASE_TOKENS[i] == old_ledger["capacity"]["input_tokens"]
        assert len(b_ids) == new_ledger["capacity"]["input_tokens"]
        assert new_ledger["capacity"]["context_window"] == WINDOW
        assert new_ledger["capacity"]["remaining_tokens"] == AVAILABLE-len(b_ids)
        assert view == json.loads(b["wire"][0]["request_utf8"])["messages"]
        old_pins=a["snapshot"]["fixed_sources"]
        new_pins=b["snapshot"]["fixed_sources"]
        assert [{k:v for k,v in x.items() if k!="name"} for x in old_pins] == [
                {k:v for k,v in x.items() if k!="name"} for x in new_pins]
        n = len(new_pins)
        aligned=archived_names(view)
        assert raw[-n-1:] == aligned[-n-1:] and raw[0] == view[0]
        _, aligned_ids=tokenized(native,aligned)
        reused_task_bytes=0
        if i < 2:
            assert raw == aligned
        else:
            matched = dict()
            for m in view[:-n-1]:
                header, _, prior_prefix = m["content"].partition("\n")
                if header.startswith('{"'+ALIASES+'":'):
                    assert not matched
                    mapping=json.loads(header)
                    matched=mapping[ALIASES]
                    reused_task_bytes=mapping["same_suffix_as_current_question_bytes"]
                    current_question=view[-1]["content"].encode()
                    archived_prior=old[i-1]["invocation"]["effective_messages"][-1]["content"].encode()
                    assert prior_prefix.encode()+current_question[-reused_task_bytes:]==archived_prior
            assert matched == {"1":1,"2":2}
            assert old_ledger["state"] == "unknown" and new_ledger["state"] == "unknown"
            assert len(b_ids) <= AVAILABLE < len(a_ids)
            assert [json.loads(m["content"]) for m in raw if m["role"]=="assistant"] == [
                json.loads(m["content"]) for m in view if m["role"]=="assistant"]
            # Explicitly map the historical #1/#2 to this turn's full records.
            previous = old[i-1]["invocation"]["effective_messages"]
            for prior_n, now_n in matched.items():
                # Archived turn 2 has exactly two current sources.
                prior = json.loads(previous[-4+int(prior_n)]["content"])
                current = json.loads(view[-n-2+now_n]["content"])
                for name in ("id","version","role","representation","range","excerpt_sha256","content","output","lineage"):
                    assert prior.get(name)==current.get(name)
        seen=set()
        duplicates=[]
        for index, message in enumerate(raw,1):
            if message["content"] in seen:
                duplicates.append(index)
            seen.add(message["content"])
        duplicate_tokens=sum(entry["standalone_content_tokens"] for entry in old_ledger["capacity"]["segments"]
                             if entry["index"] in duplicates)
        repeated_a=sum(len(raw[index-1]["content"].encode()) for index in duplicates)
        repeated_b = sum(len(m["content"].encode()) for m in view) - sum(len(m.encode()) for m in {row["content"] for row in view})
        series.append(dict(turn=i+1, historical_terminal=old_ledger["state"], offline_terminal=new_ledger["state"],
            tokens={"original":len(a_ids),"working":len(b_ids),"working_aligned_names_counterfactual":len(aligned_ids)},
            serialized_message_bytes={"original":len(old_ledger["effective_messages_utf8"].encode()),
                                      "working":len(new_ledger["effective_messages_utf8"].encode())},
            duplicate_content_utf8_bytes={"original":repeated_a,"working":repeated_b},
            available=AVAILABLE, remaining={"original":AVAILABLE-len(a_ids),"working":AVAILABLE-len(b_ids)},
            original_is_admissible=len(a_ids)<=AVAILABLE, working_is_admissible=len(b_ids)<=AVAILABLE,
            standalone_duplicate_tokens=duplicate_tokens,
            archived_task_suffix_reused_bytes=reused_task_bytes,
            original_messages=raw, working_messages=view, current_source_count=n, token_prefix={
              "original_to_working":common_prefix(a_ids,b_ids),
              "prior_original_to_original":None if last_a is None else common_prefix(last_a,a_ids),
              "prior_working_to_working":None if last_b is None else common_prefix(last_b,b_ids)},
            rendered_sha256={"original":sha(a_prompt.encode()),"working":sha(b_prompt.encode())}))
        last_a, last_b = a_ids, b_ids
    return series


def prior_usage():
    result={"authoritative_source":"sealed provider receipts; no new remote request",
            "attempts":[],"working_projection":"unmeasured remotely"}
    total=Counter()
    for run in ("first-live","live"):
        for path in sorted((ARCHIVE/run/"remote").glob("*.receipt.json")):
            receipt=read(path)
            usage=receipt.get("response",{}).get("usage")
            if usage is None:
                result["attempts"].append(dict(batch=run,request=path.stem,usage="unknown"))
                total["unknown_attempts"]+=1
                continue
            details=usage["prompt_tokens_details"]
            prompt=usage["prompt_tokens"]
            hit,writes=details["cached_tokens"],details["cache_write_tokens"]
            completion=usage["completion_tokens"]
            reasoning=usage["completion_tokens_details"]["reasoning_tokens"]
            assert 0<=hit+writes<=prompt and 0<=reasoning<=completion
            meter=dict(input=prompt,cache_hits=hit,cache_writes=writes,input_other=prompt-hit-writes,
                       output=completion,reasoning=reasoning,non_reasoning_output=completion-reasoning)
            result["attempts"].append(dict(batch=run,request=path.stem,usage=meter))
            total.update(meter)
    result["sum"]=dict(total)
    return result


def start_probe(api, p, m, snap, name):
    return must(api,"editor","POST",p+"/conversations",{
        "context_snapshot_id":snap,"message":"Check the required source. This is a capacity probe.",
        "request_key":name,"manifest":{"id":m["id"],"version":m["version"]}},201)


def checks(api, typed, working, program, frames):
    p="/1"
    c=working[0]["invocation"]["conversation_id"]
    routes={"conversation":f"{p}/conversations/{c}"}
    for row in working:
        ident=row["invocation"]["id"]
        routes[f"invocation-{ident}"]=f"{p}/invocations/{ident}"
    expected={name:must(api,"editor","GET",url) for name,url in routes.items()}
    summary_url=routes["conversation"]+"/history-summaries"
    summary=must(api,"editor","POST",summary_url,{"through_seq":4,"request_key":"a01-c2-summary"},201)
    routes["c2-summary"]=summary_url+"/"+str(summary["version"])
    expected["c2-summary"]=summary
    for name, url in routes.items():
        assert must(api,"editor","GET",url)==expected[name]
    other=register(api,program)
    before=len(frames)
    status,_=api.request("editor","POST",other["project"]+"/conversations",{
        "context_snapshot_id":working[-1]["snapshot"]["id"],"message":"Isolation probe.","request_key":"cross",
        "manifest":{"id":other["manifest"]["id"],"version":other["manifest"]["version"]}})
    assert status in (400,403,404) and len(frames)==before
    big=" x"*3650
    mat=must(api,"editor","POST",other["project"]+"/materials",{"name":"Capacity probe","body":big},201)
    snap=freeze(typed,other["project"],[pin("material",mat["id"],"required",big.encode())])
    invalid=start_probe(api,other["project"],other["manifest"],snap["id"],"required-too-large")
    ledger=wait(api,other["project"],invalid)
    assert ledger["state"]=="input_rejected" and ledger["capacity_status"]=="budget_exceeded"
    assert ledger["capacity"]["input_tokens"]>AVAILABLE and len(frames)==before
    return routes,expected,{"foreign_snapshot_http":status,"required_input_over_budget":ledger,
                            "c2_summary_version":summary["version"],"recovery_readback_equal":True}


def main(args):
    original=turns(read(ARCHIVE/"live/timeline.json"))
    assert len(original)==3
    args.out.mkdir(parents=True,exist_ok=False)
    relay=ArchivedReplies(original)
    with ExitStack() as stack:
        tmp=Path(stack.enter_context(TemporaryDirectory(prefix="aegis-a01-",dir="/tmp")))
        dsn,sql,_=stack.enter_context(database(tmp))
        native=stack.enter_context(local_server(args.server.resolve(),args.model.resolve(),context_window=WINDOW))
        endpoint,frames,gate,_=stack.enter_context(recording_relay(native,relay))
        gate["mode"]="fixture"
        binary,env,tokens,program=deployment(tmp,dsn)
        path=write_contract(tmp/"capacity.json",endpoint,args.server,args.model,reserve=RESERVE,margin=MARGIN,context_window=WINDOW)
        env.update(AEGIS_MODEL_ENDPOINT=endpoint,AEGIS_MODEL_ID="aegis-synthetic",AEGIS_MODEL_CAPACITY_FILE=str(path))
        app=Service(binary,env)
        try:
            url=app.start()
            api,typed,timeline,outcome=run_feedback(app,url,tokens,program,relay,frames,native,args.out)
            working=turns(timeline)
            assert len(frames)==3 and outcome["second_action_cites_first_stdout"]
            series=measure(native,original,working)
            routes,values,outcomes=checks(api,typed,working,program,frames)
            hist=must(api,"editor","GET",routes["conversation"])["messages"]
            historical_prompt=[m["content"] for m in hist if m["role"]=="user"]
            assert historical_prompt==[row["invocation"]["effective_messages"][-1]["content"] for row in original]
            for earlier in original[:2]:
                saved=next(m for m in hist if m["role"]=="assistant" and
                         json.loads(m["content"])==earlier["invocation"]["provider_outcome"]["draft"])
                assert saved["content"] in [msg["content"] for msg in original[-1]["invocation"]["effective_messages"]]
        finally:
            app.kill()
        bundle=tmp/"bundle"
        backed=blob_backup.backup(dsn,Path(env["AEGIS_BLOB_DIR"]),bundle)
        recovered=restored_env(tmp,"a01_restored",env,bundle,sql)
        restored=Service(binary,recovered)
        try:
            url=restored.start()
            api=Client(url,tokens)
            for name, route in routes.items():
                assert must(api,"editor","GET",route)==values[name], name
            # A role downgrade revokes the editor epoch, including dependencies
            # bound to it. Re-grant cannot make old snapshots or history readable.
            must(api,"owner","PUT","/1/members",{"member":"editor","role":"viewer"},204)
            downgraded,_=api.request("editor","GET",routes["c2-summary"])
            assert downgraded in (403,404)
            must(api,"owner","PUT","/1/members",{"member":"editor","role":"editor"},204)
            typed=Client(url.replace("/v1/projects","/v2/projects"),tokens)
            stale,_=typed.request("editor","GET",f"/1/fixed-context-snapshots/{working[-1]['snapshot']['id']}")
            old_history,_=api.request("editor","GET",routes["c2-summary"])
            assert stale in (403,404) and old_history in (403,404)
            outcomes.update(restored_equal=True, restored_objects=len(backed["objects"]),
                            stale_snapshot_http=stale, stale_history_http=old_history, revoked_history_http=downgraded)
        finally:
            restored.kill()
        persist(args.out/"comparison.json",dict(
            baseline_only="sealed historical archive; not replayed to a provider",
            working="real PostgreSQL and native llama.cpp capacity; deterministic loopback transcript capture",
            available_input_tokens=AVAILABLE,postgres=sql("SHOW server_version"),series=series,
            original_conversation_preserved=True,capacity_route={
                "direct_full@1":"same complete fixed snapshot; no source omitted",
                "required_over_budget":"input_rejected; no mock dispatch",
                "selection":"existing explicit context-selection-v2/G8 entry points; not automatically invoked"},
            controls=outcomes,provider_calls=0,cached_usage=prior_usage()))
        print([(r["tokens"],r["remaining"]) for r in series],flush=True)


if __name__=="__main__":
    if not __debug__:
        raise SystemExit("run replay without -O")
    parser=argparse.ArgumentParser(description=__doc__)
    for term in ("server","model","out"):
        parser.add_argument("--"+term,type=Path,required=True)
    main(parser.parse_args())
