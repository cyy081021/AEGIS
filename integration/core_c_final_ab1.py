"""Prepared fixed-input A and bounded B1 comparison on the already sealed holdout."""
import argparse
from collections import Counter, defaultdict
from decimal import Decimal
from pathlib import Path
import gzip
import json
import os
import sys
from tempfile import TemporaryDirectory

from core_c3_flash import MODEL, call, encode, persist
from core_c3_packets import read, write
from core_c_final_holdout_collect import public_input
from core_c_final_holdout_freeze import usable
from core_c_final_holdout_t0 import ALLOWANCE, INPUT_LIMIT, OLD, OUTPUT_LIMIT, SYSTEM_SHA, compact
from document_feedback_flash_a import classify, load_tokenizer, sha
from document_feedback_flash_bc import LOCAL_ALIAS, Relay, counting, read_steps, run_turn, wire_request
from document_feedback_model_baseline import price, within_limits

ROOT = Path(__file__).resolve().parents[1]
STATIC = ROOT / "docs/verification/core-c-final-holdout"
AB = ROOT / "docs/verification/core-c-final-ab1"
SEAL = AB / "FROZEN.json"
CAPS = {"A": (120, 1, 0, Decimal("0.22")), "B1": (360, 3, 4, Decimal("0.60"))}
SOURCE_PROTOCOL = ROOT / "docs/core/CORE_C_FINAL_AB1_PROTOCOL.md"
FIXTURES = ROOT / "integration/fixtures/core_c_final_holdout"


def verified_seal():
    seal = read(SEAL)
    for name, digest in seal["files"].items():
        assert sha((ROOT / name).read_bytes()) == digest, name
    return seal


def original_candidates():
    catalog = read(STATIC / "raw/catalog.json")
    ids = {row["material_id"]: key for key, row in catalog.items()}
    by_question = {}
    for path in sorted((STATIC/"raw").glob("p*.jsonl.gz")):
        for line in gzip.decompress(path.read_bytes()).splitlines():
            row = json.loads(line)
            if row["policy"] == "g8":
                assert row["id"] not in by_question and row["http_status"] == 201
                by_question[row["id"]] = {
                    ids[item["material_id"]]: item["candidate_rank"]
                    for item in row["response"]["items"] if item.get("candidate_rank")}
    assert len(by_question) == 120
    return by_question


def prepare(public, tokenizer_dir):
    seal, docs, questions = public_input(public)
    original = read(STATIC / "t0-preflight.json")
    assert seal == original["public_seal"]
    past = {r["id"]: r for r in original["per_question"]}
    rank = original_candidates()
    system = read(OLD)["cases"][0]["request"]["messages"][0]
    assert system["role"] == "system" and sha(system["content"].encode()) == SYSTEM_SHA
    encoder, tokenizer = load_tokenizer(tokenizer_dir)
    families = defaultdict(list)
    for doc in docs:
        families[doc["project"], doc["family"]].append(doc)

    items = []
    for q in questions:
        case = q["id"]
        in_scope = sorted((d for d in families[q["project"], q["family"]] if usable(q["scope"],d)),
                          key=lambda doc: doc["key"])
        assert 1 <= len(in_scope) <= 4 and all(0 < len(d["body"].encode()) <= 8192 for d in in_scope)
        source_keys = [d["key"] for d in in_scope]
        assert source_keys == past[case]["sources"]
        pairs = {d["key"]: [f'{d["title"]} ({d["edition"]})', d["body"]] for d in in_scope}
        messages = [system]
        for index, key in enumerate(source_keys, 1):
            title, body = pairs[key]
            messages.append(dict(role="user", content=compact(dict(
                source_scope="current", citation_index=index, title=title, content=body))))
        messages.append(dict(role="user", content=q["query"]))
        request = dict(model=MODEL, messages=messages, max_tokens=OUTPUT_LIMIT, temperature=0,
                       stream=False, thinking={"type":"disabled"}, response_format={"type":"json_object"})
        template = encoder.encode_messages(messages, thinking_mode="chat")
        assert sha(encode(request)) == past[case]["request_sha256"]
        assert sha(template.encode()) == past[case]["template_sha256"]
        assert len(tokenizer.encode(template, add_special_tokens=False).ids) == past[case]["input_tokens"]
        ranked = rank[case]
        ordered = sorted(source_keys, key=lambda k: (ranked.get(k, float("inf")), k))
        items.append(dict(id=case, project=q["project"], family=q["family"], language=q["language"],
                          goal=q["query"], scope=q["scope"], request=request,
                          a_sources=source_keys, a_input_reserve=past[case]["input_tokens_with_allowance"],
                          b1_catalog=ordered, documents=[pairs[k] for k in ordered],
                          b1_entries=[dict(key=k, rank=ranked.get(k),
                                           sha256=sha(pairs[k][1].encode()),
                                           size=len(pairs[k][1].encode())) for k in ordered]))
    assert len(items) == 120
    return dict(public_seal=seal, items=items)


