#!/usr/bin/env python3
"""Matched live-HTTP evaluation for the sealed CORE-A1-BLIND-1 corpus."""
from __future__ import annotations

from datetime import datetime, timezone
import gzip
import hashlib
import json
import os
from pathlib import Path
import platform
import statistics
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
BLIND_DIR = ROOT / "docs" / "verification" / "core-a1" / "blind"
MANIFEST = BLIND_DIR / "manifest.json"
POLICIES = (1, 2, 3)
K = 5
sys.path.insert(0, str(HERE))
import acceptance
import core_a1_ablation as ablation


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def load_frozen():
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"))
    if "fixture_file" in manifest:
        fixture_path = BLIND_DIR / manifest["fixture_file"]
        fixture_raw = fixture_path.read_bytes()
        if sha(fixture_raw) != manifest["fixture_file_sha256"]:
            raise RuntimeError("frozen fixture hash mismatch; refusing to evaluate")
        data = json.loads(fixture_raw.decode("utf-8"))
        blind = data["blind"]
        corpus_bytes = (json.dumps(blind["corpus"], ensure_ascii=False, sort_keys=True,
                                   separators=(",", ":"))+"\n").encode("utf-8")
        gold_bytes = (json.dumps(blind["questions"], ensure_ascii=False, sort_keys=True,
                                 separators=(",", ":"))+"\n").encode("utf-8")
        if sha(corpus_bytes) != manifest["blind"]["corpus_sha256"] or sha(gold_bytes) != manifest["blind"]["gold_sha256"]:
            raise RuntimeError("frozen canonical corpus/gold digest mismatch; refusing to evaluate")
        return manifest, data
    corpus_path = BLIND_DIR / manifest["blind"]["corpus_file"]
    gold_path = BLIND_DIR / manifest["blind"]["gold_file"]
    corpus_raw, gold_raw = corpus_path.read_bytes(), gold_path.read_bytes()
    if sha(corpus_raw) != manifest["blind"]["corpus_file_sha256"] or sha(gold_raw) != manifest["blind"]["gold_file_sha256"]:
        raise RuntimeError("frozen corpus/gold file hash mismatch; refusing to evaluate")
    blind_corpus = json.loads(corpus_raw.decode("utf-8"))
    blind_questions = json.loads(gold_raw.decode("utf-8"))
    corpus_bytes = (json.dumps(blind_corpus, ensure_ascii=False, sort_keys=True,
                               separators=(",", ":")) + "\n").encode("utf-8")
    gold_bytes = (json.dumps(blind_questions, ensure_ascii=False, sort_keys=True,
                             separators=(",", ":")) + "\n").encode("utf-8")
    if sha(corpus_bytes) != manifest["blind"]["corpus_sha256"] or sha(gold_bytes) != manifest["blind"]["gold_sha256"]:
        raise RuntimeError("frozen corpus/gold commitment mismatch; refusing to evaluate")
    return manifest, {"blind":{"corpus":blind_corpus,"questions":blind_questions}}


class Recorder:
    def __init__(self, base, tokens):
        self.base, self.tokens = base, tokens

    def request(self, actor, method, path, data=None, expected=(200, 201)):
        payload = None if data is None else json.dumps(data, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
        started = time.perf_counter_ns()
        req = urllib.request.Request(self.base + path, data=payload, method=method,
            headers={"Authorization":"Bearer "+self.tokens[actor], "Content-Type":"application/json"})
        try:
            response = urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=90)
        except urllib.error.HTTPError as exc:
            response = exc
        with response:
            status = response.status
            raw = response.read()
        body = json.loads(raw) if raw else None
        elapsed = (time.perf_counter_ns() - started) / 1e6
        trace = {"method": method, "path": path, "request": data, "status": status,
                 "response": body, "response_body_utf8": raw.decode("utf-8",errors="replace"),
                 "elapsed_ms": elapsed, "request_sha256": sha(payload) if payload is not None else None,
                 "response_sha256": sha(raw)}
        if status not in expected:
            trace["unexpected_status"] = True
        return trace


def normalize(data):
    source_docs = data["blind"]["corpus"]["documents"]
    ids = {d["source_id"]: str(i + 1) for i, d in enumerate(source_docs)}
    docs = []
    for d in source_docs:
        docs.append({"id": ids[d["source_id"]], "version": d["version"],
                     "project": "alpha" if d["project"] == "blind-alpha" else "beta",
                     "body": d["text"], "active": d["active"], "kind": d["kind"],
                     "source_id": d["source_id"], "name": d["name"], "family": d["family"]})
    edges = []
    for e in data["blind"]["corpus"]["edges"]:
        left, right = e["from"].split("@"), e["to"].split("@")
        edges.append({"from_id": ids[left[0]], "from_version": int(left[1]),
                      "to_id": ids[right[0]], "to_version": int(right[1])})
    questions = []
    for q in data["blind"]["questions"]:
        gold = q["gold"]
        required = [f"{ids[x['source_id']]}@{x['version']}" for x in gold]
        questions.append({**q, "terms": q["question"], "required": required,
                          "gold_source_ids": [x["source_id"] for x in gold]})
    return docs, edges, questions, ids


