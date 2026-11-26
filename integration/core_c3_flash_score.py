"""Post-hoc Flash comparison on frozen C.3 document inputs. Offline packets and scoring."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path

from core_c3_cost import percentiles
from core_c3_packets import QA, RAW, read, write
from core_c3_score import ARMS, arm_rates, digest, matches


FLASH = RAW.parent.parent / "core-c3-flash"


def require(value, message):
    if not value:
        raise ValueError(message)


def fingerprint(qid, arm, packet):
    # Bind judgments to delivered answers, evidence and validity. Equal answers across
    # arms retain independent IDs, and the original C.3 arm key cannot unmask these.
    payload = json.dumps(["C3-flash-reader-v1", qid, arm, packet], ensure_ascii=False,
                         sort_keys=True, separators=(",", ":"))
    return hashlib.sha256(payload.encode()).hexdigest()[:24]


def capture(root, primary):
    seal = read(QA / "SEALED.json")
    for name, expected in seal["files"].items():
        require(digest((QA / name).read_bytes()) == expected, f"sealed fixture changed: {name}")
    questions = read(QA / "questions.json")
    ids = {str(v["material_id"]): k for k, v in read(primary / "catalog.json").items()}
    expected = {f"{q['id']}-{a}.json.gz" for q in questions for a in ARMS}
    actual = {p.name for p in (root / "arms").glob("*.json.gz")}
    require(len(expected) == 80 and expected == actual,
            f"expected 80 captures; missing={sorted(expected-actual)}, extra={sorted(actual-expected)}")
    trials, packets = {}, {}
    for q in questions:
        qid = q["id"]
        responses = []
        for arm in ARMS:
            name = f"{qid}-{arm}.json.gz"
            orig = read(primary / "arms" / name)
            run = read(root / "arms" / name)
            require((run["id"], run["arm"]) == (orig["id"], orig["arm"]) == (qid, arm),
                    f"{name}: wrong capture identifiers")
            messages = run["request"]["messages"]
            original_messages = json.loads(orig["wire"]["request_utf8"])["messages"]
            require(messages == original_messages and messages[-1] == {"role": "user", "content": q["task"]},
                    f"{name}: Flash messages differ from the sealed-run wire capture")
            count = len(orig["snapshot"]["fixed_sources"])
            evidence = []
            for i, msg in enumerate(messages[-1-count:-1], 1):
                pin = json.loads(msg["content"])
                require(msg["role"] == "user" and pin["citation_index"] == i, f"{name}: source order")
                key = ids.get(str(pin["id"]))
                require(key is not None or orig["control_only"], f"{name}: unrecognized source")
                evidence.append({"index": i, "key": key, "text": pin["content"]})
            draft = run.get("draft")
            valid = run["status"] == "succeeded"
            require(valid == (draft is not None), f"{name}: draft/status mismatch")
            if valid:
                choice, = run["response"]["choices"]
                require(choice["finish_reason"] == "stop" and json.loads(choice["message"]["content"]) == draft,
                        f"{name}: delivered draft and provider body disagree")
            packet = dict(answer=draft["summary"] if valid else "", citations=draft["citations"] if valid else [],
                          evidence=evidence, valid=valid)
            packet["id"] = fingerprint(qid, arm, packet)
            trials[qid, arm] = (run, packet)
            responses.append(packet)
        packets[qid] = dict(question=q["task"], responses=sorted(responses, key=lambda p: p["id"]))
    return trials, packets


def labels(judgment, field, allowed, kind):
    values = judgment[field]
    require(isinstance(values, list) and all(type(v) is kind for v in values), f"invalid {field} list")
    result = set(values)
    require(len(result) == len(values) and result <= allowed, f"out-of-range or duplicate {field}: {values}")
    return result


def grade(old, run, packet, judgment, gold):
    valid, citations = packet["valid"], packet["citations"]
    required = {f["id"] for f in gold["facts"]}
    correct = labels(judgment, "correct_facts", required, str)
    supported = labels(judgment, "supported_facts", correct, str)
    relevant = labels(judgment, "relevant_citations", set(citations), int)
    unsupported, abstains = judgment["unsupported"], judgment["abstains"]
    require(type(unsupported) is bool and type(abstains) is bool, "invalid judgment flags")
    require(valid or not (correct or relevant or unsupported or abstains), "judgment credited undelivered draft")
    require(isinstance(judgment["rationale"], str) and judgment["rationale"].strip(), "missing review rationale")
    facts = {}
    for fact in gold["facts"]:
        fid = fact["id"]
        delivered = any(p["key"] in fact["sources"] and matches(p["text"], fact["input_patterns"])
                        for p in packet["evidence"])
        require(delivered == old["facts"][fid]["input"], f"{old['id']}-{old['arm']}: input mismatch {fid}")
        facts[fid] = dict(kind=fact["kind"], input=delivered, auto_match=valid and matches(packet["answer"], fact["patterns"]),
                          correct=fid in correct, cited_support=fid in supported)
    return dict(id=run["id"], arm=run["arm"], lang=old["lang"], type=old["type"], no_answer=gold["no_answer"],
                status=run["status"], review_id=packet["id"], structure=valid, facts=facts,
                whole=bool(valid and required and correct == required and not unsupported),
                unsupported=unsupported, abstains=abstains, n_citations=len(citations), citations=citations,
                citations_in_range=sum(type(i) is int and 1 <= i <= len(packet["evidence"]) for i in citations),
                relevant_citations=sorted(relevant), note=judgment["rationale"])


def quality(rates):
    return {**{k: rates[k] for k in ("whole", "structure", "no_answer_abstains", "unsupported",
                                       "citations_in_range", "citations_relevant")},
            **{"facts_" + k: v for k, v in rates["facts"].items()}}


def resources(items):
    return {k: percentiles(row.get(k) for row in items) for k in
            ("prompt_tokens", "completion_tokens", "total_tokens", "cached_prompt_tokens", "provider_http_ms")}


def sample(run):
    usage = (run.get("response") or {}).get("usage") or {}
    cache = usage.get("prompt_cache_hit_tokens")
    if cache is None:
        cache = (usage.get("prompt_tokens_details") or {}).get("cached_tokens")
    return {**{k: usage.get(k) for k in ("prompt_tokens", "completion_tokens", "total_tokens")},
            "cached_prompt_tokens": cache, "provider_http_ms": run.get("elapsed_ms")}


def local_sample(row):
    a, b = row["input_tokens"], row["output_tokens"]
    return dict(prompt_tokens=a, completion_tokens=b, total_tokens=a+b if a is not None and b is not None else None,
                cached_prompt_tokens=row.get("cache_tokens"), provider_http_ms=row.get("generation_http_ms"))


def score(root, primary, trials, review_path, out):
    gold = read(QA / "gold.json")
    old_rows = {(r["id"], r["arm"]): r for r in read(primary.parent / "scored/per-question.json")["answers"]}
    old_rates = read(primary.parent / "scored/metrics.json")["arms"]
    costs = {(r["id"], r["arm"]): local_sample(r) for r in read(primary.parent / "costs.json")["samples"]}
    review = read(review_path)
    ids = {packet["id"] for run, packet in trials.values()}
    require(len(ids) == 80 and set(review) == ids, "review IDs do not match all 80 captured drafts")
    require(set(old_rows) == set(costs) == set(trials), "paired baseline observations differ")
    rows, results, deltas = [], {}, []
    for pair, (run, packet) in trials.items():
        old = old_rows[pair]
        graded = grade(old, run, packet, review[packet["id"]], gold[run["id"]])
        graded["resources"] = sample(run)
        rows.append(graded)
        deltas.append(dict(id=pair[0], arm=pair[1], local_whole=old["whole"], flash_whole=graded["whole"],
                           correct_fact_delta=sum(x["correct"] for x in graded["facts"].values()) -
                                              sum(x["correct"] for x in old["facts"].values()),
                           cited_fact_delta=sum(x["cited_support"] for x in graded["facts"].values()) -
                                            sum(x["cited_support"] for x in old["facts"].values())))
    for arm in ARMS:
        group = [row for row in rows if row["arm"] == arm]
        # arm_rates also derives unchanged retrieval, history and local ledger metrics. Supply
        # the original provenance to reuse its frozen denominator rules; export only grades.
        frozen_inputs = [{**old_rows[row["id"], arm], **row} for row in group]
        flash = quality(arm_rates(frozen_inputs))
        local = quality(old_rates[arm]["overall"])
        change = {k: 100*(v["rate"]-local[k]["rate"]) if None not in (v["rate"], local[k]["rate"]) else None
                  for k, v in flash.items()}
        local_resources = resources([costs[row["id"], arm] for row in group])
        flash_resources = resources([row["resources"] for row in group])
        resource_delta = {}
        for key, cur in flash_resources.items():
            prev = local_resources[key]
            # Only subtract metrics when the arm has identical, complete coverage.
            resource_delta[key] = {k: cur[k]-prev[k] for k in ("sum", "p50", "p95", "p99")
                                   if cur["n"] == prev["n"] == len(group)}
        pairs = [d for d in deltas if d["arm"] == arm]
        results[arm] = dict(n=len(group), local=local, flash=flash, delta_percentage_points=change,
                            whole_gained=[d["id"] for d in pairs if d["flash_whole"] and not d["local_whole"]],
                            whole_lost=[d["id"] for d in pairs if d["local_whole"] and not d["flash_whole"]],
                            status=dict(Counter(r["status"] for r in group)),
                            resources=dict(local=local_resources, flash=flash_resources, flash_minus_local=resource_delta))
    write(out / "per-question.json", dict(answers=rows, paired_changes=deltas))
    write(out / "metrics.json", dict(
        design="Post-hoc paired replay of the original messages on 16 document questions; not an independent holdout.",
        resource_method="Final recorded requests only. Usage from model receipts; tokenizers and cache policies may differ. "
                        "Latency is per-call HTTP wall time (ms), nearest-rank percentiles; local and remote conditions differ.",
        comparison="Delta is Flash minus local, in percentage points for rates. Unsupported is lower-is-better.",
        arms=results))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="mode", required=True)
    for mode in ("packets", "score"):
        p = sub.add_parser(mode)
        p.add_argument("--root", type=Path, default=FLASH, help="Flash run root containing arms/")
        p.add_argument("--primary", type=Path, default=RAW, help="original C.3 primary capture directory")
        p.add_argument("--out", type=Path, help="packet JSON file or score output directory")
        if mode == "score":
            p.add_argument("--review", type=Path)
    args = parser.parse_args()
    trials, packets = capture(args.root, args.primary)
    if args.mode == "packets":
        write(args.out or args.root / "blind/packets.json", packets)
    else:
        score(args.root, args.primary, trials, args.review or args.root / "blind/review.json",
              args.out or args.root / "scored")


if __name__ == "__main__":
    main()