def usage(reply):
    body = reply.get("response")
    return body.get("usage") if isinstance(body, dict) else None


def dispatch(out, label, row, key, mock_response=None):
    """A crash between intent and receipt is an unknown, never a replay."""
    p = out / "calls" / label
    p.parent.mkdir(parents=True, exist_ok=True)
    with p.with_suffix(".intent.json").open("xb") as f:
        f.write(encode(row) + b"\n")
        f.flush()
        os.fsync(f.fileno())
    reply = mock_response if mock_response is not None else call(key, "/chat/completions", row["cloud_request"])
    state, _ = classify(reply)
    verified = within_limits(reply, row["reserved_input_tokens"])
    data = dict(row, cloud_receipt=reply, cloud_state=state, usage_within_limits=verified)
    if verified:
        u = usage(reply)
        data["provider_usage"] = u
        data["peak_uncached_estimate_usd"] = str(price(u["prompt_tokens"], u["completion_tokens"]))
    persist(p.with_suffix(".receipt.json"), data)
    if not verified or state not in ("model_response", "length", "refused"):
        raise RuntimeError(f"Stopped {label}: {state}; usage verified={verified}")
    return data


def run_a(bundle, out, key):
    out.mkdir(parents=True, exist_ok=False)
    for item in bundle["items"]:
        row = dispatch(out, item["id"], dict(id=item["id"], cloud_request=item["request"],
                       cloud_request_sha256=sha(encode(item["request"])),
                       reserved_input_tokens=item["a_input_reserve"]), key)
        print("A", item["id"], row["cloud_state"], flush=True)
    write(out / "COMPLETE.json", {"arm": "A", "attempts": len(bundle["items"]), "seal": sha(SEAL.read_bytes())})


def control_reply(cloud, tokens):
    task = json.loads(cloud["messages"][-1]["content"])
    unread = [c["handle"] for c in task["candidates"] if not c["read"]]
    if unread and "read" in task["available_actions"]:
        action = dict(action="read", handles=unread[:2])
    else:
        action = dict(action="finish", result=dict(status="insufficient_sources",
                      summary="The supplied sources do not establish an answer.", citations=[]))
    body = dict(model=MODEL, choices=[dict(finish_reason="stop", message=dict(content=compact(action)))],
                usage=dict(prompt_tokens=tokens+22, completion_tokens=22))
    return dict(http=200, response=body, response_utf8=compact(body), elapsed_ms=0)


class HoldoutRelay(Relay):
    def forward_chat(self, payload, ident):
        assert not self.fault and self.scope is not None and ident.isdecimal()
        arm, task = self.scope
        assert arm == "B1"
        cloud = wire_request(json.loads(payload), task, self.system, "feedback")
        metered = self.count(cloud["messages"])
        n = metered["tokens"]
        reserve = n + ALLOWANCE
        assert 0 < n and reserve <= INPUT_LIMIT
        seen = sum(row["case"] == task["id"] for row in self.calls)
        assert seen < CAPS["B1"][1] and len(self.calls) < CAPS["B1"][0]
        assert not any(row["invocation"] == ident for row in self.calls)
        row = dispatch(self.root, f'{task["id"]}/{seen+1}', dict(case=task["id"], invocation=ident,
                       request_utf8=payload.decode(), request_sha256=sha(payload), cloud_request=cloud,
                       cloud_request_sha256=sha(encode(cloud)), input_tokens_local=n,
                       reserved_input_tokens=reserve, template_sha256=metered["template_sha256"]),
                       self.key, control_reply(cloud, n) if self.mock else None)
        adapted = dict(row["cloud_receipt"]["response"], model=LOCAL_ALIAS)
        adapted.pop("usage", None)
        body = encode(adapted)
        row.update(response_utf8=body.decode(), status=200)
        self.calls.append(row)
        return 200, body


