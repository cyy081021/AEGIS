"""Reconcile the matched HTTP run with its frozen corpus and both quality denominators."""
from collections import Counter, defaultdict
import gzip
import hashlib
import json
import math
from pathlib import Path
from statistics import mean

from acceptance import ROOT
from context_core_a_benchmark_v2 import build_dataset_v2

BASE = ROOT / "docs/verification/core-a1"
POLICIES = (1, 2, 3)
SIZES = (100, 1000, 10000)


def load(path):
    with gzip.open(path, "rt", encoding="utf-8") as f:
        return json.load(f)


def percentile(values, fraction):
    return sorted(values)[math.ceil(fraction * len(values)) - 1]


def digest(data):
    return hashlib.sha256(data).hexdigest()


def score_scope(rows):
    answerable=[r for r in rows if r["required"]]
    no_answer=[r for r in rows if not r["required"]]
    slots=sum(r["material_slots"] for r in rows)
    return {"queries":len(rows), "answerable":len(answerable), "no_answer":len(no_answer),
            "initial_candidate_recall":mean(r["initial"] for r in answerable),
            "recall_at_5":mean(r["recall5"] for r in answerable),
            "precision_at_5":mean(r["precision5"] for r in answerable),
            "required_units":sum(len(r["required"]) for r in rows),
            "omitted_units":sum(len(r["missing"]) for r in rows),
            "absent_from_candidates":sum(len(r["absent"]) for r in rows),
            "material_slots":slots,"duplicate_material_slots":sum(r["repeat_slots"] for r in rows),
            "material_duplicate_slot_rate":sum(r["repeat_slots"] for r in rows)/slots if slots else None,
            "top5_material_slots":sum(r["top5_material_slots"] for r in rows),
            "top5_duplicate_material_slots":sum(r["top5_repeats"] for r in rows),
            "no_answer_nonempty":sum(r["nonempty"] for r in no_answer)}


