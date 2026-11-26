#!/usr/bin/env python3
"""Versioned, distinguishable CX-01 benchmark corpus and runner.

The v1 artifacts are immutable historical evidence. This module defines v2
materials and gold independently; HTTP requests receive only query text.
"""
import hashlib
import gzip
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
SIZES = (100, 1000, 10000)

FAMILIES = [
    ("Northstar tablet", "北辰平板", "device"),
    ("Harbor relay", "港湾中继", "network"),
    ("Cedar archive", "雪松档案", "storage"),
    ("Meridian console", "子午控制台", "access"),
    ("Kite camera", "风筝相机", "camera"),
    ("Atlas signer", "图谱签署器", "signing"),
    ("Orchid backup", "兰花备份", "backup"),
    ("Pioneer export", "先锋导出", "export"),
    ("Quartz desk", "石英工作台", "workflow"),
    ("Willow reader", "柳树阅读器", "reader"),
    ("Solstice gateway", "至日网关", "gateway"),
    ("Lumen studio", "流明工作室", "studio"),
]
CASES = [
    ("default", "What is the default {feature} for {product} in {edition}?", "{feature} 默认值"),
    ("limit", "What {feature} limit applies to {product} {edition}?", "{feature} 限额"),
    ("retention", "How long does {product} retain {feature} under {edition}?", "{feature} 保留期限"),
    ("recovery", "Which recovery path is specified for {product} {edition} {feature}?", "{feature} 恢复方式"),
    ("region", "Which region is supported by {product} {edition} for {feature}?", "{feature} 支持区域"),
    ("deadline", "What is the {feature} deadline in the {edition} guide for {product}?", "{feature} 截止时间"),
]
FEATURES = [
    ("battery reserve", "电池储备", "18 percent", "18%"),
    ("offline relay", "离线中继", "48 hours", "48 小时"),
    ("archive checksum", "档案校验", "SHA-256", "SHA-256"),
    ("review window", "复核窗口", "14 days", "14 天"),
    ("exposure lock", "曝光锁定", "1/125 second", "1/125 秒"),
    ("signature validity", "签名有效期", "90 days", "90 天"),
    ("backup retention", "备份保留", "30 days", "30 天"),
    ("export chunk", "导出分块", "8 MiB", "8 MiB"),
    ("draft expiry", "草稿期限", "7 days", "7 天"),
    ("reader cache", "阅读缓存", "256 MiB", "256 MiB"),
    ("gateway retry", "网关重试", "3 attempts", "3 次"),
    ("studio history", "工作室历史", "21 days", "21 天"),
]
EDITIONS = ("2024.2", "2025.1", "2025.3", "2026.1", "2026.2", "2026.4")


def _sha(data):
    return hashlib.sha256(data).hexdigest()