def delivered(step, mapping):
    """Match actual current source messages to ledger IDs, versions and bytes."""
    ledger = step["ledger"]
    members = ledger.get("source_refs") or []
    if not step.get("wire"):
        return {}
    messages = step["wire"]["cloud_request"]["messages"]
    result = {}
    for member in members:
        index = member["citation_index"]
        original = mapping[str(member["id"])]
        src = json.loads(messages[index-len(members)-2]["content"])
        assert member["version"] == 1 and member["original_sha256"] == original["sha256"]
        assert src["source_scope"] == "current" and src["citation_index"] == index
        blob = src["content"].encode()
        bounds = member["range"]
        assert bounds == {"start": 0, "end": original["size"]}
        assert len(blob) == original["size"] and sha(blob) == member["excerpt_sha256"] == original["sha256"]
        result[str(index)] = dict(original, range=bounds)
    claimed = json.loads(messages[-1]["content"])
    assert {x["handle"] for x in claimed["candidates"] if x["read"]} == {
        row["handle"] for row in result.values()}
    tool = claimed.get("tool_result")
    assert not tool or set(tool.get("read_handles", [])) <= {
        row["handle"] for row in result.values()}
    return result


def b1(args, bundle, key):
    from acceptance import database, service
    from agent_local_model import local_server
    from core_c1_joint import pin
    from core_c1_tokenizer import write_contract
    from core_c31 import freeze, project
    from document_feedback import begin, result, stepdata
    from document_feedback_expanded import configured_manifest
    from http_fixture import Client, must
    from research_acceptance import environment

    args.out.mkdir(parents=True, exist_ok=False)
    old = ROOT / "docs/verification/document-feedback/holdout/paired-jade-feedback.json.gz"
    system = read(old)["records"][0]["ledger"]["effective_messages"][0]
    cases = bundle["items"]
    with TemporaryDirectory(dir="/tmp", prefix="aegis-final-ab1-") as folder:
        tmp = Path(folder)
        with (database(tmp) as (dsn, _, __), local_server(args.server.resolve(), args.model.resolve()) as native,
              counting(args.python, args.tokenizer_dir) as count):
            relay = HoldoutRelay(args.out, native, key, count, system, mock=args.mode == "smoke")
            binary, env, tokens = environment(tmp,dsn)
            for name in tuple(env):
                if "API_KEY" in name.upper() or name.startswith("AEGIS_MODEL_"):
                    env.pop(name)
            with relay.serve() as endpoint:
                capacity = write_contract(tmp/"capacity.json", endpoint, args.server, args.model,
                                          reserve=OUTPUT_LIMIT)
                env.update(AEGIS_MODEL_ENDPOINT=endpoint, AEGIS_MODEL_ID=LOCAL_ALIAS,
                           AEGIS_MODEL_CAPACITY_FILE=str(capacity))
                with service(binary,env) as origin:
                    api = Client(origin,tokens)
                    typed = Client(origin.replace("/v1/projects","/v2/projects"),tokens)
                    previous_catalog = None
                    for item in cases:
                        p = project(api, "AB1 authorized public document family")
                        cfg = must(api,"owner","GET",p+"/agent-configs/document-review")["config"]
                        cfg["system"] = "Answer the requested document question."
                        manifest, _ = configured_manifest(api,p,"b1-original",cfg,"document-feedback")
                        pins, mapping = [], {}
                        for i, (source, (title, body)) in enumerate(zip(item["b1_entries"],item["documents"],strict=True),1):
                            mid = must(api,"editor","POST",p+"/materials",dict(name=title,body=body),201)["id"]
                            pins.append(pin("material",mid,f"source-{i}",body.encode()))
                            mapping[str(mid)] = dict(source, handle=f"h{i}")
                        catalog = freeze(typed,p,pins)
                        initial = freeze(typed,p,[])
                        if args.mode == "smoke" and previous_catalog is not None:
                            request = dict(request_key="foreign-catalog", message=item["goal"],
                                           manifest={"id":manifest["id"], "version":manifest["version"]},
                                           context_snapshot_id=initial["id"],
                                           document_feedback={"catalog_snapshot_id":previous_catalog, "mode":"feedback"})
                            status, _ = api.request("editor","POST",p+"/conversations",request)
                            assert status in (403,404), status
                            if item is cases[1]:
                                print("Cross-project catalog denied", status, flush=True)
                        previous_catalog = catalog["id"]
                        with relay.bound("B1",item):
                            before = len(relay.calls)
                            turn = begin(api,p,manifest,initial,catalog,"b1","feedback",task=item["goal"])
                            first = run_turn(api,p,turn,relay,before)
                            trace = read_steps(api,p,turn["id"],relay,[first],turn)
                            trace["delivered_by_turn"] = [delivered(step,mapping) for step in trace["records"]]
                            trace["catalog"] = catalog
                            trace["catalog_map"] = mapping
                            trace["offline_control"] = args.mode == "smoke"
                            trail = [stepdata(step) for step in trace["records"] if step.get("wire")]
                            trace["actions"] = [result(step).get("action") for step in trace["records"]]
                            trace["tool_receipts"] = [t["tool_result"] for t in trail if t.get("tool_result")]
                            assert len(trace["records"]) <= 3 and sum(t["tool_calls"] for t in trace["tool_receipts"]) <= 4
                            trace["stop"] = ("finished" if trace["actions"][-1]=="finish"
                                             else trace["records"][-1]["ledger"]["state"])
                            persist(args.out/"cases"/f'{item["id"]}.json.gz',trace)
                            if args.mode == "smoke":
                                assert not trace["delivered_by_turn"][0]
                                assert {x["key"] for x in trace["delivered_by_turn"][-1].values()} == set(item["b1_catalog"])
                                assert trace["stop"] == "finished"
                            print("B1",item["id"],len(trace["records"]),trace["stop"],flush=True)
                assert not relay.fault
    write(args.out/"COMPLETE.json",dict(arm="B1",attempts=len(relay.calls),offline_control=args.mode=="smoke",
                                       seal=sha(SEAL.read_bytes())))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode",choices=("prepare","smoke","A","B1"))
    for flag in ("public","tokenizer-dir","out","server","model","a-evidence"):
        parser.add_argument("--"+flag,type=Path)
    parser.add_argument("--python",default=sys.executable)
    parser.add_argument("--approved-limit")
    a = parser.parse_args()
    if not __debug__:
        parser.error("assertions must be enabled")
    if a.mode=="prepare":
        write(a.out,prepare(a.public,a.tokenizer_dir))
        return
    verified_seal()
    bundle = read(AB/"public-plan.json")
    key = ""
    if a.mode != "smoke":
        maximum, _, _, ceiling = CAPS[a.mode]
        assert a.approved_limit == str(ceiling)
        assert price(maximum*INPUT_LIMIT,maximum*OUTPUT_LIMIT) <= ceiling
        if a.mode == "B1":
            assert a.a_evidence and read(a.a_evidence/"COMPLETE.json") == {
                "arm":"A","attempts":120,"seal":sha(SEAL.read_bytes())}
            for row in bundle["items"]:
                prior = read(a.a_evidence/"calls"/(row["id"]+".receipt.json"))
                assert prior["cloud_request"] == row["request"] and prior["usage_within_limits"]
        key=sys.stdin.readline().strip()
        assert key.startswith("sk-") and len(key)>=20 and not any(c.isspace() for c in key)
    if a.mode == "A":
        run_a(bundle,a.out,key)
    else:
        b1(a,bundle,key)


if __name__ == "__main__":
    main()