def main():
    paths=list((BASE/"ablation").rglob("p*-s*-c*-r*.json.gz"))
    assert len(paths)==81, f"expected 81 cells, found {len(paths)}"
    groups, aliases, texts = {}, {}, {}
    for path in paths:
        changes=load(path)["new_registry_rows"]
        groups.update(changes["alias_sets"])
        aliases.update(changes["source_alias_records"])
        texts.update(changes["content_blobs"])
    corpus={}
    source_kind={}
    query_lang={}
    for size in SIZES:
        docs, _, questions=build_dataset_v2(size)
        source_kind[size]={f"{d['id']}@{d['version']}":d['kind'] for d in docs if d['project']=='alpha'}
        query_lang[size]={q['id']:('zh' if any('\u4e00'<=c<='\u9fff' for c in q['question']) else 'en') for q in questions}
        corpus[size]={f"{d['id']}@{d['version']}":d["body"].encode("utf-8") for d in docs if d["project"]=="alpha"}
    assert all(digest(v.encode())==k for k,v in texts.items())
    # Reuse validation of identical member lists and excerpt byte windows across requests.
    validated=set()
    grouped_refs={}
    for key,member_keys in groups.items():
        assert digest(json.dumps(member_keys,separators=(",",":")).encode())==key
        grouped_refs[key]={aliases[a]["gold_ref"] for a in member_keys}
    rows=defaultdict(list)
    timings=defaultdict(list)
    counters=defaultdict(Counter)
    schedule={}
    for path in sorted(paths):
        data=load(path)
        cell=data["cell"]
        size,policy=cell["size"],cell["policy"]
        target=(size,policy)
        assert len(data["samples"])==100
        counts=Counter(row["query_id"] for row in data["samples"])
        sk=(size,cell["round"],cell["concurrency"])
        assert schedule.setdefault(sk,counts)==counts and len(counts)==84
        timings[target].append(cell["elapsed_seconds"])
        for sample in data["samples"]:
            ctr=counters[target]
            fails=sample["state"]!="ready"
            ctr["http_failures"]+=int(fails)
            materials=[]
            top_materials=[]
            all_refs=set()
            selected=set()
            first_five=[]
            required=set(sample["required"])
            for slot,item in enumerate(sample["ranked"],1):
                key=item["alias_set_ref"]
                refs=grouped_refs[key]
                ctr["source_references"]+=item["alias_count_returned"]
                ctr["invalid_provenance"]+=len(item.get("rejected_aliases",[]))
                ctr["member_count_disagreements"]+=int(item["alias_count_returned"]!=item["group_size"])
                if item["source_ref"]["kind"]=="material":
                    materials.append(item["original_sha256"])
                    if slot<=5:
                        top_materials.append(item["original_sha256"])
                refkey=(size,key,item["original_sha256"],item.get("content_ref"),tuple(item["range"]))
                if refkey not in validated:
                    for k in groups[key]:
                        a=aliases[k]
                        body=corpus[size][a["gold_ref"]]
                        assert digest(body)==a["original_sha256"]==item["original_sha256"]
                        if a["source_ref"]["kind"]=="material":
                            assert a["source_ref"]["sha256"]==a["original_sha256"]
                        if "content_ref" in item:
                            begin,end=item["range"]
                            assert body[begin:end]==texts[item["content_ref"]].encode()
                    validated.add(refkey)
                fresh=refs-all_refs
                if fresh and len(first_five)<5:
                    first_five.append(fresh)
                all_refs.update(refs)
                if "content_ref" in item:
                    selected.update(refs)
            top=set().union(*first_five)
            missing=required-selected
            assert len(missing)==sample["required_omitted"]
            b=sample.get("budget") or {}
            if not fails:
                ctr["budget_violations"]+=int(b["input_tokens"]+b["output_reserve"]+b["safety_margin"]>b["window"])
            ctr["project_leaks"]+=sample.get("project_leaks",0)
            ctr["unmapped_aliases"]+=sample.get("alias_unmapped_count",0)
            qid=sample["query_id"]
            rows[target].append({"qid":qid,"required":sorted(required),"missing":sorted(missing),
                "absent":sorted(required-all_refs),"initial":len(required&all_refs)/len(required) if required else None,
                "recall5":len(required&top)/len(required) if required else None,
                "precision5":sum(bool(required&x) for x in first_five)/5 if required else None,
                "nonempty":bool(selected),"material_slots":len(materials),
                "repeat_slots":len(materials)-len(set(materials)),
                "top5_material_slots":len(top_materials),"top5_repeats":len(top_materials)-len(set(top_materials)),"post_ms":sample["post_ms"]})
    summary={"formula":"First five distinct-source slots; repeated pins referring to an already-credited source do not earn another slot. Precision denominator is five. Duplicate occupation counts material slots only. Metrics use prepared excerpts.",
             "nearest_rank_quantiles":True,"policies":[],"historical_query_retests":[]}
    old_cases=json.loads((BASE/"historical-duplicates.json").read_bytes())["cases"]
    for target,observed in sorted(rows.items()):
        size,policy=target
        assert len(observed)==900
        fixed={}
        for r in observed:
            prev=fixed.setdefault(r["qid"],r)
            assert all(prev[f]==r[f] for f in ("required","missing","absent","initial","recall5","precision5","material_slots","repeat_slots","nonempty"))
        pctl={f"p{q}_post_ms":percentile([r["post_ms"] for r in observed],q/100) for q in (50,95,99)}
        sides={}
        for scope,records in (("fixed",list(fixed.values())),("scheduled",observed)):
            sides[scope]={}
            for kind in ("guide","correction"):
                units=[(ref in r["missing"]) for r in records if len(r["required"])>1
                       for ref in r["required"] if source_kind[size][ref]==kind]
                sides[scope][kind]={"required":len(units),"missing":sum(units)}
        languages={lang:score_scope([r for r in fixed.values() if query_lang[size][r["qid"]]==lang])
                   for lang in ("en","zh")}
        summary["policies"].append({"size":size,"paired_units_by_role":sides,"fixed_by_language":languages,"policy":policy,"fixed":score_scope(list(fixed.values())),
            "scheduled":score_scope(observed),"correctness":dict(counters[target]),**pctl,
            "observed_full_read_qps":len(observed)/sum(timings[target])})
        if size==10000:
            for case in old_cases:
                subset=[r for r in observed if r["qid"]==case["query_id"]]
                summary["historical_query_retests"].append({"policy":policy,"query_id":case["query_id"],
                    "required":subset[0]["required"],"scheduled":len(subset),
                    "complete":sum(not r["missing"] for r in subset),"missing":subset[0]["missing"]})
    (BASE/"quality-audit.json").write_text(json.dumps(summary,indent=2)+"\n",encoding="utf-8")
    print("Validated 81 cells, 8100 scheduled observations and six historical failures across three policies.")


if __name__=="__main__":
    main()