def load_primary(sql, owner, base, docs, edges):
    """Load exact fixture titles/bodies; mapping is by unique UTF-8 body."""
    pid = ablation.api(base, owner, "POST", "", {"name":"core-a1-blind-primary"})["id"]
    beta = ablation.api(base, owner, "POST", "", {"name":"core-a1-blind-cross-project"})["id"]
    alpha_docs = [d for d in docs if d["project"] == "alpha"]
    beta_docs = [d for d in docs if d["project"] == "beta"]
    by_gold = {f"{d['id']}@{d['version']}":d for d in alpha_docs}
    for project, selected in ((pid,alpha_docs),(beta,beta_docs)):
        rows = [{"project_id":int(project),"name":d["name"],"body":d["body"]} for d in selected]
        for at in range(0,len(rows),100):
            blob=json.dumps(rows[at:at+100],ensure_ascii=False,separators=(",",":")).encode("utf-8").hex()
            sql("INSERT INTO materials(project_id,name,body) SELECT project_id,name,body FROM json_populate_recordset(NULL::materials,convert_from(decode('"+blob+"','hex'),'UTF8')::json)")
    dbrows=json.loads(sql(f"SELECT coalesce(json_agg(json_build_object('id',id::text,'name',name,'body',body)),'[]') FROM materials WHERE project_id={int(pid)}"))
    body_map={d["body"]:d for d in alpha_docs}
    idmap,material_ids={},{}
    for row in dbrows:
        doc=body_map[row["body"]]
        ref=f"{doc['id']}@{doc['version']}"
        idmap["material:"+row["id"]]={"gold_ref":ref}
        material_ids[ref]=int(row["id"])
    for edge in edges:
        node_ids=[]
        for ref,role in ((f"{edge['from_id']}@{edge['from_version']}","guide"),
                         (f"{edge['to_id']}@{edge['to_version']}","historical")):
            doc=by_gold[ref]
            mid=material_ids[ref]
            aid=int(sql(f"INSERT INTO artifacts(project_id,material_id,name,latest_version) VALUES({int(pid)},{mid},{ablation.legacy.quote(role)},1) RETURNING id").splitlines()[0])
            raw=doc["body"].encode("utf-8")
            sql(f"INSERT INTO artifact_versions(project_id,artifact_id,version,filename,content,sha256) VALUES({int(pid)},{aid},1,'blind.txt',decode('{raw.hex()}','hex'),decode('{sha(raw)}','hex'))")
            nid=int(sql(f"INSERT INTO graph_nodes(project_id,graph,kind,node_key) VALUES({int(pid)},'asset','document',{ablation.legacy.quote(ref)}) RETURNING id").splitlines()[0])
            sql(f"INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version) VALUES({int(pid)},{nid},1,'asset',{ablation.legacy.quote(role)},{aid},1)")
            idmap[f"asset:{nid}"]={"gold_ref":ref}
            node_ids.append(nid)
        sql(f"INSERT INTO graph_edges(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind) VALUES({int(pid)},'asset',{node_ids[0]},1,{node_ids[1]},1,'documents')")
    counts={"alpha_materials":int(sql(f"SELECT count(*) FROM materials WHERE project_id={int(pid)}")),
            "beta_materials":int(sql(f"SELECT count(*) FROM materials WHERE project_id={int(beta)}")),
            "graph_edges":int(sql(f"SELECT count(*) FROM graph_edges WHERE project_id={int(pid)} AND graph='asset'"))}
    expected={"alpha_materials":len(alpha_docs),"beta_materials":len(beta_docs),"graph_edges":len(edges)}
    if counts != expected:
        raise RuntimeError(f"blind fixture load mismatch: {counts} expected {expected}")
    return str(pid),str(beta),idmap,by_gold,counts


def request_snapshot(rec, project, policy, q, index):
    traces = []
    payload = {"contract_version": 1, "request_key": f"blind-p{policy}-q{index:04d}",
               "query": q["question"], "source_refs": [], "purpose": "material_qa",
               "retrieval_policy_version": policy,
               "model_profile_ref": {"key": "mock-doc", "version": 1}}
    trace = rec.request("owner", "POST", f"/{project}/context-snapshots", payload)
    traces.append(trace)
    receipt = trace["response"]
    if trace["status"] != 201:
        return {"traces": traces, "error": f"snapshot POST returned {trace['status']}", "receipt": receipt}
    trace = rec.request("owner", "GET", f"/{project}/context-snapshots/{receipt['id']}/items?limit=100")
    traces.append(trace)
    if trace["status"] != 200:
        return {"traces": traces, "error": f"items GET returned {trace['status']}", "receipt": receipt}
    items = trace["response"].get("items", [])
    return {"traces": traces, "receipt": receipt, "items": items}


