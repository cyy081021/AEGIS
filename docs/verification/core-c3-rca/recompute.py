"""Recompute C.3 RCA witnesses from the checked-in captures. Output goes to stdout."""
from collections import Counter, defaultdict
import gzip
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BASE = ROOT / "docs/verification/core-c3"
FLASH = BASE.with_name("core-c3-flash")
FIXTURES = ROOT / "integration/fixtures/core_c3"
ARMS = ("T0", "T1", "T2", "T3", "T4")
EXCLUDED = {"edition_scope", "edition_mismatch"}


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def read(path):
    raw = path.read_bytes()
    return json.loads(gzip.decompress(raw) if path.suffix == ".gz" else raw)


def verify(root):
    manifest = (root / "SHA256SUMS").read_bytes()
    lines = manifest.decode().splitlines()
    for line in lines:
        expected, relative = line.split("  ", 1)
        assert digest((root / relative).read_bytes()) == expected, relative
    return {"files": len(lines), "manifest_sha256": digest(manifest)}


def edition_filter(hit, req):
    explicit = req.get("edition", "")
    if explicit:
        return "edition_mismatch" if explicit.casefold() != hit["edition"].casefold() else None
    return "edition_scope" if hit["current"] == req.get("historical", False) else None


def witness(q, gold, trace, catalog):
    request = trace["request"]
    response = trace["response"]
    items = response["items"]
    pool = [x for x in items if x["reason"] not in EXCLUDED]
    top = max((x["semantic"] for x in pool), default=0.0)
    by_id = {v["material_id"]: k for k, v in catalog.items()}
    tree = []
    for rank, hit in enumerate(items, 1):
        key = by_id[hit["material_id"]]
        version = edition_filter(hit, request)
        assert (hit["reason"] in EXCLUDED) == bool(version)
        assert abs(hit["score"] - hit["semantic"] - 0.04 * hit["lexical"]) < 1e-12
        decision = ("insufficient_relevance" if top < 0.66 else
                    "weak_support" if hit["semantic"] < max(0.53, top - 0.16) else "eligible")
        tree.append(dict(key=key, response_position=rank,
                         fused_rank=pool.index(hit) + 1 if not version else None,
                         version_stage=version or "eligible",
                         threshold_without_parallel_passage=(decision if not version else None), **hit))
    misses = set(gold["required"]) - set(trace["selected"])
    assert len(misses) == 1
    missed = misses.pop()
    necessary = [x for x in tree if x["key"] == missed]
    assert len(necessary) == 1
    hit = necessary[0]
    body = catalog[missed]["body"].encode()
    assert digest(body) == hit["sha256"]
    window = body[hit["range_start"]:hit["range_end"]].decode()
    required = dict(gold=gold, missing_source=missed, missed_source_body=catalog[missed]["body"],
                    missed_window=window, candidates=tree, top_semantic=top, candidate_count=len(pool),
                    selected=trace["selected"], query=request, receipt_id=response["id"],
                    state=response["state"], indexed=response["indexed_materials"],
                    unindexed=response["unindexed_materials"], used=response["used"], budget=response["budget"],
                    missing_window_cost=len(window)+1, remaining_after_selected=response["budget"]-response["used"])
    required["input"] = {}
    for arm in ("T3", "T4"):
        name = f"{q['id']}-{arm}.json.gz"
        baseline = read(BASE / "primary/arms" / name)
        flash = read(FLASH / "arms" / name)
        raw = baseline["wire"]["request_utf8"]
        assert digest(raw.encode()) == baseline["wire"]["request_sha256"]
        messages = json.loads(raw)["messages"]
        assert flash["request"]["messages"] == messages
        n = len(baseline["snapshot"]["fixed_sources"])
        current = [json.loads(msg["content"]) for msg in messages[-n-1:-1]]
        assert [by_id[int(p["id"])] for p in current if int(p["id"]) in by_id] == trace["selected"]
        assert not any(int(p["id"]) == hit["material_id"] for p in current)
        required["input"][arm] = dict(current_sources=current,
                                      history_messages=len(messages)-n-2,
                                      baseline_request_sha256=baseline["wire"]["request_sha256"],
                                      flash_request_sha256=flash["request_sha256"],
                                      baseline_receipt=f"../core-c3/primary/arms/{name}",
                                      flash_receipt=f"../core-c3-flash/arms/{name}")
    return required


def unique_fields(pairs):
    fields = {}
    for key, value in pairs:
        if key in fields:
            raise ValueError(f"duplicate key: {key}")
        fields[key] = value
    return fields