def build_dataset_v2(size):
    """Return project-scoped materials, fixed-version edges, and 72+12 labels."""
    docs, edges, questions = [], [], []
    next_id = 1
    for family, (product_en, product_zh, family_key) in enumerate(FAMILIES):
        for variant, (case_key, template, feature_template) in enumerate(CASES):
            case_no = family * len(CASES) + variant
            feature_en, feature_zh, value_en, value_zh = FEATURES[family]
            edition = EDITIONS[variant]
            feature_query = feature_en if case_no % 2 == 0 else feature_zh
            query_terms = (f"{product_en} {edition} {feature_en}" if case_no % 2 == 0
                           else f"{product_zh} {edition} {feature_zh}")
            doc_id = str(next_id)
            next_id += 1
            paired = variant == 0
            value = value_en
            body = (f"{product_en} Field Guide, edition {edition}. {case_key.title()} — {feature_en}: {value}. "
                    f"This value applies to the {edition} edition only. "
                    f"{product_zh} 使用指南，第 {edition} 版。{feature_zh}：{value_zh}。"
                    f"本条仅适用于 {edition} 版。")
            docs.append({"project": "alpha", "id": doc_id, "version": 1,
                         "active": True, "exact_key": query_terms,
                         "family": family, "split": "heldout" if family >= 9 else "evaluation",
                         "edition": edition, "family_key": family_key, "body": body, "kind": "guide"})
            required = [f"{doc_id}@1"]
            if paired:
                correction_id = str(next_id)
                next_id += 1
                corrected = "20 percent" if family == 0 else "72 hours" if family == 1 else "CRC-32" if family == 2 else "30 days"
                corrected_zh = "20%" if family == 0 else "72 小时" if family == 1 else "CRC-32" if family == 2 else "30 天"
                correction = (f"Revision bulletin 2. Corrected value: {corrected}. "
                              f"This update supersedes the immediately preceding guide. "
                              f"修订公告 2。更正值：{corrected_zh}。本更新取代紧邻的上一份指南。")
                docs.append({"project": "alpha", "id": correction_id, "version": 2,
                             "active": True, "exact_key": query_terms, "family": family,
                             "split": "heldout" if family >= 9 else "evaluation",
                             "edition": edition, "family_key": family_key,
                             "body": correction, "kind": "correction"})
                edges.append({"project": "alpha", "from_id": doc_id, "from_version": 1,
                              "to_id": correction_id, "to_version": 2, "kind": "contradicts"})
                required.append(f"{correction_id}@2")
            q_en = template.format(feature=feature_query, product=product_en, edition=edition)
            q_zh = f"{product_zh} {edition} 版的{feature_template.format(feature=feature_zh)}是什么？"
            question = q_en if case_no % 2 == 0 else q_zh
            terms = query_terms
            questions.append({"id": f"a{case_no:03d}", "question": question,
                              "terms": terms,
                              "project": "alpha", "family": family,
                              "split": "heldout" if family >= 9 else "evaluation",
                              "case_key": case_key, "edition": edition,
                              "required": required, "relevant": required, "forbidden": []})
    for index in range(12):
        family = index
        product_en, product_zh, family_key = FAMILIES[family]
        absent_en = f"subtitles locale {index:02d}"
        absent_zh = f"字幕语言 {index:02d}"
        questions.append({"id": f"u{index:02d}",
                          "question": f"Which {absent_en} is required by {product_en} 2026.4?",
                          "terms": f"{product_en} 2026.4 {absent_en} {absent_zh}",
                          "exact_key": None, "project": "alpha", "family": family,
                          "split": "heldout" if family >= 9 else "evaluation",
                          "required": [], "relevant": [], "forbidden": []})
    alpha_count = sum(d["project"] == "alpha" for d in docs)
    filler_index = 0
    while alpha_count < size:
        family = filler_index % len(FAMILIES)
        product_en, product_zh, family_key = FAMILIES[family]
        feature_en, feature_zh, _, _ = FEATURES[family]
        edition = EDITIONS[filler_index % len(EDITIONS)]
        filler_index += 1
        docs.append({"project": "alpha", "id": str(next_id), "version": 1,
                     "active": True, "exact_key": "", "family": family,
                     "split": "heldout" if family >= 9 else "evaluation",
                     "edition": edition, "family_key": family_key,
                     "body": (f"{product_en} index entry, edition {edition}: {feature_en} appears in the table of contents. "
                              f"{product_zh} 索引条目，第 {edition} 版：目录提及{feature_zh}，本条不是规范值。"),
                     "kind": "index_entry"})
        next_id += 1
        alpha_count += 1
    for index, row in enumerate([d for d in docs if d["project"] == "alpha"][:20]):
        docs.append({**row, "project": "beta", "id": str(900000 + index),
                     "exact_key": "", "kind": "forbidden_copy"})
    return docs, edges, questions


