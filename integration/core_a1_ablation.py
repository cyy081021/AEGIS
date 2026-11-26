#!/usr/bin/env python3
"""Matched, real-HTTP Core-A1 retrieval ablation across policies 1/2/3.

Each size is loaded once into one isolated project. The same seeded 100-query
schedule is replayed at each policy version. Gold labels are only used after
HTTP responses have been mapped back through validated source identities.
"""
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from datetime import datetime, timezone
import gzip
import hashlib
import json
import os
from pathlib import Path
import platform
import random
import re
import statistics
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
sys.path.insert(0, str(HERE))
import acceptance
import context_core_a_benchmark as legacy
import context_core_a_benchmark_v2 as corpus
from context_core_a_resources import Sampler

SIZES = (100, 1000, 10000)
POLICIES = (1, 2, 3)
CONCURRENCY = (1, 4, 8)
ROUNDS = 3
PER_CELL = 100
K = 5


def digest(b):
    return hashlib.sha256(b).hexdigest()


def api(base, token, method, path, payload=None, expected=(200, 201)):
    data = None if payload is None else json.dumps(payload, ensure_ascii=False).encode()
    req = urllib.request.Request(base + path, data=data, method=method,
        headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"})
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        response = opener.open(req, timeout=90)
    except urllib.error.HTTPError as exc:
        response = exc
    with response:
        raw = response.read()
        parsed = json.loads(raw) if raw else None
        if response.status not in expected:
            raise RuntimeError(f"HTTP {method} {path}: {response.status} {parsed}")
        return parsed


def pct(values, p):
    if not values:
        return None
    values = sorted(values)
    return values[min(len(values)-1, max(0, int((len(values)-1)*p + .5)))]


def archive_cell(cell, registries):
    """Canonicalize repeated immutable source identities and excerpt payloads."""
    archived=[]
    for row in cell:
        item=dict(row)
        compact_ranked=[]
        for candidate in item.get("ranked", []):
            c=dict(candidate)
            alias_keys=[]
            for alias in c.pop("aliases", []):
                record={"source_ref":alias["source_ref"],"gold_ref":alias["ref"],
                        "original_sha256":alias["original_sha256"],"name":alias.get("name")}
                key=digest(json.dumps(record,ensure_ascii=False,sort_keys=True,separators=(",",":")).encode())
                registries["source_alias_records"].setdefault(key,record)
                alias_keys.append(key)
            alias_keys=sorted(set(alias_keys))
            group_key=digest(json.dumps(alias_keys,separators=(",",":")).encode())
            registries["alias_sets"].setdefault(group_key,alias_keys)
            c["alias_set_ref"]=group_key
            content=c.pop("content",None)
            if content is not None:
                content_key=c.get("derived_sha256") or digest(content.encode("utf-8"))
                registries["content_blobs"].setdefault(content_key,content)
                c["content_ref"]=content_key
            c.pop("candidate_alias_refs_validated",None)
            c.pop("selected_alias_refs_validated",None)
            c.pop("selected_alias_refs_validated",None)
            c.pop("aliases",None)
            compact_ranked.append(c)
        item["ranked"]=compact_ranked
        archived.append(item)
    return archived


def append_gzip_jsonl(path, rows):
    # Each append is a closed gzip member, so completed cells survive a later interruption.
    with gzip.open(path,"at",encoding="utf-8",newline="\n") as f:
        for row in rows:
            f.write(json.dumps(row,ensure_ascii=False,separators=(",",":"))+"\n")
            f.flush()


def get_sources(base, token, project, snapshot, ordinal):
    aliases, after, pages = [], 0, 0
    while True:
        page = api(base, token, "GET", f"/{project}/context-snapshots/{snapshot}/items/{ordinal}/sources?after={after}&limit=100")
        aliases.extend(page.get("items", []))
        pages += 1
        next_after = page.get("next_after", 0)
        if not next_after or next_after <= after:
            break
        after = next_after
        if pages > 1000:
            raise RuntimeError("source alias pagination exceeded 1000 pages")
    return aliases, pages


def read_snapshot(base, token, project, receipt, idmap, docs_by_ref):
    items_started = time.perf_counter_ns()
    page = api(base, token, "GET", f"/{project}/context-snapshots/{receipt['id']}/items?limit=100")
    items_finished = time.perf_counter_ns()
    ranked, selected, groups, alias_pages = [], [], [], 0
    for ordinal, item in enumerate(page.get("items", []), 1):
        src = item["source_ref"]
        mapping = idmap.get(f"{src.get('kind')}:{src.get('id')}")
        primary_ref = mapping.get("gold_ref",f"forbidden:{src.get('id')}") if mapping else f"unknown:{src.get('id')}"
        candidate = {
            "ref": primary_ref, "source_ref": src, "rank": item.get("rank"),
            "hit_reason": item.get("hit_reason"), "rank_reason": item.get("rank_reason"),
            "representation": item.get("representation"),
            "range": [item.get("range_start"), item.get("range_end")],
            "original_sha256": item.get("original_sha256"),
            "derived_sha256": item.get("derived_sha256"), "content": item.get("content"),
            "group_size": item.get("group_size", 1),
            "content_group_sha256": item.get("content_group_sha256"),
        }
        group_size = max(1,item.get("group_size") or 1)
        if group_size > 1:
            aliases, count = get_sources(base, token, project, receipt["id"], item.get("ordinal", ordinal))
            alias_pages += count
        else:
            aliases = [{"source_ref": src, "original_sha256": item.get("original_sha256")}]
        validated = []
        rejected_aliases = []
        content = item.get("content")
        start, end = item.get("range_start"), item.get("range_end")
        derived_valid = content is None or item.get("derived_sha256") == digest(content.encode("utf-8"))
        for alias in aliases or [{"source_ref": src, "original_sha256": item.get("original_sha256")}]:
            aref = alias.get("source_ref") or {}
            amap = idmap.get(f"{aref.get('kind')}:{aref.get('id')}")
            if not amap:
                rejected_aliases.append({"source_ref":aref,"reason":"unmapped_or_cross_project"})
                continue
            if "forbidden_ref" in amap:
                rejected_aliases.append({"source_ref":aref,"reason":"forbidden_cross_project","forbidden_ref":amap["forbidden_ref"]})
                continue
            gold_ref, doc = amap["gold_ref"], docs_by_ref[amap["gold_ref"]]
            body = doc["body"].encode("utf-8")
            if aref.get("kind") in ("asset", "finding", "artifact") and aref.get("version") != amap.get("source_version",doc.get("version")):
                rejected_aliases.append({"source_ref":aref,"reason":"wrong_fixed_version","gold_ref":gold_ref})
                continue
            same_source = digest(body) == alias.get("original_sha256") == item.get("original_sha256")
            excerpt_valid = content is not None and start is not None and end is not None and body[int(start):int(end)] == content.encode("utf-8")
            if not same_source:
                rejected_aliases.append({"source_ref":aref,"reason":"original_digest_mismatch","gold_ref":gold_ref})
            elif not derived_valid:
                rejected_aliases.append({"source_ref":aref,"reason":"derived_digest_mismatch","gold_ref":gold_ref})
            elif content is not None and not excerpt_valid:
                rejected_aliases.append({"source_ref":aref,"reason":"excerpt_bytes_mismatch","gold_ref":gold_ref})
            else:
                validated.append({"ref": gold_ref, "source_ref": aref,
                                  "original_sha256": alias.get("original_sha256"),
                                  "name": alias.get("name"),
                                  "excerpt_range_validated": bool(excerpt_valid),
                                  "selected_identity_validated": bool(content is not None and excerpt_valid)})
        candidate["aliases"] = validated
        candidate["rejected_aliases"] = rejected_aliases
        candidate["alias_source_count"] = len(aliases)
        candidate["group_size_returned"] = group_size
        candidate["group_membership_count_mismatch"] = group_size > 1 and len(aliases) != group_size
        candidate["alias_count_returned"] = len(aliases)
        candidate["selected_alias_refs_validated"] = [x["ref"] for x in validated if x["selected_identity_validated"]]
        candidate["candidate_alias_refs_validated"] = [x["ref"] for x in validated]
        ranked.append(candidate)
        groups.append({k: candidate[k] for k in ("rank", "group_size", "content_group_sha256", "rank_reason", "alias_count_returned")})
        if content is not None:
            selected.append(candidate)
    return ranked, selected, groups, alias_pages, (items_finished-items_started)/1e6


@contextmanager
def service(binary, env):
    proc = subprocess.Popen([str(binary), "serve"], env=env, stderr=subprocess.PIPE, text=True)
    line = proc.stderr.readline()
    match = re.search(r"listening on (127\.0\.0\.1:\d+)", line)
    if not match:
        proc.kill(); raise RuntimeError(f"service did not start: {line}")
    try:
        yield "http://" + match.group(1) + "/v1/projects", proc.pid
    finally:
        proc.kill(); proc.wait(timeout=15); proc.stderr.close()


def load_fixture(sql, token, base, size, docs, edges, include_forbidden=False):
    pid = api(base, token, "POST", "", {"name": f"core-a1-ablation-{size}"})["id"]
    beta = api(base, token, "POST", "", {"name": f"core-a1-ablation-beta-{size}"})["id"]
    alpha_docs = [d for d in docs if d["project"] == "alpha"]
    beta_docs = [d for d in docs if d["project"] == "beta"]
    idmap, materials, by_gold = {}, {}, {f"{d['id']}@{d['version']}": d for d in alpha_docs}
    for project, selected in ((pid, alpha_docs), (beta, beta_docs)):
        rows = [{"project_id": int(project), "name": f"source doc {d['id']}", "body": d["body"]} for d in selected]
        for start in range(0, len(rows), 100):
            encoded = json.dumps(rows[start:start+100], ensure_ascii=False, separators=(",", ":")).encode().hex()
            sql("INSERT INTO materials(project_id,name,body) SELECT project_id,name,body FROM json_populate_recordset(NULL::materials,convert_from(decode('" + encoded + "','hex'),'UTF8')::json)")
    rows = json.loads(sql(f"SELECT coalesce(json_agg(json_build_object('id',id::text,'name',name,'body',body)),'[]') FROM materials WHERE project_id={int(pid)}"))
    lookup = {(d["body"], f"source doc {d['id']}"): d for d in alpha_docs}
    for row in rows:
        doc = lookup[(row["body"], row["name"])]
        gold = f"{doc['id']}@{doc['version']}"
        ref = "material:" + row["id"]
        idmap[ref] = {"gold_ref": gold}
        materials[gold] = int(row["id"])
    beta_rows=json.loads(sql(f"SELECT coalesce(json_agg(json_build_object('id',id::text,'name',name,'body',body)),'[]') FROM materials WHERE project_id={int(beta)}"))
    beta_lookup={(d["body"],f"source doc {d['id']}"):d for d in beta_docs}
    forbidden_refs=[]
    for row in beta_rows:
        d=beta_lookup[(row["body"],row["name"])]
        forbidden=f"beta:{d['id']}@{d['version']}"
        idmap["material:"+row["id"]]={"forbidden_ref":forbidden,"source_sha256":digest(d["body"].encode())}
        forbidden_refs.append({"ref":forbidden,"material_id":row["id"],"sha256":digest(d["body"].encode())})
    # Load fixed-version relationship material for all policies; the data never changes between policy runs.
    for edge in edges:
        nodes = []
        for ref, role in ((f"{edge['from_id']}@{edge['from_version']}", "guide"),
                          (f"{edge['to_id']}@{edge['to_version']}", "correction")):
            doc = by_gold[ref]
            mid = materials[ref]
            aid = int(sql(f"INSERT INTO artifacts(project_id,material_id,name,latest_version) VALUES({int(pid)},{mid},'{role}',1) RETURNING id").splitlines()[0])
            raw = doc["body"].encode()
            sql(f"INSERT INTO artifact_versions(project_id,artifact_id,version,filename,content,sha256) VALUES({int(pid)},{aid},1,'bench.txt',decode('{raw.hex()}','hex'),decode('{digest(raw)}','hex'))")
            nid = int(sql(f"INSERT INTO graph_nodes(project_id,graph,kind,node_key) VALUES({int(pid)},'asset','document','{ref}') RETURNING id").splitlines()[0])
            sql(f"INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version) VALUES({int(pid)},{nid},1,'asset','{role}',{aid},1)")
            # Asset graph node version is always 1; the gold material/source
            # version remains separately fixed in gold_ref and source digest.
            idmap[f"asset:{nid}"] = {"gold_ref": ref,"source_version":1}
            nodes.append(nid)
        sql(f"INSERT INTO graph_edges(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind) VALUES({int(pid)},'asset',{nodes[0]},1,{nodes[1]},1,'documents')")
    counts = {"alpha_materials": int(sql(f"SELECT count(*) FROM materials WHERE project_id={int(pid)}")),
              "beta_materials": int(sql(f"SELECT count(*) FROM materials WHERE project_id={int(beta)}")),
              "graph_edges": int(sql(f"SELECT count(*) FROM graph_edges WHERE project_id={int(pid)} AND graph='asset'"))}
    if counts != {"alpha_materials": size, "beta_materials": 20, "graph_edges": len(edges)}:
        raise RuntimeError(f"fixture counts mismatch: {counts}")
    if include_forbidden:
        return str(pid), idmap, by_gold, counts, forbidden_refs
    return str(pid), idmap, by_gold, counts


def run_cell(base, token, project, size, policy, concurrency, round_no, seq, idmap, docs_by_ref):
    indexed = list(enumerate(seq))
    batches = [indexed[i::concurrency] for i in range(concurrency)]
    def do_batch(batch):
        out = []
        for idx, q in batch:
            t0 = time.perf_counter_ns()
            key = f"a1-p{policy}-{size}-c{concurrency}-r{round_no}-i{idx}"
            try:
                receipt = api(base, token, "POST", f"/{project}/context-snapshots", {
                    "contract_version": 1, "request_key": key, "query": q["terms"], "source_refs": [],
                    "purpose": "document_check", "retrieval_policy_version": policy,
                    "model_profile_ref": {"key": "mock-doc", "version": 1}})
                t1 = time.perf_counter_ns()
                ranked, selected, group_rows, alias_pages, items_ms = read_snapshot(base, token, project, receipt, idmap, docs_by_ref)
                t2 = time.perf_counter_ns()
            except Exception as exc:
                t1 = time.perf_counter_ns()
                t2 = t1
                out.append({"dataset_version":"CX-01-v2", "size":size, "policy":policy,
                    "concurrency":concurrency, "round":round_no, "query_id":q["id"],
                    "request_key":key,"query":q["question"],"query_terms":q["terms"],
                    "required":q["required"],"required_count":len(q["required"]),"state":"failed",
                    "error_type":type(exc).__name__,"error":str(exc),"ranked":[],"groups":[],
                    "selected_refs_validated":[],"required_omitted":len(q["required"]),
                    "recall_at_5":0.0 if q["required"] else None,
                    "precision_at_5":0.0 if q["required"] else None,
                    "initial_candidate_recall":0.0 if q["required"] else None,
                    "post_ms":(t1-t0)/1e6,"post_and_sources_ms":(t2-t0)/1e6,
                    "sources_read_ms":0.0,"paired":len(q["required"])>1})
                continue
            refs_by_group = [list(dict.fromkeys(x["candidate_alias_refs_validated"])) for x in ranked]
            candidate_refs = list(dict.fromkeys(r for group in refs_by_group for r in group))
            selected_refs = list(dict.fromkeys(r for x in selected for r in x["selected_alias_refs_validated"]))
            required = set(q["required"])
            required_in_candidates = required & set(candidate_refs)
            required_selected = required & set(selected_refs)
            top5_group_hits = sum(bool(required.intersection(refs_by_group[i])) for i in range(min(K,len(refs_by_group))))
            top5_source_refs = set(r for group in refs_by_group[:K] for r in group)
            out.append({"dataset_version": "CX-01-v2", "size": size, "policy": policy,
                "concurrency": concurrency, "round": round_no, "query_id": q["id"],
                "family": q["family"], "split": q["split"], "query": q["question"],
                "query_terms": q["terms"], "request_key": key, "snapshot_id": receipt["id"],
                "receipt": receipt, "state": receipt.get("state"),
                "candidate_count": len(ranked), "ranked": ranked, "groups": group_rows,
                "selected_refs_validated": selected_refs, "required": sorted(required),
                "required_count": len(required), "candidate_recall_at_5": len(required & top5_source_refs)/len(required) if required else None,
                "initial_candidate_recall": len(required_in_candidates)/len(required) if required else None,
                "selected_recall": len(required_selected)/len(required) if required else None,
                "recall_at_5": len(required & top5_source_refs)/len(required) if required else None,
                "precision_at_5": top5_group_hits/K if required else None,
                "required_omitted": len(required-required_selected), "paired": len(required)>1,
                "content_duplicate_groups": sum(1 for x in ranked if x["group_size"] > 1),
                "content_duplicate_aliases": sum(max(0, x["group_size"]-1) for x in ranked),
                "multi_source_groups_top5": sum(x["group_size"]>1 for x in ranked[:K]),
                "alias_pages": alias_pages,
                "alias_group_membership_mismatches": sum(x["group_membership_count_mismatch"] for x in ranked),
                "alias_source_count": sum(x["alias_source_count"] for x in ranked),
                "alias_unmapped_count": sum(a["reason"]=="unmapped_or_cross_project" for x in ranked for a in x["rejected_aliases"]),
                "alias_digest_mismatch_count": sum(a["reason"]=="original_digest_mismatch" for x in ranked for a in x["rejected_aliases"]),
                "alias_excerpt_mismatch_count": sum(a["reason"]=="excerpt_bytes_mismatch" for x in ranked for a in x["rejected_aliases"]),
                "alias_wrong_version_count": sum(a["reason"]=="wrong_fixed_version" for x in ranked for a in x["rejected_aliases"]),
                "alias_derived_digest_mismatch_count": sum(a["reason"]=="derived_digest_mismatch" for x in ranked for a in x["rejected_aliases"]),
                "forbidden_cross_project_hits":sum(a["reason"]=="forbidden_cross_project" for x in ranked for a in x["rejected_aliases"]),
                "project_leaks": sum(1 for x in ranked if x["ref"].startswith(("unknown:","forbidden:"))),
                "wrong_source_or_version": sum(1 for r in candidate_refs if r.split("@")[0] in {x.split("@")[0] for x in required} and r not in required),
                "budget": receipt.get("budget"), "input_tokens": (receipt.get("budget") or {}).get("input_tokens"),
                "budget_violation":int((receipt.get("budget") or {}).get("input_tokens",0)+
                    (receipt.get("budget") or {}).get("output_reserve",0)+
                    (receipt.get("budget") or {}).get("safety_margin",0)>(receipt.get("budget") or {}).get("window",0)),
                "post_ms": (t1-t0)/1e6, "post_and_sources_ms": (t2-t0)/1e6,
                "items_get_ms": items_ms, "sources_read_ms": max(0.0,(t2-t1)/1e6-items_ms)})
        return out
    started = time.perf_counter()
    with ThreadPoolExecutor(max_workers=concurrency) as pool:
        result = [row for chunk in pool.map(do_batch, batches) for row in chunk]
    return result, time.perf_counter()-started


def main(out_path):
    out_path = Path(out_path)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    checkpoint_dir=out_path.parent/"paired-http-checkpoints"
    checkpoint_dir.mkdir(parents=True,exist_ok=True)
    raw_path=out_path.with_name("paired-http-raw.jsonl.gz")
    progress_path=out_path.with_name("paired-http-progress.json")
    if raw_path.exists():
        raw_path.unlink()
    registries={"source_alias_records":{},"alias_sets":{},"content_blobs":{}}
    report = {"schema": "core-a1-paired-http-ablation-v1", "status": "running",
        "created_at_utc": datetime.now(timezone.utc).isoformat(),
        "method": "real Go API over HTTP; same isolated project and data per size; request payload differs only by policy version and unique request key; 100 fixed keyword-schedule requests per cell",
        "configuration": {"dataset_version":"CX-01-v2", "sizes":list(SIZES), "policy_versions":list(POLICIES),
            "concurrency":list(CONCURRENCY), "rounds":ROUNDS, "queries_per_cell":PER_CELL, "k":K,
            "seed_formula":"90210 + size + concurrency*100 + round", "gold_used_only_after_response":True,
            "frozen_thresholds":{"macro_recall_at_5_min":0.85,"request_weighted_required_omission_max":0.10}},
        "environment": {"os":platform.platform(), "python":platform.python_version(), "cpu_count":os.cpu_count()},
        "policies": {"1":"legacy G0 policy", "2":"grouped candidate selection G1", "3":"grouped improved ranking G2"},
        "limitations":["Synthetic bilingual corpus, not expert authored.", "Cache state is uncontrolled; no global cache flush.",
            "Fixture tokenizer counts are not model token counts; no provider call.",
            "Alias selected credit requires matching full source digest and byte-range excerpt validation."],
        "datasets":[], "cells":[], "failures":[]}
    summary_samples=[]
    append_gzip_jsonl(raw_path,[{"type":"run_header","schema":report["schema"],
        "created_at_utc":report["created_at_utc"],"configuration":report["configuration"],
        "policies":report["policies"],"method":report["method"],"environment":report["environment"]}])
    with tempfile.TemporaryDirectory(prefix="aegis-core-a1-ablation-", dir="/tmp") as td:
        tmp = Path(td)
        with acceptance.database(tmp) as (dsn, sql, _restart):
            report["environment"]["postgres"] = sql("SHOW server_version")
            host = dsn.split("host=",1)[1].split()[0]
            token = "core-a1-ablation-owner-token"
            identities = tmp/"identities.json"
            identities.write_text(json.dumps({"owner":digest(token.encode())}),encoding="utf-8")
            env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_ADDR="127.0.0.1:0", AEGIS_IDENTITIES=str(identities),
                       AEGIS_WORKERS="0", PGHOST=host, PGUSER="fixture", PGDATABASE="postgres", PGPORT="5432")
            binary=tmp/"aegis"
            acceptance.run(["go","build","-o",binary,"./cmd/aegis"],cwd=ROOT,env=env)
            acceptance.run([binary,"init"],cwd=ROOT,env=env)
            with service(binary,env) as (base, app_pid):
                pgpid=int((tmp/"data"/"postmaster.pid").read_text().splitlines()[0])
                for size in SIZES:
                    docs, edges, questions = corpus.build_dataset_v2(size)
                    project,idmap,docs_by_ref,counts,forbidden_refs=load_fixture(sql,token,base,size,docs,edges,include_forbidden=True)
                    report["datasets"].append({"size":size,"project_id":project,"counts":counts,
                        "corpus_sha256":digest(json.dumps(docs,ensure_ascii=False,sort_keys=True,separators=(",",":")).encode()),
                        "gold_sha256":digest(json.dumps(questions,ensure_ascii=False,sort_keys=True,separators=(",",":")).encode()),
                        "graph_edges_loaded":len(edges),"forbidden_beta_sources":forbidden_refs})
                    append_gzip_jsonl(raw_path,[{"type":"dataset","dataset":report["datasets"][-1]}])
                    for policy in POLICIES:
                        for concurrency in CONCURRENCY:
                            for round_no in range(1,ROUNDS+1):
                                seq=[questions[i%len(questions)] for i in range(PER_CELL)]
                                random.Random(90210+size+concurrency*100+round_no).shuffle(seq)
                                sampler=Sampler({"go_service":app_pid,"postgres_tree":pgpid}); sampler.start()
                                cell, elapsed=run_cell(base,token,project,size,policy,concurrency,round_no,seq,idmap,docs_by_ref)
                                report["failures"].extend({"size":x["size"],"policy":x["policy"],
                                    "concurrency":x["concurrency"],"round":x["round"],"query_id":x["query_id"],
                                    "request_key":x.get("request_key"),"error_type":x.get("error_type"),"error":x.get("error")}
                                    for x in cell if x.get("state")=="failed")
                                resources=sampler.finish()
                                for row in cell:
                                    row["resources_cell_delta"] = resources
                                keys_before={k:set(v) for k,v in registries.items()}
                                compact=archive_cell(cell,registries)
                                checkpoint={"type":"cell_checkpoint","cell":{"size":size,"policy":policy,
                                    "concurrency":concurrency,"round":round_no,"sample_count":len(compact),
                                    "elapsed_seconds":elapsed,"resource_metrics":resources},
                                    "samples":compact,
                                    "new_registry_rows":{name:{k:v for k,v in registries[name].items() if k not in keys_before[name]}
                                                         for name in registries}}
                                cell_name=f"p{policy}-s{size}-c{concurrency}-r{round_no}.json.gz"
                                cell_path=checkpoint_dir/cell_name
                                cell_path.write_bytes(gzip.compress((json.dumps(checkpoint,ensure_ascii=False,separators=(",",":"))+"\n").encode(),mtime=0))
                                append_gzip_jsonl(raw_path,[{"type":"sample","sample":row} for row in compact])
                                answerable=[x for x in cell if x["required_count"]]
                                cell_summary={"size":size,"policy":policy,"concurrency":concurrency,
                                    "round":round_no,"request_count":len(cell),"throughput_qps":len(cell)/elapsed,
                                    "answerable":len(answerable),
                                    "recall_at_5_macro":statistics.mean(x["recall_at_5"] for x in answerable) if answerable else None,
                                    "precision_at_5_macro":statistics.mean(x["precision_at_5"] for x in answerable) if answerable else None,
                                    "initial_candidate_recall_macro":statistics.mean(x["initial_candidate_recall"] for x in answerable) if answerable else None,
                                    "required_omitted":sum(x["required_omitted"] for x in cell),
                                    "required_units":sum(x["required_count"] for x in cell),
                                    "failed_http_or_read_requests":sum(x.get("state")=="failed" for x in cell),
                                    "alias_unmapped":sum(x.get("alias_unmapped_count",0) for x in cell),
                                    "alias_digest_mismatches":sum(x.get("alias_digest_mismatch_count",0) for x in cell),
                                    "alias_excerpt_mismatches":sum(x.get("alias_excerpt_mismatch_count",0) for x in cell),
                                    "alias_wrong_versions":sum(x.get("alias_wrong_version_count",0) for x in cell),
                                    "alias_derived_digest_mismatches":sum(x.get("alias_derived_digest_mismatch_count",0) for x in cell),
                                    "forbidden_cross_project_hits":sum(x.get("forbidden_cross_project_hits",0) for x in cell),
                                    "budget_violations":sum(x.get("budget_violation",0) for x in cell),
                                    "grouped_duplicate_slots":sum(x.get("content_duplicate_groups",0) for x in cell),
                                    "duplicate_aliases":sum(x.get("content_duplicate_aliases",0) for x in cell),
                                    "multi_source_groups_top5":sum(x.get("multi_source_groups_top5",0) for x in cell),
                                    "latency_post_p95_ms":pct([x["post_ms"] for x in cell],.95),
                                    "latency_post_p50_ms":pct([x["post_ms"] for x in cell],.5),
                                    "latency_post_p99_ms":pct([x["post_ms"] for x in cell],.99),
                                    "latency_post_plus_reads_p50_ms":pct([x["post_and_sources_ms"] for x in cell],.5),
                                    "latency_post_and_sources_p95_ms":pct([x["post_and_sources_ms"] for x in cell],.95),
                                    "latency_post_plus_reads_p99_ms":pct([x["post_and_sources_ms"] for x in cell],.99),
                                    "resource_metrics":resources,"checkpoint":cell_name}
                                report["cells"].append(cell_summary)
                                append_gzip_jsonl(raw_path,[{"type":"cell_summary","cell":cell_summary}])
                                for row in cell:
                                    summary_samples.append({k:row.get(k) for k in ("size","policy","concurrency","round","query_id","required_count","required_omitted","initial_candidate_recall","recall_at_5","precision_at_5","paired","content_duplicate_groups","content_duplicate_aliases","multi_source_groups_top5","post_ms","post_and_sources_ms","items_get_ms","sources_read_ms","state","budget_violation")})
                                progress={"status":"running","last_cell":cell_summary,
                                    "completed_cells":len(report["cells"]),"expected_cells":len(SIZES)*len(POLICIES)*len(CONCURRENCY)*ROUNDS,
                                    "completed_samples":len(summary_samples),"expected_samples":len(SIZES)*len(POLICIES)*len(CONCURRENCY)*ROUNDS*PER_CELL,
                                    "completed_schedules_each_cell":84,"failures_recorded":len(report["failures"]),
                                    "time_utc":datetime.now(timezone.utc).isoformat()}
                                progress_path.write_text(json.dumps(progress,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
        report["status"]="measured_with_failures" if report["failures"] else "measured"
        append_gzip_jsonl(raw_path,[{"type":"provenance_registry","source_alias_records":registries["source_alias_records"],
            "alias_sets":registries["alias_sets"],"content_blobs":registries["content_blobs"]},
            {"type":"run_footer","status":report["status"],"failure_count":len(report["failures"]),
             "dataset_count":len(report["datasets"]),"cell_count":len(report["cells"]),
             "raw_sha256_before_footer":digest(raw_path.read_bytes())}])
        summary={"schema":report["schema"],"status":report["status"],"raw_file":raw_path.name,
                 "raw_sha256":digest(raw_path.read_bytes()),"sample_count":len(summary_samples),"failure_count":len(report["failures"]),
                 "registry_counts":{k:len(v) for k,v in registries.items()},
                 "configuration":report["configuration"],"datasets":report["datasets"],"cells":report["cells"],
                 "final_policy_summary":[]}
        for policy in POLICIES:
            for size in SIZES:
                group=[x for x in summary_samples if x["policy"]==policy and x["size"]==size]
                ans=[x for x in group if x["required_count"]]
                unique={}
                for row in ans:
                    unique.setdefault(row["query_id"],row)
                latpost=[x["post_ms"] for x in group if x.get("post_ms") is not None]
                latfull=[x["post_and_sources_ms"] for x in group if x.get("post_and_sources_ms") is not None]
                summary["final_policy_summary"].append({"policy":policy,"size":size,"sample_count":len(group),
                    "initial_candidate_recall":statistics.mean(x["initial_candidate_recall"] for x in ans) if ans else None,
                    "recall_at_5":statistics.mean(x["recall_at_5"] for x in ans) if ans else None,
                    "precision_at_5":statistics.mean(x["precision_at_5"] for x in ans) if ans else None,
                    "selected_omitted_units":sum(x["required_omitted"] for x in group),
                    "required_units":sum(x["required_count"] for x in group),
                    "budget_violations":sum(x.get("budget_violation",0) or 0 for x in group),
                    "fixed_omission_rate":sum(x["required_omitted"] for x in group)/max(1,sum(x["required_count"] for x in group)),
                    "execution_weighted_omitted_units":sum(x["required_omitted"] for x in group),
                    "unique_query_omitted_units":sum(x["required_omitted"] for x in unique.values()),
                    "unique_query_required_units":sum(x["required_count"] for x in unique.values()),
                    "unique_query_omission_rate":sum(x["required_omitted"] for x in unique.values())/max(1,sum(x["required_count"] for x in unique.values())),
                    "failed_query_executions":sum(x["required_omitted"]>0 for x in group),
                    "content_duplicate_groups":sum(x.get("content_duplicate_groups",0) or 0 for x in group),
                    "duplicate_aliases":sum(x.get("content_duplicate_aliases",0) or 0 for x in group),
                    "multi_source_groups_top5":sum(x.get("multi_source_groups_top5",0) or 0 for x in group),
                    "post_latency_ms":{"p50":pct(latpost,.5),"p95":pct(latpost,.95),"p99":pct(latpost,.99)},
                    "post_plus_sources_latency_ms":{"p50":pct(latfull,.5),"p95":pct(latfull,.95),"p99":pct(latfull,.99)}})
        fixed_keys=("a000","a014","a028","a036","a050","a064")
        summary["six_g0_omission_queries"]=[]
        for policy in POLICIES:
            for query_id in fixed_keys:
                matched=[x for x in summary_samples if x["policy"]==policy and x["size"]==10000 and x["query_id"]==query_id]
                summary["six_g0_omission_queries"].append({"policy":policy,"query_id":query_id,
                    "sample_count":len(matched),"failed_executions":sum((x.get("required_omitted") or 0)>0 for x in matched),
                    "omitted_required_units":sum(x.get("required_omitted") or 0 for x in matched),
                    "required_units":sum(x.get("required_count") or 0 for x in matched)})
        report["summary_file"]=str(out_path)
        out_path.write_text(json.dumps(summary,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
        print(json.dumps({"summary":str(out_path),"raw":str(raw_path),"samples":len(summary_samples),"failures":len(report["failures"])}))


if __name__ == "__main__":
    import argparse
    p=argparse.ArgumentParser()
    p.add_argument("--out",default=str(ROOT/"docs/verification/core-a1/ablation/paired-http-summary.json"))
    a=p.parse_args()
    main(a.out)
