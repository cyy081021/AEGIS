#!/usr/bin/env python3
"""Matched live-HTTP evaluation for the sealed CORE-A2-BLIND-B2 corpus."""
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
BLIND_DIR = ROOT / "docs" / "verification" / "core-a2" / "blind" / "b2"
POLICIES = (3, 4, 5)
K = 5
sys.path.insert(0, str(HERE))
import acceptance
import core_a1_ablation as ablation


def sha(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def verify_ranking_freeze(revision):
    # New evidence and read-path fixes can follow the blind ranking freeze.
    frozen_paths = [
        "internal/contextmanager", "internal/bootstrap/migrations/006c_context.sql",
        "internal/bootstrap/migrations/007_context_quality.sql",
        "internal/bootstrap/migrations/008_multilingual.sql", "docs/core/CORE_A2_PROTOCOL.md",
    ]
    if revision != "f629866be34a799f84426511534f6d077b3c3c76":
        raise SystemExit("B2 evaluation requires its published ranking freeze")
    subprocess.run(["git", "merge-base", "--is-ancestor", revision, "HEAD"], cwd=ROOT, check=True)
    paths = subprocess.check_output(
        ["git", "ls-tree", "-r", "--name-only", revision, "--", *frozen_paths], cwd=ROOT, text=True
    ).splitlines()
    for path in paths:
        committed = subprocess.check_output(["git", "show", f"{revision}:{path}"], cwd=ROOT)
        work_file = ROOT / path
        if not work_file.is_file() or work_file.read_bytes().replace(b"\r\n", b"\n") != committed.replace(b"\r\n", b"\n"):
            raise SystemExit(f"working copy differs from published freeze: {path}")
    if set(subprocess.check_output(["git", "ls-files", "--", *frozen_paths], cwd=ROOT, text=True).splitlines()) != set(paths):
        raise SystemExit("tracked ranking file list differs from the B2 freeze")
    untracked = subprocess.check_output(
        ["git", "ls-files", "--others", "--exclude-standard", "--", *frozen_paths], cwd=ROOT
    )
    if untracked.strip():
        raise SystemExit("unexpected untracked files in the frozen ranking implementation")


def load_frozen(blind_dir=BLIND_DIR):
    blind_dir = Path(blind_dir)
    manifest_path = blind_dir / "manifest.json"
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    if "fixture_file" in manifest:
        fixture_path = blind_dir / manifest["fixture_file"]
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
    corpus_path = blind_dir / manifest["blind"]["corpus_file"]
    gold_path = blind_dir / manifest["blind"]["gold_file"]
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
        except Exception as exc:
            return {"method": method, "path": path, "request": data, "status": None,
                    "response": None, "response_body_utf8": "", "elapsed_ms": (time.perf_counter_ns()-started)/1e6,
                    "request_sha256": sha(payload) if payload is not None else None,
                    "response_sha256": sha(b""), "transport_error": f"{type(exc).__name__}: {exc}"}
        with response:
            status = response.status
            raw = response.read()
        try:
            body = json.loads(raw) if raw else None
            parse_error = None
        except (json.JSONDecodeError, UnicodeDecodeError) as exc:
            body, parse_error = None, f"{type(exc).__name__}: {exc}"
        elapsed = (time.perf_counter_ns() - started) / 1e6
        trace = {"method": method, "path": path, "request": data, "status": status,
                 "response": body, "response_body_utf8": raw.decode("utf-8",errors="replace"),
                 "elapsed_ms": elapsed, "request_sha256": sha(payload) if payload is not None else None,
                 "response_sha256": sha(raw)}
        if status not in expected:
            trace["unexpected_status"] = True
        if parse_error:
            trace["response_parse_error"] = parse_error
        return trace


def normalize(data):
    source_docs = data["blind"]["corpus"]["documents"]
    ids = {d["source_id"]: str(i + 1) for i, d in enumerate(source_docs)}
    docs = []
    for d in source_docs:
        docs.append({"id": ids[d["source_id"]], "version": d["version"],
                     "project": "alpha" if d["project"] in ("blind-a2", "blind-b2") else "beta",
                     "body": d["text"], "active": d["active"], "kind": d["kind"], "language": d.get("language"),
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
    pid = ablation.api(base, owner, "POST", "", {"name":"core-a2-blind-primary"})["id"]
    beta = ablation.api(base, owner, "POST", "", {"name":"core-a2-blind-cross-project"})["id"]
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
    if payload["query"] != q["question"]:
        raise RuntimeError(f"non-verbatim question payload for {q['qid']}")
    if any(k in payload for k in ("gold", "source_id", "byte_ranges", "accepted_bytes_sha256", "evidence_language")):
        raise RuntimeError("gold metadata leaked into retrieval request")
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
                            "answerable": q["answerable"], "language": q.get("query_language", q["language"]), "query_language": q.get("query_language", q["language"]), "evidence_language": q.get("evidence_language"), "direction": q.get("direction", "unknown"), "request_order": i,
                            "status": "failed", "failure": result["error"], "http": traces,
                            "required": q["required"], "required_omitted": len(q["required"]),
                            "recall_at_5": 0.0 if q["required"] else None,
                            "precision_at_5": 0.0 if q["required"] else None,
                            "budget": (result.get("receipt") or {}).get("budget")})
            continue
        receipt, items = result["receipt"], result["items"]
        candidates, selected, aliases_page_count = [], [], 0
        source_hash_total = range_claim_total = 0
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
            source_hash_total += max(1, len(aliases))
            if body_text is not None and start is not None and end is not None:
                range_claim_total += max(1, len(aliases))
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
        wrong_edition_candidate = any(x["ref"] not in required and canonical_docs.get(x["source_id"], {}).get("kind") == "historical" for c in candidates for x in c["aliases"])
        wrong_edition_selected = any(x["ref"] not in required and canonical_docs.get(x["source_id"], {}).get("kind") == "historical" for c in selected for x in c["aliases"])
        stale_conflict_co_selected = bool(stale_selected and final_hits)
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
                        "status":"ok", "language": q.get("query_language", q["language"]), "query_language": q.get("query_language", q["language"]), "evidence_language": q.get("evidence_language"), "direction": q.get("direction", "unknown"), "request_order": i, "query": q["question"],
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
                        "stale_conflict_co_selected": stale_conflict_co_selected,
                        "source_hash_correct_candidates": sum(x["source_hash_valid"] for c in candidates for x in c["aliases"]),
                        "source_hash_total_candidates": source_hash_total,
                        "range_claim_total_candidates": range_claim_total,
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


def main(out_path, blind_dir=BLIND_DIR):
    blind_dir = Path(blind_dir)
    manifest, data = load_frozen(blind_dir)
    docs, edges, questions, fixture_id_by_source = normalize(data)
    out_path = Path(out_path)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    answerable = sum(q["answerable"] for q in questions)
    report = {"schema": "core-a2-blind-live-http-v1", "status": "running",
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
              "policies": {"3": "G2 baseline", "4": "G3 / v4", "5": "G4 / v5"}, "samples": [], "denials": []}
    samples = []
    with tempfile.TemporaryDirectory(prefix="aegis-core-a2-blind-", dir="/tmp") as td:
        tmp = Path(td)
        with acceptance.database(tmp) as (dsn, sql, _restart):
            report["environment"]["postgres"] = sql("SHOW server_version")
            host = dsn.split("host=",1)[1].split()[0]
            owner, outsider = "core-a2-blind-owner-token", "core-a2-blind-outsider-token"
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
                                 "query":"Cross-project source authorization probe", "source_refs":[
                                     {"kind":"material", "id":foreign["id"], "sha256":sha(foreign["body"].encode("utf-8"))}],
                                     "purpose":"material_qa", "retrieval_policy_version":POLICIES[0],
                                 "model_profile_ref":{"key":"mock-doc", "version":1}}
                        tr = rec.request("owner", "POST", f"/{project}/context-snapshots", cross, expected=(404,))
                        report["denials"].append({"kind":"cross-project-source-reference", "expected_status":404, "passed":tr["status"]==404, "http":tr})
                # Negative permission/cross-project probes are kept separate from quality scores.
                for method, path, payload, expected in [
                    ("GET", f"/{project}", None, 403),
                    ("POST", f"/{project}/context-snapshots", {"contract_version":1,"request_key":"denied-outsider",
                     "query":"Unauthorized project scope probe","source_refs":[],"purpose":"material_qa",
                     "retrieval_policy_version":POLICIES[0],"model_profile_ref":{"key":"mock-doc","version":1}}, 403),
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
                first = next((x for x in samples if x["policy"] == POLICIES[0] and x.get("receipt")), None)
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
    index_raw = (json.dumps({"dataset":manifest["dataset"], "manifest_sha256":sha((blind_dir / "manifest.json").read_bytes()),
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
    summary["model_answer_correctness"] = "not measured; no model was invoked"
    for p in POLICIES:
        group = [s for s in samples if s["policy"] == p]
        answer = [s for s in group if s.get("answerable") and s["status"] != "failed"]
        unanswer = [s for s in group if not s.get("answerable") and s["status"] != "failed"]
        summary["policy_summary"].append({
            "policy":p, "sample_count":len(group), "failed_count":sum(s["status"]=="failed" for s in group),
            "answerable_count":len(answer), "unanswerable_count":len(unanswer),
            "candidate_recall_at_5_macro":statistics.mean(s["candidate_recall_at_5"] for s in answer) if answer else None,
            "candidate_recall_at_5_question_denominator":len(answer),
            "candidate_recall_at_5_required_units_hit":sum(len(set(s["required"]) & {x["ref"] for c in s["ranked"][:K] for x in c["aliases"] if x["source_hash_valid"]}) for s in answer),
            "candidate_recall_at_5_required_units_denominator":sum(len(s["required"]) for s in answer),
            "final_selected_coverage_macro":statistics.mean(s["recall_at_5"] for s in answer) if answer else None,
            "final_selected_coverage_question_denominator":len(answer),
            "final_selected_required_units_hit":sum(len(set(s["required"]) & set(s["selected_refs_validated"])) for s in answer),
            "final_selected_required_units_denominator":sum(len(s["required"]) for s in answer),
            "precision_at_5":statistics.mean(s["precision_at_5"] for s in answer) if answer else None,
            "precision_at_5_question_denominator":len(answer),
            "precision_at_5_relevant_ranked_items":sum(round(s["precision_at_5"]*K) for s in answer if s.get("precision_at_5") is not None),
            "precision_at_5_rank_slots_denominator":K*len(answer),
            "required_omitted":sum(s["required_omitted"] for s in answer),
            "required_retrieval_miss":sum(s["required_retrieval_miss"] for s in answer),
            "required_budget_omitted":sum(s["required_budget_omitted"] for s in answer),
            "required_other_unselected":sum(s["required_other_unselected"] for s in answer),
            "required_units":sum(len(s["required"]) for s in answer),
            "source_hash_integrity":sum(s["source_hash_correct_candidates"] for s in group) / max(1,sum(s["source_hash_total_candidates"] for s in group)),
            "source_hash_valid_claims":sum(s["source_hash_correct_candidates"] for s in group),
            "source_hash_claims_denominator":sum(s["source_hash_total_candidates"] for s in group),
            "range_integrity":sum(s["reported_range_correct_candidates"] for s in group) / max(1,sum(s.get("range_claim_total_candidates",0) for s in group)),
            "range_valid_claims":sum(s["reported_range_correct_candidates"] for s in group),
            "range_claims_denominator":sum(s.get("range_claim_total_candidates",0) for s in group),
            "gold_byte_correct_rate":statistics.mean(bool(s["gold_byte_correct"]) for s in answer) if answer else None,
            "gold_byte_coverage_question_numerator":sum(bool(s["gold_byte_correct"]) for s in answer),
            "gold_byte_coverage_question_denominator":len(answer),
            "stale_or_refuting_candidate":sum(s["stale_or_refuting_candidate"] for s in answer),
            "stale_or_refuting_candidate_question_denominator":len(answer),
            "stale_or_refuting_selected":sum(s["stale_or_refuting_selected"] for s in answer),
            "stale_or_refuting_selected_question_denominator":len(answer),
            "wrong_edition_candidate":sum(s["wrong_edition_candidate"] for s in answer),
            "wrong_edition_selected":sum(s["wrong_edition_selected"] for s in answer),
            "stale_conflict_co_selected_questions":sum(s["stale_conflict_co_selected"] for s in answer),
            "stale_conflict_co_selected_denominator":len(answer),
            "unanswerable_empty_rate":statistics.mean(s["noanswer_empty_result"] for s in unanswer) if unanswer else None,
            "unanswerable_false_evidence":sum(s["noanswer_false_evidence"] for s in unanswer),
            "unanswerable_false_evidence_denominator":len(unanswer),
            "unanswerable_empty_count":sum(s["noanswer_empty_result"] for s in unanswer),
            "unanswerable_success_denominator":len(unanswer),
            "language_slices": {lang: {"answerable_n":sum(s.get("language")==lang for s in answer), "candidate_recall_at_5":statistics.mean([s["candidate_recall_at_5"] for s in answer if s.get("language")==lang]) if any(s.get("language")==lang for s in answer) else None, "final_selected_coverage":statistics.mean([s["recall_at_5"] for s in answer if s.get("language")==lang]) if any(s.get("language")==lang for s in answer) else None, "unanswerable_n":sum(s.get("language")==lang for s in unanswer), "unanswerable_false_evidence":sum(s["noanswer_false_evidence"] for s in unanswer if s.get("language")==lang), "unanswerable_denominator":sum(s.get("language")==lang for s in unanswer)} for lang in ("en","zh")},
            "language_direction_slices": {f"{lang}:{direction}": {"n":sum(1 for s in answer if s.get("language")==lang and s.get("direction")==direction), "candidate_recall_at_5":statistics.mean([s["candidate_recall_at_5"] for s in answer if s.get("language")==lang and s.get("direction")==direction]) if any(s.get("language")==lang and s.get("direction")==direction for s in answer) else None, "final_selected_coverage":statistics.mean([s["recall_at_5"] for s in answer if s.get("language")==lang and s.get("direction")==direction]) if any(s.get("language")==lang and s.get("direction")==direction for s in answer) else None, "gold_byte_coverage_questions":sum(bool(s["gold_byte_correct"]) for s in answer if s.get("language")==lang and s.get("direction")==direction), "gold_byte_coverage_denominator":sum(1 for s in answer if s.get("language")==lang and s.get("direction")==direction)} for lang in ("en","zh") for direction in ("en_to_en","en_to_zh","zh_to_zh","zh_to_en")},
            "http_request_trace_count":sum(len(s.get("http",[])) for s in group),
            "verbatim_question_posts":sum(bool(s.get("http")) and (s["http"][0].get("request") or {}).get("query")==s.get("query") for s in group),
            "question_post_denominator":len(group),
            "duplicate_group_items":sum(s["duplicate_group_count"] for s in group),
            "duplicate_alias_occupancy":sum(s["duplicate_alias_occupancy"] for s in group),
            "alias_pages":sum(s["alias_pages"] for s in group),
            "budget_violations":sum(s["budget_violation"] or 0 for s in group),
            "p50_post_plus_get_ms":ablation.pct([s["post_and_read_ms"] for s in group if s.get("post_and_read_ms") is not None],.50),
            "p95_post_plus_get_ms":ablation.pct([s["post_and_read_ms"] for s in group if s.get("post_and_read_ms") is not None],.95),
            "throughput_qps":len(group)/report["policy_wall_seconds"][str(p)] if report["policy_wall_seconds"][str(p)] else None})
    return summary


if __name__ == "__main__":
    import argparse
    ap=argparse.ArgumentParser()
    ap.add_argument("--dataset-dir", default=str(BLIND_DIR))
    ap.add_argument("--out", default=str(BLIND_DIR / "live-http-summary.json"))
    ap.add_argument("--production-freeze-sha", required=True)
    args=ap.parse_args()
    manifest=json.loads((Path(args.dataset_dir)/"manifest.json").read_text(encoding="utf-8"))
    if manifest.get("dataset") != "CORE-A2-BLIND-B2":
        raise SystemExit("only the corrected B2 holdout is eligible for live evaluation")
    os.environ["AEGIS_PRODUCTION_FREEZE_SHA"] = args.production_freeze_sha
    verify_ranking_freeze(args.production_freeze_sha)
    main(args.out,args.dataset_dir)