def sample_policy(rec, project, policy, questions, idmap, docs_by_ref, canonical_docs):
    samples, started = [], time.perf_counter()
    for i, q in enumerate(questions, 1):
        result = request_snapshot(rec, project, policy, q, i)
        traces = result["traces"]
        if result.get("error"):
            samples.append({"policy": policy, "qid": q["qid"], "query": q["question"],
                            "answerable": q["answerable"], "request_order": i,
                            "status": "failed", "failure": result["error"], "http": traces,
                            "required": q["required"], "required_omitted": len(q["required"]),
                            "recall_at_5": 0.0 if q["required"] else None,
                            "precision_at_5": 0.0 if q["required"] else None,
                            "budget": (result.get("receipt") or {}).get("budget")})
            continue
        receipt, items = result["receipt"], result["items"]
        candidates, selected, aliases_page_count = [], [], 0
        for ordinal, item in enumerate(items, 1):
            src = item.get("source_ref") or {}
            pmap = idmap.get(f"{src.get('kind')}:{src.get('id')}")
            primary = pmap.get("gold_ref") if pmap else f"unknown:{src.get('id')}"
            aliases = []
            if item.get("group_size", 1) > 1:
                after = 0
                while True:
                    at = f"/{project}/context-snapshots/{receipt['id']}/items/{item.get('ordinal', ordinal)}/sources?after={after}&limit=100"
                    page = rec.request("owner", "GET", at)
                    traces.append(page)
                    aliases_page_count += 1
                    if page["status"] != 200:
                        break
                    aliases.extend(page["response"].get("items", []))
                    next_after = page["response"].get("next_after")
                    if next_after is None or next_after is False or next_after == 0 or next_after <= after:
                        break
                    after = int(next_after)
            else:
                aliases = [{"source_ref": src, "original_sha256": item.get("original_sha256")}]
            body_text = item.get("content")
            start, end = item.get("range_start"), item.get("range_end")
            checked = []
            for alias in aliases:
                aref = alias.get("source_ref") or {}
                amap = idmap.get(f"{aref.get('kind')}:{aref.get('id')}")
                if not amap:
                    continue
                ref = amap["gold_ref"]
                doc = docs_by_ref.get(ref)
                if not doc:
                    continue
                raw = doc["body"].encode("utf-8")
                source_ok = sha(raw) == alias.get("original_sha256") == item.get("original_sha256")
                range_ok = (body_text is not None and start is not None and end is not None and
                            0 <= int(start) <= int(end) <= len(raw) and
                            raw[int(start):int(end)] == body_text.encode("utf-8"))
                gold_byte_ok = False
                for gold in q["gold"]:
                    if gold["source_id"] != doc["source_id"] or gold["version"] != doc["version"]:
                        continue
                    gold_byte_ok |= any(sha(raw[a:b]) in gold["accepted_bytes_sha256"] and
                                        raw[a:b] == raw[int(start):int(end)]
                                        for a, b in gold["byte_ranges"]) if range_ok else False
                checked.append({"ref": ref, "source_id": doc["source_id"], "version": doc["version"],
                                "source_hash_valid": source_ok, "reported_range_valid": bool(range_ok),
                                "gold_byte_range_match": bool(gold_byte_ok)})
            candidate = {"ordinal": item.get("ordinal", ordinal), "primary_ref": primary,
                         "source_ref": src,
                         "mapped_edition_ref": pmap.get("gold_ref") if pmap else None,
                         "rank": item.get("rank"), "hit_reason": item.get("hit_reason"),
                         "rank_reason": item.get("rank_reason"), "group_size": item.get("group_size", 1),
                         "content_group_sha256": item.get("content_group_sha256"),
                         "original_sha256": item.get("original_sha256"),
                         "range": [start, end], "content": body_text,
                         "omission_reason": item.get("omission_reason"), "aliases": checked,
                         "returned_alias_count": len(aliases)}
            candidates.append(candidate)
            if body_text is not None:
                selected.append(candidate)
        ranked_top = candidates[:K]
        required = set(q["required"])
        candidate_aliases_all = {x["ref"] for c in candidates for x in c["aliases"] if x["source_hash_valid"]}
        budget_omission_aliases = {x["ref"] for c in candidates
                                   if c["omission_reason"] and "budget" in c["omission_reason"].lower()
                                   for x in c["aliases"] if x["source_hash_valid"]}
        candidate_aliases = {x["ref"] for c in ranked_top for x in c["aliases"] if x["source_hash_valid"]}
        selected_aliases = {x["ref"] for c in selected for x in c["aliases"]
                            if x["source_hash_valid"] and x["reported_range_valid"]}
        final_hits = required & selected_aliases
        relevant_groups = sum(1 for c in ranked_top if any(x["ref"] in required and x["source_hash_valid"] for x in c["aliases"]))
        stale_candidate = any(canonical_docs.get(x["source_id"], {}).get("kind") == "historical"
                              for c in candidates for x in c["aliases"])
        stale_selected = any(canonical_docs.get(x["source_id"], {}).get("kind") == "historical"
                             for c in selected for x in c["aliases"])
        wrong_edition_candidate = any(x["ref"] not in required and x["source_id"].startswith("blind-") and
                                      x["source_id"].endswith("-stale") for c in candidates for x in c["aliases"])
        wrong_edition_selected = any(x["ref"] not in required and x["source_id"].startswith("blind-") and
                                     x["source_id"].endswith("-stale") for c in selected for x in c["aliases"])
        byte_correct = any(x["gold_byte_range_match"] for c in selected for x in c["aliases"])
        noanswer_false_evidence = (not q["answerable"] and bool(selected))
        selected_count = len(selected)
        input_budget = (receipt.get("budget") or {}).get("input_tokens")
        budget = receipt.get("budget")
        budget_violation = None
        if budget:
            budget_violation = int(budget["input_tokens"] + budget["output_reserve"] + budget["safety_margin"] > budget["window"])
        omission_reasons = [c["omission_reason"] for c in candidates if c["omission_reason"]]
        samples.append({"policy": policy, "qid": q["qid"], "family": q["family"],
                        "status":"ok", "language": q["language"], "request_order": i, "query": q["question"],
                        "answerable": q["answerable"], "required": sorted(required),
                        "receipt": receipt, "http": traces, "ranked": candidates,
                        "selected_refs_validated": sorted(selected_aliases),
                        "candidate_recall_at_5": len(required & candidate_aliases)/len(required) if required else None,
                        "recall_at_5": len(final_hits)/len(required) if required else None,
                        "precision_at_5": relevant_groups/K if required else None,
                        "required_omitted": len(required-final_hits),
                        "required_retrieval_miss": len(required-candidate_aliases_all),
                        "required_budget_omitted": len(required & budget_omission_aliases),
                        "required_other_unselected": len(((required & candidate_aliases_all)-selected_aliases)-budget_omission_aliases),
                        "stale_or_refuting_candidate": stale_candidate,
                        "stale_or_refuting_selected": stale_selected,
                        "wrong_edition_candidate": wrong_edition_candidate,
                        "wrong_edition_selected": wrong_edition_selected,
                        "source_hash_correct_candidates": sum(x["source_hash_valid"] for c in candidates for x in c["aliases"]),
                        "source_hash_total_candidates": sum(max(1, len(c["aliases"])) for c in candidates),
                        "reported_range_correct_candidates": sum(x["reported_range_valid"] for c in candidates for x in c["aliases"]),
                        "gold_byte_correct": byte_correct,
                        "noanswer_false_evidence": noanswer_false_evidence,
                        "noanswer_empty_result": (not q["answerable"] and not selected),
                        "duplicate_group_count": sum(c["group_size"] > 1 for c in candidates),
                        "duplicate_alias_occupancy": sum(max(0, c["group_size"]-1) for c in candidates),
                        "duplicate_waste_slots": sum(1 for c in candidates if c["group_size"] == 1 and c["primary_ref"] in {x["primary_ref"] for x in candidates[:candidates.index(c)]}),
                        "alias_pages": aliases_page_count, "selected_count": selected_count,
                        "budget": budget, "budget_violation": budget_violation,
                        "omission_reasons": omission_reasons,
                        "post_ms": traces[0]["elapsed_ms"],
                        "post_and_read_ms": sum(t["elapsed_ms"] for t in traces),
                        "project_leaks": sum(c["primary_ref"].startswith("unknown:") for c in candidates)})
    return samples, time.perf_counter()-started