def classify(raw, sources):
    try:
        value = json.loads(raw, object_pairs_hook=unique_fields)
    except ValueError as error:
        return ["json_parse_failure"], str(error), [], []
    assert isinstance(value, dict) and {"summary", "citations"} <= value.keys()
    summary, cites = value["summary"], value["citations"]
    assert isinstance(summary, str) and 1 <= len(summary.strip()) <= 2000
    assert isinstance(cites, list) and all(type(n) is int for n in cites)
    assert len(cites) == len(set(cites))
    problems = []
    extra = sorted(value.keys() - {"summary", "citations"})
    if extra:
        problems.append("extra_fields")
    if not cites:
        problems.append("empty_references")
    if any(not 1 <= n <= len(sources) for n in cites):
        problems.append("out_of_range")
    return problems, None, extra, cites


def outputs(questions):
    rejects = []
    repeated = {}
    group_results = defaultdict(list)
    for root in (BASE, FLASH):
        local = root == BASE
        requests = defaultdict(list)
        for q in questions:
            for arm in ARMS:
                name = f"{q}-{arm}.json.gz"
                base = read(BASE / "primary/arms" / name)
                request = json.loads(base["wire"]["request_utf8"])
                reply = json.loads(base["wire"]["response_utf8"])
                state = base["status"]
                pins = base["snapshot"]["fixed_sources"]
                if not local:
                    record = read(FLASH / "arms" / name)
                    assert record["http"] == 200
                    assert record["request"]["messages"] == request["messages"]
                    request, reply, state = record["request"], record["response"], record["status"]
                    assert reply["model"] == request["model"] == "deepseek-flash"
                choice, = reply["choices"]
                assert choice["finish_reason"] == "stop"
                raw = choice["message"]["content"]
                assert request["max_tokens"] == 384 and request["temperature"] == 0
                if not local:
                    groups, parse_error, fields, cites = classify(raw, pins)
                    assert bool(groups) == (state == "invalid_output"), name
                    if groups:
                        matches = set(cites) & {int(x["id"]) for x in pins}
                        rejects.append(dict(qid=q, arm=arm, classes=groups,
                                            parse_error=parse_error, additional_fields=fields, returned_citations=cites,
                                            allowed_range=[1,len(pins)], material_ids=[int(x["id"]) for x in pins],
                                            offending_ids_matching_material_id=sorted(matches-set(range(1,len(pins)+1))),
                                            response_text=raw, completion_tokens=reply["usage"]["completion_tokens"],
                                            wire_receipt=f"../core-c3-flash/arms/{name}"))
                signature = digest(json.dumps(request, sort_keys=True, ensure_ascii=False).encode())
                row = dict(id=q, arm=arm, status=state, finish=choice["finish_reason"],
                           output_sha256=digest(raw.encode()), prompt_tokens=reply["usage"]["prompt_tokens"],
                           completion_tokens=reply["usage"]["completion_tokens"])
                requests[signature].append(row)
                group_results[root.name].append(row)
        multi = {k:v for k,v in requests.items() if len(v)>1}
        repeated[root.name] = dict(total=sum(map(len,requests.values())), unique=len(requests),
                                   repeated_inputs=len(multi),
                                   different_answers=sum(len({r["output_sha256"] for r in v})>1 for v in multi.values()),
                                   different_validity=sum(len({r["status"] for r in v})>1 for v in multi.values()),
                                   groups=multi)
    class_count=Counter(k for row in rejects for k in row["classes"])
    overlap=Counter("+".join(row["classes"]) for row in rejects)
    assert all(len(row["offending_ids_matching_material_id"]) == 1 for row in rejects if "out_of_range" in row["classes"])
    assert len(rejects)==28 and class_count==dict(extra_fields=17,empty_references=8,out_of_range=8,json_parse_failure=1)
    return dict(rejected=rejects, reject_classes=class_count, reject_combinations=overlap,
                repeated_requests=repeated, per_model_samples=group_results)


def main():
    evidence = {p.name: verify(p) for p in (BASE, FLASH)}
    seal = read(FIXTURES / "SEALED.json")
    for name, expected in seal["files"].items():
        assert digest((FIXTURES / name).read_bytes()) == expected, name
    gold = read(FIXTURES / "gold.json")
    questions = {q["id"]: q for q in read(FIXTURES / "questions.json")}
    traces = read(BASE / "primary/searches.json.gz")
    catalog = read(BASE / "primary/catalog.json")
    lost = {q for q,g in gold.items() if set(g["required"]) - set(traces[q]["selected"])}
    required = sum(len(g["required"]) for g in gold.values())
    assert lost == {"q03","q06","q07","q14","q15"} and required==15
    assert catalog["d06"]["sha256"] == catalog["d07"]["sha256"]
    assert catalog["d02"]["sha256"] != catalog["d03"]["sha256"]
    matrix = [dict(qid=q, **witness(questions[q], gold[q], traces[q], catalog)) for q in sorted(lost)]
    print(json.dumps(dict(evidence=evidence, retrieval=dict(required=required, missed=len(lost), witnesses=matrix),
                          outputs=outputs(questions)), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