def prepare(output=None):
    """Write independent, hashed v2 fixtures without touching v1 evidence."""
    output = Path(output or ROOT / "docs" / "verification" / "core-a")
    output.mkdir(parents=True, exist_ok=True)
    corpora, golds = [], []
    for size in SIZES:
        docs, edges, questions = build_dataset_v2(size)
        corpus = {"version": 2, "documents": docs, "edges": edges, "questions": questions}
        corpus_bytes = json.dumps(corpus, ensure_ascii=False, sort_keys=True, indent=2).encode("utf-8")
        gold_bytes = json.dumps(questions, ensure_ascii=False, sort_keys=True,
                               separators=(",", ":")).encode("utf-8")
        corpus_name = f"context-v2-corpus-{size}.json"
        (output / corpus_name).write_bytes(corpus_bytes + b"\n")
        answerable = sum(bool(q["required"]) for q in questions)
        unanswerable = len(questions) - answerable
        corpora.append({"size_per_project": size, "blocks_alpha": size,
                        "blocks_beta_isolation": 20, "answerable": answerable,
                        "unanswerable": unanswerable, "question_count": len(questions),
                        "heldout_families": [9, 10, 11], "corpus_file": corpus_name,
                        "corpus_sha256": _sha(corpus_bytes), "corpus_file_sha256": _sha(corpus_bytes+b"\n"),
                        "gold_sha256": _sha(gold_bytes),
                        "docs_sha256": _sha(json.dumps(docs, ensure_ascii=False, sort_keys=True,
                                                       separators=(",", ":")).encode()),
                        "edges_sha256": _sha(json.dumps(edges, ensure_ascii=False, sort_keys=True,
                                                        separators=(",", ":")).encode())})
        golds.append({"size": size, "sha256": _sha(gold_bytes), "questions": questions})
    manifest = {"schema": 2, "dataset_version": "CX-01-v2", "corpora": corpora,
                "gold": [{k: v for k, v in item.items() if k != "questions"} for item in golds],
                "generator": "integration/context_core_a_benchmark_v2.py",
                "generator_sha256": _sha(Path(__file__).read_bytes()),
                "distinguishability": "72 unique answerable product/edition/case questions; 12 unanswerable questions; document-family holdout 9-11; paired revision conflicts for each family default case; query requests contain query text only."}
    (output / "context-v2-benchmark-manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return manifest, golds


def measure_http(output):
    """Benchmark the live v1 API under three test-only data projections.

    The exact-precedence projection uses query-matching material titles, the
    FTS projection uses searchable body text and nonmatching titles, and the
    hybrid projection adds fixed-version graph neighbors. Request bodies are
    identical across projections and contain no gold refs.
    """
    import os
    import platform
    import random
    import resource
    import statistics
    import subprocess
    import tempfile
    import time
    from concurrent.futures import ThreadPoolExecutor
    import acceptance as acceptance_module
    output = Path(output)
    output.mkdir(parents=True, exist_ok=True)
    runner_path = HERE / "context_core_a_benchmark.py"
    sys.path.insert(0, str(HERE))
    import context_core_a_benchmark as runner
    pg = Path(os.getenv("PGBIN") or subprocess.run(["pg_config", "--bindir"], text=True,
                    capture_output=True, check=True).stdout.strip())
    samples, cells, manifests = [], [], []
    methods = ("exact_precedence", "fts_only", "fts_plus_fixed_edge")
    with tempfile.TemporaryDirectory(prefix="aegis-context-v2-live-", dir="/tmp") as tmpname:
        tmp = Path(tmpname)
        with runner.database(tmp) as (dsn, sql, _restart):
            postgres_version = sql("SHOW server_version")
            host = dsn.split("host=", 1)[1].split()[0]
            token = "context-core-a-owner-token-v2"
            identities = tmp / "identities.json"
            identities.write_text(json.dumps({"owner": runner.digest(token.encode())}), encoding="utf-8")
            service_env = dict(os.environ, AEGIS_DSN=dsn, AEGIS_ADDR="127.0.0.1:0",
                              AEGIS_IDENTITIES=str(identities), AEGIS_WORKERS="0",
                              PGHOST=host, PGUSER="fixture", PGDATABASE="postgres", PGPORT="5432")
            binary = tmp / "aegis"
            built = subprocess.run(["go", "build", "-o", str(binary), "./cmd/aegis"], cwd=ROOT,
                                   env=service_env, text=True, capture_output=True)
            if built.returncode:
                raise RuntimeError(f"go build failed: {built.stderr[-3000:]}")
            subprocess.run([str(binary), "init"], cwd=ROOT, env=service_env,
                           text=True, capture_output=True, check=True)
            with acceptance_module.service(str(binary), service_env) as base:
                for size in SIZES:
                    docs, edges, questions = build_dataset_v2(size)
                    alpha_docs = [d for d in docs if d["project"] == "alpha"]
                    beta_docs = [d for d in docs if d["project"] == "beta"]
                    q_by_gold = {}
                    for q in questions:
                        for ref in q["required"]:
                            q_by_gold.setdefault(ref, q)
                    method_projects = {}
                    method_idmaps = {}
                    for method in methods:
                        label = {"exact_precedence":"exact", "fts_only":"fts", "fts_plus_fixed_edge":"hybrid"}[method]
                        project_id = runner.api_request(base, token, "POST", "", {"name":f"context-v2-{label}-{size}"})["id"]
                        beta_project = runner.api_request(base, token, "POST", "", {"name":f"context-v2-beta-{label}-{size}"})["id"]
                        by_gold = {f"{d['id']}@{d['version']}":d for d in alpha_docs}
                        idmap, material_ids = {}, {}
                        def name_for(doc):
                            ref = f"{doc['id']}@{doc['version']}"
                            q = q_by_gold.get(ref)
                            if method == "exact_precedence" and q:
                                return q["terms"]
                            return f"source doc {doc['id']}"
                        def insert_materials(pid, selected):
                            rows = [{"project_id":int(pid), "name":name_for(d), "body":d["body"]} for d in selected]
                            for start in range(0, len(rows), 100):
                                batch = rows[start:start+100]
                                data = json.dumps(batch, ensure_ascii=False, separators=(",", ":")).encode().hex()
                                sql("INSERT INTO materials(project_id,name,body) SELECT project_id,name,body "
                                    f"FROM json_populate_recordset(NULL::materials,convert_from(decode('{data}','hex'),'UTF8')::json)")
                        insert_materials(project_id, alpha_docs)
                        insert_materials(beta_project, beta_docs)
                        rows = json.loads(sql(f"SELECT coalesce(json_agg(json_build_object('id',id::text,'name',name,'body',body)),'[]') FROM materials WHERE project_id={int(project_id)}"))
                        title_to_docs = {}
                        for d in alpha_docs:
                            title_to_docs.setdefault(name_for(d), []).append(d)
                        for row in rows:
                            matches = title_to_docs[row["name"]]
                            if len(matches) > 1:
                                matches = [d for d in matches if d["body"] == row["body"]]
                            if len(matches) != 1:
                                raise RuntimeError(f"ambiguous material-to-gold source mapping: {row['name']}")
                            d = matches[0]
                            gold = f"{d['id']}@{d['version']}"
                            idmap["material:"+row["id"]] = {"gold_ref":gold,"doc":d}
                            material_ids[gold] = int(row["id"])
                        # Only the hybrid projection carries relational evidence.
                        graph_edges_loaded = 0
                        if method == "fts_plus_fixed_edge":
                            for edge in edges:
                                endpoint_refs = [f"{edge['from_id']}@{edge['from_version']}",
                                                 f"{edge['to_id']}@{edge['to_version']}"]
                                node_ids=[]
                                for ref in endpoint_refs:
                                    doc=by_gold[ref]
                                    role="guide" if doc["kind"] == "guide" else "correction"
                                    material_id=material_ids[ref]
                                    artifact_id=int(sql(f"INSERT INTO artifacts(project_id,material_id,name,latest_version) VALUES({int(project_id)},{material_id},{runner.quote('v2-'+role)},1) RETURNING id").splitlines()[0])
                                    raw=doc["body"].encode("utf-8")
                                    sql(f"INSERT INTO artifact_versions(project_id,artifact_id,version,filename,content,sha256) VALUES({int(project_id)},{artifact_id},1,'bench.txt',decode('{raw.hex()}','hex'),decode('{runner.digest(raw)}','hex'))")
                                    node_id=int(sql(f"INSERT INTO graph_nodes(project_id,graph,kind,node_key) VALUES({int(project_id)},'asset','document',{runner.quote('v2-'+ref)}) RETURNING id").splitlines()[0])
                                    sql(f"INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version) VALUES({int(project_id)},{node_id},1,'asset',{runner.quote(role)},{artifact_id},1)")
                                    idmap["asset:"+str(node_id)]={"gold_ref":ref,"doc":doc}
                                    node_ids.append(node_id)
                                # The asset graph schema allows documents edges; the paired source
                                # bodies themselves state the revision conflict explicitly.
                                sql(f"INSERT INTO graph_edges(project_id,graph,from_node_id,from_version,to_node_id,to_version,kind) VALUES({int(project_id)},'asset',{node_ids[0]},1,{node_ids[1]},1,'documents')")
                                graph_edges_loaded += 1
                        actual_alpha_materials = int(sql(f"SELECT count(*) FROM materials WHERE project_id={int(project_id)}"))
                        actual_beta_materials = int(sql(f"SELECT count(*) FROM materials WHERE project_id={int(beta_project)}"))
                        actual_graph_edges = int(sql(f"SELECT count(*) FROM graph_edges WHERE project_id={int(project_id)} AND graph='asset'"))
                        expected_graph_edges = len(edges) if method == "fts_plus_fixed_edge" else 0
                        if actual_alpha_materials != size or actual_beta_materials != 20 or actual_graph_edges != expected_graph_edges:
                            raise RuntimeError(f"fixture count mismatch {method}/{size}: alpha={actual_alpha_materials}, beta={actual_beta_materials}, edges={actual_graph_edges}")
                        method_projects[method]=project_id
                        method_idmaps[method]=idmap
                        manifests.append({"size":size,"method":method,"project":str(project_id),
                                          "beta_project":str(beta_project),"alpha_materials":actual_alpha_materials,
                                          "beta_copies":actual_beta_materials,
                                          "graph_edges_loaded":graph_edges_loaded,
                                          "actual_asset_graph_edges":actual_graph_edges,
                                          "dataset_sha256":runner.digest(json.dumps(alpha_docs,ensure_ascii=False,sort_keys=True,separators=(",",":")).encode())})
                    for method in methods:
                        project_id=method_projects[method]
                        idmap=method_idmaps[method]
                        for concurrency in runner.CONCURRENCY:
                            for round_no in range(1, runner.ROUNDS+1):
                                sequence=[questions[i % len(questions)] for i in range(runner.PER_CELL)]
                                random.Random(90210+size+concurrency*100+round_no).shuffle(sequence)
                                indexed=list(enumerate(sequence))
                                batches=[indexed[i::concurrency] for i in range(concurrency)]
                                wall_start=time.perf_counter()
                                with ThreadPoolExecutor(max_workers=concurrency) as pool:
                                    futures=[pool.submit(runner.production_batch,base,token,project_id,size,concurrency,round_no,batch,idmap) for batch in batches]
                                    worker_results=[future.result() for future in futures]
                                wall_ms=(time.perf_counter()-wall_start)*1000
                                cell=[]
                                for results in worker_results:
                                    for result in results:
                                        q=result["query"]
                                        ranked=result["ranked"]
                                        refs=[x["ref"] for x in ranked]
                                        selected={x["ref"] for x in result["selected"]}
                                        required=set(q["required"])
                                        receipt=result["receipt"]
                                        tokens=receipt["budget"]["input_tokens"]
                                        evidence_check={"source_count":len(ranked),"source_map_mismatch":0,
                                          "original_hash_mismatch":0,"excerpt_range_mismatch":0,
                                          "derived_hash_mismatch":0}
                                        for candidate in ranked:
                                            source_ref=candidate["source_ref"]
                                            source_key=source_ref.get("kind","")+":"+str(source_ref.get("id"))
                                            mapped=idmap.get(source_key)
                                            if not mapped or mapped["gold_ref"] != candidate["ref"]:
                                                evidence_check["source_map_mismatch"]+=1
                                                continue
                                            source_bytes=mapped["doc"]["body"].encode("utf-8")
                                            if runner.digest(source_bytes) != candidate["original_sha256"]:
                                                evidence_check["original_hash_mismatch"]+=1
                                            if candidate.get("derived_sha256") and candidate.get("content") is not None:
                                                if runner.digest(candidate["content"].encode("utf-8")) != candidate["derived_sha256"]:
                                                    evidence_check["derived_hash_mismatch"]+=1
                                            start,end=candidate.get("range",[None,None])
                                            if candidate.get("content") is not None and start is not None and end is not None and candidate["representation"] == "raw_content":
                                                if source_bytes[int(start):int(end)] != candidate["content"].encode("utf-8"):
                                                    evidence_check["excerpt_range_mismatch"]+=1
                                        sample={"dataset_version":"CX-01-v2","size":size,"concurrency":concurrency,
                                          "round":round_no,"method":method,"query_id":q["id"],"family":q["family"],
                                          "split":q["split"],"language":"bilingual" if any(ord(c)>127 for c in q["terms"]) else "english",
                                          "query":q["question"],"query_terms":q["terms"],"temperature":"uncontrolled_cache",
                                          "snapshot_id":receipt["id"],"state":receipt["state"],"index_watermark":receipt["index_watermark"],
                                          "tokenizer_ref":receipt["tokenizer_ref"],"budget":receipt["budget"],"ranked":ranked,
                                          "ranked_count":len(ranked),"selected":result["selected"],"omissions":result["omissions"],
                                          "required":sorted(required),"required_count":len(required),"required_omitted":len(required-selected),
                                          "paired":len(required)>1,"recall_at_5":len(required & set(refs[:runner.K]))/len(required) if required else None,
                                          "precision_at_5":len(required & set(refs[:runner.K]))/runner.K if required else None,
                                          "input_tokens":tokens,"budget_violation":int(tokens+receipt["budget"]["output_reserve"]+receipt["budget"]["safety_margin"]>receipt["budget"]["window"]),
                                          "project_leaks":sum(x["source_ref"].get("kind","")+":"+x["source_ref"]["id"] not in idmap for x in ranked),
                                          "wrong_source_or_version":sum(x["ref"].startswith("unknown:") or (x["ref"].split("@")[0] in {r.split("@")[0] for r in required} and x["ref"] not in required) for x in ranked),
                                          "evidence_check":evidence_check,
                                          "post_ms":result["post_ms"],"post_and_items_ms":result["post_and_items_ms"],
                                          "range_evidence":[{"ref":x["ref"],"range":x["range"],"original_sha256":x["original_sha256"],"derived_sha256":x["derived_sha256"],"representation":x["representation"],"hit_reason":x["hit_reason"]} for x in ranked]}
                                        cell.append(sample);samples.append(sample)
                                cells.append({"size":size,"concurrency":concurrency,"round":round_no,"method":method,
                                              "query_count":len(cell),"throughput_qps":len(cell)/(wall_ms/1000),
                                              "summary":runner.production_summary(cell)})
    report={"requirement_id":"CX-01","case_id":"context-core-a-v2-live-http-benchmark",
      "status":"measured","contract_version":1,"api":"real Go service loopback over HTTP; public v1 contract unchanged",
      "configuration":{"dataset_version":"CX-01-v2","sizes":list(SIZES),"concurrency":list(runner.CONCURRENCY),
        "rounds":runner.ROUNDS,"queries_per_cell":runner.PER_CELL,"k":runner.K,"methods":list(methods)},
      "channel_design":{"exact_precedence":"query-matching natural material title; service exact channel is returned before duplicate FTS candidate",
        "fts_only":"nonmatching title, query terms in indexed source body, no graph edges",
        "fts_plus_fixed_edge":"same searchable source plus a fixed-version graph neighbor for paired cases",
        "limitation":"The API has no channel-disable flag. These are integration-only data projections; title terms remain part of the production GIN index, so exact-precedence is a distinguishable API path but not a mathematically isolated exact-only channel."},
      "environment":{"os":platform.platform(),"python":platform.python_version(),"postgres":postgres_version,"cpu_count":os.cpu_count()},
      "dataset_manifest":manifests,"gold_manifest_sha256":runner.digest(json.dumps(build_dataset_v2(100)[2],ensure_ascii=False,sort_keys=True,separators=(",",":")).encode()),
      "methods_note":"Every POST body contains contract metadata and q['terms'] only; gold source refs are used only after the GET response for local scoring. No provider call.",
      "query_text_note":"The real HTTP request sends the product/edition/feature keyword string in query, not the display natural-language question. Gold question text and gold refs are never sent.",
      "limitations":["Fixture corpus is synthetic and bilingual, not independently authored by domain experts.",
        "Cache state was not flushed or controlled; all latency figures are ordinary observed loopback request timings.",
        "Fixture tokenizer counters are not real model token counts; provider not called.",
        "The exact-precedence path is distinguishable by returned hit_reason but the public API does not support isolated channel switches.",
        "No 16 MiB artifact streaming or BlobStore performance is measured."],
      "cells":cells,"samples":samples,
      "evidence_validation_totals":{k:sum(s["evidence_check"][k] for s in samples) for k in
        ("source_count","source_map_mismatch","original_hash_mismatch","excerpt_range_mismatch","derived_hash_mismatch")},
      "peak_rss_kib":{"controller":resource.getrusage(resource.RUSAGE_SELF).ru_maxrss,
        "psql_children":resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss}}
    raw=output/"context-v2-benchmark-production-raw.json.gz"
    with gzip.open(raw,"wt",encoding="utf-8",compresslevel=6) as stream:
        json.dump(report,stream,ensure_ascii=False,indent=2)
        stream.write("\n")
    return report


def measure_sql(output):
    """Run exact, production-tokenized FTS, and fixed-edge SQL controls."""
    import tempfile
    sys.path.insert(0, str(HERE))
    import context_core_a_benchmark as runner
    runner.build_dataset = build_dataset_v2
    output = Path(output)
    output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="aegis-context-v2-sql-stage-", dir="/tmp") as stage:
        report = runner.measure(Path(stage))
    report["dataset_version"] = "CX-01-v2"
    report["case_id"] = "context-core-a-v2-sql-benchmark"
    report["configuration"]["tokenizer"] = "aegis_context_terms_v1 + fixture-codepoint@1 budget"
    report["methods"]["exact"] = "Natural query exact-name/key equality; query text only, no gold-only match key."
    report["methods"]["fts"] = "PostgreSQL english-config FTS over aegis_context_terms_v1(body), GIN indexed; direct SQL fixture, not HTTP."
    report["methods"]["hybrid"] = "The same SQL FTS candidate set plus one-hop fixed-id/version references/supports/contradicts fixture edges; reciprocal rank denominator 60."
    report["sql_timing_method"] = "psql \\timing per statement, elapsed client-side over the local socket; the clock CTE field is diagnostic-invalid and is not used for latency summaries."
    report["limitations"].append("Server clock CTE values are retained only as invalid diagnostic evidence; latency uses psql \\timing wall measurements per SELECT.")
    raw = json.dumps(report, ensure_ascii=False, indent=2).encode("utf-8") + b"\n"
    with gzip.open(output / "context-v2-benchmark-sql-raw.json.gz", "wb", compresslevel=6) as stream:
        stream.write(raw)
    return report


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument("--prepare-only", action="store_true", help="write v2 data/manifest; never run services")
    parser.add_argument("--output", type=Path)
    parser.add_argument("--http-only", action="store_true", help="run the live HTTP matrix without rerunning standalone SQL")
    parser.add_argument("--sql-only", action="store_true", help="run standalone SQL without starting the service")
    args = parser.parse_args()
    manifest, golds = prepare(args.output)
    print(json.dumps({"dataset_version": "CX-01-v2", "sizes": [c["size_per_project"] for c in manifest["corpora"]],
                      "answerable": 72, "unanswerable": 12,
                      "question_gold_sha256": [x["sha256"] for x in manifest["gold"]]}, ensure_ascii=False))
    if not args.prepare_only:
        destination=args.output or ROOT / "docs" / "verification" / "core-a"
        result={}
        if not args.http_only:
            sql_report=measure_sql(destination)
            result.update({"sql_samples":len(sql_report["samples"]),"sql_cells":len(sql_report["cells"])})
        if not args.sql_only:
            http_report=measure_http(destination)
            result.update({"production_samples":len(http_report["samples"]),"production_cells":len(http_report["cells"]),
                           "status":http_report["status"]})
        print(json.dumps(result))