def main(out_path):
    manifest, data = load_frozen()
    docs, edges, questions, fixture_id_by_source = normalize(data)
    out_path = Path(out_path)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    answerable = sum(q["answerable"] for q in questions)
    report = {"schema": "core-a1-blind-live-http-v1", "status": "running",
              "created_at_utc": datetime.now(timezone.utc).isoformat(),
              "production_freeze_sha": os.environ.get("AEGIS_PRODUCTION_FREEZE_SHA"),
              "dataset": manifest["dataset"],
              "fixture_sha256": manifest.get("fixture_file_sha256", manifest["blind"].get("corpus_file_sha256")),
              "gold_file_sha256": manifest["blind"].get("gold_file_sha256", manifest["blind"]["gold_sha256"]),
              "blind_corpus_sha256": manifest["blind"]["corpus_sha256"],
              "blind_gold_sha256": manifest["blind"]["gold_sha256"],
              "authoring_note": manifest["authoring"],
              "configuration": {"policy_versions": list(POLICIES), "request_order": [q["qid"] for q in questions],
                                "question_count": len(questions), "answerable": answerable,
                                "unanswerable": len(questions)-answerable, "k": K,
                                "project_fixtures_identical": True, "questions_sent_verbatim": True},
              "environment": {"os": platform.platform(), "python": platform.python_version()},
              "policies": {"1": "G0", "2": "G1", "3": "G2"}, "samples": [], "denials": []}
    samples = []
    with tempfile.TemporaryDirectory(prefix="aegis-core-a1-blind-", dir="/tmp") as td:
        tmp = Path(td)
        with acceptance.database(tmp) as (dsn, sql, _restart):
            report["environment"]["postgres"] = sql("SHOW server_version")
            host = dsn.split("host=",1)[1].split()[0]
            owner, outsider = "core-a1-blind-owner-token", "core-a1-blind-outsider-token"
            identities = tmp / "identities.json"
            identities.write_text(json.dumps({"owner": sha(owner.encode()), "outsider": sha(outsider.encode())}), encoding="utf-8")
            env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_ADDR="127.0.0.1:0", AEGIS_IDENTITIES=str(identities),
                       AEGIS_WORKERS="0", PGHOST=host, PGUSER="fixture", PGDATABASE="postgres", PGPORT="5432")
            binary = tmp / "aegis"
            acceptance.run(["go", "build", "-o", binary, "./cmd/aegis"], cwd=ROOT, env=env)
            acceptance.run([binary, "init"], cwd=ROOT, env=env)
            with ablation.service(binary, env) as (base, app_pid):
                rec = Recorder(base, {"owner": owner, "outsider": outsider})
                pgpid = int((tmp / "data" / "postmaster.pid").read_text(encoding="utf-8").splitlines()[0])
                # Identical production data exists once for all three policy runs.
                project, beta_project, idmap, docs_by_ref, counts = load_primary(sql, owner, base, docs, edges)
                docs_by_source = {d["source_id"]: d for d in docs}
                report["fixture"] = {"project_id": project, "counts": counts,
                                      "materials": len(docs), "graph_edges": len(edges),
                                      "identical_project_for_policy_runs": True}
                report["identity_map_sha256"] = sha(json.dumps(idmap, sort_keys=True, separators=(",", ":")).encode())
                if beta_project:
                    beta_rows = json.loads(sql(f"SELECT coalesce(json_agg(json_build_object('id',id::text,'body',body)),'[]') FROM materials WHERE project_id={int(beta_project)}"))
                    foreign = next((r for r in beta_rows if any(d["project"] == "beta" and d["body"] == r["body"] for d in docs)), None)
                    if foreign:
                        cross = {"contract_version":1, "request_key":"cross-project-source-ref",
                                 "query":"Lattice Notes 2025.4 offline queue", "source_refs":[
                                     {"kind":"material", "id":foreign["id"], "sha256":sha(foreign["body"].encode("utf-8"))}],
                                 "purpose":"material_qa", "retrieval_policy_version":1,
                                 "model_profile_ref":{"key":"mock-doc", "version":1}}
                        tr = rec.request("owner", "POST", f"/{project}/context-snapshots", cross, expected=(404,))
                        report["denials"].append({"kind":"cross-project-source-reference", "expected_status":404, "passed":tr["status"]==404, "http":tr})
                # Negative permission/cross-project probes are kept separate from quality scores.
                for method, path, payload, expected in [
                    ("GET", f"/{project}", None, 403),
                    ("POST", f"/{project}/context-snapshots", {"contract_version":1,"request_key":"denied-outsider",
                     "query":"Lattice Notes offline queue","source_refs":[],"purpose":"material_qa",
                     "retrieval_policy_version":1,"model_profile_ref":{"key":"mock-doc","version":1}}, 403),
                ]:
                    tr = rec.request("outsider", method, path, payload, expected=(expected,))
                    report["denials"].append({"kind":"unauthorized", "expected_status":expected, "passed":tr["status"]==expected, "http":tr})
                # Replaying an alpha snapshot through a different project path is checked after first success.
                for policy in POLICIES:
                    sampler = ablation.Sampler({"go_service":app_pid, "postgres_tree":pgpid})
                    sampler.start()
                    rows, elapsed = sample_policy(rec, project, policy, questions, idmap, docs_by_ref, docs_by_source)
                    report.setdefault("policy_resources", {})[str(policy)] = sampler.finish()
                    samples.extend(rows)
                    report.setdefault("policy_wall_seconds", {})[str(policy)] = elapsed
                # Score a project-path substitution using a valid snapshot ID under alpha.
                first = next((x for x in samples if x["policy"] == 1 and x.get("receipt")), None)
                if first:
                    tr = rec.request("owner", "GET", f"/{beta_project}/context-snapshots/{first['receipt']['id']}", expected=(403,404))
                    report["denials"].append({"kind":"cross-project-snapshot-read", "expected_statuses":[403,404], "passed":tr["status"] in (403,404), "http":tr})
                report["unauthorized_leak_count"] = sum(1 for x in report["denials"] if x["http"]["status"] < 400)
                report["denial_failure_count"] = sum(not x["passed"] for x in report["denials"])
                report["samples"] = samples
                report["status"] = "measured_with_failures" if any(x["status"] == "failed" for x in samples) else "measured"
    raw_path = out_path.with_suffix(".json.gz")
    raw_path.write_bytes(gzip.compress((json.dumps(report, ensure_ascii=False, separators=(",", ":"))+"\n").encode("utf-8"), mtime=0))
    sample_dir = out_path.parent / (out_path.stem + "-samples")
    sample_dir.mkdir(parents=True, exist_ok=True)
    sample_index = []
    for sample in samples:
        filename = f"p{sample['policy']}-{sample['qid']}.json.gz"
        sample_raw = gzip.compress((json.dumps(sample, ensure_ascii=False, separators=(",", ":"))+"\n").encode("utf-8"), mtime=0)
        (sample_dir / filename).write_bytes(sample_raw)
        sample_index.append({"policy": sample["policy"], "qid": sample["qid"],
                             "file": filename, "sha256": sha(sample_raw)})
    index_raw = (json.dumps({"dataset":manifest["dataset"], "manifest_sha256":sha(MANIFEST.read_bytes()),
                             "samples":sample_index}, ensure_ascii=False, indent=2)+"\n").encode("utf-8")
    (sample_dir / "index.json").write_bytes(index_raw)
    summary = summarize(report, raw_path)
    summary["per_sample_raw_directory"] = sample_dir.name
    summary["per_sample_raw_count"] = len(sample_index)
    summary["per_sample_index_sha256"] = sha(index_raw)
    out_path.write_text(json.dumps(summary, ensure_ascii=False, indent=2)+"\n", encoding="utf-8")
    print(json.dumps({"summary":str(out_path), "raw":str(raw_path), "sample_count":len(samples),
                      "policy_counts":{str(p):sum(x["policy"]==p for x in samples) for p in POLICIES},
                      "status":report["status"]}, ensure_ascii=False))


def summarize(report, raw_path):
    samples = report["samples"]
    summary = {k:v for k,v in report.items() if k not in ("samples",)}
    summary["raw_file"] = raw_path.name
    summary["raw_sha256"] = sha(raw_path.read_bytes())
    summary["policy_summary"] = []
    for p in POLICIES:
        group = [s for s in samples if s["policy"] == p]
        answer = [s for s in group if s.get("answerable") and s["status"] != "failed"]
        unanswer = [s for s in group if not s.get("answerable") and s["status"] != "failed"]
        summary["policy_summary"].append({
            "policy":p, "sample_count":len(group), "failed_count":sum(s["status"]=="failed" for s in group),
            "answerable_count":len(answer), "unanswerable_count":len(unanswer),
            "initial_recall_at_5":statistics.mean(s["candidate_recall_at_5"] for s in answer) if answer else None,
            "recall_at_5":statistics.mean(s["recall_at_5"] for s in answer) if answer else None,
            "precision_at_5":statistics.mean(s["precision_at_5"] for s in answer) if answer else None,
            "required_omitted":sum(s["required_omitted"] for s in answer),
            "required_retrieval_miss":sum(s["required_retrieval_miss"] for s in answer),
            "required_budget_omitted":sum(s["required_budget_omitted"] for s in answer),
            "required_other_unselected":sum(s["required_other_unselected"] for s in answer),
            "required_units":sum(len(s["required"]) for s in answer),
            "source_hash_integrity":sum(s["source_hash_correct_candidates"] for s in answer) / max(1,sum(s["source_hash_total_candidates"] for s in answer)),
            "range_integrity":sum(s["reported_range_correct_candidates"] for s in answer) / max(1,sum(s["source_hash_total_candidates"] for s in answer)),
            "gold_byte_correct_rate":statistics.mean(bool(s["gold_byte_correct"]) for s in answer) if answer else None,
            "stale_or_refuting_candidate":sum(s["stale_or_refuting_candidate"] for s in answer),
            "stale_or_refuting_selected":sum(s["stale_or_refuting_selected"] for s in answer),
            "wrong_edition_candidate":sum(s["wrong_edition_candidate"] for s in answer),
            "wrong_edition_selected":sum(s["wrong_edition_selected"] for s in answer),
            "unanswerable_empty_rate":statistics.mean(s["noanswer_empty_result"] for s in unanswer) if unanswer else None,
            "unanswerable_false_evidence":sum(s["noanswer_false_evidence"] for s in unanswer),
            "duplicate_group_items":sum(s["duplicate_group_count"] for s in group),
            "duplicate_alias_occupancy":sum(s["duplicate_alias_occupancy"] for s in group),
            "alias_pages":sum(s["alias_pages"] for s in group),
            "budget_violations":sum(s["budget_violation"] or 0 for s in group),
            "p50_post_plus_get_ms":ablation.pct([s["post_and_read_ms"] for s in group if s.get("post_and_read_ms") is not None],.50),
            "p95_post_plus_get_ms":ablation.pct([s["post_and_read_ms"] for s in group if s.get("post_and_read_ms") is not None],.95),
            "throughput_qps":len(group)/report["policy_wall_seconds"][str(p)] if report["policy_wall_seconds"][str(p)] else None})
    return summary


def rescore_original(input_path, summary_path):
    """Recompute gold scoring offline from the exact recorded HTTP evidence."""
    manifest, data = load_frozen()
    docs, edges, questions, _source_ids = normalize(data)
    docs_by_source = {d["source_id"]:d for d in docs}
    q_by_id = {q["qid"]:q for q in questions}
    original=json.loads(gzip.decompress(Path(input_path).read_bytes()).decode("utf-8"))
    rescored=[]
    for old in original["samples"]:
        q=q_by_id[old["qid"]]
        required=set(q["required"])
        ranked=[]
        range_claims=range_matches=range_mismatches=source_claims=source_matches=0
        exact_gold=full_gold=partial_gold=0
        selected_exact_gold=selected_full_gold=selected_partial_gold=0
        for prior in old.get("ranked",[]):
            body_text=prior.get("content")
            start,end=prior.get("range") or [None,None]
            claims=body_text is not None and start is not None and end is not None
            if claims:
                range_claims+=1
            aliases=[]
            for a in prior.get("aliases",[]):
                d=docs_by_source.get(a.get("source_id"))
                if not d:
                    aliases.append({**a,"source_hash_valid":False,"reported_range_valid":False,
                                    "gold_byte_range_exact":False,"gold_interval_full_coverage":False,
                                    "gold_interval_partial_coverage":False})
                    continue
                raw=d["body"].encode("utf-8")
                source_hash_valid=sha(raw)==prior.get("original_sha256")
                range_valid=bool(claims and source_hash_valid and 0<=int(start)<=int(end)<=len(raw) and
                                 raw[int(start):int(end)]==body_text.encode("utf-8"))
                source_claims+=1
                source_matches+=int(source_hash_valid)
                if claims:
                    range_matches+=int(range_valid)
                    range_mismatches+=int(not range_valid)
                exact=full=partial=False
                for gold in q["gold"]:
                    if gold["source_id"]!=d["source_id"] or gold["version"]!=d["version"] or not claims or not source_hash_valid:
                        continue
                    for (ga,gb), expected_hash in zip(gold["byte_ranges"],gold["accepted_bytes_sha256"]):
                        exact |= int(start)==ga and int(end)==gb and sha(raw[ga:gb])==expected_hash
                        full |= int(start)<=ga and int(end)>=gb and sha(raw[ga:gb])==expected_hash
                        partial |= (max(int(start),ga)<min(int(end),gb) and
                                    not (int(start)<=ga and int(end)>=gb) and sha(raw[ga:gb])==expected_hash)
                exact_gold+=int(exact); full_gold+=int(full); partial_gold+=int(partial)
                if body_text is not None:
                    selected_exact_gold+=int(exact); selected_full_gold+=int(full); selected_partial_gold+=int(partial)
                aliases.append({"ref":a["ref"],"source_id":d["source_id"],"version":d["version"],
                                "source_hash_valid":source_hash_valid,"reported_range_valid":range_valid,
                                "gold_byte_range_exact":bool(exact),"gold_interval_full_coverage":bool(full),
                                "gold_interval_partial_coverage":bool(partial)})
            ranked.append({**prior,"aliases":aliases,"range_claimed":claims})
        top=ranked[:K]
        candidate5={a["ref"] for c in top for a in c["aliases"] if a["source_hash_valid"]}
        candidates={a["ref"] for c in ranked for a in c["aliases"] if a["source_hash_valid"]}
        selected=[c for c in ranked if c.get("content") is not None]
        selected_refs={a["ref"] for c in selected for a in c["aliases"]
                       if a["source_hash_valid"] and a["reported_range_valid"]}
        hits5=required&candidate5
        selected_hits=required&selected_refs
        relgroups=sum(bool(required & {a["ref"] for a in c["aliases"] if a["source_hash_valid"]}) for c in top)
        budget_ids={a["ref"] for c in ranked if c.get("omission_reason") and "budget" in c["omission_reason"].lower()
                    for a in c["aliases"] if a["source_hash_valid"]}
        stale_any=any(docs_by_source.get(a["source_id"],{}).get("kind")=="historical"
                      for c in ranked for a in c["aliases"])
        stale_selected=any(docs_by_source.get(a["source_id"],{}).get("kind")=="historical"
                           for c in selected for a in c["aliases"])
        wrong_any=any(a["ref"] not in required and a["source_id"].endswith("-stale") for c in ranked for a in c["aliases"])
        wrong_selected=any(a["ref"] not in required and a["source_id"].endswith("-stale") for c in selected for a in c["aliases"])
        budget=old.get("budget") or (old.get("receipt") or {}).get("budget") or {}
        violation=(int(budget.get("input_tokens",0)+budget.get("output_reserve",0)+budget.get("safety_margin",0)>budget.get("window",10**9)) if budget else None)
        row={**old,"ranked":ranked,
             "candidate_recall_at_5":len(hits5)/len(required) if required else None,
             "recall_at_5":len(hits5)/len(required) if required else None,
             "selected_recall":len(selected_hits)/len(required) if required else None,
             "precision_at_5":relgroups/K if required else None,
             "required_omitted":len(required-selected_hits),
             "required_retrieval_miss":len(required-candidates),
             "required_budget_omitted":len(required&budget_ids),
             "required_other_unselected":len(((required&candidates)-selected_hits)-budget_ids),
             "source_hash_claimed_candidates":source_claims,
             "source_hash_correct_candidates":source_matches,
             "range_claimed_candidates":range_claims,
             "reported_range_correct_candidates":range_matches,
             "reported_range_mismatch_candidates":range_mismatches,
             "gold_byte_range_exact_count":exact_gold,
             "gold_interval_full_coverage_count":full_gold,
             "gold_interval_partial_coverage_count":partial_gold,
             "selected_gold_byte_range_exact_count":selected_exact_gold,
             "selected_gold_interval_full_coverage_count":selected_full_gold,
             "selected_gold_interval_partial_coverage_count":selected_partial_gold,
             "gold_byte_correct":bool(selected_exact_gold),
             "gold_interval_full_coverage":bool(selected_full_gold),
             "gold_interval_partial_coverage":bool(selected_partial_gold),
             "stale_or_refuting_candidate":stale_any,"stale_or_refuting_selected":stale_selected,
             "wrong_edition_candidate":wrong_any,"wrong_edition_selected":wrong_selected,
             "noanswer_false_evidence":not q["answerable"] and bool(selected),
             "noanswer_empty_result":not q["answerable"] and not selected,
             "budget_violation":violation}
        rescored.append(row)
    out={**original,"samples":rescored,"scoring_pass":"offline-v2 on preserved HTTP traces",
         "original_raw_preserved":str(input_path),"status":original.get("status")}
    raw_path=Path(summary_path).with_suffix(".json.gz")
    raw_bytes=gzip.compress((json.dumps(out,ensure_ascii=False,separators=(",",":"))+"\n").encode("utf-8"),mtime=0)
    raw_path.write_bytes(raw_bytes)
    sample_dir=Path(summary_path).parent/(Path(summary_path).stem+"-samples")
    sample_dir.mkdir(parents=True,exist_ok=True)
    sample_index=[]
    for row in rescored:
        filename=f"p{row['policy']}-{row['qid']}.json.gz"
        packed=gzip.compress((json.dumps(row,ensure_ascii=False,separators=(",",":"))+"\n").encode("utf-8"),mtime=0)
        (sample_dir/filename).write_bytes(packed)
        sample_index.append({"policy":row["policy"],"qid":row["qid"],"file":filename,"sha256":sha(packed)})
    index=(json.dumps({"dataset":manifest["dataset"],"fixture_sha256":manifest["fixture_file_sha256"],"samples":sample_index},ensure_ascii=False,indent=2)+"\n").encode("utf-8")
    (sample_dir/"index.json").write_bytes(index)
    summary={"schema":"core-a1-blind-rescored-v1","status":out["status"],
             "dataset":manifest["dataset"],"production_freeze_sha":out["production_freeze_sha"],
             "fixture_sha256":manifest["fixture_file_sha256"],"blind_corpus_sha256":manifest["blind"]["corpus_sha256"],
             "blind_gold_sha256":manifest["blind"]["gold_sha256"],"raw_http_file":Path(input_path).name,
             "raw_http_sha256":sha(Path(input_path).read_bytes()),"rescored_raw_file":raw_path.name,
             "rescored_raw_sha256":sha(raw_bytes),"per_sample_raw_directory":sample_dir.name,
             "per_sample_count":len(sample_index),"per_sample_index_sha256":sha(index),
             "scoring_note":"Ranking Recall@5 is calculated from the first five ranked groups; selected recall is reported separately. Range integrity denominators include only items with an actual content+byte-range claim. Gold evidence reports exact interval equality and selected full/partial interval coverage independently.",
             "denials":out["denials"],"policy_summary":[]}
    for p in POLICIES:
        group=[x for x in rescored if x["policy"]==p]
        ans=[x for x in group if x["answerable"] and x["status"]!="failed"]
        noans=[x for x in group if not x["answerable"] and x["status"]!="failed"]
        range_claim=sum(x["range_claimed_candidates"] for x in ans)
        range_correct=sum(x["reported_range_correct_candidates"] for x in ans)
        source_claim=sum(x["source_hash_claimed_candidates"] for x in ans)
        source_correct=sum(x["source_hash_correct_candidates"] for x in ans)
        wall=out["policy_wall_seconds"][str(p)]
        latency=[x["post_and_read_ms"] for x in group if x.get("post_and_read_ms") is not None]
        summary["policy_summary"].append({"policy":p,"samples":len(group),"failed_samples":sum(x["status"]=="failed" for x in group),
            "answerable_questions":len(ans),"unanswerable_questions":len(noans),
            "initial_recall_at_5":statistics.mean(x["recall_at_5"] for x in ans) if ans else None,
            "recall_at_5":statistics.mean(x["recall_at_5"] for x in ans) if ans else None,
            "selected_recall":statistics.mean(x["selected_recall"] for x in ans) if ans else None,
            "precision_at_5":statistics.mean(x["precision_at_5"] for x in ans) if ans else None,
            "required_units":sum(len(x["required"]) for x in ans),
            "required_omitted_from_selected":sum(x["required_omitted"] for x in ans),
            "retrieval_miss_units":sum(x["required_retrieval_miss"] for x in ans),
            "budget_omitted_units":sum(x["required_budget_omitted"] for x in ans),
            "other_unselected_units":sum(x["required_other_unselected"] for x in ans),
            "source_hash_integrity":source_correct/source_claim if source_claim else None,
            "range_claim_count":range_claim,"range_integrity":range_correct/range_claim if range_claim else None,
            "range_mismatch_count":sum(x["reported_range_mismatch_candidates"] for x in ans),
            "gold_exact_interval_questions":sum(x["gold_byte_correct"] for x in ans),
            "gold_full_interval_coverage_questions":sum(x["gold_interval_full_coverage"] for x in ans),
            "gold_partial_interval_coverage_questions":sum(x["gold_interval_partial_coverage"] for x in ans),
            "candidate_gold_exact_interval_count":sum(x["gold_byte_range_exact_count"] for x in ans),
            "candidate_gold_full_interval_coverage_count":sum(x["gold_interval_full_coverage_count"] for x in ans),
            "candidate_gold_partial_interval_coverage_count":sum(x["gold_interval_partial_coverage_count"] for x in ans),
            "stale_candidate_questions":sum(x["stale_or_refuting_candidate"] for x in ans),
            "stale_selected_questions":sum(x["stale_or_refuting_selected"] for x in ans),
            "wrong_edition_candidate_questions":sum(x["wrong_edition_candidate"] for x in ans),
            "wrong_edition_selected_questions":sum(x["wrong_edition_selected"] for x in ans),
            "noanswer_empty_rate":statistics.mean(x["noanswer_empty_result"] for x in noans) if noans else None,
            "noanswer_false_evidence":sum(x["noanswer_false_evidence"] for x in noans),
            "duplicate_group_items":sum(x["duplicate_group_count"] for x in group),
            "duplicate_alias_occupancy":sum(x["duplicate_alias_occupancy"] for x in group),
            "alias_pages":sum(x["alias_pages"] for x in group),
            "budget_violations":sum(x.get("budget_violation") or 0 for x in group),
            "p50_post_plus_get_ms":ablation.pct(latency,.5),"p95_post_plus_get_ms":ablation.pct(latency,.95),
            "p99_post_plus_get_ms":ablation.pct(latency,.99),"throughput_qps":len(group)/wall if wall else None,
            "resources":out.get("policy_resources",{}).get(str(p))})
    Path(summary_path).write_text(json.dumps(summary,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    print(json.dumps({"summary":str(summary_path),"raw":str(raw_path),"samples":len(rescored),
                      "policies":summary["policy_summary"]},ensure_ascii=False))


if __name__ == "__main__":
    import argparse
    ap=argparse.ArgumentParser()
    ap.add_argument("--out", default=str(BLIND_DIR / "live-http-summary.json"))
    ap.add_argument("--production-freeze-sha", required=True)
    ap.add_argument("--rescore", help="offline-rescore an existing raw HTTP gzip without sending requests")
    args=ap.parse_args()
    if args.rescore:
        rescore_original(args.rescore,args.out)
    else:
        os.environ["AEGIS_PRODUCTION_FREEZE_SHA"] = args.production_freeze_sha
        if args.production_freeze_sha != subprocess.run(["git","rev-parse","HEAD"], cwd=ROOT, text=True, capture_output=True, check=True).stdout.strip():
            raise SystemExit("production freeze SHA does not match current HEAD")
        main(args.out)
